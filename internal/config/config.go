package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwk"

	"github.com/reportportal/service-marketplace/internal/auth"
)

type StorageType string

const (
	StorageLocal StorageType = "local"
	StorageGCS   StorageType = "gcs"

	insecureJWTDefault     = "dev-jwt-secret-change-me"
	insecureSigningDefault = "dev-signing-secret"
	minSecretLen           = 32
)

type Config struct {
	StorageType               StorageType
	StorageLocalRoot          string
	StorageSigningSecret      string
	GCSBucket                 string
	GCSPrivateBucket          string
	CDNBaseURL                string
	CDNURLMap                 string
	AdminLoginEnabled         bool
	AdminUsername             string
	AdminPasswordHash         string
	JWTSecret                 string
	JWTIssuer                 string
	JWTTTLSeconds             int
	GitHubOAuthClientID       string
	GitHubOAuthClientSecret   string
	GitHubOAuthOrg            string
	GitHubOAuthAllowedTeam    string
	GitHubOAuthRedirectURL    string
	PublishOIDCAudience       string
	PublishOIDCAllowedSources map[string]string
	// PublishOIDCGitLabIssuer enables GitLab CI publish tokens. Empty keeps
	// GitHub Actions as the only OIDC issuer.
	PublishOIDCGitLabIssuer  string
	PublishOIDCGitLabJWKSURL string
	// PublishOIDCGitLabJWKS holds GitLab's signing keys from configuration.
	// Set, GitLab tokens are verified against it and the keys are never
	// fetched, for a registry that cannot reach the GitLab host.
	PublishOIDCGitLabJWKS jwk.Set
	GA4MeasurementID      string
	GA4APISecret          string
	HTTPAddr              string
	OrphanCleanupInterval time.Duration
	GCPProject            string
	TrustedProxyHops      int
	AllowInsecureDefaults bool
	CDNSelfCheck          bool
	CDNBaseURLSuffixCheck bool
}

