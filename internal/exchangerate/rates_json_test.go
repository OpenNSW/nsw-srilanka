package exchangerate

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrencyRates_UnmarshalJSON(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		want     CurrencyRates
		problems []string // a *ValidationError with these problems
		fails    bool     // any other error
	}{
		{name: "rates", body: `{"USD":"298.45","EUR":"321.1"}`, want: CurrencyRates{"USD": "298.45", "EUR": "321.1"}},
		{name: "no rates", body: `{}`, want: CurrencyRates{}},
		{name: "null", body: `null`, want: nil},
		{name: "codes differing only in case are not repeats", body: `{"USD":"1","usd":"2"}`, want: CurrencyRates{"USD": "1", "usd": "2"}},
		{
			name:     "a currency listed twice",
			body:     `{"USD":"298.45","EUR":"321.1","USD":"301.00"}`,
			problems: []string{"rates lists USD 2 times; list each currency once, with the rate Customs publishes for it"},
		},
		{
			name: "every repeated currency, by code",
			body: `{"USD":"1","GBP":"2","USD":"3","EUR":"4","GBP":"5","USD":"6"}`,
			problems: []string{
				"rates lists GBP 2 times; list each currency once, with the rate Customs publishes for it",
				"rates lists USD 3 times; list each currency once, with the rate Customs publishes for it",
			},
		},
		{
			name:     "the same rate twice is still a repeat",
			body:     `{"USD":"298.45","USD":"298.45"}`,
			problems: []string{"rates lists USD 2 times; list each currency once, with the rate Customs publishes for it"},
		},
		{name: "a rate as a number", body: `{"USD":298.45}`, fails: true},
		{name: "a rate as an object", body: `{"USD":{"rate":"298.45"}}`, fails: true},
		{name: "an array", body: `[["USD","298.45"]]`, fails: true},
		{name: "a string", body: `"USD"`, fails: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req UpdateRequest
			err := json.Unmarshal([]byte(`{"rates":`+tt.body+`}`), &req)

			switch {
			case tt.problems != nil:
				var verr *ValidationError
				require.ErrorAs(t, err, &verr)
				assert.Equal(t, tt.problems, verr.Problems)
			case tt.fails:
				require.Error(t, err)
				var verr *ValidationError
				assert.False(t, errors.As(err, &verr), "a malformed rates object is not a validation problem: %v", err)
			default:
				require.NoError(t, err)
				assert.Equal(t, tt.want, req.Rates)
			}
		})
	}
}

// thisWeekBody is thisWeek as an admin sends it: the JSON of a week's rates.
const thisWeekBody = `{"effectiveFrom":"2026-12-07","effectiveTo":"2026-12-13",
	"sourceUrl":"https://www.customs.gov.lk/exchange-rates/",
	"rates":{"EUR":"320","USD":"303.5","GBP":"377.9"}}`

// The rest of the request decodes as before around the rates.
func TestUpdateRequest_UnmarshalJSON(t *testing.T) {
	var req UpdateRequest
	require.NoError(t, json.Unmarshal([]byte(thisWeekBody), &req))
	assert.Equal(t, thisWeek(), req)
}
