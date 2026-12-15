// Package exchangerate keeps the exchange rates Customs publishes each week
// (https://www.customs.gov.lk/exchange-rates/), which an admin replaces as a whole each week.
// SLTB uses them to convert a CusDec's invoice amounts to LKR for its statistical value, until
// Customs offers an API for the rates. "Removing the exchange rates" in
// configs/agency/sltb/README.md lists what to delete then.
package exchangerate

import (
	"time"

	"github.com/shopspring/decimal"
)

// Rate is one currency's exchange rate for the week Customs published it for: a row of the
// customs_exchange_rates table. LKR has no Rate: its rate is always 1.
type Rate struct {
	// CurrencyCode is the currency's ISO 4217 code, such as USD.
	CurrencyCode string
	// Rate is the LKR value of one unit of the currency.
	Rate decimal.Decimal
	// EffectiveFrom and EffectiveTo are the first and last day the rate applies, both
	// included. Only their date counts: they are stored as dates, without a time of day.
	EffectiveFrom time.Time
	EffectiveTo   time.Time
	// SourceURL is where Customs published the rate.
	SourceURL string
	// UpdatedAt is when the rate was stored. The store sets it.
	UpdatedAt time.Time
}
