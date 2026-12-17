[简体中文](README.md) | English
# sniplink

A high-concurrency URL shortener service written in Go.

[![Go Version](https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go)](https://go.dev)
[![Framework](https://img.shields.io/badge/Framework-Gin-008080?style=flat-square)](https://github.com/gin-gonic/gin)
[![ORM](https://img.shields.io/badge/ORM-GORM-1B9AAA?style=flat-square)](https://gorm.io)
[![Database](https://img.shields.io/badge/Database-MySQL-4479A1?style=flat-square&logo=mysql&logoColor=white)](https://www.mysql.com)
[![Cache](https://img.shields.io/badge/Cache-Redis-DC382D?style=flat-square&logo=redis&logoColor=white)](https://redis.io)
[![Deploy](https://img.shields.io/badge/Deploy-Docker-2496ED?style=flat-square&logo=docker&logoColor=white)](https://www.docker.com)

![首页](ui/index.png)

![短链生成](ui/links.png)

## Features

- **Short code generation**: Redis `INCR` for ID issuance + Sqids obfuscated encoding (alphabet randomly shuffled at every startup — codes are unpredictable and unenumerable), with a DB unique index as a safety net — inherently collision-free.
- **Redirect caching**: Cache-Aside pattern with null-value caching to prevent cache penetration.
- **Visit statistics**: In-memory aggregation with scheduled batch flush to the DB — avoids database writes on every redirect, keeping the main path fast.
- **Engineering quality**: Graceful shutdown, health checks, dynamic rate limiting, fully config-driven.
- **Deployment**: Multi-stage Docker build, minimal image size, out-of-the-box.
- **Multi-tenancy & Authentication**: Stateless user authentication implemented with JWT, combined with Bcrypt password salting and hashing to ensure user account security.
- **Full account lifecycle**: Email-code sign-up, sign-in by username *or* email, forgot-password (email-code reset), and change-password while signed in. After a password change every previously issued token is revoked immediately (revocation instant stored in Redis, compared against the JWT `iat` — the middleware still only verifies signatures, no DB hit).
- **Data Isolation**: Introduced a UserID foreign key index and strictly validated resource ownership to completely eliminate horizontal privilege escalation (IDOR) vulnerabilities.
- **Link Enable/Disable**: Disable or re-enable short links at any time — disabled links stop redirecting instantly and can be restored later; cache is invalidated in both directions, so there is no "still redirects after disable" window.
- **Guest Temporary Links**: Create 24-hour short links without an account (`/guest.html`), protected by per-IP rate limiting plus a configurable daily quota, auto-expiring on time.
- **Bundled Frontend**: A cool-toned Swiss-minimal UI with five pages (sign-in & sign-up / reset password / console / link library / guest creation), featuring search & filters, enable/disable management, quick copy, and keyboard shortcuts.
- **Standardized Error Handling**: A global Error Mapper that converges underlying business sentinel errors into standard HTTP status codes and structured error responses.

## Key Design Decisions

| Challenge | Solution |
| :--- | :--- |
| **Short code generation** | Redis `INCR` ID generator + Sqids obfuscated encoding (alphabet randomly shuffled at startup), no collision-retry pressure and unenumerable |
| **Cache penetration** | Null-value caching (60s TTL) + DB unique index as a fallback |
| **Redirect status code** | **302** temporary redirect for accurate click statistics; switch to 301 if you want maximum performance |
| **Visit statistics** | In-memory channel-based batch aggregation, flushed to MySQL periodically, avoiding row-lock contention |
| **Route conflicts** | Short links handled by Gin's `NoRoute` fallback; APIs explicitly registered under `/api/v1`, completely avoiding wildcard vs. static route conflicts |
| **Link enable/disable** | `enabled` field + bidirectional cache invalidation: disabling deletes the hot cache (redirect 404s instantly), enabling deletes the null-value marker (instant recovery) — no stale window |
| **Guest anti-abuse** | Three rate-limiting layers: group-level global token bucket → per-IP token bucket (burst control) → per-IP daily quota (atomic Redis counter, default 5/day, configurable) |
| **Sign-in channels** | A single `username = ? OR LOWER(email) = ?` query serves both username and email sign-in; that is why usernames **may not contain `@`** — otherwise user A's username could collide with user B's email and sign the wrong account in |
| **Email verification codes** | Keys are separated per purpose (register / reset), so a sign-up code can never be replayed to reset a password; `GetDel` makes each code single-use (a wrong guess burns it too), `SetNX` claims the 60s cooldown key, and one email is capped at 10 codes/day (shared by both purposes) |
| **Token revocation** | Changing the password writes `sniplink:auth:revoked:<uid>` (the revocation instant), compared against the JWT `iat` with **strictly-less-than** semantics; the check fails open, so a Redis outage degrades to "no revocation check" rather than 401-ing the whole site |

## Architecture

```text
Client ──> Gin ──> Service ──┬─> Redis (short code → long URL cache + ID generator + codes/revocation)
                             ├─> MySQL (persistence)
                             └─> SMTP  (email verification codes, optional: disabled = codes unavailable only)
```

## Project Structure

```text
sniplink/
├── cmd/server/             # Entry point, dependency injection & lifecycle management
├── configs/                # Config file templates (config.example.yaml)
├── docs/                   # API design document (fields, status codes, error semantics)
├── internal/               # Internal business logic (no external imports allowed)
│   ├── cache/              # Redis wrappers: link cache, guest quota, email codes, token revocation
│   ├── config/             # Viper config loading & parsing
│   ├── handler/            # HTTP controllers (Gin) & global error mapping
│   ├── idgen/              # Redis-based distributed ID generator
│   ├── mail/               # SMTP delivery (code email templates); nil impl when unconfigured
│   ├── middleware/         # Rate limiting, JWT auth (incl. revocation check), etc.
│   ├── model/              # GORM database models (User, Link)
│   ├── repository/         # MySQL data access layer (DAO)
│   ├── router/             # Route registration & wiring (public & protected routes)
│   ├── service/            # Core business logic & sentinel errors
│   ├── shortcode/          # Sqids obfuscated codec (alphabet shuffled at startup)
│   └── utils/              # Utilities (JWT generation, Bcrypt hashing)
├── scripts/                # Setup, migration & deployment scripts (setup_go_env.sh, migrate.sql, install_docker.sh, setup_systemd.sh)
├── test/                   # Project tests
│   ├── benchmark/          # Benchmark scripts & reports
│   └── cloudflare-tunnel/  # Public network mapping tests
├── web/                    # Frontend static assets (sign-in & sign-up / reset password / console / link library / guest creation)
├── docker-compose.yml      # Local dev middleware orchestration (MySQL/Redis)
└── Makefile                # Automated build & run scripts
```

## Quick Start

### 1. Dev Environment Setup (Ubuntu)

On a fresh Ubuntu machine, bootstrap the Go environment, domestic (China) proxies, and build tools in one shot:

```bash
bash scripts/setup_go_env.sh
```

### 2. Start Dependencies & Run the Service

**Deployment prerequisites — both `.env` and `configs/config.yaml` are required; neither is optional.**

```bash
cp .env.example .env                                 # fill in MYSQL_PASSWORD, JWT_SECRET, SMTP_PASSWORD
cp configs/config.example.yaml configs/config.yaml   # fill in the DB password inside the DSN, SMTP account, etc.
```

| File | Purpose | Consumed by |
| :--- | :--- | :--- |
| `.env` | Secrets: `MYSQL_PASSWORD`, `JWT_SECRET`, `SMTP_PASSWORD` (never commit to the repo) | `docker-compose.yml` reads it via `env_file` and composes `MYSQL_DSN` / `SNIPLINK_JWT_SECRET` / `SMTP_PASSWORD`; `make run` also loads it before starting |
| `configs/config.yaml` | Main config: listen address, rate limits, default TTL, SMTP, logging | Hard-required by Viper at startup — **the process exits if it is missing**; `COPY configs` bakes it into the Docker image, and sensitive values are overridden by environment variables at runtime |

> **SMTP is optional**: when `host` / `username` / `password` under the `smtp` section is missing, startup logs `email verification is disabled`. Link creation and redirects keep working; only the two code-sending endpoints return `503 email service not configured`. `password` means the "client credential / app password" generated in your mailbox console — **not** the mailbox login password.
>
> **Upgrading an existing database**: the `ALTER` statements that add `email`, `email_verified_at` and the unique index to `user` are left **commented out** in `scripts/migrate.sql` (MySQL has no `ADD COLUMN IF NOT EXISTS`, so replaying them would fail on duplicate columns). An old database must run them once manually, otherwise any query touching `email` fails with `1054 Unknown column`.

```make
make docker-up  # start MySQL and Redis containers
make migrate    # initialize/upgrade the schema (replays scripts/migrate.sql, idempotent)
make run        # start the sniplink service (requires go run)
```

*Note: GORM `AutoMigrate` is NOT used — `scripts/migrate.sql` is the single source of truth for the schema. Run `make migrate` on a fresh database to create tables; future `ALTER`s and seed data will also be appended to that file, and `make migrate` is safe to replay (`IF NOT EXISTS` / `INSERT IGNORE` guarantee idempotency).*

### 3. Public Access (via Cloudflare Tunnel — free, for development-stage testing)

This project can expose your local service to the public internet through Cloudflare Tunnel (intranet penetration), giving you a real HTTPS domain without purchasing a cloud server or a public IP.

**3.1 Install cloudflared (via APT source)**

Installing from the official APT source is recommended so it auto-updates with the system and comes with signature verification (more secure):

```bash
# Add the Cloudflare official GPG signing key
sudo mkdir -p --mode=0755 /usr/share/keyrings
curl -fsSL https://pkg.cloudflare.com/cloudflare-public-v2.gpg | sudo tee /usr/share/keyrings/cloudflare-public-v2.gpg >/dev/null
# Add the APT repository
echo 'deb [signed-by=/usr/share/keyrings/cloudflare-public-v2.gpg] https://pkg.cloudflare.com/cloudflared any main' | sudo tee /etc/apt/sources.list.d/cloudflared.list
# Update and install
sudo apt-get update && sudo apt-get install -y cloudflared
```

**3.2 Start the Tunnel**

Make sure your sniplink service (`make run`) is listening on port `8080`, then open a new terminal window and run:

```
cloudflared tunnel --url http://localhost:8080
```

**3.3 Get the Public Address**

The terminal will print a `trycloudflare.com` address, for example:

```
Your quick Tunnel has been created! Visit it at (it may take some time to be reachable):
https://petite-arnold-novel-mem.trycloudflare.com
```

**Just open that address in your browser and experience your short-link service on the public internet!**

*Note: Because the demo uses Cloudflare's temporary tunnel, the domain is long, so the generated short links aren't exactly 'short' in total length. In production, simply bind the service to a very short custom domain (e.g., a.cn) to get truly short links.*
*The short link is even longer than the original one — a bit of dark humor, 😄. Just buy a short domain and bind it: the generated short link becomes 'short-domain/custom-code' — take Bilibili's bt2.tv as a reference.*

> **Notes**:
>
> 1. **Temporary tunnel**: `trycloudflare` provides a temporary test domain — it changes every time the `cloudflared` command-line process is restarted.
> 2. **Keep it online**: As soon as your local machine shuts down or the `cloudflared` terminal is closed, the public link dies immediately.
> 3. **Dynamic domain adaptation**: Since the public domain changes, the frontend (`web/index.html`) builds short-link URLs dynamically with `window.location.origin`, and the backend API uses relative paths — adapting to public deployment seamlessly **without changing any code**.
> 4. **Real IP retrieval**: Thanks to Gin's default trust of local proxies (`TrustedProxies`), when requests are forwarded by local `cloudflared`, Gin automatically extracts the user's real public IP from the `CF-Connecting-IP` or `X-Forwarded-For` HTTP headers. This means future IP-based anti-abuse rate limiting can pinpoint real users precisely.

### 4. Test the API (Locally)

**4.1. Send a Sign-up Verification Code**

Registration requires email verification first. Codes are valid for 10 minutes and are **single-use** (a wrong guess burns the code). One email gets a 60-second cooldown and at most 10 codes per day (shared between sign-up and password reset).

```bash
curl -X POST http://localhost:8080/api/v1/auth/email/code \
  -H "Content-Type: application/json" \
  -d '{"email": "you@example.com"}'
# Response: 200 {"message": "verification code sent"}
```

*An already-registered email returns `409 email already exists` (saving one email); without SMTP it returns `503 email service not configured`.*

**4.2. User Registration (username + email + code)**

```bash
curl -X POST http://localhost:8080/api/v1/register \
  -H "Content-Type: application/json" \
  -d '{"username": "admin", "password": "123456", "email": "you@example.com", "code": "482913"}'
# Response: 201 {"message": "user created successfully"}
```

*Constraints: usernames are 3–20 chars and **may not contain `@`** (sign-in looks the account up by username or email — allowing `@` would let A's username collide with B's email); passwords are 6–72 chars (72 is bcrypt's hard limit, anything longer is silently dropped, hence rejected up front); emails are globally unique and normalized (trim + lowercase) in code before comparison and storage, never relying on DB collation.*

**4.3. User Login & Get Token (username or email)**

```bash
curl -X POST http://localhost:8080/api/v1/login \
  -H "Content-Type: application/json" \
  -d '{"identifier": "admin", "password": "123456"}'
# Sign in with email: {"identifier": "you@example.com", "password": "123456"}
# Legacy frontend:    {"username": "admin", "password": "123456"}
# Response: {"message": "login successful", "token": "eyJhbG...", "username": "admin"}
```

*`identifier` wins; when absent the request falls back to `username`. The returned `username` is the account's **real username** — when signing in by email the frontend should display it instead of the typed email.*

**4.4. Create a Short Link with Token (Protected Route)**
```bash
curl -X POST http://localhost:8080/api/v1/links \
  -H "Authorization: Bearer <Your-Token>" \
  -H "Content-Type: application/json" \
  -d '{"url": "https://go.dev"}'
```

**4.5. Enable/Disable a Short Link (Protected Route)**
```bash
curl -X PATCH http://localhost:8080/api/v1/links/<code>/enabled \
  -H "Authorization: Bearer <Your-Token>" \
  -H "Content-Type: application/json" \
  -d '{"enabled": false}'
```
*Disabled links return 404 on redirect immediately; set it back to `true` to restore at any time.*

**4.6. Delete a Short Link (Protected Route)**

```bash
curl -X DELETE http://localhost:8080/api/v1/links/<code> \
  -H "Authorization: Bearer <Your-Token>"
# Response: 204 No Content (403 if not yours, 404 if the code does not exist)
```

**4.7. List Query & Aggregate Overview (Server-side Pagination)**

```bash
# Paged list: status=all|active|disabled|expired; search matches code/target URL; sort=newest|clicks
curl "http://localhost:8080/api/v1/links/my_links?status=active&search=go&sort=clicks&page=1&page_size=10" \
-H "Authorization: Bearer <Your-Token>"

# Aggregate overview: tab counts + total clicks + TOP3 most popular
curl http://localhost:8080/api/v1/links/overview -H "Authorization: Bearer <Your-Token>"
```

*Details: filtering, search, sorting and pagination are all done at the database layer. `my_links` returns `{links, counts, total, page, page_size, total_pages}`; `counts` holds the tab counters (`all/active/disabled/expired` — same semantics as the frontend tabs; expired may overlap with disabled); the overview endpoint additionally returns `clicks` and `top`. `page_size` is capped at 100.*

**4.8. Create a Guest Temporary Link (No Login, No Token)**
```bash
curl -X POST http://localhost:8080/api/v1/links/guest \
  -H "Content-Type: application/json" \
  -d '{"url": "https://go.dev"}'
```
*Details: fixed 24-hour validity, random code, owned by `user_id=0` (never appears in any user's `my_links`), auto-expiring. Anti-abuse: per-IP rate limiting (3/min) + per-IP daily quota (default 5, tunable via `sniplink.guest_daily_limit` in `configs/config.yaml`). Page entry: `/guest.html`.*

**4.9. Forgot Password (email code reset, no login required)**

```bash
# Step 1: request a code for a registered email. Unregistered emails return 400 "email not registered" —
# without that check, any address could trigger a send and the endpoint becomes a free mail relay
curl -X POST http://localhost:8080/api/v1/auth/password/code \
-H "Content-Type: application/json" \
-d '{"email": "you@example.com"}'

# Step 2: reset with the code. On success every existing token of that user is revoked — sign in again
curl -X POST http://localhost:8080/api/v1/auth/password/reset \
-H "Content-Type: application/json" \
-d '{"email": "you@example.com", "code": "482913", "new_password": "new123456"}'
# Response: 200 {"message": "password reset, please sign in with your new password"}
```

**4.10. Change Password While Signed In (Protected Route)**

```bash
curl -X PUT http://localhost:8080/api/v1/auth/password \
-H "Authorization: Bearer <Your-Token>" \
-H "Content-Type: application/json" \
-d '{"old_password": "123456", "new_password": "new123456"}'
# Response: 200 {"message": "password changed, please sign in again"}
```

*A wrong current password returns **400**, not 401: the frontend treats 401 on protected endpoints as an expired session and clears credentials, while the user merely mistyped. After a successful change every token — including the current one — is invalidated, so sign in again.*

**4.11. Test Redirect (Browser or curl):**
Visit http://localhost:8080/golang, it will return 302 Found and redirect to https://go.dev.

**4.12. API Test Screenshots**

![Short link creation & conflict detection](https://foruda.gitee.com/images/1792778841888796397/e7516498_7824773.png "image-20261023150610260.png")
![Short link redirect test](https://foruda.gitee.com/images/1792778876749411559/3d67d0a6_7824773.png "image-20261023150726460.png")

## API Reference

| Method | Path | Auth | Description |
| :--- | :--- | :--- | :--- |
| POST | `/api/v1/auth/email/code` | Public | Send a sign-up verification code (3 req/min per IP) |
| POST | `/api/v1/register` | Public | Register: username + email + code |
| POST | `/api/v1/login` | Public | Sign in and get a JWT; `identifier` accepts username or email |
| POST | `/api/v1/auth/password/code` | Public | Send a password-reset code (email must be registered) |
| POST | `/api/v1/auth/password/reset` | Public | Reset the password with a code; all old tokens revoked |
| PUT | `/api/v1/auth/password` | Required | Change password (verifies the current one); all old tokens revoked |
| POST | `/api/v1/links` | Required | Create a link (custom code and TTL supported) |
| GET | `/api/v1/links/:code` | Required | Get link details |
| PATCH | `/api/v1/links/:code/enabled` | Required | Enable / disable a link |
| DELETE | `/api/v1/links/:code` | Required | Delete a link (204) |
| GET | `/api/v1/links/my_links` | Required | Paged list (filter / search / sort) |
| GET | `/api/v1/links/overview` | Required | Aggregate overview (tab counts, total clicks, TOP3) |
| POST | `/api/v1/links/guest` | Public | Guest 24h link (3 req/min per IP + daily quota) |
| GET | `/:code` | Public | Redirect (302), served by the `NoRoute` fallback |
| GET | `/healthz` | Public | Health check |

> Fields, status codes and error semantics are documented in [`docs/接口设计文档.md`](docs/接口设计文档.md) (Chinese).

## Configuration

This project uses **Viper** for configuration management:

1. `configs/config.yaml` file configuration (local development)
2. **Environment variable overrides** (production deployment)

In production, configuration can be dynamically overridden by injecting environment variables (e.g., `MYSQL_DSN`, `REDIS_ADDR`), enabling image reuse and isolating sensitive information.

Common tunables (under the `sniplink:` section of `configs/config.yaml`, all overridable via environment variables):

| Parameter | Description | Default |
| :--- | :--- | :--- |
| `addr` | HTTP listen address | `:8080` |
| `jwt_expiration_time` | Login token lifetime (unrelated to link TTL) | `30m` |
| `link_default_ttl` | Default validity when creating a link without specifying one | `720h` (30 days) |
| `rate_limit_rps` / `rate_limit_burst` | Global rate limit for the API route group | 800 / 1600 |
| `guest_daily_limit` | Max guest-created links per IP per day (falls back to built-in 5 when ≤0) | 5 |

Email verification settings live under the `smtp:` section (also overridable via environment variables, e.g. `SMTP_PASSWORD`):

| Parameter | Description | Default |
| :--- | :--- | :--- |
| `host` / `port` | SMTP server; encryption is chosen by port convention: **465 = implicit TLS**, any other port uses STARTTLS (port 25 is widely blocked in China — don't use it) | — / 465 |
| `username` / `password` | Auth account (also the sender) and client credential; inject `password` via `SMTP_PASSWORD` in production | — / empty |
| `from_name` | Display name in the recipient's inbox | `Sniplink` |
| `timeout` | Per-delivery timeout so a stuck SMTP server can't stall the request | `30s` |
| `code_ttl` | Code validity, also drives the "valid for X minutes" wording in the email body | `10m` |
| `cooldown` | Minimum interval between two code requests for the same email | `60s` |
| `daily_limit` | Max codes per email per day (shared by sign-up and reset) | 10 |

> Missing or ≤0 values in the `smtp` section fall back to built-in defaults (10m / 60s / 10). The section **must not be deleted**: Viper's environment override only applies to keys that already exist in the YAML — removing the section silently disables `SMTP_PASSWORD` injection.

> Note: the short-code obfuscation alphabet is deliberately *not* configurable — it is re-shuffled from the Base62 charset on every startup (see `internal/shortcode/codec.go`), so codes are unpredictable and unenumerable, with no "leaked key" attack surface.


## Performance Benchmark

To validate throughput and stability under high concurrency, this project was stress-tested with `wrk` across multiple dimensions, including bottleneck analysis at different concurrency levels.

### Development & Benchmark Environment

To ensure the data is authentic and reproducible, all benchmarks ran in a local WSL2 virtualized environment:

| Component | Config / Version |
| :--- | :--- |
| **CPU** | Intel(R) Core(TM) i5-8300H CPU @ 2.30GHz (WSL2 allocated 4 cores) |
| **Memory** | 7.8 GiB (WSL2 allocated) |
| **OS** | Ubuntu 24.04.5 LTS |
| **Linux kernel** | 6.18.33.2-microsoft-standard-WSL2 |
| **Go version** | go1.22.2 linux/amd64 |
| **Docker** | Docker version 29.8.2 |
| **MySQL** | MySQL 8.0.46 (Docker deployment) |
| **Redis** | Redis server v=7.4.11 (Docker deployment) |
| **Benchmark tool** | wrk debian/4.1.0-4build2 (epoll) |

> **Note**: Due to WSL2 virtualization network forwarding overhead (requests traverse the Windows host's Hyper-V virtual switch) and the test machine being allocated only 4 CPU cores, the metrics (QPS and P99 latency) are expected to improve significantly on a real physical Linux cloud server (e.g., 8 cores / 16 GB).

### Test Scenarios & Commands

- **Test endpoint**: short-link redirect (cache-hit scenario) -> `GET http://localhost:8080/golang`
- **Benchmark command**: `wrk -t4 -c<concurrency> -d10s --latency http://localhost:8080/golang`
- **Parameters**: 4 benchmark threads, 10-second duration, latency statistics enabled.

### Results

By varying the number of concurrent connections (`-c`), the throughput curve is as follows:

| Connections | Peak QPS (Req/Sec) | Avg Latency | P99 Latency (Tail) | System state & bottleneck |
| :---: | :---: | :---: | :---: | :--- |
| **100** | 9,260 | 11.51 ms | 42.77 ms | **Excellent** — the system handles it with ease. |
| **200** | **9,811** | 20.99 ms | 61.23 ms | **Peak throughput** — QPS approaches the 10k mark. |
| **400** | 9,595 | 42.47 ms | 122.17 ms | Slight QPS dip, P99 exceeds 100 ms, CPU starts straining. |
| **800** | 9,699 | 84.73 ms | 257.76 ms | Throughput stays strong, but tail latency rises noticeably — requests begin to queue. |
| **1600** | 9,425 | 173.23 ms | 528.21 ms | Hits the hardware physical limit, P99 exceeds 500 ms, a few Socket Timeouts occur. |

> **Note**: See the `sniplink/test/benchmark` directory for test details and screenshots.


## Project Links

- **GitHub**: [https://github.com/SuperApeA/sniplink](https://github.com/SuperApeA/sniplink)
- **Gitee**: [https://gitee.com/SupermusicA/sniplink](https://gitee.com/SupermusicA/sniplink)

## Author

- **GitHub**: [@SuperApeA](https://github.com/SuperApeA)
- **Gitee**: [@SupermusicA](https://gitee.com/SupermusicA)

Feel free to open an Issue. If this project helps you, please give it a ⭐️ Star!