package exchangerate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// DefaultMaxChangePercent is how far, in percent either way, a currency's rate may move from
// one week to the next before the update is held back as an anomaly, when no limit is set.
const DefaultMaxChangePercent = 10

// The digits customs_exchange_rates.rate holds: NUMERIC(18, 6).
const (
	rateScale         = 6
	rateIntegerDigits = 18 - rateScale
)

// ErrAnomalies is returned by Update when the new rates look wrong against the current ones and
// the update was not forced: nothing was stored. The Result returned with it lists the anomalies.
var ErrAnomalies = errors.New("the new exchange rates have anomalies; review them and force the update if they are right")

// ValidationError is returned by Update when the new rates are not valid rates at all, such as a
// rate of 0 or an unknown currency code. Unlike an anomaly, forcing does not get past it.
type ValidationError struct {
	// Problems describes each thing wrong with the request.
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid exchange rates: " + strings.Join(e.Problems, "; ")
}

// UpdateRequest is a week's rates as Customs published them: the JSON an admin sends each week.
type UpdateRequest struct {
	// EffectiveFrom and EffectiveTo are the first and last day the rates apply, both included,
	// as YYYY-MM-DD.
	EffectiveFrom string `json:"effectiveFrom"`
	EffectiveTo   string `json:"effectiveTo"`
	// SourceURL is where Customs published the rates: an https URL.
	SourceURL string `json:"sourceUrl"`
	// Rates maps each currency's ISO 4217 code to the LKR value of one unit of it, as a decimal
	// string with at most 6 decimal places, such as "298.45". LKR is not listed: its rate is
	// always 1. Each currency may appear once: see CurrencyRates.
	Rates CurrencyRates `json:"rates"`
}

// Options are how Update treats the new rates.
type Options struct {
	// DryRun reports what the update would change and its anomalies, and stores nothing.
	DryRun bool
	// Force stores the new rates even when they have anomalies.
	Force bool
}

// ChangeStatus is how a currency's rate changes in an update.
type ChangeStatus string

const (
	StatusAdded     ChangeStatus = "added"
	StatusRemoved   ChangeStatus = "removed"
	StatusChanged   ChangeStatus = "changed"
	StatusUnchanged ChangeStatus = "unchanged"
)

// Change is how one currency's rate changes in an update.
type Change struct {
	CurrencyCode string       `json:"currencyCode"`
	Status       ChangeStatus `json:"status"`
	// Old is the current rate; nil for an added currency.
	Old *decimal.Decimal `json:"old"`
	// New is the new rate; nil for a removed currency.
	New *decimal.Decimal `json:"new"`
	// ChangePercent is how far the rate moves, in percent of the old rate, rounded to 2 decimal
	// places; nil unless the currency has both an old and a new rate.
	ChangePercent *decimal.Decimal `json:"changePercent"`
}

// AnomalyKind is what looks wrong about the new rates.
type AnomalyKind string

const (
	// AnomalyRateChange is a rate moving more than the allowed percentage from the current one.
	AnomalyRateChange AnomalyKind = "rate_change"
	// AnomalyMissingCurrency is a currency that has a rate now but none in the new rates.
	AnomalyMissingCurrency AnomalyKind = "missing_currency"
	// AnomalyStaleWeek is new rates that start before the current ones: last week's, uploaded again.
	AnomalyStaleWeek AnomalyKind = "stale_week"
)

// Anomaly is one thing that looks wrong about the new rates against the current ones. It holds
// the update back unless the update is forced.
type Anomaly struct {
	Kind AnomalyKind `json:"kind"`
	// CurrencyCode is the currency it concerns; empty for one about the whole week.
	CurrencyCode string `json:"currencyCode,omitempty"`
	Message      string `json:"message"`
}

// Result is what an update changes, or would change on a dry run or when it is held back.
type Result struct {
	// Applied is whether the new rates were stored.
	Applied bool `json:"applied"`
	DryRun  bool `json:"dryRun"`
	// Forced is whether the new rates were stored despite anomalies.
	Forced        bool   `json:"forced"`
	EffectiveFrom string `json:"effectiveFrom"`
	EffectiveTo   string `json:"effectiveTo"`
	// Changes lists every currency in the current or the new rates, by currency code.
	Changes   []Change  `json:"changes"`
	Anomalies []Anomaly `json:"anomalies"`
}

// Service keeps the exchange rates: it lists them, and replaces them all with a week's new
// rates once they are valid and, unless forced, free of anomalies.
type Service struct {
	store            store
	maxChangePercent decimal.Decimal
}

