package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OpenNSW/core/artifact/loaders"
	"github.com/OpenNSW/core/artifact/loaders/local"
	"github.com/OpenNSW/core/cors"
	"github.com/OpenNSW/core/database"
	"github.com/OpenNSW/core/notification/providers"
	"github.com/OpenNSW/core/remote"
	remoteauth "github.com/OpenNSW/core/remote/auth"
	"github.com/OpenNSW/core/storage"
	"github.com/OpenNSW/core/storage/drivers"

	"github.com/OpenNSW/core/platform/authn"
	"github.com/OpenNSW/core/platform/catalog"
	nswstorage "github.com/OpenNSW/core/platform/storage"
	"github.com/OpenNSW/core/temporal"
	integrations "github.com/OpenNSW/nsw-srilanka/external-integration"
	"gopkg.in/yaml.v3"
)

// baseYAML is the smallest config.yaml Load accepts: every setting the server
// requires, there being no built-in defaults. Tests change or drop single keys
// of it with configYAML rather than repeat it.
const baseYAML = `
mode: tnsw
db:
  driver: postgres
  postgres:
    host: localhost
    port: 5432
    user: postgres
    password: testpassword
    name: nsw_db
    sslMode: disable
    pool:
      maxIdleConns: 10
      maxOpenConns: 100
      maxConnLifetimeSeconds: 3600
server:
  port: 8080
  serviceURL: http://localhost:8080
  logLevel: info
  maxRequestBytes: 33554432
  readHeaderTimeout: 5s
  readTimeout: 15s
  writeTimeout: 30s
  idleTimeout: 60s
services:
  - id: tnsw
    url: http://localhost:8080
cors:
  allowedOrigins: ["http://localhost:3000"]
  allowedMethods: [GET, POST, PUT, DELETE, OPTIONS]
  allowedHeaders: [Content-Type, Authorization]
  allowCredentials: true
  maxAge: 3600
storage:
  type: local
  local:
    baseDir: ./bucket
    publicURL: http://localhost:8080
    putSecret: test-put-secret
  presignTTLSeconds: 900
  allowedUploadTypes: [application/pdf, image/png]
  uploadTypeExtensions:
    application/pdf: [.pdf]
    image/png: [.png]
  inlineTypes: [application/pdf, image/png]
  maxUploadBytes: 1048576
  # A test key: 32 bytes of 0x07.
  tokenKeyset: "test:BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="
authn:
  jwksURL: http://localhost:8090/oauth2/jwks
  issuer: http://localhost:8090
  audience: https://api.nsw-srilanka.local
temporal:
  host: localhost
  port: 7233
  namespace: default
notification:
  providers:
    email:
      baseURL: https://email.example.com
      auth:
        type: oauth2
        oauth2:
          tokenURL: https://idp.example.com/oauth2/token
          clientID: pingmailer
          clientSecret: email-client-secret
      smtpHost: mail.example.com
      smtpPort: 587
      sender: no-reply@example.com
    sms:
      baseURL: https://sms.example.com
      userName: nsw
      password: sms-password
      sidCode: NSW
integrations:
  slpaWebhookSecret: a-secret-shared-with-slpa
artifactLoader:
  type: local
  local:
    root: "."
catalog:
  roles:
    trader: Trader
  clients:
    fcau: FCAU_TO_NSW
`

// agencyYAML is the override that makes baseYAML an agency's: the mode, and the flows
// another system may start on it.
const agencyYAML = "mode: agency\nflows:\n  clients:\n    enabled: true\n    ouHandle: cda\n    workflows:\n      - { id: review, clients: [fcau] }\n"

// configYAML returns baseYAML with override deep-merged over it and the
// dotted keys in drop removed, so a test states only the settings it is about.
func configYAML(t *testing.T, override string, drop ...string) string {
	t.Helper()
	var base, over map[string]any
	if err := yaml.Unmarshal([]byte(baseYAML), &base); err != nil {
		t.Fatalf("baseYAML: %v", err)
	}
	if err := yaml.Unmarshal([]byte(override), &over); err != nil {
		t.Fatalf("override: %v", err)
	}
	mergeYAML(base, over)
	for _, key := range drop {
		dropYAML(base, strings.Split(key, "."))
	}
	out, err := yaml.Marshal(base)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}

func mergeYAML(dst, src map[string]any) {
	for k, v := range src {
		if sv, ok := v.(map[string]any); ok {
			if dv, ok := dst[k].(map[string]any); ok {
				mergeYAML(dv, sv)
				continue
			}
		}
		dst[k] = v
	}
}

func dropYAML(m map[string]any, path []string) {
	if len(path) == 1 {
		delete(m, path[0])
		return
	}
	if sub, ok := m[path[0]].(map[string]any); ok {
		dropYAML(sub, path[1:])
	}
}

// loadYAML writes body as config.yaml, points CONFIG_PATH at it and runs Load.
func loadYAML(t *testing.T, body string) (*Config, error) {
	t.Helper()
	t.Setenv("CONFIG_PATH", writeConfigFile(t, body))
	return Load()
}

