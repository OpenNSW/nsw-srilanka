package exchangerate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// CurrencyRates maps each currency's ISO 4217 code to its rate, as a decimal string: the
// rates of an UpdateRequest.
//
// Its JSON form is an object, decoded by UnmarshalJSON rather than as a plain map, because a
// map keeps only the last value of a repeated key. A currency listed twice, such as USD copied
// from two tables of the Customs PDF, would then be stored with whichever rate came last,
// without anyone seeing the first.
type CurrencyRates map[string]string

// UnmarshalJSON decodes an object of currency codes to rate strings. A code listed more than
// once is refused with a *ValidationError naming it, so the request is answered like any other
// invalid rate. JSON null leaves no rates.
func (r *CurrencyRates) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		*r = nil
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil {
		return err
	} else if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return errors.New("rates must be an object of currency codes to rates")
	}

	rates := CurrencyRates{}
	counts := map[string]int{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		code, ok := tok.(string)
		if !ok {
			return fmt.Errorf("rates: unexpected %v where a currency code was expected", tok)
		}
		var rate string
		if err := dec.Decode(&rate); err != nil {
			return fmt.Errorf("the %s rate must be a string such as \"298.45\": %w", code, err)
		}
		counts[code]++
		rates[code] = rate
	}
	if _, err := dec.Token(); err != nil {
		return err
	}

	var repeated []string
	for code, n := range counts {
		if n > 1 {
			repeated = append(repeated, code)
		}
	}
	if len(repeated) > 0 {
		sort.Strings(repeated)
		problems := make([]string, 0, len(repeated))
		for _, code := range repeated {
			problems = append(problems, fmt.Sprintf("rates lists %s %d times; list each currency once, with the rate Customs publishes for it", code, counts[code]))
		}
		return &ValidationError{Problems: problems}
	}
	*r = rates
	return nil
}
