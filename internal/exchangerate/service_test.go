package exchangerate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStore holds the rates in memory. Swap replaces them as postgresStore's does: all of them,
// and only when decide returns no error.
type fakeStore struct {
	rates   []Rate
	listErr error
	swapErr error
	swaps   int
}

func (f *fakeStore) List(context.Context) ([]Rate, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.rates, nil
}

func (f *fakeStore) Swap(_ context.Context, decide func([]Rate) ([]Rate, error)) error {
	if f.swapErr != nil {
		return f.swapErr
	}
	next, err := decide(f.rates)
	if err != nil {
		return err
	}
	f.rates = next
	f.swaps++
	return nil
}

func rate(code, value, from, to string) Rate {
	return Rate{CurrencyCode: code, Rate: decimal.RequireFromString(value), EffectiveFrom: day(from), EffectiveTo: day(to), SourceURL: sourceURL}
}

// lastWeek is the stored rates of the week of 30 November.
func lastWeek() []Rate {
	return []Rate{
		rate("EUR", "320", "2026-11-30", "2026-12-06"),
		rate("USD", "300", "2026-11-30", "2026-12-06"),
	}
}

// request is the week of 7 December with rates, which change last week's within 10%.
func request(rates map[string]string) UpdateRequest {
	return UpdateRequest{EffectiveFrom: "2026-12-07", EffectiveTo: "2026-12-13", SourceURL: sourceURL, Rates: rates}
}

func thisWeek() UpdateRequest {
	return request(map[string]string{"EUR": "320", "USD": "303.5", "GBP": "377.9"})
}

func ptr(value string) *decimal.Decimal {
	d := decimal.RequireFromString(value)
	return &d
}

// assertChange checks one Change, comparing the decimals by value.
func assertChange(t *testing.T, want, got Change) {
	t.Helper()
	assert.Equal(t, want.CurrencyCode, got.CurrencyCode)
	assert.Equal(t, want.Status, got.Status, want.CurrencyCode)
	for _, pair := range []struct {
		name      string
		want, got *decimal.Decimal
	}{{"old", want.Old, got.Old}, {"new", want.New, got.New}, {"changePercent", want.ChangePercent, got.ChangePercent}} {
		if pair.want == nil {
			assert.Nil(t, pair.got, "%s %s", want.CurrencyCode, pair.name)
			continue
		}
		if assert.NotNil(t, pair.got, "%s %s", want.CurrencyCode, pair.name) {
			assert.True(t, pair.want.Equal(*pair.got), "%s %s: want %s, got %s", want.CurrencyCode, pair.name, pair.want, pair.got)
		}
	}
}

func anomalyKinds(result Result) []string {
	var kinds []string
	for _, a := range result.Anomalies {
		kinds = append(kinds, string(a.Kind)+":"+a.CurrencyCode)
	}
	return kinds
}

// --- Update: applied ---

// Rates within the limit replace the current ones, with every currency's change listed.
func TestUpdate_AppliesRatesWithinTheLimit(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	svc := newService(st, 10)

	result, err := svc.Update(context.Background(), thisWeek(), Options{})

	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.False(t, result.DryRun)
	assert.False(t, result.Forced)
	assert.Equal(t, "2026-12-07", result.EffectiveFrom)
	assert.Equal(t, "2026-12-13", result.EffectiveTo)
	assert.Empty(t, result.Anomalies)
	require.Len(t, result.Changes, 3)
	assertChange(t, Change{CurrencyCode: "EUR", Status: StatusUnchanged, Old: ptr("320"), New: ptr("320"), ChangePercent: ptr("0")}, result.Changes[0])
	assertChange(t, Change{CurrencyCode: "GBP", Status: StatusAdded, New: ptr("377.9")}, result.Changes[1])
	assertChange(t, Change{CurrencyCode: "USD", Status: StatusChanged, Old: ptr("300"), New: ptr("303.5"), ChangePercent: ptr("1.17")}, result.Changes[2])

	assert.Equal(t, 1, st.swaps)
	require.Len(t, st.rates, 3)
	for _, r := range st.rates {
		assert.Equal(t, day("2026-12-07"), r.EffectiveFrom, r.CurrencyCode)
		assert.Equal(t, day("2026-12-13"), r.EffectiveTo, r.CurrencyCode)
		assert.Equal(t, sourceURL, r.SourceURL, r.CurrencyCode)
	}
	assert.Equal(t, []string{"EUR", "GBP", "USD"}, []string{st.rates[0].CurrencyCode, st.rates[1].CurrencyCode, st.rates[2].CurrencyCode})
}

