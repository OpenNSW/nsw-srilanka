package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/OpenNSW/core/configyaml"
	"github.com/OpenNSW/core/platform/server"
	"github.com/OpenNSW/core/shared/validation"

	integrations "github.com/OpenNSW/nsw-srilanka/external-integration"
)

// defaultConfigPath is where Load looks for config.yaml when CONFIG_PATH is
// unset.
const defaultConfigPath = "configs/config.yaml"

// DefaultPaymentReferenceIssuer is the refid issuer of the default payment
// reference format (<issuer>/payment_ref), used when payment.referenceIssuer is
// omitted.
const DefaultPaymentReferenceIssuer = "TNSW"

// RecommendedMaxRequestBytes is the largest server.maxRequestBytes the server
// starts with without a warning.
const RecommendedMaxRequestBytes = server.RecommendedMaxRequestBytes

// Type aliases preserve the configuration types for callers and tests in this
// repository while delegating ownership to core/platform/server.
type (
	ServerConfig          = server.HTTPConfig
	ArtifactsConfig       = server.ArtifactsConfig
	PaymentConfig         = server.PaymentConfig
	NotificationConfig    = server.NotificationConfig
	NotificationProviders = server.NotificationProviders
)

// HTTPURL validates that value is an absolute http or https URL.
var HTTPURL = validation.HTTPURL

// Config holds all configuration for the application, in the shape of
// config.yaml: top-level deployment mode, generic platform sections, and
// Sri Lanka's external integrations.
type Config struct {
	// Mode is what this deployment runs as: TNSW or an agency. Required.
	Mode Mode `yaml:"mode"`

	// Generic platform server sections (server, db, temporal, storage, authn,
	// catalog, artifactLoader, artifacts, cors, services, payment, refid,
	// notification, flows, otel).
	server.Config `yaml:",inline"`

	Integrations integrations.Config `yaml:"integrations"`
}

// EffectivePaymentReferenceIssuer returns the configured payment reference
// issuer, falling back to DefaultPaymentReferenceIssuer when empty.
func (c *Config) EffectivePaymentReferenceIssuer() string {
	if issuer := strings.TrimSpace(c.Payment.ReferenceIssuer); issuer != "" {
		return issuer
	}
	return DefaultPaymentReferenceIssuer
}

// Load reads the configuration from the config.yaml at CONFIG_PATH (default
// configs/config.yaml) and validates it.
func Load() (*Config, error) {
	path := strings.TrimSpace(os.Getenv("CONFIG_PATH"))
	if path == "" {
		path = defaultConfigPath
	}
	cfg, err := loadFile(path)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// loadFile decodes config.yaml at path, resolving its placeholders. It does
// not validate.
func loadFile(path string) (*Config, error) {
	var cfg Config
	if err := configyaml.LoadAndExpand(path, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// validateTNSW checks TNSW's trade integrations; an agency builds none of them, and is
// checked by validateAgency instead.
func (c *Config) validateTNSW() error {
	if c.Mode == ModeAgency {
		return c.validateAgency()
	}
	if err := c.Integrations.Validate(); err != nil {
		return fmt.Errorf("invalid external integration configuration: %w", err)
	}
	return nil
}

// validateAgency checks that the agency lists the flows TNSW starts on it.
func (c *Config) validateAgency() error {
	if !c.Flows.Clients.Enabled || len(c.Flows.Clients.Workflows) == 0 {
		return fmt.Errorf("invalid flows configuration: an agency needs flows.clients enabled, listing the workflows TNSW may start")
	}
	return nil
}

// Validate checks that all required configuration is present.
func (c *Config) Validate() error {
	if err := c.Mode.Validate(); err != nil {
		return err
	}
	if err := c.Config.Validate(); err != nil {
		return err
	}
	if err := c.validateTNSW(); err != nil {
		return err
	}
	if len(c.Services) == 0 {
		return fmt.Errorf("services is required: declare outbound services in config.yaml")
	}
	return nil
}