// NewService returns the service on db's customs_exchange_rates table. maxChangePercent is how
// far, in percent either way, a rate may move in one update without being an anomaly; 0 or less
// means DefaultMaxChangePercent.
func NewService(db *sql.DB, maxChangePercent float64) *Service {
	return newService(newPostgresStore(db), maxChangePercent)
}

func newService(st store, maxChangePercent float64) *Service {
	if maxChangePercent <= 0 {
		maxChangePercent = DefaultMaxChangePercent
	}
	return &Service{store: st, maxChangePercent: decimal.NewFromFloat(maxChangePercent)}
}

// List returns the current rates, by currency code.
func (s *Service) List(ctx context.Context) ([]Rate, error) {
	return s.store.List(ctx)
}

// Update replaces every rate with req's. It returns a *ValidationError, with no Result, when req
// is not valid. Otherwise it compares the new rates with the current ones and returns the
// changes and anomalies:
//   - on a dry run, it stores nothing, whatever the anomalies;
//   - with anomalies and no Force, it stores nothing and returns ErrAnomalies;
//   - otherwise it stores the new rates in place of all the current ones.
//
// The comparison and the replacement happen in one transaction, so a concurrent update can't
// change the current rates between them.
func (s *Service) Update(ctx context.Context, req UpdateRequest, opts Options) (Result, error) {
	next, err := parseRequest(req)
	if err != nil {
		return Result{}, err
	}

	if opts.DryRun {
		current, err := s.store.List(ctx)
		if err != nil {
			return Result{}, err
		}
		result := s.compare(current, next)
		result.DryRun = true
		return result, nil
	}

	var result Result
	err = s.store.Swap(ctx, func(current []Rate) ([]Rate, error) {
		result = s.compare(current, next)
		if len(result.Anomalies) > 0 && !opts.Force {
			return nil, ErrAnomalies
		}
		return next, nil
	})
	if errors.Is(err, ErrAnomalies) {
		return result, ErrAnomalies
	}
	if err != nil {
		return Result{}, err
	}
	result.Applied = true
	result.Forced = len(result.Anomalies) > 0
	return result, nil
}

var currencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

