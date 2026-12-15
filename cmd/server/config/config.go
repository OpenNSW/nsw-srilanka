package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/OpenNSW/core/artifact/loaders"
	"github.com/OpenNSW/core/configyaml"
	"github.com/OpenNSW/core/cors"
	"github.com/OpenNSW/core/database"
	"github.com/OpenNSW/core/payment"
	"github.com/OpenNSW/core/refid"
	"github.com/OpenNSW/core/remote"
	"github.com/OpenNSW/core/telemetry"
	"github.com/OpenNSW/core/temporal"

	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/caseflow"
	"github.com/OpenNSW/core/platform/catalog"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	integrations "github.com/OpenNSW/nsw-srilanka/external-integration"
	nswdatabase "github.com/OpenNSW/nsw-srilanka/internal/database"
	"github.com/OpenNSW/nsw-srilanka/internal/exchangerate"
)

// defaultConfigPath is where Load looks for config.yaml when CONFIG_PATH is
// unset.
const defaultConfigPath = "configs/config.yaml"

// Config holds all configuration for the application, in the shape of
// config.yaml: each field is one top-level section of the file.
type Config struct {
	// Mode is what this deployment runs as: TNSW or an agency. Required.
	Mode Mode `yaml:"mode"`

	Server   ServerConfig      `yaml:"server"`
	Database database.Config   `yaml:"db"`
	Temporal temporal.Config   `yaml:"temporal"`
	Storage  nswstorage.Config `yaml:"storage"`

	Authn authn.Config `yaml:"authn"`

	// Catalog maps the logical names used across configuration onto this
	// deployment's IdP token roles and OAuth2 client ids. Required.
	Catalog catalog.Catalog `yaml:"catalog"`

	ArtifactLoader loaders.Config `yaml:"artifactLoader"`

	// Artifacts picks the manifest version new flows start on. Optional.
	Artifacts ArtifactsConfig `yaml:"artifacts"`

	CORS cors.Config `yaml:"cors"`

	// Services declares outbound endpoints and authentication in this file.
	Services []remote.ServiceConfig `yaml:"services"`

	// Payment lists the payment methods fees can be paid with, each with its
	// gateway's config and the ids it maps every payee to, plus the refid issuer
	// for default payment references. Optional: an agency takes no payments and
	// lists none.
	Payment PaymentConfig `yaml:"payment"`

	// RefID holds the reference ID formats the REFID_GENERATOR task plugin
	// generates from. Optional: with no issuers, generation is disabled and a
	// template using the plugin fails at run time (see bootstrap.initRefIDs).
	RefID refid.Config `yaml:"refid"`

	Notification NotificationConfig  `yaml:"notification"`
	Integrations integrations.Config `yaml:"integrations"`

	// Flows lists the workflows a person (users) or another system (clients) may start
	// on a case. Optional: with none, nothing outside this deployment's own code starts a
	// flow.
	Flows caseflow.Config `yaml:"flows"`

	// ExchangeRates keeps the weekly Customs exchange rates, replaced through an admin route.
	// Optional, and only for an agency: SLTB converts a CusDec's amounts to LKR with them.
	ExchangeRates exchangerate.Config `yaml:"exchangeRates"`

	Otel telemetry.Config `yaml:"otel"`
}

// ServerConfig holds server configuration.
type ServerConfig struct {
	Port              int           `yaml:"port"`
	ServiceURL        string        `yaml:"serviceURL"`
	LogLevel          slog.Level    `yaml:"logLevel"`
	MaxRequestBytes   int64         `yaml:"maxRequestBytes"`
	ReadHeaderTimeout time.Duration `yaml:"readHeaderTimeout"`
	ReadTimeout       time.Duration `yaml:"readTimeout"`
	WriteTimeout      time.Duration `yaml:"writeTimeout"`
	IdleTimeout       time.Duration `yaml:"idleTimeout"`
}