// The first rates go into an empty table: every currency is added, and nothing is an anomaly.
func TestUpdate_FirstLoad(t *testing.T) {
	st := &fakeStore{}

	result, err := newService(st, 10).Update(context.Background(), thisWeek(), Options{})

	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.Empty(t, result.Anomalies)
	require.Len(t, result.Changes, 3)
	for _, c := range result.Changes {
		assert.Equal(t, StatusAdded, c.Status, c.CurrencyCode)
	}
	assert.Len(t, st.rates, 3)
}

// The same week may be sent again, to correct a rate.
func TestUpdate_SameWeekAgain(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	req := request(map[string]string{"EUR": "321", "USD": "300"})
	req.EffectiveFrom, req.EffectiveTo = "2026-11-30", "2026-12-06"

	result, err := newService(st, 10).Update(context.Background(), req, Options{})

	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.Empty(t, result.Anomalies)
}

// --- Update: anomalies ---

// A move of exactly the limit is allowed; just past it, either way, is an anomaly.
func TestUpdate_ChangeLimit(t *testing.T) {
	tests := []struct {
		usd     string
		anomaly bool
	}{
		{"330", false},        // +10%
		{"270", false},        // -10%
		{"330.000001", true},  // just over +10%
		{"269.999999", true},  // just over -10%
		{"400", true},         // +33.33%
		{"299.999999", false}, // a tiny move
		{"300.000000", false}, // unchanged, written with trailing zeros
	}
	for _, tt := range tests {
		t.Run(tt.usd, func(t *testing.T) {
			st := &fakeStore{rates: lastWeek()}

			result, err := newService(st, 10).Update(context.Background(), request(map[string]string{"EUR": "320", "USD": tt.usd}), Options{})

			if tt.anomaly {
				require.ErrorIs(t, err, ErrAnomalies)
				assert.False(t, result.Applied)
				assert.Equal(t, []string{"rate_change:USD"}, anomalyKinds(result))
				assert.Equal(t, 0, st.swaps)
				assert.Equal(t, lastWeek(), st.rates)
				return
			}
			require.NoError(t, err)
			assert.True(t, result.Applied)
			assert.Empty(t, result.Anomalies)
		})
	}
}

// A currency missing from the new rates is an anomaly, and listed as removed.
func TestUpdate_MissingCurrency(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}

	result, err := newService(st, 10).Update(context.Background(), request(map[string]string{"USD": "300"}), Options{})

	require.ErrorIs(t, err, ErrAnomalies)
	assert.Equal(t, []string{"missing_currency:EUR"}, anomalyKinds(result))
	require.Len(t, result.Changes, 2)
	assertChange(t, Change{CurrencyCode: "EUR", Status: StatusRemoved, Old: ptr("320")}, result.Changes[0])
	assert.Equal(t, lastWeek(), st.rates)
}

// Rates that start before the current ones are an older week, sent again by mistake.
func TestUpdate_StaleWeek(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	req := request(map[string]string{"EUR": "320", "USD": "300"})
	req.EffectiveFrom, req.EffectiveTo = "2026-11-23", "2026-11-29"

	result, err := newService(st, 10).Update(context.Background(), req, Options{})

	require.ErrorIs(t, err, ErrAnomalies)
	assert.Equal(t, []string{"stale_week:"}, anomalyKinds(result))
	assert.Contains(t, result.Anomalies[0].Message, "2026-11-30")
}

// Every anomaly is reported at once, the whole week's first.
func TestUpdate_ReportsEveryAnomaly(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	req := request(map[string]string{"USD": "400"})
	req.EffectiveFrom = "2026-11-01"

	result, err := newService(st, 10).Update(context.Background(), req, Options{})

	require.ErrorIs(t, err, ErrAnomalies)
	assert.Equal(t, []string{"stale_week:", "rate_change:USD", "missing_currency:EUR"}, anomalyKinds(result))
	assert.Equal(t, "the USD rate moves 33.33% (from 300 to 400), more than the 10% allowed", result.Anomalies[1].Message)
}

// Force stores rates with anomalies, and the result says so.
func TestUpdate_Force(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}

	result, err := newService(st, 10).Update(context.Background(), request(map[string]string{"USD": "400"}), Options{Force: true})

	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.True(t, result.Forced)
	assert.Equal(t, []string{"rate_change:USD", "missing_currency:EUR"}, anomalyKinds(result))
	require.Len(t, st.rates, 1)
	assert.True(t, st.rates[0].Rate.Equal(decimal.RequireFromString("400")))
}

// Force with nothing to override stores the rates as usual: the result is not marked forced.
func TestUpdate_ForceWithoutAnomalies(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}

	result, err := newService(st, 10).Update(context.Background(), thisWeek(), Options{Force: true})

	require.NoError(t, err)
	assert.True(t, result.Applied)
	assert.False(t, result.Forced)
}

