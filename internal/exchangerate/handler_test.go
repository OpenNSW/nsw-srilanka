package exchangerate

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OpenNSW/core/platform/audit"
	"github.com/OpenNSW/core/platform/authn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupHandler returns a handler on st, with an audit capture, and a mux serving its routes.
func setupHandler(st *fakeStore) (*http.ServeMux, *audit.CaptureSink) {
	auditor, sink := audit.NewWithCapture()
	h := NewHandler(newService(st, 10), auditor, 1<<10)
	mux := http.NewServeMux()
	mux.HandleFunc(ListRoute, h.HandleList)
	mux.HandleFunc(UpdateRoute, h.HandleUpdate)
	return mux, sink
}

// serve sends a request as an SLTB admin, or with no principal when anonymous.
func serve(mux *http.ServeMux, method, target, body string, anonymous bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if !anonymous {
		r = r.WithContext(authn.ContextWithPrincipal(r.Context(), &authn.Principal{
			Kind: authn.KindUser, UserID: "admin-1", Roles: []string{"SLTB Admin"}, OUHandle: "sltb",
		}))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), rec.Body.String())
	return v
}

// --- GET ---

func TestHandleList(t *testing.T) {
	stored := lastWeek()
	stored[0].UpdatedAt = updatedAt
	mux, _ := setupHandler(&fakeStore{rates: stored})

	rec := serve(mux, http.MethodGet, "/api/v1/admin/exchange-rates", "", false)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"rates":[
		{"currencyCode":"EUR","rate":"320","effectiveFrom":"2026-11-30","effectiveTo":"2026-12-06",
		 "sourceUrl":"https://www.customs.gov.lk/exchange-rates/","updatedAt":"2026-12-07T03:00:00Z"},
		{"currencyCode":"USD","rate":"300","effectiveFrom":"2026-11-30","effectiveTo":"2026-12-06",
		 "sourceUrl":"https://www.customs.gov.lk/exchange-rates/","updatedAt":"0001-01-01T00:00:00Z"}]}`, rec.Body.String())
}

// No rates yet is an empty list, not null.
func TestHandleList_Empty(t *testing.T) {
	mux, _ := setupHandler(&fakeStore{})

	rec := serve(mux, http.MethodGet, "/api/v1/admin/exchange-rates", "", false)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"rates":[]}`, rec.Body.String())
}

func TestHandleList_StoreError(t *testing.T) {
	mux, _ := setupHandler(&fakeStore{listErr: errors.New("connection reset")})

	rec := serve(mux, http.MethodGet, "/api/v1/admin/exchange-rates", "", false)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "connection reset")
}

// --- PUT ---

// Rates within the limit are stored, and the update is audited as one.
func TestHandleUpdate_Applied(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates", thisWeekBody, false)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	result := decode[Result](t, rec)
	assert.True(t, result.Applied)
	assert.False(t, result.Forced)
	assert.Len(t, result.Changes, 3)
	assert.Empty(t, result.Anomalies)
	assert.Len(t, st.rates, 3)

	records := sink.Records()
	require.Len(t, records, 1)
	rec0 := records[0]
	assert.Equal(t, audit.EventCustoms, rec0.EventType)
	assert.Equal(t, audit.ActionUpdate, rec0.Action)
	assert.Equal(t, audit.StatusSuccess, rec0.Status)
	assert.Equal(t, audit.ActorAdmin, rec0.ActorType)
	assert.Equal(t, targetExchangeRates, rec0.TargetType)
	assert.Equal(t, "2026-12-07", rec0.TargetID)
	assert.Equal(t, true, rec0.Metadata["applied"])
	assert.Equal(t, 3, rec0.Metadata["currencies"])
	assert.Equal(t, map[string]string{"EUR": "320", "USD": "303.5", "GBP": "377.9"}, rec0.Metadata["rates"],
		"the audit keeps the week's rates after the next week replaces them")
	assert.NotContains(t, rec0.Metadata, "anomalies")
}