// ArtifactsConfig is how this deployment uses the versioned artifact manifests the
// artifact loader reads (manifest_v1.json, manifest_v2.json, …; see core/artifact).
type ArtifactsConfig struct {
	// ManifestVersion pins the manifest version new flows start on. 0, the default,
	// takes the highest published one. Pin to roll back to the last good manifest, or to
	// publish a manifest before turning it on. Flows already running keep the version
	// they started on either way.
	ManifestVersion int `yaml:"manifestVersion"`

	// FileCacheBytes is how many bytes of artifact files the server keeps in memory once
	// loaded, evicting the least recently used. 0, the default, keeps core's default (64
	// MiB); a negative value turns the cache off. Only versioned manifests are cached: a
	// source with only manifest.json is a working copy, so its files are fetched every time.
	FileCacheBytes int `yaml:"fileCacheBytes"`
}

// Validate checks the artifacts configuration.
func (a ArtifactsConfig) Validate() error {
	if a.ManifestVersion < 0 {
		return fmt.Errorf("artifacts.manifestVersion must be 0 (the highest published) or a published version, got %d", a.ManifestVersion)
	}
	return nil
}

// DefaultPaymentReferenceIssuer is the refid issuer of the default payment
// reference format (<issuer>/payment_ref), used when payment.referenceIssuer is
// omitted.
const DefaultPaymentReferenceIssuer = "TNSW"

// PaymentConfig holds payment gateway configuration and the refid issuer used
// for default payment references.
type PaymentConfig struct {
	payment.Config `yaml:",inline"`
	// ReferenceIssuer is the refid issuer of the default payment reference format
	// (<issuer>/payment_ref), used for fees without a format of their own.
	// Defaults to DefaultPaymentReferenceIssuer when unset.
	ReferenceIssuer string `yaml:"referenceIssuer"`
}

// EffectiveReferenceIssuer returns the configured ReferenceIssuer, falling back
// to DefaultPaymentReferenceIssuer when empty.
func (p PaymentConfig) EffectiveReferenceIssuer() string {
	if issuer := strings.TrimSpace(p.ReferenceIssuer); issuer != "" {
		return issuer
	}
	return DefaultPaymentReferenceIssuer
}

// RecommendedMaxRequestBytes is the largest server.maxRequestBytes the server starts with
// without a warning. A task submission is decoded and copied in memory at several times its
// size, so the limit bounds what one request can cost.
const RecommendedMaxRequestBytes = 1 << 20

// RequestLimitAboveRecommended reports whether MaxRequestBytes is above
// RecommendedMaxRequestBytes.
func (s ServerConfig) RequestLimitAboveRecommended() bool {
	return s.MaxRequestBytes > RecommendedMaxRequestBytes
}

// Validate checks that the server configuration is valid.
func (s ServerConfig) Validate() error {
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("server.port must be between 1 and 65535, got %d", s.Port)
	}
	if s.ServiceURL == "" {
		return fmt.Errorf("server.serviceURL is required")
	}
	if err := HTTPURL("server.serviceURL", s.ServiceURL); err != nil {
		return err
	}
	if s.MaxRequestBytes <= 0 {
		return fmt.Errorf("server.maxRequestBytes must be greater than zero")
	}
	if s.ReadHeaderTimeout <= 0 {
		return fmt.Errorf("server.readHeaderTimeout must be greater than zero")
	}
	if s.ReadTimeout <= 0 {
		return fmt.Errorf("server.readTimeout must be greater than zero")
	}
	if s.WriteTimeout <= 0 {
		return fmt.Errorf("server.writeTimeout must be greater than zero")
	}
	if s.IdleTimeout <= 0 {
		return fmt.Errorf("server.idleTimeout must be greater than zero")
	}
	return nil
}

// Load reads the configuration from the config.yaml at CONFIG_PATH (default
// configs/config.yaml) and validates it. The file is mandatory. Settings the
// server can't run without are checked by Validate, so one left out fails
// here, at startup, rather than when it is first used. Optional settings left
// out take Go's zero value (false, 0, empty), and unrecognised keys are
// ignored.
//
// The server reads only two env vars itself: CONFIG_PATH and APP_ENV. Every
// other setting is in the config file. A secret may still come from the
// environment (or a mounted file), but only where the config file asks for it
// with a "{{env:NAME}}" / "{{file:/path}}" placeholder, which configyaml
// resolves at load.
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
	if c.ExchangeRates.Enabled {
		return fmt.Errorf("invalid exchangeRates configuration: only an agency keeps the exchange rates; set mode: agency or turn exchangeRates.enabled off")
	}
	return nil
}

