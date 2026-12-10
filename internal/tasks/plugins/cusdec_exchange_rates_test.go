package plugins

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/OpenNSW/core/taskflow/plugins"
	"github.com/OpenNSW/core/taskflow/store"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/nsw-srilanka/internal/exchangerate"
)

type fakeExchangeRates struct {
	rates []exchangerate.Rate
	err   error
	calls int
}

func (f *fakeExchangeRates) List(context.Context) ([]exchangerate.Rate, error) {
	f.calls++
	return f.rates, f.err
}

const testRatesSource = "https://www.customs.gov.lk/exchange-rates/"

func testRate(code, rate, from, to string) exchangerate.Rate {
	return exchangerate.Rate{
		CurrencyCode:  code,
		Rate:          decimal.RequireFromString(rate),
		EffectiveFrom: mustDate(from),
		EffectiveTo:   mustDate(to),
		SourceURL:     testRatesSource,
	}
}

func mustDate(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// thisWeek is the stored USD and EUR rates for the week of 2026-12-07.
func thisWeek() *fakeExchangeRates {
	return &fakeExchangeRates{rates: []exchangerate.Rate{
		testRate("USD", "298.45", "2026-12-07", "2026-12-13"),
		testRate("EUR", "321.10", "2026-12-07", "2026-12-13"),
	}}
}

// exchangeRatesPlugin returns the plugin with today as the date in Colombo.
func exchangeRatesPlugin(rates ExchangeRates, today string) *CusdecExchangeRatesPlugin {
	p := NewCusdecExchangeRatesPlugin(rates)
	p.now = func() time.Time { return mustDate(today).Add(12 * time.Hour) }
	return p
}

func draftItem(amount any, currency string) map[string]any {
	invoice := map[string]any{"amount": amount}
	if currency != "" {
		invoice["currencyCode"] = currency
	}
	return map[string]any{"valuation": map[string]any{"invoiceAmount": invoice}}
}

func exchangeRatesCtx(draft any) plugins.PluginContext {
	inputs := map[string]any{}
	if draft != nil {
		inputs["cusdec_draft"] = draft
	}
	return plugins.PluginContext{
		Context:         context.Background(),
		Record:          &store.TaskRecord{TaskID: "task-1", CaseID: "case-1"},
		Inputs:          inputs,
		OutputNamespace: "rates",
	}
}

// outputDraft returns the draft the plugin wrote under its namespace.
func outputDraft(t *testing.T, ctx plugins.PluginContext) map[string]any {
	t.Helper()
	out, ok := ctx.Record.Data["rates"].(map[string]any)
	require.True(t, ok, "the plugin writes its output under its namespace")
	draft, ok := out["cusdec_draft"].(map[string]any)
	require.True(t, ok, "the output holds the draft")
	return draft
}

func itemRate(t *testing.T, draft map[string]any, i int) any {
	t.Helper()
	return invoiceAmount(draft["items"].([]any)[i])["exchangeRate"]
}

// Each item gets its currency's rate, and the draft records the rates used.
func TestCusdecExchangeRates_AddsEachItemsRate(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{
		"valuation": map[string]any{"totalAmountInvoiced": map[string]any{"amount": 300, "currencyCode": "USD"}},
		"items":     []any{draftItem(100, "USD"), draftItem("200.50", "eur"), draftItem(50, "USD")},
	})
	rates := thisWeek()

	require.NoError(t, exchangeRatesPlugin(rates, "2026-12-10").Execute(ctx, nil))

	draft := outputDraft(t, ctx)
	assert.Equal(t, 298.45, itemRate(t, draft, 0))
	assert.Equal(t, 321.10, itemRate(t, draft, 1))
	assert.Equal(t, 298.45, itemRate(t, draft, 2))
	assert.NotContains(t, draft["valuation"].(map[string]any)["totalAmountInvoiced"], "exchangeRate",
		"nothing reads a rate on the invoice total yet")
	assert.Equal(t, map[string]any{
		"rates": []any{
			map[string]any{"currencyCode": "EUR", "rate": "321.1", "effectiveFrom": "2026-12-07", "effectiveTo": "2026-12-13", "sourceUrl": testRatesSource},
			map[string]any{"currencyCode": "USD", "rate": "298.45", "effectiveFrom": "2026-12-07", "effectiveTo": "2026-12-13", "sourceUrl": testRatesSource},
		},
		"warnings": []any{},
	}, draft["exchangeRates"])
	assert.Equal(t, 1, rates.calls, "the rates are listed once per task")
}

// An item invoiced in LKR needs no conversion.
func TestCusdecExchangeRates_LKRIsOne(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": []any{draftItem(1000, "LKR")}})

	require.NoError(t, exchangeRatesPlugin(&fakeExchangeRates{}, "2026-12-10").Execute(ctx, nil))

	draft := outputDraft(t, ctx)
	assert.Equal(t, float64(1), itemRate(t, draft, 0))
	assert.Equal(t, map[string]any{
		"rates":    []any{map[string]any{"currencyCode": "LKR", "rate": "1"}},
		"warnings": []any{},
	}, draft["exchangeRates"])
}

// A currency with no stored rate gets rate 0, so the review goes on, with a warning.
func TestCusdecExchangeRates_MissingCurrencyIsZero(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": []any{draftItem(100, "JPY"), draftItem(5, "JPY")}})

	require.NoError(t, exchangeRatesPlugin(thisWeek(), "2026-12-10").Execute(ctx, nil))

	draft := outputDraft(t, ctx)
	assert.Equal(t, float64(0), itemRate(t, draft, 0))
	assert.Equal(t, float64(0), itemRate(t, draft, 1))
	audit := draft["exchangeRates"].(map[string]any)
	assert.Empty(t, audit["rates"])
	assert.Equal(t, []any{"no exchange rate is stored for JPY, so its statistical value is 0"}, audit["warnings"],
		"a currency is warned about once, however many items use it")
}