// ratePattern is the only form a rate may take: plain digits, with "." and more digits for a
// fraction. decimal.NewFromString also reads "+298.45", "2.9845E2" and ".5", which the README
// tells the AI agent never to write; a rate in one of those forms is more likely a misread
// than a value Customs published, so it is refused, not parsed.
var ratePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// parseRequest checks req and returns its rates, by currency code, or a *ValidationError naming
// everything wrong with it.
func parseRequest(req UpdateRequest) ([]Rate, error) {
	from, to, problems := parseDates(req.EffectiveFrom, req.EffectiveTo)
	if u, err := url.Parse(req.SourceURL); err != nil || u.Scheme != "https" || u.Host == "" {
		problems = append(problems, fmt.Sprintf("sourceUrl %q is not an https URL", req.SourceURL))
	}
	if len(req.Rates) == 0 {
		problems = append(problems, "rates lists no currency")
	}

	codes := make([]string, 0, len(req.Rates))
	for code := range req.Rates {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	rates := make([]Rate, 0, len(codes))
	for _, code := range codes {
		rate, problem := parseRate(code, req.Rates[code])
		if problem != "" {
			problems = append(problems, problem)
			continue
		}
		rates = append(rates, Rate{CurrencyCode: code, Rate: rate, EffectiveFrom: from, EffectiveTo: to, SourceURL: req.SourceURL})
	}

	if len(problems) > 0 {
		return nil, &ValidationError{Problems: problems}
	}
	return rates, nil
}

// parseDates parses the first and last day of a week's rates, and describes what is wrong with
// them.
func parseDates(effectiveFrom, effectiveTo string) (from, to time.Time, problems []string) {
	from, fromErr := time.Parse(time.DateOnly, effectiveFrom)
	if fromErr != nil {
		problems = append(problems, fmt.Sprintf("effectiveFrom %q is not a date in the form YYYY-MM-DD", effectiveFrom))
	}
	to, toErr := time.Parse(time.DateOnly, effectiveTo)
	if toErr != nil {
		problems = append(problems, fmt.Sprintf("effectiveTo %q is not a date in the form YYYY-MM-DD", effectiveTo))
	}
	if fromErr == nil && toErr == nil && to.Before(from) {
		problems = append(problems, fmt.Sprintf("effectiveTo %s is before effectiveFrom %s", effectiveTo, effectiveFrom))
	}
	return from, to, problems
}

// rateLimit is the smallest rate with more integer digits than customs_exchange_rates.rate holds.
var rateLimit = decimal.New(1, rateIntegerDigits)

// parseRate parses currency code's rate, or describes what is wrong with it.
func parseRate(code, value string) (decimal.Decimal, string) {
	if code == "LKR" {
		return decimal.Decimal{}, "rates lists LKR, whose rate is always 1"
	}
	if !currencyCodePattern.MatchString(code) {
		return decimal.Decimal{}, fmt.Sprintf("rates lists %q, which is not a currency code of 3 capital letters", code)
	}
	if !ratePattern.MatchString(value) {
		return decimal.Decimal{}, fmt.Sprintf("the %s rate %q is not a plain decimal number such as \"298.45\"", code, value)
	}
	rate, err := decimal.NewFromString(value)
	switch {
	case err != nil:
		return decimal.Decimal{}, fmt.Sprintf("the %s rate %q is not a number", code, value)
	case !rate.IsPositive():
		return decimal.Decimal{}, fmt.Sprintf("the %s rate %s is not greater than 0", code, value)
	case !rate.Equal(rate.Truncate(rateScale)):
		return decimal.Decimal{}, fmt.Sprintf("the %s rate %s has more than %d decimal places", code, value, rateScale)
	case rate.GreaterThanOrEqual(rateLimit):
		return decimal.Decimal{}, fmt.Sprintf("the %s rate %s has more than %d digits before the decimal point", code, value, rateIntegerDigits)
	}
	return rate, ""
}

var hundred = decimal.NewFromInt(100)

// compare lists how next changes current, and its anomalies. next is by currency code, as
// parseRequest returns it.
func (s *Service) compare(current, next []Rate) Result {
	result := Result{Changes: []Change{}, Anomalies: []Anomaly{}}
	if len(next) > 0 {
		result.EffectiveFrom = next[0].EffectiveFrom.Format(time.DateOnly)
		result.EffectiveTo = next[0].EffectiveTo.Format(time.DateOnly)
	}

	old := make(map[string]Rate, len(current))
	var latestFrom time.Time
	for _, r := range current {
		old[r.CurrencyCode] = r
		if r.EffectiveFrom.After(latestFrom) {
			latestFrom = r.EffectiveFrom
		}
	}
	if len(next) > 0 && len(current) > 0 && next[0].EffectiveFrom.Before(latestFrom) {
		result.Anomalies = append(result.Anomalies, Anomaly{
			Kind: AnomalyStaleWeek,
			Message: fmt.Sprintf("the new rates start on %s, before the current ones, which start on %s",
				result.EffectiveFrom, latestFrom.Format(time.DateOnly)),
		})
	}

	seen := make(map[string]bool, len(next))
	for _, n := range next {
		seen[n.CurrencyCode] = true
		newRate := n.Rate
		o, ok := old[n.CurrencyCode]
		if !ok {
			result.Changes = append(result.Changes, Change{CurrencyCode: n.CurrencyCode, Status: StatusAdded, New: &newRate})
			continue
		}
		oldRate := o.Rate
		change := newRate.Sub(oldRate).Div(oldRate).Mul(hundred)
		rounded := change.Round(2)
		status := StatusChanged
		if newRate.Equal(oldRate) {
			status = StatusUnchanged
		}
		result.Changes = append(result.Changes, Change{
			CurrencyCode: n.CurrencyCode, Status: status, Old: &oldRate, New: &newRate, ChangePercent: &rounded,
		})
		if change.Abs().GreaterThan(s.maxChangePercent) {
			result.Anomalies = append(result.Anomalies, Anomaly{
				Kind:         AnomalyRateChange,
				CurrencyCode: n.CurrencyCode,
				Message: fmt.Sprintf("the %s rate moves %s%% (from %s to %s), more than the %s%% allowed",
					n.CurrencyCode, rounded.StringFixed(2), oldRate, newRate, s.maxChangePercent),
			})
		}
	}

	for _, o := range current {
		if seen[o.CurrencyCode] {
			continue
		}
		oldRate := o.Rate
		result.Changes = append(result.Changes, Change{CurrencyCode: o.CurrencyCode, Status: StatusRemoved, Old: &oldRate})
		result.Anomalies = append(result.Anomalies, Anomaly{
			Kind:         AnomalyMissingCurrency,
			CurrencyCode: o.CurrencyCode,
			Message:      fmt.Sprintf("%s has a rate now but none in the new rates", o.CurrencyCode),
		})
	}
	sort.SliceStable(result.Changes, func(i, j int) bool {
		return result.Changes[i].CurrencyCode < result.Changes[j].CurrencyCode
	})
	return result
}