// validateAgency checks that the agency lists the flows TNSW starts on it. Without them it
// would start, but refuse every flow TNSW starts, and no officer task would ever be
// created.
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
	if err := c.Server.Validate(); err != nil {
		return fmt.Errorf("invalid server configuration: %w", err)
	}
	if err := nswdatabase.Validate(c.Database); err != nil {
		return fmt.Errorf("invalid database configuration: %w", err)
	}
	if err := c.Storage.Validate(); err != nil {
		return fmt.Errorf("invalid storage configuration: %w", err)
	}
	if err := c.Authn.Validate(); err != nil {
		return fmt.Errorf("invalid authn configuration: %w", err)
	}
	if err := c.Catalog.Validate(); err != nil {
		return fmt.Errorf("invalid catalog configuration: %w", err)
	}
	if err := c.validateTNSW(); err != nil {
		return err
	}
	// Refuse to skip JWKS TLS verification outside development: a forged
	// signing-key response here means full JWT forgery / auth bypass.
	if c.Authn.InsecureSkipTLSVerify && !isDevEnvironment() {
		return fmt.Errorf("authn.insecureSkipTLSVerify: insecure TLS verification requested but APP_ENV is not \"development\" (unset or any other value is treated as production); refusing to start — provide a trusted certificate chain, or set APP_ENV=development for a non-production run")
	}
	// Outbound M2M may also disable TLS verification per service;
	// hold it to the same rule so an insecure token endpoint can't ship to prod.
	if len(c.Services) == 0 {
		return fmt.Errorf("services is required: declare outbound services in config.yaml")
	}
	if err := guardServicesConfigTLS(c.Services); err != nil {
		return err
	}
	return c.validateAuxiliary()
}

// validateAuxiliary checks the remaining config sections. Kept separate so
// Validate stays under the gocyclo limit.
func (c *Config) validateAuxiliary() error {
	if err := c.Temporal.Validate(); err != nil {
		return fmt.Errorf("invalid temporal configuration: %w", err)
	}
	if err := validateCORS(c.CORS); err != nil {
		return fmt.Errorf("invalid CORS configuration: %w", err)
	}
	if err := c.Notification.Validate(); err != nil {
		return fmt.Errorf("invalid notification configuration: %w", err)
	}
	if err := c.ArtifactLoader.Validate(); err != nil {
		return fmt.Errorf("invalid artifact loader configuration: %w", err)
	}
	if err := c.Otel.Validate(); err != nil {
		return fmt.Errorf("invalid otel configuration: %w", err)
	}
	if err := c.Artifacts.Validate(); err != nil {
		return fmt.Errorf("invalid artifacts configuration: %w", err)
	}
	if err := c.Flows.Validate(&c.Catalog); err != nil {
		return fmt.Errorf("invalid flows configuration: %w", err)
	}
	if err := c.ExchangeRates.Validate(); err != nil {
		return fmt.Errorf("invalid exchangeRates configuration: %w", err)
	}
	return nil
}

// validateCORS runs core/cors's checks, then requires the allowed methods and
// headers too: core/cors accepts them empty, which answers every preflight with
// none allowed, so browsers refuse all but simple requests.
func validateCORS(c cors.Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if len(c.AllowedMethods) == 0 {
		return fmt.Errorf("cors.allowedMethods is required")
	}
	if len(c.AllowedHeaders) == 0 {
		return fmt.Errorf("cors.allowedHeaders is required")
	}
	return nil
}

// guardServicesConfigTLS enforces the APP_ENV=development gate on any per-service
// insecureSkipTLSVerify in the outbound services registry.
func guardServicesConfigTLS(services []remote.ServiceConfig) error {
	for _, s := range services {
		if s.Auth != nil && s.Auth.OAuth2 != nil && s.Auth.OAuth2.InsecureSkipTLSVerify && !isDevEnvironment() {
			return fmt.Errorf("services service %q auth.oauth2.insecureSkipTLSVerify: APP_ENV is not \"development\" (unset or any other value is treated as production); refusing to start", s.ID)
		}
	}
	return nil
}

// isDevEnvironment reports whether APP_ENV explicitly designates a development
// run (case-insensitive "development"). Unset or any other value is treated as
// production. This is the only place APP_ENV is read; it exists solely to gate
// the insecure-TLS escape hatches above, which must never be honored outside an
// explicit development run.
func isDevEnvironment() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "development")
}