// Anomalies hold the update back with 409, listing them beside the changes; the old rates stay.
func TestHandleUpdate_Anomalies(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"https://www.customs.gov.lk/exchange-rates/","rates":{"USD":"400"}}`

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates", body, false)

	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	resp := decode[AnomaliesResponse](t, rec)
	assert.Equal(t, ErrAnomalies.Error(), resp.Error)
	assert.False(t, resp.Applied)
	assert.Equal(t, []string{"rate_change:USD", "missing_currency:EUR"}, anomalyLabels(resp.Anomalies))
	assert.Len(t, resp.Changes, 2)
	assert.Equal(t, lastWeek(), st.rates)

	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.StatusFailure, records[0].Status)
	assert.Equal(t, []string{"rate_change:USD", "missing_currency:EUR"}, records[0].Metadata["anomalies"])
}

// force=true stores rates with anomalies, and says so.
func TestHandleUpdate_Force(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"https://www.customs.gov.lk/exchange-rates/","rates":{"EUR":"320","USD":"400"}}`

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates?force=true", body, false)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	result := decode[Result](t, rec)
	assert.True(t, result.Applied)
	assert.True(t, result.Forced)
	assert.Equal(t, 1, st.swaps)
	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.StatusSuccess, records[0].Status)
	assert.Equal(t, true, records[0].Metadata["force"])
	assert.Equal(t, true, records[0].Metadata["forced"])
}

// dryRun=true reports and stores nothing, even with anomalies, and is audited as a read.
func TestHandleUpdate_DryRun(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"https://www.customs.gov.lk/exchange-rates/","rates":{"USD":"400"}}`

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates?dryRun=true", body, false)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	result := decode[Result](t, rec)
	assert.True(t, result.DryRun)
	assert.False(t, result.Applied)
	assert.Len(t, result.Anomalies, 2)
	assert.Equal(t, 0, st.swaps)
	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.ActionRead, records[0].Action)
	assert.Equal(t, audit.StatusSuccess, records[0].Status)
}

// Invalid rates are refused with 400, naming every problem, and audited as a failure.
func TestHandleUpdate_Invalid(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"http://x","rates":{"USD":"0"}}`

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates?force=true", body, false)

	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	resp := decode[ValidationErrorResponse](t, rec)
	assert.Equal(t, "invalid exchange rates", resp.Error)
	assert.Equal(t, []string{`sourceUrl "http://x" is not an https URL`, "the USD rate 0 is not greater than 0"}, resp.Problems)
	assert.Equal(t, lastWeek(), st.rates)
	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.StatusFailure, records[0].Status)
	assert.Equal(t, map[string]string{"USD": "0"}, records[0].Metadata["rates"], "a refused file is audited as sent")
}