// A rate whose week is over is still used, with a warning; its last day is not over yet.
func TestCusdecExchangeRates_StaleRateIsUsed(t *testing.T) {
	for _, tc := range []struct {
		today string
		stale bool
	}{
		{today: "2026-12-13", stale: false},
		{today: "2026-12-14", stale: true},
	} {
		t.Run(tc.today, func(t *testing.T) {
			ctx := exchangeRatesCtx(map[string]any{"items": []any{draftItem(100, "USD")}})

			require.NoError(t, exchangeRatesPlugin(thisWeek(), tc.today).Execute(ctx, nil))

			draft := outputDraft(t, ctx)
			assert.Equal(t, 298.45, itemRate(t, draft, 0))
			warnings := draft["exchangeRates"].(map[string]any)["warnings"]
			if tc.stale {
				assert.Equal(t, []any{"the USD rate is for 2026-12-07 to 2026-12-13, a week that is over; it is used until a newer week is stored"}, warnings)
			} else {
				assert.Empty(t, warnings)
			}
		})
	}
}

// Today is the date in Colombo: late on the 13th in UTC is already the 14th there.
func TestCusdecExchangeRates_TodayIsInColombo(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": []any{draftItem(100, "USD")}})
	p := NewCusdecExchangeRatesPlugin(thisWeek())
	p.now = func() time.Time { return time.Date(2026, 12, 13, 20, 0, 0, 0, time.UTC) }

	require.NoError(t, p.Execute(ctx, nil))

	assert.Len(t, outputDraft(t, ctx)["exchangeRates"].(map[string]any)["warnings"], 1)
}

// An item without a currency, or without an invoice amount, gets no rate, so its export
// falls back to 0.
func TestCusdecExchangeRates_SkipsItemsWithoutACurrency(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": []any{
		draftItem(100, ""),
		map[string]any{"valuation": map[string]any{}},
		"not an item",
	}})

	require.NoError(t, exchangeRatesPlugin(thisWeek(), "2026-12-10").Execute(ctx, nil))

	draft := outputDraft(t, ctx)
	assert.NotContains(t, invoiceAmount(draft["items"].([]any)[0]), "exchangeRate")
	assert.Equal(t, map[string]any{"rates": []any{}, "warnings": []any{}}, draft["exchangeRates"])
}

// A draft whose items are not a list is passed on with only the (empty) audit added.
func TestCusdecExchangeRates_ItemsNotAList(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": "none"})

	require.NoError(t, exchangeRatesPlugin(thisWeek(), "2026-12-10").Execute(ctx, nil))

	draft := outputDraft(t, ctx)
	assert.Equal(t, "none", draft["items"])
}

// A task without a draft goes on to the review without rates, and without listing them.
func TestCusdecExchangeRates_NoDraft(t *testing.T) {
	for name, draft := range map[string]any{"absent": nil, "not an object": "draft"} {
		t.Run(name, func(t *testing.T) {
			ctx := exchangeRatesCtx(draft)
			rates := thisWeek()

			require.NoError(t, exchangeRatesPlugin(rates, "2026-12-10").Execute(ctx, nil))

			assert.Nil(t, ctx.Record.Data)
			assert.Zero(t, rates.calls)
		})
	}
}

// The plugin writes a copy: the inputs are left as they were.
func TestCusdecExchangeRates_LeavesTheInputsAlone(t *testing.T) {
	input := map[string]any{"items": []any{draftItem(100, "USD")}}
	ctx := exchangeRatesCtx(input)

	require.NoError(t, exchangeRatesPlugin(thisWeek(), "2026-12-10").Execute(ctx, nil))

	assert.Equal(t, map[string]any{"items": []any{draftItem(100, "USD")}}, input)
}

// A failed lookup may clear, so the step is retried.
func TestCusdecExchangeRates_ReportsAFailedLookup(t *testing.T) {
	ctx := exchangeRatesCtx(map[string]any{"items": []any{draftItem(100, "USD")}})

	err := exchangeRatesPlugin(&fakeExchangeRates{err: errors.New("connection refused")}, "2026-12-10").Execute(ctx, nil)

	require.Error(t, err)
	assert.False(t, plugins.IsPermanent(err), "a failed lookup may clear, so the step is retried")
	assert.Nil(t, ctx.Record.Data)
}

// A step without a record or an output namespace parks on its first attempt.
func TestCusdecExchangeRates_PermanentErrors(t *testing.T) {
	noRecord := exchangeRatesCtx(map[string]any{})
	noRecord.Record = nil
	noNamespace := exchangeRatesCtx(map[string]any{})
	noNamespace.OutputNamespace = ""

	for name, tc := range map[string]struct {
		ctx     plugins.PluginContext
		errType string
	}{
		"no record":    {ctx: noRecord, errType: plugins.ErrorTypeInput},
		"no namespace": {ctx: noNamespace, errType: plugins.ErrorTypeConfig},
	} {
		t.Run(name, func(t *testing.T) {
			err := exchangeRatesPlugin(thisWeek(), "2026-12-10").Execute(tc.ctx, nil)

			errType, permanent := plugins.PermanentType(err)
			require.True(t, permanent)
			assert.Equal(t, tc.errType, errType)
		})
	}
}