// validConfig returns a minimal Config that passes Validate().
func validConfig() *Config {
	return &Config{
		Mode: ModeTNSW,
		Database: database.Config{
			Driver: database.Postgres,
			Postgres: &database.PostgresConfig{
				Host:     "localhost",
				Port:     5432,
				User:     "postgres",
				Password: "secret",
				Name:     "testdb",
				SSLMode:  "disable",
				Pool: database.PoolConfig{
					MaxIdleConns:           10,
					MaxOpenConns:           100,
					MaxConnLifetimeSeconds: 3600,
				},
			},
		},
		Server: ServerConfig{
			Port:              8080,
			ServiceURL:        "http://localhost:8080",
			MaxRequestBytes:   33554432,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      30 * time.Second,
			IdleTimeout:       60 * time.Second,
		},
		Services: []remote.ServiceConfig{{ID: "tnsw", URL: "http://localhost:8080"}},
		CORS: cors.Config{
			AllowedOrigins: []string{"http://localhost:3000"},
			AllowedMethods: []string{"GET", "POST"},
			AllowedHeaders: []string{"Content-Type", "Authorization"},
		},
		Storage: nswstorage.Config{
			Config: storage.Config{
				Type: storage.TypeLocal,
				Local: drivers.LocalConfig{
					BaseDir:   "./bucket",
					PublicURL: "http://localhost:8080",
					PutSecret: "secret",
				},
				PresignTTLSeconds: 900,
			},
			AllowedUploadTypes:   []string{"application/pdf"},
			UploadTypeExtensions: map[string][]string{"application/pdf": {".pdf"}},
			InlineTypes:          []string{"application/pdf"},
			MaxUploadBytes:       1 << 20,
			// A test key: 32 bytes of 0x07.
			TokenKeyset: "test:BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc=",
		},
		Integrations: integrations.Config{
			SLPAWebhookSecret: "a-secret-shared-with-slpa",
		},
		Authn: authn.Config{
			JWKSURL:  "https://example.com/jwks",
			Issuer:   "https://example.com",
			Audience: "myapp",
		},
		Notification: NotificationConfig{
			Providers: NotificationProviders{
				Email: &providers.EmailConfig{
					BaseURL: "https://email.example.com",
					Auth: remoteauth.Config{
						Type: remoteauth.TypeOAuth2,
						OAuth2: &remoteauth.OAuth2Config{
							TokenURL:     "https://idp.example.com/oauth2/token",
							ClientID:     "pingmailer",
							ClientSecret: "email-client-secret",
						},
					},
					SMTPHost: "mail.example.com",
					SMTPPort: 587,
					Sender:   "no-reply@example.com",
				},
				SMS: &providers.SMSConfig{
					BaseURL:  "https://sms.example.com",
					UserName: "nsw",
					Password: "sms-password",
					SIDCode:  "NSW",
				},
			},
		},
		Temporal: temporal.Config{
			Host:      "localhost",
			Port:      7233,
			Namespace: "default",
		},
		ArtifactLoader: loaders.Config{
			Type:  loaders.TypeLocal,
			Local: local.Config{Root: "."},
		},
		Catalog: catalog.Catalog{
			Roles:   map[string]string{"trader": "Trader"},
			Clients: map[string]string{"fcau": "FCAU_TO_NSW"},
		},
	}
}

// --- HTTPURL ---

