package bootstrap

import (
	"context"
	"testing"

	"github.com/OpenNSW/core/artifact"
	"github.com/OpenNSW/core/artifact/testutil"
	"github.com/OpenNSW/core/platform/payloadschema"
	"github.com/OpenNSW/core/platform/profile/company"
)

// oneCHA is a company service holding one company, which holds the CHA role.
type oneCHA struct {
	company.Service
}

func (oneCHA) GetCompanyByID(_ context.Context, id string) (*company.Record, error) {
	if id != "adam-pvt-ltd" {
		return nil, company.ErrCompanyNotFound
	}
	return &company.Record{ID: id, Roles: company.Roles{"cha"}}, nil
}

// The payload schema check is given a validator for each search service the trader
// portal offers values from, each answering from that service's data.
func TestSearchValidators(t *testing.T) {
	set, err := artifact.LoadSet(context.Background(), testutil.MemLoader{
		"ports.json":       []byte(`{"data":[{"const":"LKCMB","title":"COLOMBO"}]}`),
		"manifest_v1.json": []byte(`{"artifacts":[{"id":"ports","kind":"static_data","path":"ports.json"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	validators := searchValidators(set, oneCHA{})

	cases := []struct {
		service string
		params  map[string]any
		value   string
		want    bool
	}{
		{"static-data", map[string]any{"id": "ports"}, "LKCMB", true},
		{"static-data", map[string]any{"id": "ports"}, "XXABC", false},
		{"cha", nil, "adam-pvt-ltd", true},
		{"cha", nil, "nobody-ltd", false},
	}
	for _, tc := range cases {
		validator := validators[tc.service]
		if validator == nil {
			t.Fatalf("no validator for search service %q", tc.service)
		}
		got, err := validator.Offers(context.Background(), payloadschema.SearchQuery{ManifestVersion: 1, Params: tc.params, Value: tc.value})
		if err != nil || got != tc.want {
			t.Errorf("%s offers %q: got %v, %v; want %v, nil", tc.service, tc.value, got, err, tc.want)
		}
	}
}