func Load() (*Config, error) {
	adminLoginEnabled, err := getEnvBoolE("ADMIN_LOGIN_ENABLED", true)
	if err != nil {
		return nil, err
	}
	jwtTTLSeconds, err := getEnvIntE("JWT_TTL_SECONDS", 3600)
	if err != nil {
		return nil, err
	}
	orphanCleanupInterval, err := getEnvDurationE("ORPHAN_CLEANUP_INTERVAL", 5*time.Minute)
	if err != nil {
		return nil, err
	}
	trustedProxyHops, err := getEnvIntE("TRUSTED_PROXY_HOPS", 0)
	if err != nil {
		return nil, err
	}
	allowInsecureDefaults, err := getEnvBoolE("ALLOW_INSECURE_DEFAULTS", false)
	if err != nil {
		return nil, err
	}
	cdnSelfCheck, err := getEnvBoolE("CDN_SELF_CHECK", true)
	if err != nil {
		return nil, err
	}
	cdnBaseURLSuffixCheck, err := getEnvBoolE("CDN_BASE_URL_SUFFIX_CHECK", true)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		StorageType:             StorageType(strings.ToLower(getEnv("STORAGE_TYPE", "local"))),
		StorageLocalRoot:        getEnv("STORAGE_LOCAL_ROOT", "./data"),
		StorageSigningSecret:    getEnv("STORAGE_SIGNING_SECRET", ""),
		GCSBucket:               getEnv("GCS_BUCKET", ""),
		GCSPrivateBucket:        getEnv("GCS_PRIVATE_BUCKET", ""),
		CDNBaseURL:              strings.TrimRight(getEnv("CDN_BASE_URL", "http://localhost:8080/cdn"), "/"),
		CDNURLMap:               getEnv("CDN_URL_MAP", ""),
		AdminLoginEnabled:       adminLoginEnabled,
		AdminUsername:           getEnv("ADMIN_USERNAME", "admin"),
		AdminPasswordHash:       getEnv("ADMIN_PASSWORD_HASH", ""),
		JWTSecret:               getEnv("JWT_SECRET", ""),
		JWTIssuer:               getEnv("JWT_ISSUER", "service-marketplace"),
		JWTTTLSeconds:           jwtTTLSeconds,
		GitHubOAuthClientID:     getEnv("GITHUB_OAUTH_CLIENT_ID", ""),
		GitHubOAuthClientSecret: getEnv("GITHUB_OAUTH_CLIENT_SECRET", ""),
		GitHubOAuthOrg:          getEnv("GITHUB_OAUTH_ORG", ""),
		GitHubOAuthAllowedTeam:  getEnv("GITHUB_OAUTH_ALLOWED_TEAM", ""),
		GitHubOAuthRedirectURL:  getEnv("GITHUB_OAUTH_REDIRECT_URL", ""),
		PublishOIDCAudience:     getEnv("PUBLISH_OIDC_AUDIENCE", ""),
		GA4MeasurementID:        getEnv("GA4_MEASUREMENT_ID", ""),
		GA4APISecret:            getEnv("GA4_API_SECRET", ""),
		HTTPAddr:                getEnv("HTTP_ADDR", ":8080"),
		OrphanCleanupInterval:   orphanCleanupInterval,
		GCPProject:              getEnv("GCP_PROJECT", ""),
		TrustedProxyHops:        trustedProxyHops,
		AllowInsecureDefaults:   allowInsecureDefaults,
		CDNSelfCheck:            cdnSelfCheck,
		CDNBaseURLSuffixCheck:   cdnBaseURLSuffixCheck,
	}

	if cfg.GitHubOAuthRedirectURL == "" {
		cfg.GitHubOAuthRedirectURL = "http://localhost:8080/api/v1/auth/github/callback"
	}

	raw := getEnv("PUBLISH_OIDC_ALLOWED_SOURCES", "{}")
	cfg.PublishOIDCAllowedSources = map[string]string{}
	if err = json.Unmarshal([]byte(raw), &cfg.PublishOIDCAllowedSources); err != nil {
		return nil, fmt.Errorf("PUBLISH_OIDC_ALLOWED_SOURCES: %w", err)
	}
	cfg.PublishOIDCGitLabIssuer = strings.TrimRight(strings.TrimSpace(getEnv("PUBLISH_OIDC_GITLAB_ISSUER", "")), "/")
	cfg.PublishOIDCGitLabJWKSURL = strings.TrimSpace(getEnv("PUBLISH_OIDC_GITLAB_JWKS_URL", ""))
	if err = validateGitLabOIDC(cfg); err != nil {
		return nil, err
	}
	if cfg.PublishOIDCGitLabJWKS, err = parseGitLabJWKS(cfg, getEnv("PUBLISH_OIDC_GITLAB_JWKS", "")); err != nil {
		return nil, err
	}

	if cfg.StorageType != StorageLocal && cfg.StorageType != StorageGCS {
		return nil, fmt.Errorf("invalid STORAGE_TYPE: %s", cfg.StorageType)
	}
	if cfg.JWTTTLSeconds > 3600 {
		cfg.JWTTTLSeconds = 3600
	}
	if cfg.JWTTTLSeconds < 60 {
		cfg.JWTTTLSeconds = 60
	}
	if cfg.TrustedProxyHops < 0 {
		return nil, fmt.Errorf("TRUSTED_PROXY_HOPS: %d is negative", cfg.TrustedProxyHops)
	}

	if err := cfg.validateSecrets(); err != nil {
		return nil, err
	}
	if len(cfg.PublishOIDCAllowedSources) > 0 && strings.TrimSpace(cfg.PublishOIDCAudience) == "" {
		return nil, fmt.Errorf("PUBLISH_OIDC_AUDIENCE is required when PUBLISH_OIDC_ALLOWED_SOURCES is non-empty")
	}
	if cfg.PublishOIDCGitLabIssuer != "" && strings.TrimSpace(cfg.PublishOIDCAudience) == "" {
		return nil, fmt.Errorf("PUBLISH_OIDC_AUDIENCE is required when PUBLISH_OIDC_GITLAB_ISSUER is set")
	}
	if cfg.StorageType == StorageGCS && cfg.GCSBucket == "" {
		return nil, fmt.Errorf("GCS_BUCKET is required when STORAGE_TYPE=gcs")
	}
	return cfg, nil
}

func validateGitLabOIDC(cfg *Config) error {
	if cfg.PublishOIDCGitLabJWKSURL != "" && cfg.PublishOIDCGitLabIssuer == "" {
		return fmt.Errorf("PUBLISH_OIDC_GITLAB_ISSUER is required when PUBLISH_OIDC_GITLAB_JWKS_URL is set")
	}
	if cfg.PublishOIDCGitLabIssuer == "" {
		return nil
	}
	if cfg.PublishOIDCGitLabIssuer == auth.GitHubActionsIssuer {
		return fmt.Errorf("PUBLISH_OIDC_GITLAB_ISSUER must not be the GitHub Actions issuer")
	}
	if err := requireHTTPSOrigin("PUBLISH_OIDC_GITLAB_ISSUER", cfg.PublishOIDCGitLabIssuer); err != nil {
		return err
	}
	if cfg.PublishOIDCGitLabJWKSURL != "" {
		u, err := url.Parse(cfg.PublishOIDCGitLabJWKSURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("PUBLISH_OIDC_GITLAB_JWKS_URL must be an https URL")
		}
	}
	return nil
}