func TestHTTPURL(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
		errMsg  string
	}{
		{"valid http", "http://example.com", false, ""},
		{"valid https", "https://example.com/path?q=1", false, ""},
		{"empty string", "", true, "must be a valid absolute URL"},
		{"no scheme", "example.com/path", true, "must be a valid absolute URL"},
		{"ftp scheme", "ftp://example.com", true, "must use http or https"},
		{"scheme only no host", "http://", true, "must be a valid absolute URL"},
		{"path only", "/foo/bar", true, "must be a valid absolute URL"},
		{"whitespace url", "   ", true, "must be a valid absolute URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := HTTPURL("FIELD", tc.value)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				if tc.errMsg != "" && !containsString(err.Error(), tc.errMsg) {
					t.Errorf("expected error containing %q, got %q", tc.errMsg, err.Error())
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// --- ServerConfig.Validate ---

func TestServerConfigValidate_NonPositiveLimits(t *testing.T) {
	base := func() ServerConfig {
		return validConfig().Server
	}
	tests := []struct {
		name   string
		mutate func(*ServerConfig)
		errMsg string
	}{
		{"zero MaxRequestBytes", func(s *ServerConfig) { s.MaxRequestBytes = 0 }, "server.maxRequestBytes must be greater than zero"},
		{"negative MaxRequestBytes", func(s *ServerConfig) { s.MaxRequestBytes = -1 }, "server.maxRequestBytes must be greater than zero"},
		{"zero ReadHeaderTimeout", func(s *ServerConfig) { s.ReadHeaderTimeout = 0 }, "server.readHeaderTimeout must be greater than zero"},
		{"negative ReadHeaderTimeout", func(s *ServerConfig) { s.ReadHeaderTimeout = -1 * time.Second }, "server.readHeaderTimeout must be greater than zero"},
		{"zero ReadTimeout", func(s *ServerConfig) { s.ReadTimeout = 0 }, "server.readTimeout must be greater than zero"},
		{"negative ReadTimeout", func(s *ServerConfig) { s.ReadTimeout = -1 * time.Second }, "server.readTimeout must be greater than zero"},
		{"zero WriteTimeout", func(s *ServerConfig) { s.WriteTimeout = 0 }, "server.writeTimeout must be greater than zero"},
		{"negative WriteTimeout", func(s *ServerConfig) { s.WriteTimeout = -1 * time.Second }, "server.writeTimeout must be greater than zero"},
		{"zero IdleTimeout", func(s *ServerConfig) { s.IdleTimeout = 0 }, "server.idleTimeout must be greater than zero"},
		{"negative IdleTimeout", func(s *ServerConfig) { s.IdleTimeout = -1 * time.Second }, "server.idleTimeout must be greater than zero"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := base()
			tc.mutate(&s)
			err := s.Validate()
			if err == nil || !containsString(err.Error(), tc.errMsg) {
				t.Errorf("expected error containing %q, got %v", tc.errMsg, err)
			}
		})
	}
}

// A limit above the recommended one still validates: the server warns about it
// instead of refusing to start.
func TestServerConfig_RequestLimitAboveRecommended(t *testing.T) {
	tests := []struct {
		name  string
		limit int64
		want  bool
	}{
		{"below", RecommendedMaxRequestBytes - 1, false},
		{"at", RecommendedMaxRequestBytes, false},
		{"above", RecommendedMaxRequestBytes + 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := validConfig().Server
			s.MaxRequestBytes = tc.limit
			if got := s.RequestLimitAboveRecommended(); got != tc.want {
				t.Errorf("RequestLimitAboveRecommended() = %v, want %v", got, tc.want)
			}
			if err := s.Validate(); err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}

// --- Load ---

func TestLoad_Base(t *testing.T) {
	cfg, err := loadYAML(t, baseYAML)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	for _, tc := range []struct {
		name string
		got  any
		want any
	}{
		{"Mode", cfg.Mode, ModeTNSW},
		{"Server.Port", cfg.Server.Port, 8080},
		{"Server.ReadTimeout", cfg.Server.ReadTimeout, 15 * time.Second},
		{"Server.LogLevel", cfg.Server.LogLevel, slog.LevelInfo},
		{"Database.Port", cfg.Database.Postgres.Port, 5432},
		{"Database.SSLMode", cfg.Database.Postgres.SSLMode, "disable"},
		{"Storage.Local.PublicURL", cfg.Storage.Local.PublicURL, "http://localhost:8080"},
		{"ArtifactLoader.Type", cfg.ArtifactLoader.Type, loaders.TypeLocal},
	} {
		if tc.got != tc.want {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}
}

// There are no built-in defaults: leaving out any setting the server needs
// fails Load at startup rather than running on a value of the code's choosing.
func TestLoad_MissingRequiredSettingFails(t *testing.T) {
	for _, key := range []string{
		"mode",
		"db.driver",
		"db.postgres.host",
		"db.postgres.port",
		"db.postgres.user",
		"db.postgres.password",
		"db.postgres.name",
		"db.postgres.sslMode",
		"db.postgres.pool.maxIdleConns",
		"db.postgres.pool.maxOpenConns",
		"db.postgres.pool.maxConnLifetimeSeconds",
		"server.port",
		"server.serviceURL",
		"services",
		"catalog",
		"server.maxRequestBytes",
		"server.readHeaderTimeout",
		"server.readTimeout",
		"server.writeTimeout",
		"server.idleTimeout",
		"cors.allowedOrigins",
		"cors.allowedMethods",
		"cors.allowedHeaders",
		"storage.type",
		"storage.local.baseDir",
		"storage.local.publicURL",
		"storage.local.putSecret",
		"storage.presignTTLSeconds",
		"storage.allowedUploadTypes",
		"storage.uploadTypeExtensions",
		"storage.inlineTypes",
		"storage.maxUploadBytes",
		"storage.tokenKeyset",
		"authn.jwksURL",
		"authn.issuer",
		"authn.audience",
		"temporal.host",
		"temporal.port",
		"temporal.namespace",
		"notification.providers.email.baseURL",
		"notification.providers.email.auth",
		"notification.providers.email.smtpHost",
		"notification.providers.email.smtpPort",
		"notification.providers.email.sender",
		"notification.providers.sms.baseURL",
		"notification.providers.sms.userName",
		"notification.providers.sms.password",
		"notification.providers.sms.sidCode",
		"integrations.slpaWebhookSecret",
		"artifactLoader.type",
		"artifactLoader.local.root",
	} {
		t.Run(key, func(t *testing.T) {
			if _, err := loadYAML(t, configYAML(t, "", key)); err == nil {
				t.Fatalf("expected Load to fail without %s, got nil", key)
			}
		})
	}
}

func TestLoad_InvalidCORSWildcardWithCredentials(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, `
cors:
  allowedOrigins: ["*"]
  allowCredentials: true
`))
	if err == nil {
		t.Fatal("expected error for wildcard origin with credentials=true, got nil")
	}
	if !containsString(err.Error(), "allowedOrigins cannot contain the wildcard '*' when allowCredentials is true") {
		t.Errorf("expected error mentioning wildcard credentials constraint, got: %v", err)
	}
}

// A deployment declares its own token attributes in the authn section; both
// sections are optional, and each decodes into its own principal kind.
func TestLoad_AuthnExtraClaims(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
authn:
  extraUserClaims:
    required: [tenant]
    optional: [department, officerGrade]
  extraClientClaims:
    optional: [agency]
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	for _, tc := range []struct {
		name      string
		got, want []string
	}{
		{"extraUserClaims.required", cfg.Authn.ExtraUserClaims.Required, []string{"tenant"}},
		{"extraUserClaims.optional", cfg.Authn.ExtraUserClaims.Optional, []string{"department", "officerGrade"}},
		{"extraClientClaims.required", cfg.Authn.ExtraClientClaims.Required, nil},
		{"extraClientClaims.optional", cfg.Authn.ExtraClientClaims.Optional, []string{"agency"}},
	} {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s = %v, want %v", tc.name, tc.got, tc.want)
		}
	}

	base, err := loadYAML(t, baseYAML)
	if err != nil {
		t.Fatalf("Load() without extra claims error: %v", err)
	}
	if got := base.Authn; len(got.ExtraUserClaims.Required)+len(got.ExtraUserClaims.Optional)+
		len(got.ExtraClientClaims.Required)+len(got.ExtraClientClaims.Optional) != 0 {
		t.Errorf("expected no extra claims by default, got %+v", got)
	}
}

// A claim that already has a dedicated field would be read twice under two
// meanings, so Load refuses to start.
func TestLoad_AuthnReservedExtraClaimFails(t *testing.T) {
	for _, tc := range []struct {
		name, override string
		want           []string
	}{
		{"built-in user claim", `
authn:
  extraUserClaims:
    optional: [ouHandle]
`, []string{"invalid authn configuration", "authn.extraUserClaims.optional", "ouHandle"}},
		{"fixed-schema user claim", `
authn:
  extraUserClaims:
    required: [scope]
`, []string{"invalid authn configuration", "UserClaims.Required", "scope"}},
		{"fixed-schema client claim", `
authn:
  extraClientClaims:
    optional: [sub]
`, []string{"invalid authn configuration", "ClientClaims.Optional", "sub"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadYAML(t, configYAML(t, tc.override))
			if err == nil {
				t.Fatal("expected Load to fail")
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should mention %q", err, want)
				}
			}
		})
	}
}

