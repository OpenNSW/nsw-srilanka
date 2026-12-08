package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/OpenNSW/nsw-srilanka/internal/profile/company"
)

func TestRolesScanner(t *testing.T) {
	tests := []struct {
		name string
		src  any
		want company.Roles
	}{
		{name: "one role", src: "{cha}", want: company.Roles{"cha"}},
		{name: "several roles", src: []byte("{cha,forwarder}"), want: company.Roles{"cha", "forwarder"}},
		{name: "quoted role", src: `{"has space","q\"x"}`, want: company.Roles{"has space", `q"x`}},
		{name: "empty array", src: "{}", want: company.Roles{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got company.Roles
			require.NoError(t, rolesScanner{&got}.Scan(tt.src))
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRolesScanner_RefusesNonArray(t *testing.T) {
	var got company.Roles
	err := rolesScanner{&got}.Scan("not an array")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "company: reading roles")
}

func TestRolesScanner_NullIsEmpty(t *testing.T) {
	got := company.Roles{"stale"}
	require.NoError(t, rolesScanner{&got}.Scan(nil))
	assert.Equal(t, company.Roles{}, got)
}

func TestRolesValue(t *testing.T) {
	tests := []struct {
		name  string
		roles []string
		want  string
	}{
		{name: "nil is an empty array", roles: nil, want: "{}"},
		{name: "empty", roles: []string{}, want: "{}"},
		{name: "several roles", roles: []string{"cha", "forwarder"}, want: "{cha,forwarder}"},
		{name: "quoted role", roles: []string{"has space"}, want: `{"has space"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rolesValue(tt.roles)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRolesValue_ScanRoundTrip(t *testing.T) {
	in := []string{"cha", "has space", `q"x`, `back\slash`, "{brace}"}
	v, err := rolesValue(in)
	require.NoError(t, err)
	var out company.Roles
	require.NoError(t, rolesScanner{&out}.Scan(v))
	assert.Equal(t, company.Roles(in), out)
}
