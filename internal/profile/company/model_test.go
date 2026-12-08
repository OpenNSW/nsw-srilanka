package company

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoles_Scan(t *testing.T) {
	tests := []struct {
		name string
		src  any
		want Roles
	}{
		{name: "one role", src: "{cha}", want: Roles{"cha"}},
		{name: "several roles", src: []byte("{cha,forwarder}"), want: Roles{"cha", "forwarder"}},
		{name: "quoted role", src: `{"has space","q\"x"}`, want: Roles{"has space", `q"x`}},
		{name: "empty array", src: "{}", want: Roles{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got Roles
			require.NoError(t, got.Scan(tt.src))
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRoles_ScanRefusesNonArray(t *testing.T) {
	var got Roles
	err := got.Scan("not an array")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "company: reading roles")
}

func TestRoles_ScanNullIsEmpty(t *testing.T) {
	got := Roles{"stale"}
	require.NoError(t, got.Scan(nil))
	assert.Equal(t, Roles{}, got)
}

func TestRoles_Value(t *testing.T) {
	tests := []struct {
		name  string
		roles Roles
		want  string
	}{
		{name: "nil is an empty array", roles: nil, want: "{}"},
		{name: "empty", roles: Roles{}, want: "{}"},
		{name: "several roles", roles: Roles{"cha", "forwarder"}, want: "{cha,forwarder}"},
		{name: "quoted role", roles: Roles{"has space"}, want: `{"has space"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.roles.Value()
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRoles_ValueScanRoundTrip(t *testing.T) {
	in := Roles{"cha", "has space", `q"x`, `back\slash`, "{brace}"}
	v, err := in.Value()
	require.NoError(t, err)
	var out Roles
	require.NoError(t, out.Scan(v))
	assert.Equal(t, in, out)
}

func TestRoles_MarshalJSON(t *testing.T) {
	b, err := json.Marshal(Summary{ID: "co-1", Name: "ACME"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"co-1","name":"ACME","roles":[]}`, string(b))

	b, err = json.Marshal(Summary{ID: "co-1", Name: "ACME", Roles: Roles{"cha"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"co-1","name":"ACME","roles":["cha"]}`, string(b))
}

func TestRecord_HasRole(t *testing.T) {
	r := &Record{Roles: Roles{"forwarder", "cha"}}
	assert.True(t, r.HasRole("cha"))
	assert.False(t, r.HasRole("CHA"))
	assert.False(t, (&Record{}).HasRole("cha"))
}

func TestNormalizeRoles(t *testing.T) {
	got, err := normalizeRoles([]string{" cha", "forwarder ", "cha"})
	require.NoError(t, err)
	assert.Equal(t, Roles{"cha", "forwarder"}, got)

	got, err = normalizeRoles(nil)
	require.NoError(t, err)
	assert.Equal(t, Roles{}, got)

	for _, blank := range []string{"", "  "} {
		_, err = normalizeRoles([]string{"cha", blank})
		assert.True(t, errors.Is(err, ErrBlankRole), "role %q: %v", blank, err)
	}
}