func TestLoad_CustomPort(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
server:
  port: 9090
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %d, want 9090", cfg.Server.Port)
	}
}

func TestLoad_CustomServiceURL(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
server:
  serviceURL: https://api.example.com
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Server.ServiceURL != "https://api.example.com" {
		t.Errorf("Server.ServiceURL = %q, want https://api.example.com", cfg.Server.ServiceURL)
	}
}

func TestLoad_CustomLogLevel(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
server:
  logLevel: debug
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Server.LogLevel != slog.LevelDebug {
		t.Errorf("LogLevel = %v, want Debug", cfg.Server.LogLevel)
	}
}

func TestLoad_CustomServerLimits(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
server:
  maxRequestBytes: 262144
  readHeaderTimeout: 2s
  readTimeout: 7s
  writeTimeout: 9s
  idleTimeout: 11s
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Server.MaxRequestBytes != 262144 {
		t.Errorf("Server.MaxRequestBytes = %d, want 262144", cfg.Server.MaxRequestBytes)
	}
	if cfg.Server.ReadHeaderTimeout != 2*time.Second {
		t.Errorf("Server.ReadHeaderTimeout = %v, want 2s", cfg.Server.ReadHeaderTimeout)
	}
	if cfg.Server.ReadTimeout != 7*time.Second {
		t.Errorf("Server.ReadTimeout = %v, want 7s", cfg.Server.ReadTimeout)
	}
	if cfg.Server.WriteTimeout != 9*time.Second {
		t.Errorf("Server.WriteTimeout = %v, want 9s", cfg.Server.WriteTimeout)
	}
	if cfg.Server.IdleTimeout != 11*time.Second {
		t.Errorf("Server.IdleTimeout = %v, want 11s", cfg.Server.IdleTimeout)
	}
}

// Unlike the env vars this file replaced, a value that does not parse fails
// the load rather than silently falling back to the default.
func TestLoad_UnparseableValueRejected(t *testing.T) {
	for name, server := range map[string]string{
		"duration":  "readTimeout: soon",
		"log level": "logLevel: loud",
		"int":       "port: eighty",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadYAML(t, configYAML(t, "server:\n  "+server+"\n")); err == nil {
				t.Fatalf("expected %q to be rejected, got nil", server)
			}
		})
	}
}

func TestLoad_InvalidServiceURL(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, `
server:
  serviceURL: not-a-url
`))
	if err == nil {
		t.Fatal("expected error for invalid server.serviceURL, got nil")
	}
}

func TestLoad_ZeroReadTimeoutRejected(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, `
server:
  readTimeout: 0s
`))
	if err == nil || !containsString(err.Error(), "server.readTimeout must be greater than zero") {
		t.Fatalf("expected server.readTimeout validation error, got: %v", err)
	}
}

func TestLoad_DatabaseValidationError(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, "", "db.postgres.password"))
	if err == nil {
		t.Fatal("expected error for missing db.postgres.password, got nil")
	}
	if !containsString(err.Error(), "database") {
		t.Errorf("expected error mentioning 'database', got: %v", err)
	}
}