// The limit is configurable, and 0 or less means the default.
func TestUpdate_MaxChangePercent(t *testing.T) {
	tests := []struct {
		name    string
		max     float64
		anomaly bool
	}{
		{"a wider limit lets 15% through", 20, false},
		{"a narrower limit holds 15% back", 5, true},
		{"0 means the default of 10", 0, true},
		{"a negative limit means the default", -1, true},
		{"a fractional limit", 15.5, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeStore{rates: lastWeek()}

			_, err := newService(st, tt.max).Update(context.Background(), request(map[string]string{"EUR": "320", "USD": "345"}), Options{})

			if tt.anomaly {
				assert.ErrorIs(t, err, ErrAnomalies)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// --- Update: dry run ---

// A dry run reports the changes and anomalies and stores nothing, even with Force.
func TestUpdate_DryRun(t *testing.T) {
	for _, force := range []bool{false, true} {
		st := &fakeStore{rates: lastWeek()}

		result, err := newService(st, 10).Update(context.Background(), request(map[string]string{"USD": "400"}), Options{DryRun: true, Force: force})

		require.NoError(t, err, "force=%v", force)
		assert.True(t, result.DryRun)
		assert.False(t, result.Applied)
		assert.False(t, result.Forced)
		assert.Equal(t, []string{"rate_change:USD", "missing_currency:EUR"}, anomalyKinds(result))
		assert.Len(t, result.Changes, 2)
		assert.Equal(t, 0, st.swaps)
		assert.Equal(t, lastWeek(), st.rates)
	}
}

func TestUpdate_DryRunListError(t *testing.T) {
	errList := errors.New("connection reset")
	st := &fakeStore{listErr: errList}

	_, err := newService(st, 10).Update(context.Background(), thisWeek(), Options{DryRun: true})

	assert.ErrorIs(t, err, errList)
}

// --- Update: store errors ---

func TestUpdate_StoreError(t *testing.T) {
	errSwap := errors.New("connection reset")
	st := &fakeStore{swapErr: errSwap}

	result, err := newService(st, 10).Update(context.Background(), thisWeek(), Options{})

	assert.ErrorIs(t, err, errSwap)
	assert.NotErrorIs(t, err, ErrAnomalies)
	assert.False(t, result.Applied)
}

// --- Update: validation ---

// Invalid rates are refused before the store is touched, forced or not, with every problem named.
func TestUpdate_Validation(t *testing.T) {
	tests := []struct {
		name    string
		req     UpdateRequest
		problem string
	}{
		{"no rates", request(nil), "rates lists no currency"},
		{"LKR", request(map[string]string{"LKR": "1"}), "rates lists LKR, whose rate is always 1"},
		{"lower-case code", request(map[string]string{"usd": "300"}), `rates lists "usd", which is not a currency code of 3 capital letters`},
		{"short code", request(map[string]string{"US": "300"}), `rates lists "US"`},
		{"not a number", request(map[string]string{"USD": "abc"}), `the USD rate "abc" is not a plain decimal number such as "298.45"`},
		{"empty rate", request(map[string]string{"USD": ""}), `the USD rate "" is not a plain decimal number`},
		{"leading plus", request(map[string]string{"USD": "+298.45"}), `the USD rate "+298.45" is not a plain decimal number`},
		{"exponent", request(map[string]string{"USD": "2.9845E2"}), `the USD rate "2.9845E2" is not a plain decimal number`},
		{"lower-case exponent", request(map[string]string{"USD": "1e2"}), `the USD rate "1e2" is not a plain decimal number`},
		{"no integer part", request(map[string]string{"USD": ".5"}), `the USD rate ".5" is not a plain decimal number`},
		{"no fraction after the point", request(map[string]string{"USD": "5."}), `the USD rate "5." is not a plain decimal number`},
		{"thousands separator", request(map[string]string{"USD": "1,298.45"}), `the USD rate "1,298.45" is not a plain decimal number`},
		{"comma as the decimal point", request(map[string]string{"USD": "298,45"}), `the USD rate "298,45" is not a plain decimal number`},
		{"spaces", request(map[string]string{"USD": " 298.45"}), `the USD rate " 298.45" is not a plain decimal number`},
		{"currency sign", request(map[string]string{"USD": "Rs298.45"}), `the USD rate "Rs298.45" is not a plain decimal number`},
		{"non-ASCII digits", request(map[string]string{"USD": "٣٠٠"}), `the USD rate "٣٠٠" is not a plain decimal number`},
		{"zero", request(map[string]string{"USD": "0"}), "the USD rate 0 is not greater than 0"},
		{"negative", request(map[string]string{"USD": "-300"}), `the USD rate "-300" is not a plain decimal number`},
		{"zero with decimals", request(map[string]string{"USD": "0.000000"}), "the USD rate 0.000000 is not greater than 0"},
		{"7 decimal places", request(map[string]string{"JPY": "1.1234567"}), "the JPY rate 1.1234567 has more than 6 decimal places"},
		{"13 integer digits", request(map[string]string{"USD": "1000000000000"}), "the USD rate 1000000000000 has more than 12 digits before the decimal point"},
		{"bad effectiveFrom", func() UpdateRequest { r := thisWeek(); r.EffectiveFrom = "07/12/2026"; return r }(), `effectiveFrom "07/12/2026" is not a date`},
		{"missing effectiveTo", func() UpdateRequest { r := thisWeek(); r.EffectiveTo = ""; return r }(), `effectiveTo "" is not a date`},
		{"dates reversed", func() UpdateRequest { r := thisWeek(); r.EffectiveTo = "2026-12-06"; return r }(), "effectiveTo 2026-12-06 is before effectiveFrom 2026-12-07"},
		{"http URL", func() UpdateRequest { r := thisWeek(); r.SourceURL = "http://www.customs.gov.lk/"; return r }(), `sourceUrl "http://www.customs.gov.lk/" is not an https URL`},
		{"missing URL", func() UpdateRequest { r := thisWeek(); r.SourceURL = ""; return r }(), `sourceUrl "" is not an https URL`},
		{"URL without a host", func() UpdateRequest { r := thisWeek(); r.SourceURL = "https:///rates"; return r }(), "is not an https URL"},
	}
	for _, tt := range tests {
		for _, opts := range []Options{{}, {Force: true}, {DryRun: true}} {
			t.Run(tt.name, func(t *testing.T) {
				st := &fakeStore{rates: lastWeek(), listErr: errors.New("must not list"), swapErr: errors.New("must not swap")}

				result, err := newService(st, 10).Update(context.Background(), tt.req, opts)

				var verr *ValidationError
				require.ErrorAs(t, err, &verr)
				assert.Contains(t, strings.Join(verr.Problems, "\n"), tt.problem)
				assert.Equal(t, Result{}, result)
			})
		}
	}
}

// Every problem is named at once, not just the first.
func TestUpdate_ValidationNamesEveryProblem(t *testing.T) {
	req := UpdateRequest{EffectiveFrom: "x", EffectiveTo: "2026-12-13", SourceURL: "ftp://x", Rates: map[string]string{"USD": "0", "LKR": "1", "EUR": "320"}}

	_, err := newService(&fakeStore{}, 10).Update(context.Background(), req, Options{})

	var verr *ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Equal(t, []string{
		`effectiveFrom "x" is not a date in the form YYYY-MM-DD`,
		`sourceUrl "ftp://x" is not an https URL`,
		"rates lists LKR, whose rate is always 1",
		"the USD rate 0 is not greater than 0",
	}, verr.Problems)
	assert.True(t, strings.HasPrefix(err.Error(), "invalid exchange rates: "))
}

// --- List ---

func TestList(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}

	rates, err := newService(st, 10).List(context.Background())

	require.NoError(t, err)
	assert.Equal(t, lastWeek(), rates)
}

// The API returns a Result as it is: rates go as decimal strings, so no precision is lost, and
// a missing old or new rate as null.
func TestResult_JSON(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	result, err := newService(st, 10).Update(context.Background(), request(map[string]string{"USD": "400.5"}), Options{DryRun: true})
	require.NoError(t, err)

	body, err := json.Marshal(result)

	require.NoError(t, err)
	assert.JSONEq(t, `{
		"applied": false, "dryRun": true, "forced": false,
		"effectiveFrom": "2026-12-07", "effectiveTo": "2026-12-13",
		"changes": [
			{"currencyCode": "EUR", "status": "removed", "old": "320", "new": null, "changePercent": null},
			{"currencyCode": "USD", "status": "changed", "old": "300", "new": "400.5", "changePercent": "33.5"}
		],
		"anomalies": [
			{"kind": "rate_change", "currencyCode": "USD", "message": "the USD rate moves 33.50% (from 300 to 400.5), more than the 10% allowed"},
			{"kind": "missing_currency", "currencyCode": "EUR", "message": "EUR has a rate now but none in the new rates"}
		]
	}`, string(body))
}

// Plain decimals are accepted in every form the pattern allows, and stored by value.
func TestUpdate_PlainDecimalRates(t *testing.T) {
	for value, want := range map[string]string{
		"298":        "298",
		"298.45":     "298.45",
		"298.450000": "298.45",
		"0.5":        "0.5",
		"0.000001":   "0.000001",
		"0298.45":    "298.45",
	} {
		t.Run(value, func(t *testing.T) {
			st := &fakeStore{}

			_, err := newService(st, 10).Update(context.Background(), request(map[string]string{"USD": value}), Options{})

			require.NoError(t, err)
			require.Len(t, st.rates, 1)
			assert.True(t, st.rates[0].Rate.Equal(decimal.RequireFromString(want)), "stored %s", st.rates[0].Rate)
		})
	}
}