// parseGitLabJWKS parses PUBLISH_OIDC_GITLAB_JWKS, the contents of GitLab's
// /oauth/discovery/keys. Empty returns nil, which keeps fetching the keys.
func parseGitLabJWKS(cfg *Config, raw string) (jwk.Set, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if cfg.PublishOIDCGitLabIssuer == "" {
		return nil, fmt.Errorf("PUBLISH_OIDC_GITLAB_ISSUER is required when PUBLISH_OIDC_GITLAB_JWKS is set")
	}
	if cfg.PublishOIDCGitLabJWKSURL != "" {
		return nil, fmt.Errorf("set only one of PUBLISH_OIDC_GITLAB_JWKS and PUBLISH_OIDC_GITLAB_JWKS_URL")
	}
	set, err := jwk.Parse([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("PUBLISH_OIDC_GITLAB_JWKS: %w", err)
	}
	if set.Len() == 0 {
		return nil, fmt.Errorf("PUBLISH_OIDC_GITLAB_JWKS: no keys")
	}
	for i := range set.Len() {
		key, _ := set.Key(i)
		private, err := jwk.IsPrivateKey(key)
		if err != nil {
			return nil, fmt.Errorf("PUBLISH_OIDC_GITLAB_JWKS: key %d: %w", i, err)
		}
		if private {
			return nil, fmt.Errorf("PUBLISH_OIDC_GITLAB_JWKS: key %d is a private key; use the public key set", i)
		}
	}
	return set, nil
}

func requireHTTPSOrigin(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%s must be an https origin (for example https://git.example.com)", name)
	}
	return nil
}

func (c *Config) validateSecrets() error {
	if c.AllowInsecureDefaults {
		if c.JWTSecret == "" || c.JWTSecret == insecureJWTDefault {
			c.JWTSecret = insecureJWTDefault
		}
		if c.StorageSigningSecret == "" || c.StorageSigningSecret == insecureSigningDefault {
			c.StorageSigningSecret = insecureSigningDefault
		}
		return nil
	}
	if err := requireSecret("JWT_SECRET", c.JWTSecret, insecureJWTDefault); err != nil {
		return err
	}
	if err := requireSecret("STORAGE_SIGNING_SECRET", c.StorageSigningSecret, insecureSigningDefault); err != nil {
		return err
	}
	return nil
}

func requireSecret(name, value, insecureDefault string) error {
	if value == "" || value == insecureDefault {
		return fmt.Errorf("%s must be set to a strong secret (or set ALLOW_INSECURE_DEFAULTS=true for local development only)", name)
	}
	if len(value) < minSecretLen {
		return fmt.Errorf("%s must be at least %d characters", name, minSecretLen)
	}
	return nil
}

// Warnings returns non-fatal configuration problems for main to log at
// startup. They are heuristics: a deployment can be correct and still trip
// one, which is why they warn instead of failing Load.
func (c *Config) Warnings() []string {
	var out []string
	// Every URL the registry hands out (public 302 targets, changelog and
	// screenshot links, signed premium URLs) is CDN_BASE_URL + "/" + object
	// path, and signed URLs are only ever verified by this registry's own
	// /cdn handler. A base without the /cdn suffix usually means those URLs
	// land on the bucket or the load balancer's default backend instead.
	// A CDN host that rewrites onto /cdn is legitimate; it opts out with
	// CDN_BASE_URL_SUFFIX_CHECK=false and relies on the live CDN_SELF_CHECK.
	if c.CDNBaseURLSuffixCheck && !strings.HasSuffix(c.CDNBaseURL, "/cdn") {
		out = append(out, fmt.Sprintf("CDN_BASE_URL=%q does not end with /cdn: artifact, changelog and signed premium URLs "+
			"must resolve to this registry's /cdn handler (signatures are verified there; a CDN may cache in front of it). "+
			"Set CDN_BASE_URL_SUFFIX_CHECK=false if the base is a CDN host that forwards to /cdn", c.CDNBaseURL))
	}
	return out
}

func (c *Config) GitHubOAuthEnabled() bool {
	return c.GitHubOAuthClientID != "" && c.GitHubOAuthClientSecret != "" && c.GitHubOAuthOrg != ""
}

func (c *Config) AdminLoginConfigured() bool {
	return c.AdminLoginEnabled && c.AdminPasswordHash != ""
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// The getEnv*E helpers below deliberately return an error for a value that is
// present but unparseable, rather than standing in the default. A default is
// the right answer for an UNSET variable; for a misspelt one it silently
// contradicts what the operator asked for. That was fail-open on an
// authentication control: ADMIN_LOGIN_ENABLED="flase" left password login
// ENABLED, and TRUSTED_PROXY_HOPS="one" became 0, which stops isHTTPS trusting
// X-Forwarded-Proto and drops Secure from the session cookie behind a
// TLS-terminating ingress.

func getEnvBoolE(key string, def bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %q is not a boolean", key, v)
	}
	return b, nil
}

func getEnvIntE(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not an integer", key, v)
	}
	return n, nil
}

func getEnvDurationE(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a duration (e.g. 30s, 5m)", key, v)
	}
	return d, nil
}