func TestLoad_SecretPlaceholders(t *testing.T) {
	t.Setenv("TEST_DB_PASSWORD", "from-env")
	secret := filepath.Join(t.TempDir(), "webhook-secret")
	if err := os.WriteFile(secret, []byte("from-file"), 0o600); err != nil {
		t.Fatalf("failed to write fixture: %v", err)
	}
	cfg, err := loadYAML(t, configYAML(t, `
db:
  postgres:
    password: "{{env:TEST_DB_PASSWORD}}"
integrations:
  slpaWebhookSecret: '{{file:`+secret+`}}'
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Database.Postgres.Password != "from-env" {
		t.Errorf("Database.Password = %q, want it resolved from the env var", cfg.Database.Postgres.Password)
	}
	if cfg.Integrations.SLPAWebhookSecret != "from-file" {
		t.Errorf("SLPAWebhookSecret = %q, want it resolved from the file", cfg.Integrations.SLPAWebhookSecret)
	}
}

// The payment section decodes into core/payment's config: each method's
// gateway config is left for its gateway to decode, and payee ids keep the
// type YAML gives them.
func TestLoad_Payment(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
payment:
  methods:
    - id: govpay
      is_active: true
      render_info:
        display_name: GovPay
        display_order: 1
      config:
        webhook_client_id: GOVPAY_TO_NSW
      payees:
        npqs:
          defaults: { subinst_id: "002" }
          services:
            certificate_fee: { service_id: "001" }
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if len(cfg.Payment.Methods) != 1 {
		t.Fatalf("payment.methods has %d entries, want 1", len(cfg.Payment.Methods))
	}
	m := cfg.Payment.Methods[0]
	if m.ID != "govpay" || !m.IsActive || m.RenderInfo.DisplayName != "GovPay" {
		t.Errorf("payment.methods[0] = %+v, want the govpay method", m.GatewayInfo)
	}
	var gw struct {
		WebhookClientID string `yaml:"webhook_client_id"`
	}
	if err := m.Config.Decode(&gw); err != nil || gw.WebhookClientID != "GOVPAY_TO_NSW" {
		t.Errorf("payment.methods[0].config decodes to %+v (err %v), want webhook_client_id GOVPAY_TO_NSW", gw, err)
	}
	if got := m.Payees["npqs"].Services["certificate_fee"]["service_id"]; got != "001" {
		t.Errorf("payees.npqs.services.certificate_fee.service_id = %#v, want the string \"001\"", got)
	}
	if got := cfg.Payment.EffectiveReferenceIssuer(); got != DefaultPaymentReferenceIssuer {
		t.Errorf("Payment.EffectiveReferenceIssuer() = %q, want %q when omitted", got, DefaultPaymentReferenceIssuer)
	}
}

func TestLoad_PaymentReferenceIssuer(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
payment:
  referenceIssuer: CUSTOM
  methods:
    - id: govpay
      is_active: true
      render_info:
        display_name: GovPay
        display_order: 1
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Payment.ReferenceIssuer != "CUSTOM" {
		t.Errorf("Payment.ReferenceIssuer = %q, want CUSTOM", cfg.Payment.ReferenceIssuer)
	}
	if got := cfg.Payment.EffectiveReferenceIssuer(); got != "CUSTOM" {
		t.Errorf("Payment.EffectiveReferenceIssuer() = %q, want CUSTOM", got)
	}
	if len(cfg.Payment.Methods) != 1 || cfg.Payment.Methods[0].ID != "govpay" {
		t.Errorf("Payment.Methods = %+v, want single govpay method", cfg.Payment.Methods)
	}
}

func TestPaymentConfig_EffectiveReferenceIssuer(t *testing.T) {
	tests := []struct {
		name   string
		issuer string
		want   string
	}{
		{name: "empty defaults to TNSW", issuer: "", want: DefaultPaymentReferenceIssuer},
		{name: "whitespace defaults to TNSW", issuer: "   \t  ", want: DefaultPaymentReferenceIssuer},
		{name: "configured value is trimmed", issuer: "  ACME  ", want: "ACME"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := PaymentConfig{ReferenceIssuer: tc.issuer}
			if got := cfg.EffectiveReferenceIssuer(); got != tc.want {
				t.Errorf("EffectiveReferenceIssuer() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoad_UnsetSecretPlaceholderFails(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, `
db:
  postgres:
    password: "{{env:TEST_DB_PASSWORD_UNSET}}"
`))
	if err == nil || !containsString(err.Error(), "db.postgres.password") {
		t.Fatalf("expected an unset placeholder to fail naming db.postgres.password, got: %v", err)
	}
}

func TestLoad_NotificationProviders(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
notification:
  providers:
    email:
      sender: alerts@example.org
    sms:
      baseURL: https://sms.example.org
      sidCode: sid
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfg.Notification.Providers.Email.Sender; got != "alerts@example.org" {
		t.Errorf("email sender = %q, want alerts@example.org", got)
	}
	if got := cfg.Notification.Providers.SMS.BaseURL; got != "https://sms.example.org" {
		t.Errorf("sms baseURL = %q, want https://sms.example.org", got)
	}
	if got := cfg.Notification.Providers.SMS.SIDCode; got != "sid" {
		t.Errorf("sms sidCode = %q, want sid", got)
	}
}

// A secret that only looks like a number or a boolean must reach the provider
// as the text it resolved to. Load clears a placeholder's string tag once it
// resolves, so the value is re-typed unless its field is a string.
func TestLoad_NotificationSecretsStayStrings(t *testing.T) {
	t.Setenv("TEST_EMAIL_CLIENT_SECRET", "true")
	t.Setenv("TEST_SMS_PASSWORD", "12345678")
	t.Setenv("TEST_SMS_SID_CODE", "0123")
	cfg, err := loadYAML(t, configYAML(t, `
notification:
  providers:
    email:
      auth:
        oauth2:
          clientSecret: "{{env:TEST_EMAIL_CLIENT_SECRET}}"
    sms:
      password: "{{env:TEST_SMS_PASSWORD}}"
      sidCode: "{{env:TEST_SMS_SID_CODE}}"
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	p := cfg.Notification.Providers
	for name, got := range map[string][2]string{
		"email.auth.oauth2.clientSecret": {p.Email.Auth.OAuth2.ClientSecret, "true"},
		"sms.password":                   {p.SMS.Password, "12345678"},
		"sms.sidCode":                    {p.SMS.SIDCode, "0123"},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %q, want %q", name, got[0], got[1])
		}
	}
	if err := cfg.Notification.Validate(); err != nil {
		t.Errorf("Validate() error: %v", err)
	}
}

// Notifications are optional: without the section, or with a channel left out,
// the server starts and builds a provider only for each channel set.
func TestLoad_NotificationProvidersOptional(t *testing.T) {
	for _, tc := range []struct {
		drop string
		want int
	}{
		{"notification", 0},
		{"notification.providers", 0},
		{"notification.providers.email", 1},
		{"notification.providers.sms", 1},
	} {
		t.Run(tc.drop, func(t *testing.T) {
			cfg, err := loadYAML(t, configYAML(t, "", tc.drop))
			if err != nil {
				t.Fatalf("Load() error: %v", err)
			}
			built, err := cfg.Notification.Build()
			if err != nil {
				t.Fatalf("Build() error: %v", err)
			}
			if len(built) != tc.want {
				t.Errorf("Build() built %d providers, want %d", len(built), tc.want)
			}
		})
	}
}

// The SMTP provider sends email in place of PingMailer, so a config may set
// one of them but not both.
func TestLoad_NotificationSMTP(t *testing.T) {
	smtp := `
notification:
  providers:
    smtp:
      host: smtp.example.com
      username: no-reply@example.com
      password: smtp-password
      sender: no-reply@example.com
`
	cfg, err := loadYAML(t, configYAML(t, smtp, "notification.providers.email"))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfg.Notification.Providers.SMTP; got == nil || got.Host != "smtp.example.com" || got.Password != "smtp-password" {
		t.Fatalf("notification.providers.smtp = %+v, want it decoded", got)
	}
	built, err := cfg.Notification.Build()
	if err != nil {
		t.Fatalf("Build() error: %v", err)
	}
	if len(built) != 2 {
		t.Errorf("Build() built %d providers, want 2 (smtp and sms)", len(built))
	}

	_, err = loadYAML(t, configYAML(t, smtp))
	if err == nil || !containsString(err.Error(), "email and smtp both send email") {
		t.Fatalf("expected email and smtp together to fail, got: %v", err)
	}
}

func TestLoad_StorageS3(t *testing.T) {
	cfg, err := loadYAML(t, configYAML(t, `
storage:
  type: s3
  s3:
    bucket: uploads
    region: ap-south-1
    endpoint: http://minio:9000
  presignTTLSeconds: 60
`))
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Storage.S3.Bucket != "uploads" || cfg.Storage.S3.Region != "ap-south-1" || cfg.Storage.S3.Endpoint != "http://minio:9000" {
		t.Errorf("Storage.S3 = %+v, want the file's values", cfg.Storage.S3)
	}
	if cfg.Storage.PresignTTLSeconds != 60 {
		t.Errorf("Storage.PresignTTLSeconds = %d, want 60", cfg.Storage.PresignTTLSeconds)
	}
	if got := cfg.Storage.AllowedUploadTypes; len(got) != 2 || got[0] != "application/pdf" || got[1] != "image/png" {
		t.Errorf("Storage.AllowedUploadTypes = %v, want the file's list", got)
	}
	if got := cfg.Storage.InlineTypes; len(got) != 2 || got[0] != "application/pdf" || got[1] != "image/png" {
		t.Errorf("Storage.InlineTypes = %v, want the file's list", got)
	}
	if cfg.Storage.MaxUploadBytes != 1048576 {
		t.Errorf("Storage.MaxUploadBytes = %d, want 1048576", cfg.Storage.MaxUploadBytes)
	}
}

// --- Config.Validate ---

func TestConfigValidate_Success(t *testing.T) {
	if err := validConfig().Validate(); err != nil {
		t.Fatalf("Validate() unexpected error: %v", err)
	}
}

func TestConfigValidate_EmptyServiceURL(t *testing.T) {
	cfg := validConfig()
	cfg.Server.ServiceURL = ""
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "server.serviceURL is required") {
		t.Errorf("expected server.serviceURL required error, got: %v", err)
	}
}

