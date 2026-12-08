package main

import (
	"bufio"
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

func TestParseApplyFileFields(t *testing.T) {
	t.Run("roles", func(t *testing.T) {
		specs, err := parseApplyFile([]byte(`{"companies": [{"id":"co-1","roles":["cha","forwarder"]}]}`))
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !slices.Equal(specs[0].Roles, []string{"cha", "forwarder"}) {
			t.Errorf("Roles = %v, want [cha forwarder]", specs[0].Roles)
		}
	})

	t.Run("unknown company field", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{"companies": [{"id":"co-1","hasCha":true}]}`))
		if err == nil || !strings.Contains(err.Error(), `unknown field "hasCha"`) {
			t.Fatalf("expected an unknown field error naming hasCha, got %v", err)
		}
	})

	t.Run("unknown top-level field", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{"companies": [], "users": []}`))
		if err == nil || !strings.Contains(err.Error(), `unknown field "users"`) {
			t.Fatalf("expected an unknown field error naming users, got %v", err)
		}
	})

	t.Run("free-form data keeps its fields", func(t *testing.T) {
		specs, err := parseApplyFile([]byte(`{"companies": [{"id":"co-1","data":{"anything":1}}]}`))
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if string(specs[0].Data) != `{"anything":1}` {
			t.Errorf("Data = %s, want {\"anything\":1}", specs[0].Data)
		}
	})

	t.Run("data after the object", func(t *testing.T) {
		_, err := parseApplyFile([]byte(`{"companies": []} {}`))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParseRoles(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{name: "one", input: "cha", want: []string{"cha"}},
		{name: "several with spaces", input: " cha , forwarder ", want: []string{"cha", "forwarder"}},
		{name: "blank entries dropped", input: "cha,, ,forwarder,", want: []string{"cha", "forwarder"}},
		{name: "none", input: "-", want: []string{}},
		{name: "none with spaces", input: " - ", want: []string{}},
		{name: "empty", input: "", want: []string{}},
		{name: "only commas", input: ",,", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseRoles(tt.input)
			if got == nil || !slices.Equal(got, tt.want) {
				t.Errorf("parseRoles(%q) = %#v, want %#v", tt.input, got, tt.want)
			}
		})
	}
}

func TestPromptRoles(t *testing.T) {
	tests := []struct {
		name    string
		current []string
		input   string
		want    []string
	}{
		{name: "enter keeps current", current: []string{"cha", "forwarder"}, input: "\n", want: []string{"cha", "forwarder"}},
		{name: "enter with none keeps none", current: nil, input: "\n", want: []string{}},
		{name: "new list replaces current", current: []string{"cha"}, input: "forwarder\n", want: []string{"forwarder"}},
		{name: "dash clears", current: []string{"cha"}, input: "-\n", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := promptRoles(bufio.NewReader(strings.NewReader(tt.input)), tt.current)
			if !slices.Equal(got, tt.want) {
				t.Errorf("promptRoles = %#v, want %#v", got, tt.want)
			}
		})
	}
}
