package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseApplyFile(t *testing.T) {
	t.Run("missing companies key", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{}`))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), `"companies"`) {
			t.Errorf("expected error mentioning companies, got: %v", err)
		}
	})

	t.Run("null companies value", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{"companies": null}`))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), `"companies"`) {
			t.Errorf("expected error mentioning companies, got: %v", err)
		}
	})

	t.Run("top-level null", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`null`))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("explicit empty array is allowed", func(t *testing.T) {
		specs, err := parseApplyFile([]byte(`{"companies": []}`))
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if specs == nil {
			t.Fatal("expected empty slice, got nil")
		}
		if len(specs) != 0 {
			t.Errorf("expected 0 specs, got %d", len(specs))
		}
	})

	t.Run("valid companies", func(t *testing.T) {
		specs, err := parseApplyFile([]byte(`{"companies": [{"id":"co-1","name":"ACME"}]}`))
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(specs) != 1 {
			t.Fatalf("expected 1 spec, got %d", len(specs))
		}
		if specs[0].ID != "co-1" || specs[0].Name != "ACME" {
			t.Errorf("got %+v, want id=co-1 name=ACME", specs[0])
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{`))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestCompanySpecRoles(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []string
	}{
		{name: "roles", file: `{"companies": [{"id":"co-1","roles":["cha","forwarder"]}]}`, want: []string{"cha", "forwarder"}},
		{name: "hasCha true", file: `{"companies": [{"id":"co-1","hasCha":true}]}`, want: []string{"cha"}},
		{name: "hasCha true with roles", file: `{"companies": [{"id":"co-1","hasCha":true,"roles":["forwarder"]}]}`, want: []string{"forwarder", "cha"}},
		{name: "hasCha true with cha listed", file: `{"companies": [{"id":"co-1","hasCha":true,"roles":["cha"]}]}`, want: []string{"cha"}},
		{name: "hasCha false keeps listed roles", file: `{"companies": [{"id":"co-1","hasCha":false,"roles":["cha"]}]}`, want: []string{"cha"}},
		{name: "neither", file: `{"companies": [{"id":"co-1"}]}`, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			specs, err := parseApplyFile([]byte(tt.file))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got := specs[0].roles(); !slices.Equal(got, tt.want) {
				t.Errorf("roles() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWithCHARole(t *testing.T) {
	in := []string{"forwarder", "cha"}
	if got := withCHARole(in, false); !slices.Equal(got, []string{"forwarder"}) {
		t.Errorf("removing cha: got %v", got)
	}
	if got := withCHARole([]string{"forwarder"}, true); !slices.Equal(got, []string{"forwarder", "cha"}) {
		t.Errorf("adding cha: got %v", got)
	}
	if got := withCHARole(in, true); !slices.Equal(got, []string{"forwarder", "cha"}) {
		t.Errorf("keeping cha: got %v", got)
	}
	if got := withCHARole(nil, false); len(got) != 0 {
		t.Errorf("nil without cha: got %v", got)
	}
	if !slices.Equal(in, []string{"forwarder", "cha"}) {
		t.Errorf("withCHARole changed its input: %v", in)
	}
}