func TestConfigValidate_InvalidServiceURL(t *testing.T) {
	cfg := validConfig()
	cfg.Server.ServiceURL = "not-a-url"
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected error for invalid server.serviceURL")
	}
}

func TestConfigValidate_ServiceURLWrongScheme(t *testing.T) {
	cfg := validConfig()
	cfg.Server.ServiceURL = "ftp://example.com"
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "must use http or https") {
		t.Errorf("expected scheme error, got: %v", err)
	}
}

func TestConfigValidate_DatabaseError(t *testing.T) {
	cfg := validConfig()
	cfg.Database = database.Config{} // no driver → driver required
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid database configuration") {
		t.Errorf("expected database config error, got: %v", err)
	}
}

func TestConfigValidate_StorageError(t *testing.T) {
	cfg := validConfig()
	cfg.Storage = nswstorage.Config{Config: storage.Config{Type: storage.TypeLocal}} // missing local.baseDir
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid storage configuration") {
		t.Errorf("expected storage config error, got: %v", err)
	}
}

func TestConfigValidate_Otel(t *testing.T) {
	cfg := validConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() with otel unset: %v", err)
	}

	cfg.Otel.Endpoint = "http://openobserve.nsw-infra-staging.svc.cluster.local:5080/api/default"
	cfg.Otel.ServiceName = "tnsw-api"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() with otel set: %v", err)
	}

	cfg.Otel.ServiceName = ""
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "otel.serviceName") {
		t.Errorf("expected otel.serviceName error, got: %v", err)
	}

	cfg.Otel.ServiceName = "tnsw-api"
	cfg.Otel.Endpoint = "not-a-url"
	err = cfg.Validate()
	if err == nil || !containsString(err.Error(), "otel.endpoint") {
		t.Errorf("expected otel.endpoint error, got: %v", err)
	}
}

func TestConfigValidate_RejectsInvalidOtelEndpoint(t *testing.T) {
	for _, endpoint := range []string{
		"https://collector.example?token=secret",
		"https://collector.example#fragment",
		"https://collector.example/v1/metrics/extra",
	} {
		cfg := validConfig()
		cfg.Otel.Endpoint = endpoint
		cfg.Otel.ServiceName = "tnsw-api"
		if err := cfg.Validate(); err == nil || !containsString(err.Error(), "otel.endpoint") {
			t.Errorf("expected otel.endpoint validation error, got: %v", err)
		}
	}
}

func TestConfigValidate_StorageProxy(t *testing.T) {
	cfg := validConfig()
	// Proxy mode validates the proxy settings, not the core/storage backend,
	// which would reject "proxy" as an unknown backend type.
	cfg.Storage = nswstorage.Config{
		Config: storage.Config{Type: nswstorage.TypeProxy},
		Proxy: nswstorage.ProxyConfig{
			Service:            "files-api",
			UploadPath:         "/api/v1/storage",
			InternalUploadPath: "/api/v1/internal/storage",
			DownloadPath:       "/api/v1/storage/{key}",
			DeletePath:         "/api/v1/storage/{key}",
			AllowedUploadTypes: []string{"application/pdf"},
		},
		TokenKeyset: cfg.Storage.TokenKeyset,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil for a complete proxy configuration", err)
	}

	cfg.Storage.Proxy.Service = ""
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "storage.proxy.service") {
		t.Errorf("expected storage.proxy.service error, got: %v", err)
	}
}

