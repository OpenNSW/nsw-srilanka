package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/OpenNSW/core/platform/catalog"
	"github.com/OpenNSW/core/platform/taskauthz"
	"gopkg.in/yaml.v3"

	"github.com/OpenNSW/core/platform/tasks/readauthz"
)

// TestClaimKeysMatchCatalog pins the claim keys task reads produce to the
// shipped catalog. Render configs name claims as literal strings, so renaming a
// catalog role would leave every requireClaim in the artifacts referring to a
// claim nothing produces — which uiprojector reports as a caller bug, failing
// every read of those tasks. Fail here instead.
func TestClaimKeysMatchCatalog(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "configs", "config.example.yaml"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg struct {
		Catalog catalog.Catalog `yaml:"catalog"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	cat := taskauthz.Catalog{Roles: cfg.Catalog.Roles, Clients: cfg.Catalog.Clients}

	in := taskauthz.Input{
		Kind:  taskauthz.KindUser,
		Roles: []string{"Trader", "CHA"},
		OwnedRoles: func(context.Context, string) (map[string]bool, error) {
			return map[string]bool{"trader": true, "cha": true}, nil
		},
	}
	claims, err := readauthz.Resolve(context.Background(), cat, in, nil, "consignment-1")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for _, want := range []string{"role:trader", "role:cha"} {
		if _, ok := claims[want]; !ok {
			t.Errorf("claim %q is referenced by the shipped render configs but not produced; got %v", want, claims)
		}
	}
}