// The audit records each rate as the string the admin sent, not the number it parses to, on a
// dry run as on an update.
func TestHandleUpdate_AuditsRatesAsSent(t *testing.T) {
	st := &fakeStore{rates: lastWeek()}
	mux, sink := setupHandler(st)
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"https://www.customs.gov.lk/exchange-rates/","rates":{"USD":"298.450000","EUR":"321.10"}}`

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates?dryRun=true", body, false)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.ActionRead, records[0].Action)
	assert.Equal(t, map[string]string{"USD": "298.450000", "EUR": "321.10"}, records[0].Metadata["rates"])
}

// A currency listed twice is refused with 400 naming it, like the rates' other problems, on a
// dry run and when forced too: storing either rate could store the wrong one.
func TestHandleUpdate_RepeatedCurrency(t *testing.T) {
	body := `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13","sourceUrl":"https://www.customs.gov.lk/exchange-rates/",
		"rates":{"USD":"300.5","EUR":"320","USD":"298.1"}}`
	for _, query := range []string{"", "?dryRun=true", "?force=true"} {
		t.Run(query, func(t *testing.T) {
			st := &fakeStore{rates: lastWeek()}
			mux, _ := setupHandler(st)

			rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates"+query, body, false)

			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			resp := decode[ValidationErrorResponse](t, rec)
			assert.Equal(t, "invalid exchange rates", resp.Error)
			assert.Equal(t, []string{"rates lists USD 2 times; list each currency once, with the rate Customs publishes for it"}, resp.Problems)
			assert.Equal(t, 0, st.swaps)
			assert.Equal(t, lastWeek(), st.rates)
		})
	}
}

// A body or query the handler can't read is refused before the service, and not audited.
func TestHandleUpdate_BadRequests(t *testing.T) {
	tests := []struct {
		name   string
		target string
		body   string
		status int
	}{
		{"unknown field", "/api/v1/admin/exchange-rates", `{"effective_from":"2026-12-07"}`, http.StatusBadRequest},
		{"not JSON", "/api/v1/admin/exchange-rates", `rates`, http.StatusBadRequest},
		{"bad dryRun", "/api/v1/admin/exchange-rates?dryRun=maybe", thisWeekBody, http.StatusBadRequest},
		{"bad force", "/api/v1/admin/exchange-rates?force=yes", thisWeekBody, http.StatusBadRequest},
		{"misspelt dryRun", "/api/v1/admin/exchange-rates?dryrun=true", thisWeekBody, http.StatusBadRequest},
		{"snake_case dryRun", "/api/v1/admin/exchange-rates?dry_run=true", thisWeekBody, http.StatusBadRequest},
		{"undecodable dryRun", "/api/v1/admin/exchange-rates?dryRun=%zz", thisWeekBody, http.StatusBadRequest},
		{"empty dryRun", "/api/v1/admin/exchange-rates?dryRun", thisWeekBody, http.StatusBadRequest},
		{"blank dryRun", "/api/v1/admin/exchange-rates?dryRun=", thisWeekBody, http.StatusBadRequest},
		{"dryRun twice", "/api/v1/admin/exchange-rates?dryRun=true&dryRun=false", thisWeekBody, http.StatusBadRequest},
		{"dryRun not lower case", "/api/v1/admin/exchange-rates?dryRun=TRUE", thisWeekBody, http.StatusBadRequest},
		{"dryRun as 1", "/api/v1/admin/exchange-rates?dryRun=1", thisWeekBody, http.StatusBadRequest},
		{"too large", "/api/v1/admin/exchange-rates", `{"sourceUrl":"` + strings.Repeat("x", 2<<10) + `"}`, http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeStore{rates: lastWeek()}
			mux, sink := setupHandler(st)

			rec := serve(mux, http.MethodPut, tt.target, tt.body, false)

			assert.Equal(t, tt.status, rec.Code, rec.Body.String())
			assert.Equal(t, lastWeek(), st.rates)
			assert.Empty(t, sink.Records())
		})
	}
}

func TestHandleUpdate_StoreError(t *testing.T) {
	mux, sink := setupHandler(&fakeStore{swapErr: errors.New("connection reset")})

	rec := serve(mux, http.MethodPut, "/api/v1/admin/exchange-rates", thisWeekBody, false)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "connection reset")
	records := sink.Records()
	require.Len(t, records, 1)
	assert.Equal(t, audit.StatusFailure, records[0].Status)
}

// Both routes need an authenticated caller; the scope is checked by the route's middleware.
func TestHandlers_Unauthenticated(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		st := &fakeStore{rates: lastWeek()}
		mux, sink := setupHandler(st)

		rec := serve(mux, method, "/api/v1/admin/exchange-rates", thisWeekBody, true)

		assert.Equal(t, http.StatusUnauthorized, rec.Code, method)
		assert.Equal(t, lastWeek(), st.rates)
		assert.Empty(t, sink.Records())
	}
}

func TestParseOptions(t *testing.T) {
	tests := []struct {
		query string
		want  Options
	}{
		{"", Options{}},
		{"dryRun=true", Options{DryRun: true}},
		{"force=true", Options{Force: true}},
		{"dryRun=true&force=true", Options{DryRun: true, Force: true}},
		{"dryRun=false&force=false", Options{}},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/admin/exchange-rates?"+tt.query, nil)
		got, msg := parseOptions(r)
		assert.Empty(t, msg, tt.query)
		assert.Equal(t, tt.want, got, tt.query)
	}
}

// A query parameter other than dryRun and force, or a flag that isn't exactly true or false,
// is refused with what is wrong.
func TestParseOptions_Refused(t *testing.T) {
	tests := []struct{ query, msg string }{
		{"dryrun=true", `unknown query parameter "dryrun"; only dryRun and force are allowed`},
		{"dryRun=true&page=2", `unknown query parameter "page"; only dryRun and force are allowed`},
		{"dryRun", "dryRun must be true or false"},
		{"force=", "force must be true or false"},
		{"force=True", "force must be true or false"},
		{"dryRun=t", "dryRun must be true or false"},
		{"force=true&force=true", "force must be given once"},
		{"dryRun=%zz", `the query can't be read: invalid URL escape "%zz"`},
		{"dryRun=true;force=true", "the query can't be read: invalid semicolon separator in query"},
	}
	for _, tt := range tests {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/admin/exchange-rates?"+tt.query, nil)
		got, msg := parseOptions(r)
		assert.Equal(t, tt.msg, msg, tt.query)
		assert.Equal(t, Options{}, got, tt.query)
	}
}

func TestConfigValidate(t *testing.T) {
	assert.NoError(t, Config{}.Validate())
	assert.NoError(t, Config{Enabled: true, MaxChangePercent: 10}.Validate())
	assert.ErrorContains(t, Config{MaxChangePercent: -0.5}.Validate(), "must not be negative")
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		assert.ErrorContains(t, Config{Enabled: true, MaxChangePercent: v}.Validate(), "exchangeRates.maxChangePercent must be a finite number", v)
	}
}