// Proxy mode has no default endpoint paths either: the owning service's are
// stated in the file.
func TestLoad_StorageProxyRequiresPaths(t *testing.T) {
	_, err := loadYAML(t, configYAML(t, `
storage:
  type: proxy
  proxy:
    service: files-api
`))
	if err == nil || !containsString(err.Error(), "is required when storage.type is proxy") {
		t.Fatalf("expected a missing storage.proxy path error, got: %v", err)
	}
}

func TestConfigValidate_RequiredSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(*Config)
		errMsg string
	}{
		"no mode":         {func(c *Config) { c.Mode = "" }, "mode is required"},
		"unknown mode":    {func(c *Config) { c.Mode = "both" }, "invalid mode"},
		"no server port":  {func(c *Config) { c.Server.Port = 0 }, "server.port must be between 1 and 65535"},
		"no services":     {func(c *Config) { c.Services = nil }, "services is required"},
		"no catalog":      {func(c *Config) { c.Catalog = catalog.Catalog{} }, "invalid catalog configuration"},
		"no CORS methods": {func(c *Config) { c.CORS.AllowedMethods = nil }, "cors.allowedMethods is required"},
		"no CORS headers": {func(c *Config) { c.CORS.AllowedHeaders = nil }, "cors.allowedHeaders is required"},
		"no db port":      {func(c *Config) { c.Database.Postgres.Port = 0 }, "db.postgres.port"},
		"no db sslMode":   {func(c *Config) { c.Database.Postgres.SSLMode = "" }, "db.postgres.sslMode is required"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := validConfig()
			tc.mutate(cfg)
			if err := cfg.Validate(); err == nil || !containsString(err.Error(), tc.errMsg) {
				t.Errorf("expected error containing %q, got %v", tc.errMsg, err)
			}
		})
	}
}

func TestConfigValidate_ArtifactLoaderError(t *testing.T) {
	cfg := validConfig()
	cfg.ArtifactLoader = loaders.Config{Type: "bogus"} // unsupported type
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid artifact loader configuration") {
		t.Errorf("expected artifact loader config error, got: %v", err)
	}
}

func TestConfigValidate_ArtifactsError(t *testing.T) {
	cfg := validConfig()
	cfg.Artifacts.ManifestVersion = -1
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid artifacts configuration") {
		t.Errorf("expected artifacts config error, got: %v", err)
	}

	cfg.Artifacts.ManifestVersion = 3
	if err := cfg.Validate(); err != nil {
		t.Errorf("a positive pin should validate, got: %v", err)
	}

	for _, n := range []int{-1, 0, 1 << 20} {
		cfg.Artifacts.FileCacheBytes = n
		if err := cfg.Validate(); err != nil {
			t.Errorf("fileCacheBytes %d should validate, got: %v", n, err)
		}
	}
}

func TestConfigValidate_AuthnError(t *testing.T) {
	cfg := validConfig()
	cfg.Authn = authn.Config{} // all empty → JWKSURL required
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid authn configuration") {
		t.Errorf("expected authn config error, got: %v", err)
	}
}

func TestConfigValidate_TemporalError(t *testing.T) {
	cfg := validConfig()
	cfg.Temporal = temporal.Config{Host: "localhost", Port: 0, Namespace: "default"} // port 0 → invalid
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid temporal configuration") {
		t.Errorf("expected temporal config error, got: %v", err)
	}
}

func TestConfigValidate_CORSError(t *testing.T) {
	cfg := validConfig()
	cfg.CORS = cors.Config{} // empty AllowedOrigins → CORS error
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "allowedOrigins is required") {
		t.Errorf("expected CORS config error mentioning 'allowedOrigins is required', got: %v", err)
	}
}

func TestConfigValidate_CORSWildcardCredentialsError(t *testing.T) {
	cfg := validConfig()
	cfg.CORS = cors.Config{
		AllowedOrigins:   []string{"*"},
		AllowCredentials: true,
	}
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "allowedOrigins cannot contain the wildcard '*' when allowCredentials is true") {
		t.Errorf("expected invalid CORS configuration error for wildcard origin with AllowCredentials=true, got: %v", err)
	}
}

func TestConfigValidate_NotificationError(t *testing.T) {
	cfg := validConfig()
	cfg.Notification.Providers.SMS.Password = ""
	err := cfg.Validate()
	if err == nil || !containsString(err.Error(), "invalid notification configuration: sms: password is required") {
		t.Errorf("expected notification config error, got: %v", err)
	}
}

// --- insecure-TLS guard (APP_ENV) ---

func TestConfigValidate_JWKSInsecure_FailsClosedOutsideDev(t *testing.T) {
	t.Setenv("APP_ENV", "production") // not development
	cfg := validConfig()
	cfg.Authn.InsecureSkipTLSVerify = true
	if err := cfg.Validate(); err == nil || !containsString(err.Error(), "APP_ENV") {
		t.Fatalf("expected APP_ENV guard error for insecure JWKS, got: %v", err)
	}
}

func TestConfigValidate_JWKSInsecure_AllowedInDev(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	cfg := validConfig()
	cfg.Authn.InsecureSkipTLSVerify = true
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected no error with insecure JWKS in development, got: %v", err)
	}
}

