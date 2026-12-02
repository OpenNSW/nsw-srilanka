package trade

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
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

func TestCHASearchValidator(t *testing.T) {
	validate := CHASearchValidator(companiesByID{records: map[string]*company.Record{
		"adam-pvt-ltd": {ID: "adam-pvt-ltd", HasCHA: true},
		"trader-ltd":   {ID: "trader-ltd"},
	}})
	cases := map[string]struct {
		value string
		want  bool
	}{
		"a company enabled as a CHA":     {"adam-pvt-ltd", true},
		"a company not enabled as a CHA": {"trader-ltd", false},
		"no company":                     {"nobody-ltd", false},
		"an empty id":                    {"", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := validate(context.Background(), nil, tc.value)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

// A company store that can't be read leaves the value unchecked, so it is an
// error and not a verdict.
func TestCHASearchValidatorStoreError(t *testing.T) {
	unavailable := errors.New("database unavailable")
	validate := CHASearchValidator(companiesByID{err: unavailable})

	_, err := validate(context.Background(), nil, "adam-pvt-ltd")

	require.ErrorIs(t, err, unavailable)
}
