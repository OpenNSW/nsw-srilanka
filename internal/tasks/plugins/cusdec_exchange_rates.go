package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/OpenNSW/core/shared/deepcopy"

	"github.com/OpenNSW/nsw-srilanka/internal/exchangerate"
)

// TaskTypeCusdecExchangeRates adds the stored Customs exchange rates to a CusDec draft, so the
// draft's XML export can convert each item's invoice amount to LKR for its statistical value.
const TaskTypeCusdecExchangeRates = "CUSDEC_EXCHANGE_RATES"

// cusdecDraftInput is the input key the plugin reads the CusDec draft from, and the key it
// writes the draft back under, inside its output namespace.
const cusdecDraftInput = "cusdec_draft"

// colombo is the time zone Customs publishes its weekly rates in.
var colombo = time.FixedZone("Asia/Colombo", 5*3600+1800)

// ExchangeRates lists the stored exchange rates. exchangerate's Service satisfies it.
type ExchangeRates interface {
	List(ctx context.Context) ([]exchangerate.Rate, error)
}

// CusdecExchangeRatesPlugin writes, under its output namespace, a copy of the cusdec_draft
// input with the exchange rate of each item's invoice currency:
//   - items[i].valuation.invoiceAmount.exchangeRate, a number: the LKR value of one unit of
//     the item's currency;
//   - exchangeRates, the rates used and why any is missing or out of date, for audit.
//
// It never blocks the review: a currency with no stored rate gets rate 0, and a rate whose
// week is over is still used, each with a warning.
type CusdecExchangeRatesPlugin struct {
	rates ExchangeRates
	now   func() time.Time
}

// NewCusdecExchangeRatesPlugin returns the plugin, reading the rates from rates.
func NewCusdecExchangeRatesPlugin(rates ExchangeRates) *CusdecExchangeRatesPlugin {
	return &CusdecExchangeRatesPlugin{rates: rates, now: time.Now}
}

// Execute adds the rates to the draft. A task without a draft is left as it is. Only a failed
// lookup of the rates is an error, and it stays retryable.
func (p *CusdecExchangeRatesPlugin) Execute(ctx pluginContext, _ json.RawMessage) error {
	if ctx.Record == nil {
		return inputError(fmt.Errorf("cusdec_exchange_rates: task record is nil"))
	}
	if ctx.OutputNamespace == "" {
		return configError(fmt.Errorf("cusdec_exchange_rates: an output namespace is required"))
	}
	input, ok := ctx.Inputs[cusdecDraftInput].(map[string]any)
	if !ok {
		slog.Info("cusdec_exchange_rates: the task has no CusDec draft, so no rates are added",
			"taskId", ctx.Record.TaskID)
		return nil
	}
	stored, err := p.rates.List(ctx.Context)
	if err != nil {
		return fmt.Errorf("cusdec_exchange_rates: list the exchange rates: %w", err)
	}

	draft := deepcopy.Map(input)
	lookup := newRateLookup(stored, p.now().In(colombo).Format(time.DateOnly), ctx.Record.TaskID)
	items, _ := draft["items"].([]any)
	for _, item := range items {
		amount := invoiceAmount(item)
		if amount == nil {
			continue
		}
		code, _ := amount["currencyCode"].(string)
		if code = strings.ToUpper(strings.TrimSpace(code)); code == "" {
			continue
		}
		amount["exchangeRate"] = lookup.rate(code)
	}
	draft["exchangeRates"] = lookup.audit()

	if ctx.Record.Data == nil {
		ctx.Record.Data = make(map[string]any)
	}
	ctx.Record.Data[ctx.OutputNamespace] = map[string]any{cusdecDraftInput: draft}
	slog.Info("cusdec_exchange_rates: added the exchange rates to the CusDec draft",
		"taskId", ctx.Record.TaskID, "currencies", len(lookup.used), "warnings", len(lookup.warnings))
	return nil
}

// invoiceAmount returns item's valuation.invoiceAmount object, or nil when it has none.
func invoiceAmount(item any) map[string]any {
	itemMap, _ := item.(map[string]any)
	valuation, _ := itemMap["valuation"].(map[string]any)
	amount, _ := valuation["invoiceAmount"].(map[string]any)
	return amount
}

// rateLookup finds each currency's rate once, recording the rates it used and a warning for
// each currency it has no rate for, or only an out-of-date one.
type rateLookup struct {
	byCode   map[string]exchangerate.Rate
	today    string
	taskID   string
	used     map[string]map[string]any
	warnings []any
	results  map[string]float64
}

func newRateLookup(stored []exchangerate.Rate, today, taskID string) *rateLookup {
	byCode := make(map[string]exchangerate.Rate, len(stored))
	for _, r := range stored {
		byCode[r.CurrencyCode] = r
	}
	return &rateLookup{
		byCode:  byCode,
		today:   today,
		taskID:  taskID,
		used:    make(map[string]map[string]any),
		results: make(map[string]float64),
	}
}

// rate returns the LKR value of one unit of code: 1 for LKR, and 0 for a currency with no
// stored rate.
func (l *rateLookup) rate(code string) float64 {
	if v, seen := l.results[code]; seen {
		return v
	}
	v := l.find(code)
	l.results[code] = v
	return v
}

func (l *rateLookup) find(code string) float64 {
	if code == "LKR" {
		l.used[code] = map[string]any{"currencyCode": code, "rate": "1"}
		return 1
	}
	r, ok := l.byCode[code]
	if !ok {
		l.warn(code, fmt.Sprintf("No exchange rate is stored for %s, so its statistical value is 0", code))
		return 0
	}
	from, to := r.EffectiveFrom.Format(time.DateOnly), r.EffectiveTo.Format(time.DateOnly)
	if l.today > to {
		l.warn(code, fmt.Sprintf("The %s rate is for %s to %s, a week that is over; it is used until a newer week is stored", code, from, to))
	}
	l.used[code] = map[string]any{
		"currencyCode":  code,
		"rate":          r.Rate.String(),
		"effectiveFrom": from,
		"effectiveTo":   to,
		"sourceUrl":     r.SourceURL,
	}
	return r.Rate.InexactFloat64()
}

func (l *rateLookup) warn(code, msg string) {
	slog.Warn("cusdec_exchange_rates: "+msg, "taskId", l.taskID, "currency", code)
	l.warnings = append(l.warnings, msg)
}

// audit returns the rates used, by currency code, and the warnings. It leaves warnings out
// when there are none, so a workflow can map them with "?!" and drop the ones an earlier
// run wrote.
func (l *rateLookup) audit() map[string]any {
	codes := make([]string, 0, len(l.used))
	for code := range l.used {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	rates := make([]any, 0, len(codes))
	for _, code := range codes {
		rates = append(rates, l.used[code])
	}
	audit := map[string]any{"rates": rates}
	if len(l.warnings) > 0 {
		audit["warnings"] = l.warnings
	}
	return audit
}
