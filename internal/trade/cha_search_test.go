package trade

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/core/platform/profile/company"
)

// companiesByID answers GetCompanyByID from records, as the company service
// does: an empty id is invalid, and an id with no record isn't found. With err
// set, every lookup fails with it.
type companiesByID struct {
	company.Service
	records map[string]*company.Record
	err     error
}

func (c companiesByID) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	switch {
	case c.err != nil:
		return nil, c.err
	case id == "":
		return nil, company.ErrInvalidCompanyID
	}
	if r, ok := c.records[id]; ok {
		return r, nil
	}
	return nil, company.ErrCompanyNotFound
}

func TestCHASearchValidator_Offers(t *testing.T) {
	validator := NewCHASearchValidator(companiesByID{records: map[string]*company.Record{
		"adam-pvt-ltd": {ID: "adam-pvt-ltd", Roles: company.Roles{"forwarder", "cha"}},
		"trader-ltd":   {ID: "trader-ltd", Roles: company.Roles{"forwarder"}},
	}})
	cases := map[string]struct {
		value string
		want  bool
	}{
		"a company holding the CHA role": {"adam-pvt-ltd", true},
		"a company without it":           {"trader-ltd", false},
		"no company":                     {"nobody-ltd", false},
		"an empty id":                    {"", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := validator.Offers(context.Background(), payloadschema.SearchQuery{Value: tc.value})
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// A company store that can't be read leaves the value unchecked, so it is an
// error and not a verdict.
func TestCHASearchValidator_OffersStoreError(t *testing.T) {
	unavailable := errors.New("database unavailable")
	validator := NewCHASearchValidator(companiesByID{err: unavailable})

	_, err := validator.Offers(context.Background(), payloadschema.SearchQuery{Value: "adam-pvt-ltd"})

	require.ErrorIs(t, err, unavailable)
}