func TestConfigValidate_ServicesInsecure(t *testing.T) {
	for _, env := range []string{"", "production", "staging", "development"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("APP_ENV", env)
			_, err := loadYAML(t, configYAML(t, `
services:
  - id: npqs
    url: https://npqs.example.com
    auth:
      type: oauth2
      oauth2:
        tokenURL: https://idp.example.com/token
        clientID: test-client
        clientSecret: test-secret
        insecureSkipTLSVerify: true
`))
			if env == "development" {
				if err != nil {
					t.Fatalf("expected insecure services allowed in development, got: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "APP_ENV") {
				t.Fatalf("expected APP_ENV guard error, got: %v", err)
			}
		})
	}
}

// Check committed deployment files through YAML loading and remote setup,
// including M2M authentication, scopes, resource audiences and mTLS paths.
func TestServices_DeploymentTemplates(t *testing.T) {
	root := filepath.Join("..", "..", "..", "configs")
	paths := []string{filepath.Join(root, "config.example.yaml"), filepath.Join(root, "config.docker.example.yaml")}
	agencyPaths, err := filepath.Glob(filepath.Join(root, "agency", "*", "config*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, agencyPaths...)
	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range regexp.MustCompile(`\{\{env:([A-Z0-9_]+)\}\}`).FindAllSubmatch(data, -1) {
				t.Setenv(string(match[1]), "test-client-secret")
			}
			cfg, err := loadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Services) == 0 {
				t.Fatal("deployment has no services")
			}
			for _, service := range cfg.Services {
				if service.ID == "ippc-hub" {
					if service.TLS == nil || service.TLS.ClientCertFile == "" || service.TLS.ClientKeyFile == "" {
						t.Fatal("IPPC mTLS file paths were lost")
					}
					continue
				}
				checkOAuthServiceTemplate(t, service)
			}
			if err := remote.NewManager().SetServices(cfg.Services...); err != nil {
				t.Fatalf("configure remote services: %v", err)
			}
		})
	}
}

func checkOAuthServiceTemplate(t *testing.T, service remote.ServiceConfig) {
	t.Helper()
	if service.Auth == nil || service.Auth.Type != remoteauth.TypeOAuth2 || service.Auth.OAuth2 == nil {
		t.Fatalf("service %q lost its OAuth2 settings", service.ID)
	}
	oauth := service.Auth.OAuth2
	if oauth.TokenURL == "" || oauth.ClientID == "" {
		t.Fatalf("service %q lost its token endpoint or client ID", service.ID)
	}
	if oauth.ClientSecret != "test-client-secret" {
		t.Fatalf("service %q secret placeholder was not expanded", service.ID)
	}
	if service.ID != "slpa" && service.ID != "customs-asycuda" {
		if len(oauth.Scopes) == 0 || len(oauth.EndpointParams["resource"]) == 0 {
			t.Fatalf("service %q lost its scopes or resource audience", service.ID)
		}
	}
}

const servicesSecretYAML = `
services:
  - id: agency
    url: https://agency.example.com
    auth:
      type: oauth2
      oauth2:
        tokenURL: https://idp.example.com/token
        clientID: test-client
        clientSecret: "SECRET_PLACEHOLDER"
        endpointParams:
          resource: [https://agency.example.com, https://storage.example.com]
`

func TestServices_MissingSecretFailsAtLoad(t *testing.T) {
	t.Setenv("TEST_REMOTE_SECRET", "")
	_, err := loadYAML(t, configYAML(t, strings.ReplaceAll(servicesSecretYAML, "SECRET_PLACEHOLDER", "{{env:TEST_REMOTE_SECRET}}")))
	if err == nil || !strings.Contains(err.Error(), "TEST_REMOTE_SECRET") {
		t.Fatalf("expected missing-secret error while loading YAML, got: %v", err)
	}
}

func TestServices_SecretPlaceholders(t *testing.T) {
	// Secret values with scheme prefixes must reach remote verbatim.
	for _, value := range []string{"env:NOT_A_REFERENCE", "file:/not-a-reference", "literal:secret"} {
		for _, source := range []string{"env", "file"} {
			t.Run(source+"/"+value, func(t *testing.T) {
				placeholder := "{{env:TEST_REMOTE_SECRET}}"
				t.Setenv("TEST_REMOTE_SECRET", value)
				if source == "file" {
					path := filepath.Join(t.TempDir(), "secret")
					if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
						t.Fatal(err)
					}
					// Forward slashes: Windows backslashes are escapes in a quoted YAML scalar.
					placeholder = "{{file:" + filepath.ToSlash(path) + "}}"
				}
				cfg, err := loadYAML(t, configYAML(t, strings.ReplaceAll(servicesSecretYAML, "SECRET_PLACEHOLDER", placeholder)))
				if err != nil {
					t.Fatal(err)
				}
				oauth := cfg.Services[0].Auth.OAuth2
				if oauth.ClientSecret != value {
					t.Fatal("secret was not passed through verbatim")
				}
				if len(oauth.EndpointParams["resource"]) != 2 {
					t.Fatal("expected both resource parameters")
				}
				if err := remote.NewManager().SetServices(cfg.Services...); err != nil {
					t.Fatalf("setup with a resolved secret: %v", err)
				}
			})
		}
	}
}

func TestIsDevEnvironment(t *testing.T) {
	cases := []struct {
		val  string
		want bool
	}{
		{"development", true},
		{"Development", true},
		{" development ", true},
		{"production", false},
		{"", false},
		{"staging", false},
	}
	for _, c := range cases {
		t.Run(c.val, func(t *testing.T) {
			t.Setenv("APP_ENV", c.val)
			if got := isDevEnvironment(); got != c.want {
				t.Fatalf("isDevEnvironment() with APP_ENV=%q = %v, want %v", c.val, got, c.want)
			}
		})
	}
}

// containsString is a helper to check if s contains substr.
func containsString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(substr); i++ {
				if s[i:i+len(substr)] == substr {
					return true
				}
			}
			return false
		}())
}
