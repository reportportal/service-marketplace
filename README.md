# ReportPortal Plugin Marketplace

## Overview

HTTP registry for ReportPortal plugin catalogue, publish, lifecycle, licensing, and operator console. Implements [OpenAPI v1](docs/openapi/service-marketplace-v1.yaml).

## Quick start (local)

Requires [Go 1.27.5+](https://go.dev/dl/) on your `PATH`.

Production requires strong `JWT_SECRET` and `STORAGE_SIGNING_SECRET` (≥32 chars). Set `TRUSTED_PROXY_HOPS` only when behind a trusted reverse proxy.

After start:

- Health: `GET http://localhost:8080/health`, `GET http://localhost:8080/ready`
- Operator UI: <http://localhost:8080/operator/>
- API: `/api/v1/...`

### Linux / macOS

```bash
export ALLOW_INSECURE_DEFAULTS=true   # local/dev only — never in production
export ADMIN_PASSWORD_HASH='$2a$10$...'
export JWT_SECRET='local-dev-jwt-secret-at-least-32-chars!!'
export STORAGE_SIGNING_SECRET='local-dev-signing-secret-32chars!'
# Or omit the two secrets above when ALLOW_INSECURE_DEFAULTS=true

export STORAGE_TYPE=local
export STORAGE_LOCAL_ROOT=./data
export CDN_BASE_URL=http://localhost:8080/cdn

go run ./cmd/marketplace
```

### Windows (PowerShell)

From the repository root (`service-marketplace`):

```powershell
$env:ALLOW_INSECURE_DEFAULTS = "true"   # local/dev only — never in production
$env:STORAGE_TYPE = "local"
$env:STORAGE_LOCAL_ROOT = ".\data"
$env:CDN_BASE_URL = "http://localhost:8080/cdn"
$env:HTTP_ADDR = ":8080"

# Optional when ALLOW_INSECURE_DEFAULTS=true — otherwise set strong secrets (≥32 chars):
# $env:JWT_SECRET = "local-dev-jwt-secret-at-least-32-chars!!"
# $env:STORAGE_SIGNING_SECRET = "local-dev-signing-secret-32chars!"

# Optional admin login (bcrypt hash). Generate one, then set:
#   go run golang.org/x/crypto/bcrypt@latest
# $env:ADMIN_LOGIN_ENABLED = "true"
# $env:ADMIN_USERNAME = "admin"
# $env:ADMIN_PASSWORD_HASH = '$2a$10$...'

go run .\cmd\marketplace
```

Stop with `Ctrl+C`. Data is written under `.\data`.

Verify in another PowerShell window:

```powershell
curl.exe -s http://localhost:8080/health
curl.exe -s http://localhost:8080/api/v1/plugins
curl.exe -s http://localhost:8080/api/v1/auth/config
```

## Configuration

Env configuration for GCS, Cloud CDN, and auth (description and example for each variable this process reads, and a separate retired env vars section): [docs/env-configuration.md](docs/env-configuration.md).

| Variable | Description |
| ---------- | ------------- |
| `STORAGE_TYPE` | `local` or `gcs` |
| `STORAGE_LOCAL_ROOT` | Local filesystem root (default `./data`) |
| `STORAGE_SIGNING_SECRET` | HMAC secret for local signed URLs |
| `GCS_BUCKET` / `GCS_PRIVATE_BUCKET` | GCS buckets |
| `CDN_BASE_URL` | Base of every artifact, changelog and screenshot URL the registry hands out (default `http://localhost:8080/cdn`). Must resolve to this registry's `/cdn` handler, normally `https://<host>/cdn`: signatures on premium (signed) URLs are verified there, and a bucket behind the load balancer answers 403. A CDN may cache in front of `/cdn`. A startup warning fires when it does not end with `/cdn` |
| `CDN_BASE_URL_SUFFIX_CHECK` | `false` silences the `/cdn` suffix warning, for a CDN host that forwards to `/cdn` (default `true`) |
| `CDN_SELF_CHECK` | Background check that `CDN_BASE_URL` reaches this registry's `/cdn` handler: retried after startup, then repeated every 10 minutes. See [CDN self-check](#cdn-self-check). Set `false` when the registry cannot reach its own public host (default `true`) |
| `CDN_URL_MAP` | GCP URL map name for invalidation |
| `ADMIN_LOGIN_ENABLED` | Enable admin form login |
| `ADMIN_USERNAME` / `ADMIN_PASSWORD_HASH` | Bcrypt admin credentials |
| `JWT_SECRET` / `JWT_ISSUER` / `JWT_TTL_SECONDS` | Operator session JWT (≥32 chars; required unless `ALLOW_INSECURE_DEFAULTS`) |
| `STORAGE_SIGNING_SECRET` | HMAC for signed CDN URLs (≥32 chars; required unless insecure defaults) |
| `ALLOW_INSECURE_DEFAULTS` | `true` only for local/dev — enables weak default secrets |
| `TRUSTED_PROXY_HOPS` | Number of `X-Forwarded-For` entries the trusted proxies in front of the registry append; 0 (default) ignores the header. Keys the admin login rate limit and decides whether `X-Forwarded-Proto` marks cookies `Secure`. Behind a proxy, 0 makes all clients share the proxy address, so 5 wrong passwords from anyone lock the admin out for 15 minutes; a value above the real count lets clients pick their own key. Check a captured header: some load balancers append two entries |
| `GITHUB_OAUTH_*` | GitHub OAuth for operator login |
| `PUBLISH_OIDC_AUDIENCE` | Required when the OIDC allow-list is non-empty, and when GitLab OIDC is enabled |
| `PUBLISH_OIDC_ALLOWED_SOURCES` | JSON map `source→pluginId`. GitHub uses `owner/repo`; GitLab uses `project_path` (for example `EPM-RPP/plugin-auth-saml` → `plugin-auth-saml`) |
| `PUBLISH_OIDC_GITLAB_ISSUER` | GitLab origin, for example `https://git.example.com`. Empty disables GitLab; GitHub Actions keeps working |
| `PUBLISH_OIDC_GITLAB_JWKS_URL` | Optional. Defaults to `<issuer>/oauth/discovery/keys` |
| `PUBLISH_OIDC_GITLAB_JWKS` | Optional. GitLab's public key set as JSON, for a registry that cannot reach the GitLab host. Replaces the fetch; refresh it when GitLab rotates keys |
| `GA4_MEASUREMENT_ID` / `GA4_API_SECRET` | Analytics (optional) |
| `GCP_PROJECT` | GCP project for Cloud CDN invalidation |
| `HTTP_ADDR` | Listen address (default `:8080`) |
| `ORPHAN_CLEANUP_INTERVAL` | Orphan artifact cleanup interval |

### CDN self-check

The registry signs a unique probe URL under `CDN_BASE_URL` (the same way it signs premium artifact URLs) and requests it. Only this registry's `/cdn` handler, holding the same `STORAGE_SIGNING_SECRET`, answers it correctly. Redirects are not followed, so a 3xx counts as a wrong answer. Network errors, 5xx responses and the registry's own JSON 404 (an older replica during a rolling update) are inconclusive. Three wrong answers without a correct one in between mark the deployment misconfigured.

`GET /ready` reports the result under `checks.cdn`:

| `checks.cdn.status` | Meaning |
| ---------- | ------------- |
| `pending` | No conclusive answer yet (startup retries with backoff for up to 15 minutes) |
| `ok` | `CDN_BASE_URL` reaches this registry's `/cdn` handler |
| `misconfigured` | Something else answers; `reason` names the URL, status, `Server` and `Location` headers. Top-level `status` becomes `degraded` |
| `unverified` | Startup gave up without a conclusive answer; re-checked every 10 minutes |
| `disabled` | `CDN_SELF_CHECK=false` |

The status code of `/ready` stays 200 in every case. A misconfiguration surfaces only as the `ERROR cdn self-check: ...` log line (state changes are logged as they happen, including `RECOVERED`) and in the body of a manual `curl -s https://<host>/ready`.

## Layout

```txt
cmd/marketplace/          Entrypoint
internal/config/          Environment config
internal/domain/          Index, plugin, manifest, license types
internal/storage/         ObjectStore (local + GCS)
internal/cdn/             CDN invalidation
internal/auth/            Session JWT, admin, GitHub OAuth, publish OIDC
internal/catalogue/       Public read API
internal/publish/         Jar ingest & index commit
internal/lifecycle/       Block, remove, tier, advisory, orphan cleanup
internal/license/         authorized_keys.json entitlements
internal/analytics/       GA4 events
internal/httpapi/         Chi router & handlers
web/operator/             Operator console (static)
actions/marketplace-publish-action/  GitHub Action for CI publish
```

## Docker

```bash
docker build -t service-marketplace .
docker run -p 8080:8080 -e ADMIN_PASSWORD_HASH='...' -e JWT_SECRET='...' -v mp-data:/data service-marketplace
```

## Tests

```bash
go test ./...
```

## GitHub Oauth App

GitHub login for the Operator UI is enabled when these three env vars are set: `GITHUB_OAUTH_CLIENT_ID`, `GITHUB_OAUTH_CLIENT_SECRET`, and `GITHUB_OAUTH_ORG`.

### 1. Create a GitHub OAuth App

1. GitHub → **Settings** → **Developer settings** → **OAuth Apps** → **New OAuth App**
2. Set:
   - **Homepage URL:** `http://localhost:8080/operator/`
   - **Authorization callback URL:** `http://localhost:8080/api/v1/auth/github/callback`
3. Create the app and generate a **Client secret**.

For non-local hosts, use your real base URL in both fields (and in `GITHUB_OAUTH_REDIRECT_URL`).

### 2. Set env vars and start

PowerShell example:

```powershell
$env:ALLOW_INSECURE_DEFAULTS = "true"
$env:STORAGE_TYPE = "local"
$env:STORAGE_LOCAL_ROOT = ".\data"
$env:CDN_BASE_URL = "http://localhost:8080/cdn"

$env:GITHUB_OAUTH_CLIENT_ID = "<from OAuth App>"
$env:GITHUB_OAUTH_CLIENT_SECRET = "<from OAuth App>"
$env:GITHUB_OAUTH_ORG = "reportportal"   # org the user must belong to
# restrict to a team (slug)
$env:GITHUB_OAUTH_ALLOWED_TEAM = "marketplace-admins"
# Optional override (defaults to localhost callback above)
# $env:GITHUB_OAUTH_REDIRECT_URL = "http://localhost:8080/api/v1/auth/github/callback"

go run .\cmd\marketplace
```

### 3. Verify config

```powershell
curl.exe -s http://localhost:8080/api/v1/auth/config
```

You should see `"githubEnabled": true`.

## API

See [docs/openapi/service-marketplace-v1.yaml](docs/openapi/service-marketplace-v1.yaml) and [docs/schemas/marketplace-manifest.schema.json](docs/schemas/marketplace-manifest.schema.json).

## License

Apache 2.0
