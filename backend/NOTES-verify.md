# Verify-at-implementation notes

SPEC items marked "verify at implementation" are checked against the real library or service and recorded here
(decision D4). One entry per item, newest status wins. Status is `open` until someone checks it, then `verified`.

Entry format:
```
### <short title>                         status: open | verified (YYYY-MM-DD, task)
- SPEC: §<n>
- Library / version: <module or tool> <version>
- Checked: <what was looked at: go doc, module source, registry, a test>
- Finding: <what is true>
- Consequence: <what the code or SPEC does because of it>
```

## M0

### Go version and golang image tags                status: verified (2026-11-27, T1)
- SPEC: §12.2, §11.13
- Library / version: Go 1.27.4; Docker Hub `library/golang`
- Checked: `https://go.dev/dl/?mode=json` (stable: go1.27.4, go1.26.11); local `go version` = go1.27.4 darwin/arm64;
  Docker Hub tags `golang:1.27.4`, `1.27.4-bookworm`, `1.27.4-trixie`, `1.27.4-alpine` all exist (HTTP 200).
- Finding: Go 1.27.4 is the current stable release and has everything §12.2 needs (≥ 1.24 `omitzero`, `crypto/hkdf`;
  ≥ 1.25 `http.CrossOriginProtection`).
- Consequence: `go.mod` has `go 1.27` and `toolchain go1.27.4`. The Dockerfile and CI pin `golang:1.27.4-<variant>`
  (variant is T8's choice).

### Distroless base image tag                       status: verified (2026-11-27, T1)
- SPEC: §11.13
- Library / version: `gcr.io/distroless/static-debian12`, `gcr.io/distroless/static-debian13`
- Checked: the gcr.io registry tag lists.
- Finding: both `static-debian12:nonroot` and `static-debian13:nonroot` exist.
- Consequence: §11.13's `static-debian12:nonroot` is valid as written; moving to `static-debian13` is optional and
  would be a SPEC change. Pin by digest in the Dockerfile if reproducibility is wanted (T8).

### staticcheck support for Go 1.27                status: verified (2026-11-27, T1)
- SPEC: §12.2 (lint), D2
- Library / version: `honnef.co/go/tools` v0.8.2 (staticcheck 2026.2.2, released 2026-10-12, the latest on the proxy)
- Checked: `go get -tool honnef.co/go/tools/cmd/staticcheck@v0.8.2`; `go tool staticcheck -version` →
  `staticcheck 2026.2.2 (0.8.2)`; `go tool staticcheck ./...` runs clean under go1.27.4.
- Finding: works with Go 1.27. Re-check when packages with generics and iterators land (T2+), since the M0 scaffold
  only has `db`.
- Consequence: pinned with a `tool` directive in `go.mod`; run as `go tool staticcheck`.

### http.CrossOriginProtection vs §11.4             status: verified (2026-11-27, T1); acted on in T4
- SPEC: §11.4 (CSRF)
- Library / version: `net/http` in Go 1.27.4 (`$GOROOT/src/net/http/csrf.go`)
- Checked: `go doc net/http.CrossOriginProtection` and the source of `(*CrossOriginProtection).Check`.
- Finding: for non-safe methods it allows `Sec-Fetch-Site: same-origin` **and `none`**, rejects any other value
  unless the Origin is trusted (`AddTrustedOrigin`) or the path is bypassed; when `Sec-Fetch-Site` is absent it
  compares the `Origin` host with the request `Host` (not with `APP_ORIGIN`, scheme ignored); when **both headers
  are absent it allows the request** ("same-origin or not a browser request").
- Consequence: it differs from §11.4 in two ways: §11.4 refuses with `403 FORBIDDEN` when both headers are absent,
  and §11.4 compares `Origin` with `APP_ORIGIN` exactly. So `http.CrossOriginProtection` alone does not implement
  §11.4. Lead's ruling (2026-11-27): §11.4 is the rule; T4 implements it in our own middleware (exact `APP_ORIGIN`
  match; `Sec-Fetch-Site: same-origin` only when `Origin` is absent; 403 when both are absent) plus the Content-Type
  rule. If `http.CrossOriginProtection` is used at all, only in a way that still meets §11.4; T4 records the choice
  here.
- T4 choice (2026-11-27): `http.CrossOriginProtection` is **not used**. `httpx.CSRF(appOrigin)` alone implements
  §11.4 on every method but GET/HEAD/OPTIONS: one `Origin` header equal to `APP_ORIGIN` byte for byte (config
  lower-cases it and, since the M0 review, drops a default port :443/:80 as browsers do; scheme and other ports count), else, with no `Origin`, `Sec-Fetch-Site: same-origin`; anything else,
  including both headers absent, `Sec-Fetch-Site: none` and two `Origin` headers, is `403 FORBIDDEN`; then
  `Content-Type` must parse as `application/json`. Every request `CrossOriginProtection` (with `APP_ORIGIN` trusted)
  refuses is refused by this rule too, so layering it would add nothing. `TestCSRFStricterThanCrossOriginProtection`
  pins the three differences (neither header, `Sec-Fetch-Site: none`, `Origin` matching only `Host`) and fails if a
  later Go changes `CrossOriginProtection` so that the comparison no longer holds. The multipart (guide preview) and
  audio (voice STT) Content-Type exceptions come with those routes.

### pgx date scanner/valuer interface names         status: verified (2026-11-27, T2)
- SPEC: §7.0a (Days), §12.4
- Library / version: `github.com/jackc/pgx/v5` v5.13.0
- Checked: `pgtype/date.go` in the module source; `DateCodec.PlanEncode` / `PlanScan`.
- Finding: the interfaces are `pgtype.DateScanner { ScanDate(pgtype.Date) error }` and
  `pgtype.DateValuer { DateValue() (pgtype.Date, error) }`. `pgtype.Date` = `{Time time.Time; InfinityModifier;
  Valid bool}`; decoded dates carry `Time` at 00:00 UTC. NULL is passed to `ScanDate` as `Date{}` (Valid false); a
  `*T` target gets nil through pgx's pointer handling. A valuer returning `Valid: false` encodes NULL.
- Consequence: `timex.Day` implements both (compile-time assertions in `day.go`). `ScanDate` refuses NULL and
  ±infinity (nullable columns map to `*timex.Day`); `DateValue` refuses the zero Day instead of sending NULL. Binary and
  text round trips are tested with `pgtype.Map` (`TestDayPgx`); T3 maps `date` to `timex.Day` in `sqlc.yaml`.

### shopspring/decimal rounding mode                status: verified (2026-11-27, T2)
- SPEC: §11.2, §5.15 (D82 cases: 168 122 ÷ 186 088 → 90,3; half away from zero from full precision)
- Library / version: `github.com/shopspring/decimal` v1.6.0
- Checked: source of `Decimal.Round` (truncate to places+1, add sign·5, truncate toward zero) and tests in
  `internal/platform/num`.
- Finding: `Round(places)` is half away from zero: −2.5 → −3, 2.5 → 3, −1.45 → −1.5, 90.345… → 90.3 at 1 dp (and
  90.35 → 90.4 when rounded twice, the case §5.15 forbids). `RoundBank` is the half-even variant, not used. `String()`
  drops trailing zeros and never uses exponent notation (`UseScientificNotation` defaults to false; we never set it).
  `Div` keeps `DivisionPrecision` = 16 digits, enough for 1-dp ratios. `NewFromString` caps exponents at
  `MaxDecodeExponent` = 10 000.
- Consequence: `num.Round` calls `Decimal.Round`. `num.Num` JSON rounds to 4 dp. `UnmarshalJSON` also refuses
  exponents beyond ±18 and literals over 40 bytes, so a short "1e9999" can't make later comparisons expensive.

### encoding/json in Go 1.27 is the v2-backed implementation  status: verified (2026-11-27, T2); acted on in T4
- SPEC: §7.0a (Decoding: "one issue naming the JSON path")
- Library / version: Go 1.27.4 standard library (`internal/buildcfg`: `JSONv2: true` in the baseline experiments)
- Checked: `go list -f '{{.GoFiles}}' encoding/json` → `v2_decode.go v2_encode.go …`; source of
  `encoding/json/v2_inject.go` and `ReportErrorsWithLegacySemantics`.
- Finding: `encoding/json` (v1 API) runs on `encoding/json/v2` with v1 options. With the default legacy error
  semantics, an error returned by a type's own `UnmarshalJSON` is returned **verbatim**: a `*json.UnmarshalTypeError`
  from `num.Num` or `timex.Day` comes back without `Field`/`Struct`, so the JSON path is lost. Errors for built-in kinds
  (a string into an `int`) still carry `Field`. Unknown fields are `json: unknown field "x"`. `encoding/json/v2` is
  importable; with `json.ReportErrorsWithLegacySemantics(false)` errors are `*jsonv2.SemanticError` with a
  `JSONPointer`, including errors from Unmarshal methods. `GOEXPERIMENT=nojsonv2` would switch back to the classic
  decoder, which does fill `Field` for method errors.
- Consequence: `num.Num`, `timex.Day` and `timex.LocalTime` return `*json.UnmarshalTypeError` with `Type` set (so
  httpx can tell `bad_date` from `bad_type`), and their tests don't rely on `Field`. T4's `httpx.Decode` must derive
  `issues[0].path` in a way that works for method errors (e.g. decode with `encoding/json/v2` and v1 options, legacy
  errors off, and map `SemanticError.JSONPointer` to the `a.b[0].c` form), with tests for a `num.Num` and a
  `timex.Day` field.
- T4 (2026-11-27), checked with probes against go1.27.4: `jsonv2.Unmarshal(data, &v, json.DefaultOptionsV1(),
  json.ReportErrorsWithLegacySemantics(false), jsonv2.RejectUnknownMembers(true))` returns
  - `*jsonv2.SemanticError` with `JSONPointer` for method errors (`/sections/0/F/mortality`, wrapping the
    `*json.UnmarshalTypeError`, `GoType` = `num.Num` / `timex.Day`), for built-in kinds (a string into an `int`,
    `Err` nil) and for unknown members (`errors.Is(err, jsonv2.ErrUnknownName)`, pointer includes the member name);
  - `*jsontext.SyntacticError` (with a pointer) for malformed JSON, an empty body and a second top-level value
    (`invalid character '{' after top-level value`).
  Everything else is v1 behaviour: names match case-insensitively (`"Login"` fills `login`), duplicate names keep the
  last value, invalid UTF-8 becomes U+FFFD, and a type's `UnmarshalJSONFrom` is called for JSON `null` (so
  `httpx.Optional` sees null). Consequence: `httpx.Decode` reads the body (≤ limit) and calls `jsonv2.Unmarshal` with
  those options; `jsonPath` turns the pointer into `sections[1].F.mortality`, using the document to tell array
  indexes from numeric map keys. Codes: `unknown_field`, `bad_date` (a `timex.Day`/`LocalTime` target), `bad_type`,
  `malformed` (syntax, empty, trailing value), `bad_content_type`. Tests: `TestDecodeErrors`, `TestOptional`.

### net/http ServeMux sets r.Pattern on the request it receives   status: verified (2026-11-27, T4)
- SPEC: §11.11 (access log: the matched route pattern, `r.Pattern`)
- Library / version: `net/http` in Go 1.27.4 (`$GOROOT/src/net/http/server.go`, `(*ServeMux).ServeHTTP`)
- Checked: source (`h, r.Pattern, r.pat, r.matches = mux.findHandler(r)`) and `TestAccessLog` through a real mux.
- Finding: the mux writes `Pattern` into the `*http.Request` it is given; a middleware that calls `r.WithContext`
  between the access log and the mux hands the mux a copy, and the access log then sees an empty pattern.
- Consequence: `httpx.AccessLog` must sit inside `RequestID` and `ClientIP` (which add to the context) and outside
  only middleware that pass `r` through unchanged (`Recover`, `SecurityHeaders`, `CORS`, `CSRF`) before the mux.
  Per-route middleware (auth) runs inside the mux and may replace `r`; it reports the user with `httpx.SetUserID(w,
  id)`. T6 documents the order in code.

### How goose serialises concurrent runs            status: verified (2026-11-27, T3)
- SPEC: §11.9
- Library / version: `github.com/pressly/goose/v3` v3.30.2 (Provider API), driver `github.com/jackc/pgx/v5/stdlib`
- Checked: `goose.NewProvider`, `goose.WithSessionLocker`, source of `lock/postgres.go`; test `TestMigrateConcurrentRuns`.
- Finding: without an option the Provider does **no** locking. `lock.NewPostgresSessionLocker()` holds
  `pg_try_advisory_lock(4097083626)` on a dedicated session for the whole run, retried every 5 s up to 60 times by
  default (`WithLockTimeout(period s, attempts)`); unlock retries 2 s × 30. Each migration file runs in its own
  transaction. `NewProvider` refuses a nil `*sql.DB`, so the newest embedded version is read from the file names
  (`goose.NumericComponent`).
- Consequence: `db.NewMigrator` uses the session locker with `WithLockTimeout(1, 300)` (retry every second, give up
  after 5 min). Two concurrent `api migrate up` runs both exit 0 and each file is applied once
  (`TestMigrateConcurrentRuns`). `db.LatestVersion` feeds /readyz (T6).

### sqlc.yaml keys                                  status: verified (2026-11-27, T3)
- SPEC: §12.4
- Library / version: sqlc CLI v1.31.1 (local Homebrew)
- Checked: `sqlc generate`, `sqlc vet`, `sqlc diff` on `db/migrations` (0001 unchanged, 0002) + `db/queries/auth.sql`.
- Finding: the full schema parses unchanged (views, functions, enums, the exclusion constraint, the generated
  column). Every §12.4 key is valid. Override `db_type` names: `uuid`, `date` and `pg_catalog.numeric` work as
  written; `timestamptz` must be written `timestamptz` (`pg_catalog.timestamptz` is silently ignored). Without a
  timestamptz override, pgx/v5 output uses `pgtype.Timestamptz`. sqlc infers `max(ts)` as `interface{}` and a cast
  `max(ts)::timestamptz` as non-null, so a nullable aggregate needs `coalesce(…)`. A parameter compared with a
  nullable column becomes a pointer unless cast (`sqlc.arg(now)::timestamptz`). A leading `--` comment block before
  the first `-- name:` becomes that query's doc comment (use `/* … */` for file headers). `emit_empty_slices` gives
  `[]T{}` for `:many`.
- Consequence: `sqlc.yaml` is §12.4 with the module path filled in, plus `timestamptz` → `time.Time` /
  `*time.Time` (SPEC §7.0a: instants are `time.Time` in Go). The auth queries use the casts and `coalesce` above.
  No `database:` (database-backed analysis) block was needed.

### testcontainers-go vs Docker 29 API              status: verified (2026-11-27, T3)
- SPEC: §11.8
- Library / version: `github.com/testcontainers/testcontainers-go` and `modules/postgres` v0.45.0 (moby client
  v0.6.2, API module v1.56.1); local Docker Desktop, Engine 29.6.2, API 1.55
- Checked: `postgres.Run(ctx, "postgres:16.16-bookworm", postgres.BasicWaitStrategies())`, `ConnectionString`,
  `testcontainers.TerminateContainer`; `go test -race ./...` starts one container per test package process, reaper
  (Ryuk) included.
- Finding: works with the Docker 29 API (version negotiation, no minimum-API errors). Startup ≈ 1–2 s per package with
  the image cached. With `TEST_DATABASE_URL` set, no container is started.
- Consequence: `internal/testdb` uses the module as above. Two `go test` runs (6 test processes) at the same time
  against one `TEST_DATABASE_URL` passed with no collisions and left no databases behind.

### http.Server timeouts and graceful shutdown       status: verified (2026-11-27, T6)
- SPEC: §11.12, §9.1 ("http.Server timeouts caveat")
- Library / version: `net/http` in Go 1.27.4 (`go doc net/http.Server.Shutdown`)
- Checked: the doc of `Server.Shutdown` and `Serve`; `TestServeGracefulShutdown`, `TestServeShutdownBudget`, `TestRunServe`.
- Finding: `Shutdown` closes the listeners first, then idle connections, then waits for active ones; `Serve` returns
  `ErrServerClosed` at once, so the caller must wait for `Shutdown`. On an expired context it returns the context's
  error and leaves the remaining connections open (`Close` ends them). Hijacked connections (the M12 WebSocket) are
  not waited for: `RegisterOnShutdown` hooks must end them.
- Consequence: `cmd/api/serve.go` sets `ReadHeaderTimeout` 10 s, `ReadTimeout` 30 s, `WriteTimeout` 60 s,
  `IdleTimeout` 120 s (the §9.1 values; `MaxHeaderBytes` stays at the 1 MiB default), and `ErrorLog` through slog at
  warn level. Shutdown on SIGINT/SIGTERM (context cancel): `/readyz` answers 503 `shutdown` first, then `Shutdown`
  with a 20 s budget (from a `context.WithoutCancel` of the signal context), `Close` if the budget runs out (exit 1),
  then both pools close. Requests in flight keep their own context (the server's base context is not the signal
  context), so their database calls finish. There is no drain delay between the 503 and `Shutdown` (§11.12 names
  none); add one if a load balancer needs time to notice.

### Image tags for the Dockerfile, compose and CI   status: verified (2026-11-27, T8)
- SPEC: §11.13, §12.2; plan D2, D3, D7
- Library / version: `golang:1.27.4-bookworm`, `gcr.io/distroless/static-debian12:nonroot`, `postgres:16.16-bookworm`,
  `caddy:2.11.9-alpine`; sqlc v1.31.1 linux/amd64; `actions/checkout` v7.0.1, `actions/setup-go` v7.1.0
- Checked: Docker Hub tag API (golang 1.27.4 variants; postgres 16.16 is the newest 16.x; caddy 2.11.9-alpine has the
  same digest as `caddy:alpine` and `2-alpine`, sha256:003a9780…836f0); the sqlc v1.31.1 release assets (tarball
  sha256 497ae4fc…ca27354, pinned in CI); action tags resolved to commit SHAs with `gh api`. Then `make docker`,
  `make up` and `make e2e` on Docker 29.6.2 / Compose v5.3.1.
- Finding: all tags exist and work together. The image is 37 MB and runs as 65532:65532 (`nonroot`); with no
  environment it exits 1 with one `config: missing required environment variables: …` line; with the env, `/healthz`
  is 200. hadolint v2.15.1 flags `USER nonroot:nonroot` (DL3066, non-numeric user).
- Consequence: the Dockerfile pins tags (no digests, as elsewhere in the project) and uses `USER 65532:65532`, the
  numeric form of §11.13's `nonroot:nonroot`. CI pins actions by SHA and sqlc by checksum. Moving to
  `static-debian13` stays optional and would be a SPEC change.

## M1

### Base image digests: golang build image          status: verified (2026-11-27, M1 T2)
- SPEC: §11.13, §12.2; plan D2, D7
- Library / version: `golang:1.27.4-bookworm` on Docker Hub (`registry-1.docker.io/library/golang`)
- Checked (2026-11-27): `docker buildx imagetools inspect golang:1.27.4-bookworm` and a registry `HEAD
  /v2/library/golang/manifests/1.27.4-bookworm` with an OCI index `Accept` header; both give the same
  `docker-content-digest`.
- Finding: the tag is an OCI image index (`application/vnd.oci.image.index.v1+json`), digest
  `sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34` (built 2026-11-24), covering linux/amd64,
  arm64/v8, arm/v7, 386 and ppc64le plus attestations. `docker build` resolves it on Docker 29.6.2 (arm64).
- Consequence: the Dockerfile's build stage is `golang:1.27.4-bookworm@sha256:ce59b414…a2bd34`. This supersedes the
  "tags, no digests" consequence of the M0 image-tags entry for the Dockerfile; compose and CI pins are unchanged.

### Base image digests: distroless runtime image    status: verified (2026-11-27, M1 T2)
- SPEC: §11.13
- Library / version: `gcr.io/distroless/static-debian12:nonroot`
- Checked (2026-11-27): `docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot` and a registry
  `HEAD https://gcr.io/v2/distroless/static-debian12/manifests/nonroot` with an OCI index `Accept` header; same digest.
- Finding: OCI image index, digest `sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab`,
  covering linux/amd64, arm64/v8, arm/v7, s390x and ppc64le. The image built on it is unchanged in behaviour: runs as
  65532:65532; with no environment `docker run --rm impex-api` exits 1 with the one `config: missing required
  environment variables: …` line; `make e2e` passes.
- Consequence: the runtime stage is `gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872…ff57f7ab`.

### How to bump the base image digests             status: verified (2026-11-27, M1 T2)
- SPEC: §11.13
- Procedure (from `backend/`), per image:
  1. `docker buildx imagetools inspect <image>:<tag>`: take the top-level `Digest:` and check that `MediaType` is an
     image index (`…oci.image.index…` or `…manifest.list…`). A per-platform digest from `docker pull`/`docker
     images --digests` on one machine is the wrong one: it would pin one architecture.
  2. Optionally cross-check with the registry: `HEAD /v2/<repo>/manifests/<tag>` with
     `Accept: application/vnd.oci.image.index.v1+json`, header `docker-content-digest`.
  3. Replace only the digest after `@` in the `FROM` line; keep the tag (it documents the version; the digest wins).
     A Go version bump changes the golang tag, `go.mod`'s `toolchain` line and CI's `GO_VERSION` together (D2).
  4. `make docker`; `docker run --rm impex-api` must exit 1 with the missing-variables line; `make e2e`
     (`COMPOSE_ENV_FILES=.env.example make e2e` without a `.env`); push and check the CI `docker` job.
  5. Update the two entries above (digest, date).
- When: the distroless `nonroot` tag is rebuilt for Debian security fixes and golang for each patch release, so the
  pins go stale; bump at least once per milestone and on any Go or Debian security release.

### calc readers vs the dense view's app_today() reach   status: verified (2026-11-27, M1 T3; review COR-1)
- SPEC: §4.12, §5.3–§5.8; plan M1 T3 criterion 2 ("never app_today() implicitly"), D4 (Verify does not set app.today)
- Library / version: `0001_baseline.sql` views on PostgreSQL 16.16; sqlc v1.31.1
- Checked: the view definitions; `TestReadFarmDay`, `TestLayDay`, `TestFeedKg` ("after app.today" cases, 31.12.2026
  with app.today 18.11.2026);
  generated `dbq/calc.sql.go`.
- Finding: `v_section_sex_day` (and so `v_farm_sex_day`) lists days only up to `greatest(max(event date),
  app_today())`, so a filter on a later day returns no row rather than the last count. `v_section_sex_delta`
  and `v_bird_event` have no such bound. `v_egg_day` and `v_feed_consumption` read `v_section_sex_day` only for days
  that have an egg or allocation row, so a row dated after that bound gets no count. sqlc types an aggregate cast `::integer` /
  `::numeric` wrapped in `coalesce` as non-null; reusing `sqlc.arg(day)` binds one parameter.
- Consequence: `calc` bird counts (`ReadFarmDay`, `SectionsAliveEnd`, `CycleDeaths`, `Sold`, `FarmBase`) are running
  sums over `v_section_sex_delta` / `v_bird_event` up to the asked day (the §5.3 formula), so they hold for any day
  and on a pool without app.today. Lay and feed (review COR-1) take the hens / birds at the start of the day the
  same way, as a running sum over `v_section_sex_delta` before the day, not from `v_egg_day` / `v_feed_consumption`:
  those join the dense view, so an egg or allocation row dated after `greatest(last event, app_today())` would read
  0 hens / 0 kg (`TestLayDay`, `TestFeedKg` "after app.today", 31.12.2026). Stock still reads `v_feed_stock`
  (stock = the latest row ≤ the day), whose consumption comes from `v_feed_consumption`: an allocation dated after
  that bound would count 0 kg there (open for the M3 stock work; SPEC §3.2 refuses future-dated writes).
  `FarmBase` counts a transfer-in row without `peer_section_id` (allowed for migration rows) as from outside only
  when its entry is a `transfer` entry whose source farm is another farm.

### pgx and context.Canceled                         status: verified (2026-11-27, M1 T1)
- SPEC: §11.11; plan M1-D8 (follow-up COR-3)
- Library / version: `github.com/jackc/pgx/v5` v5.13.0 (`pgconn/errors.go`: `normalizeTimeoutError`, `errTimeout`,
  `contextAlreadyDoneError`; pgxpool acquire)
- Checked: the source, and probes against PostgreSQL 16 (testcontainers) and a silent TCP listener.
- Finding: every cancellation pgx returns satisfies `errors.Is(err, context.Canceled)`, in four shapes:
  - canceled during a query (`select pg_sleep(5)` through the pool, sqlc `:one` included): bare `context.Canceled`
    ("context canceled"); `normalizeTimeoutError` turns the deadline-interrupted read back into the context error;
  - a pool call with an already-canceled context: bare `context.Canceled` from the acquire;
  - a `*pgx.Conn` call with an already-done context: `*pgconn.errTimeout` → `contextAlreadyDoneError` → `Canceled`
    ("timeout: context already done: context canceled"; `pgconn.Timeout(err)` is true);
  - canceled while connecting: `*pgconn.ConnectError` wrapping it ("failed to connect to `user=… database=…`: …:
    failed to receive message: context canceled"; a context canceled before the dial gives "dial error: … operation
    was canceled", still `errors.Is` `Canceled`).
- Consequence: `httpx.WriteError` tests `errors.Is(err, context.Canceled)` and whether the request context AccessLog
  saw is done (the recorder keeps it). If so it writes nothing and the access line is INFO, status 499,
  `error` "context canceled" (the literal, not the wrapped chain); a cancel with the request context still live stays
  ERROR 500. Without AccessLog (no recorder) it can't tell and stays 500. `TestCanceled` uses the `ConnectError`
  shape (no database needed).

### ServeMux: telling 404 from 405                   status: verified (2026-11-27, M1 T1)
- SPEC: §7.0 (user answer Q5); follow-up COR-5
- Library / version: `net/http` in Go 1.27.4 (`(*ServeMux).Handler`, `findHandler`, `matchingMethods`)
- Checked: the source and `TestMuxFallback`.
- Finding: `ServeMux.Handler(r)` returns the matched pattern, or `""` with the mux's own handler: a 405 handler
  (sets `Allow`, e.g. `POST` or `GET, HEAD`, then `http.Error` "Method Not Allowed"), `NotFoundHandler()`, or, for a
  path that needs cleaning (`/api//x`), a 307 redirect (a trailing-slash redirect returns a non-empty pattern). The
  handlers are unexported closures, so the pattern alone can't tell them apart; a catch-all pattern such as `/api/`
  would also swallow the 405s (it matches every method). `Handler` does not touch the request; `ServeHTTP` sets
  `r.Pattern`.
- Consequence: `httpx.MuxFallback(mux, "/api")` wraps the mux (no pattern registered, so the route list and the §3.3
  matrix don't see it). For a path at or under `/api` with an empty pattern it runs the mux's handler against a
  throw-away writer: 404 → the `NOT_FOUND` envelope; 405 → `METHOD_NOT_ALLOWED` with the mux's `Allow` header; any
  other status (the redirect) → the mux as before. Matched paths go to `mux.ServeHTTP` with the same request, so
  `r.Pattern` still reaches the access log. Paths outside `/api` keep the mux's plain text.

### sqlc: a uuid[] column with the uuid override     status: verified (2026-11-27, M1 T1)
- SPEC: §12.4; follow-up ARC-2
- Library / version: sqlc CLI v1.31.1, pgx/v5 v5.13.0
- Checked: `make generate` output for `GetActiveSession` and `TestRequireSessionQueries`.
- Finding: `coalesce(array_agg(f.id order by f.name_key), '{}')::uuid[]` generates `FarmIds []uuid.UUID` (the
  `db_type: uuid` override applies to the element type); pgx scans `{}` as an empty slice.
- Consequence: the session middleware gets the user's farms in the session query; `auth.principalFarms` keeps the
  owner's `FarmIDs` nil and never hands out nil for the others.

### textkey: x/text NFD and the cedilla / comma-below letters   status: verified (2026-11-27, M1 T4)
- SPEC: §10.2 (`textkey.Key`), §4.4 (D111 name keys)
- Library / version: `golang.org/x/text` v0.44.0 (`unicode/norm`), Go 1.27.4 `unicode`
- Checked: `go doc golang.org/x/text/unicode/norm`; `TestKey` / `TestKeyCollisions` in `internal/platform/textkey`.
- Finding: `norm.NFD` splits ş/ţ (U+015F/U+0163) into s/t + U+0327 (cedilla) and ș/ț (U+0219/U+021B) into s/t +
  U+0326 (comma below); both marks are in `unicode.Mn`, as are the breve and circumflex of ă/î/â. Dropping `Mn`
  and lower-casing gives "hirbovat" for "Hîrbovăț", "Hirbovat" and "HÎRBOVAŢ".
- Consequence: `textkey.Key` = NFD, drop `Mn`, lower-case, drop whitespace and the stand-alone unit words "g" and
  "%". The migration fills every `name_key` with it (farms, guides, feed types, series).

### Extracts vs the §10.3 rules and the table constraints   status: verified (2026-11-27, M1 T4)
- SPEC: §10.3
- Library / version: design/data/extracts (DATA06), `migratehistory.BuildPlan`
- Checked: `go test -race ./internal/migratehistory -run 'TestPlan|TestBuildPlanRejects'`; the plan's own
  constraint check (`plan_check.go`) mirrors the 0001 checks and unique indexes before any COPY.
- Finding: everything §10.3 lists reproduces (goldens 5, 7, 9–11, 16, 26, 27, 35, 36 from the plan alone), with
  two extract facts the rules didn't name: (1) Telița also has two rows with g and 0 kg (H5-2 ♂ 22–23.02.2026), so
  the Q6 rule skips 16 rows, not 14; (2) `eggs-hirbovat-prev-daily.json` has three negative ♂ cells (H1.2 = H5.2
  10.09.2025 −75 and 09.11.2025 −6, H4.2 = H7.2 09.11.2025 −10) that `legacy_mortality.deaths >= 0` refuses.
- Consequence: (1) skipped like the Q6 rows (user answer 27.11.2026), SPEC §10.3 names them; (2) skipped (user
  answer Q-T4-1), SPEC §10.3 names them.

### go-cmp, unexported fields and the golden value types   status: verified (2026-11-27, M1 T6)
- SPEC: §11.7, §11.8 (`go-cmp` for diffs)
- Library / version: `github.com/google/go-cmp` v0.7.0; Go 1.27.4 `reflect`, `errors.AsType`
- Checked: `go doc github.com/google/go-cmp/cmp.Equal`; `TestCheck`, `TestGoldenRowsOnHandBuiltLedger` in
  `internal/golden`, and a mutation run (banker's rounding in place of `num.Round` fails goldens 12 and 26 on the
  hand-built ledger: 51,25 → "51.2", 1,05 → "1.0").
- Finding: `cmp.Equal`/`cmp.Diff` panic on a struct with unexported fields unless it has an `Equal(T) bool` method
  or an option allows it; `timex.Day` has unexported fields and no `Equal`, and `decimal.Decimal` compares by
  representation (2303.2 vs 2303.20) under `reflect.DeepEqual`.
- Consequence: the golden rows return plain values only (ints, `calc.PerSex`, days as "YYYY-MM-DD", decimals
  rounded once with `num.Round` and written with `StringFixed` at the §11.7 precision). `Row.Check`
  (`reflect.DeepEqual`, used by `migratehistory.Verify`) and `cmp.Diff` (TestGolden's message) then agree, and the
  precision is part of the expected value (Cocoși "1781.0": 1 781,04 passes, 1 781,1 fails).

### pgx CopyFrom vs sqlc :copyfrom                   status: verified (2026-11-27, M1 T5)
- SPEC: §10.3 ("bulk rows with pgx `CopyFrom` / sqlc `:copyfrom`"), §12.4
- Library / version: sqlc v1.31.1 (`sql_package: pgx/v5`), pgx v5.13.0 (`copy_from.go`, `values.go`)
- Checked: `make generate` output for `db/queries/migratehistory.sql`; pgx source; `TestLoad` (16 tables, ~13 500 rows,
  about 0.5 s with Verify).
- Finding: `:copyfrom` generates `internal/db/dbq/copyfrom.go` (one `Copy…(ctx, []Copy…Params)` per query, an
  iterator over the params) and adds `CopyFrom` to the generated `DBTX` interface; `*pgxpool.Pool` and `pgx.Tx`
  satisfy it. The column list is the INSERT's, so `egg_production.total_eggs` (generated) is simply not listed.
  pgx's `CopyFrom` always uses the binary format; for a column type it doesn't know (our enums) it encodes a
  string-kind value's text bytes, which is the enum's binary form, so `dbq.Sex` etc. need no registration.
  `timex.Day` (DateValuer) and `decimal.NullDecimal` (pgx-shopspring-decimal, registered by `db.PoolConfig`) encode
  as date and numeric. COPY fires the row triggers (`cycle_guide_type_trg`) and checks every constraint.
- Consequence: the migration writes through sqlc `:copyfrom` (compile-time column lists, §10.3 point 3), not
  hand-written `pgx.CopyFrom` calls. Callers of `dbq.New` must pass a pool, a connection or a transaction (all
  implement `CopyFrom`).

### The dev seed vs golden 10                        status: verified (2026-11-27, M1 T7)
- SPEC: §11.9, §11.7 row 10, §5.5; plan M1-D7
- Library / version: `illustrative-events-hirbovat.json` (RF08), `migratehistory.Load` with `SeedDev`
- Checked: a load with every D7 item, including the sexing error carved out of H6.2 ♀ 19.05.2026 deaths (3 → 2 + −1).
- Finding: Verify then fails only golden 10: cycle deaths ♀ 1 520, 5,65 % (want 1 521, 5,66 %). §5.5 deaths are mortality +
  culls; a sexing error is neither, so carving one out of the deaths lowers them. The 5 culls keep the deaths.
- Consequence: the sexing error is not seeded (user answer Q-T7-1, 27.11.2026); everything else in D7 is.

### testdb's seeded template vs Go's test import cycles   status: verified (2026-11-27, M1 T8)
- SPEC: §11.8 (`il_seed` template), plan M1-D5/D6 ("testdb → migratehistory → golden → calc → db")
- Library / version: Go 1.27.4 `go vet`/`go test`; PostgreSQL 16.16 `CREATE DATABASE … TEMPLATE`
- Checked: a probe file in `internal/testdb` importing `migratehistory`, then `go vet ./internal/auth ./internal/calc`;
  `go test -race ./internal/testdb ./internal/golden`.
- Finding: `internal/auth/auth_test.go` (`package auth`) and `internal/calc/readers_test.go` (`package calc`) import
  testdb, and migratehistory imports auth (seeddev.go) and calc (verify.go): "import cycle not allowed in test". So
  testdb can't import migratehistory. Building `il_seed` (copy of the migrated template + Load with the dev seed +
  Verify) takes about 2 s under `-race`; each `NewSeeded` copy about 0.1–0.3 s.
- Consequence: testdb takes the loader as a `testdb.Seeder` through `testdb.MainSeeded(m, seeder)`; the small package
  `internal/testdb/seed` supplies it (`seed.Main(m)`, `seed.Load`). A package that calls `testdb.NewSeeded(t)` uses
  `func TestMain(m *testing.M) { seed.Main(m) }`; packages on `testdb.Main` are unchanged and never pay for the seed.
  The seeded template is `il_t_<pid>_<random>_seed`, built lazily once per process (`sync.OnceValue`), dropped at exit.

## M2

### pgx.RowToStructByName and the `db` tags            status: verified (2026-11-27, M2 T8)
- SPEC: §12.4 (hand-written SQL scanned with `pgx.CollectRows(…, pgx.RowToStructByName[T])`); plan M2-D1
- Library / version: `github.com/jackc/pgx/v5` v5.13.0 (`rows.go`: `RowToStructByName`, `namedStructRowScanner`,
  `lookupNamedStructFields`, `computeNamedStructFields`, `fieldPosByName`)
- Checked: the source, and a throw-away probe (`pgx.CollectRows` on PostgreSQL 16.16 through a testdb pool with the
  registered decimal and `timex.Day` codecs), removed after the run.
- Finding:
  - The match is strict both ways: a struct field without a column fails with `cannot find field b in returned row`,
    a column without a field with `struct doesn't have corresponding row field c` (the `…Lax` variants allow missing
    columns, never extra ones). A `db:"name"` tag matches the column exactly first, then case-insensitively; an
    untagged field matches case-insensitively with `_` ignored (`FooBar` ← `foo_bar`); `db:"-"` skips the field;
    unexported fields are skipped; embedded structs are flattened.
  - The field-to-column mapping is cached per struct type and column list (`sync.Map`), so the reflection cost is
    paid once per query shape.
  - Nullable columns: NULL into `int` fails (`cannot scan NULL into *int`), into `decimal.Decimal` fails (`use
    NullDecimal or *Decimal`), into `timex.Day` fails (`timex: cannot scan NULL into Day (use *Day)`). NULL into
    `*int`, `*timex.Day` gives nil, into `decimal.NullDecimal` `Valid: false`, into `[]string` a nil slice (`'{}'` an
    empty one). `bigint` (`sum(int)`) and an integral `numeric` scan into `int`.
- Consequence: `periodtable.dayRow` tags every column; every aggregate is `coalesce(…, 0)::integer|numeric` and the
  chips come from `array(…)` (never NULL), so the struct has no nullable field. A later query with a nullable
  column scans it into a pointer (or `decimal.NullDecimal`), never a value type. The tests that run `ReadDays` /
  `Build` fail on any drift between `daysSQL` and `dayRow`.

### encoding/json `omitzero` on maps, struct pointers and nil map values   status: verified (2026-11-27, M2 T8)
- SPEC: §7.0a (`null` vs omitted), §7.4 (cells `null` = "–"; `more`, `start` always written)
- Library / version: Go 1.27.4 `encoding/json` (the v2-backed v1 API, see M0 above)
- Checked: a throw-away probe marshalling the field kinds below; `TestNullLists`, `TestFarmReadsOnSeededData`
  (every M2 body on the seeded data through `stack.do`'s null walker).
- Finding:
  - `omitzero` omits a **nil** map, slice or pointer; a non-nil empty map is written `{}`, an empty slice `[]`, a
    pointer to a zero struct `{"before":0,…}`. `omitzero` on a `bool` omits `false`.
  - A pointer field without an omit option writes `null` when nil (`"more": null`).
  - `map[string]*num.Num` writes a nil value as `null` (`{"a":null,"b":1.5}`); the map itself, nil and without
    `omitzero`, is written `null`.
- Consequence: `Cells` has no omit option and the builders always make it (`Cells{}`), so a row's cells are an
  object and a missing figure is `"key": null`. `Status`/`Reasons` maps are `omitzero` and the builder leaves them
  nil when empty (an empty non-nil one would be written `{}`). `Loaded`, `Totals`, `Empty` (pointers) and `NoGuide`
  are left out when unset; `More` and `Start` have no omit option, so they are written `null` until they apply. The
  cmd/api contract walker (`nullableFields`) lists every nullable path of the M2 bodies; `"weeks[].cells.*"` allows
  a null under any cell key but not `"cells": null` itself.

### Hen-days on an emptying day (M2 Q1 (b))            status: verified (2026-11-27, M2 T8)
- SPEC: §5.6 (`hen_days`, amended in M2), §11.7 goldens 20 and 24
- Library / version: `internal/periodtable/sql.go` (`daysSQL`, CTE `unit_day`), PostgreSQL 16.16
- Checked: `daysSQL`; the golden figures in the plan (planner's Python on the extracts) and the periodtable tests.
- Finding: the rule lives once, in `unit_day`: `case when egg_rows > 0 or alive_end_f = 0 then alive_start_f else 0
  end as hen_days`, per egg unit and day. H7 on 14.11.2026 (6 915 hens at the start, sold out, no egg row) counts,
  so SAPT 58 is 156 418 hen-days → 30,4 % and the foot SAPT 56–59 545 038 → 41,6 % (§5.6 as first written gave
  31,8 % and 42,1 %). A unit with no hens contributes 0 either way. Weeks without any egg row (SAPT 21–22) keep a
  null lay % (Σ eggs has no entry), and the hen-day guide weighting (59,9 over 56–59) uses the same hen-days.
  Egg parts and egg weight still count only unit-days with a total.
- Consequence: `calc` rollups take the hen-days from the row as summed by SQL; `WeekSeries` and the summary readout
  use the same rows, so goldens 20, 23 and 24 share one definition.

### Where the JSON golden files live                    status: verified (2026-11-27, M2 review)
- SPEC: §11.8 (JSON golden files), plan M2 T9
- Library / version: Go 1.27.4 test runner (one `TestMain` per test binary); `internal/testdb/seed`
- Checked: `go vet` with a probe import of `seed` from an in-package `periodtable` test; `go test ./internal/golden
  -run TestJSONGolden` (with and without `-update`).
- Finding: the files need the seeded data, so the test binary that compares them needs `TestMain` = `seed.Main`.
  `seed` imports `migratehistory` → `golden` → `farms` → `periodtable`, so an in-package test of `farms` or
  `periodtable` importing it is "import cycle not allowed in test"; only an external `_test` package can. A
  package's in-package and external test files build into one binary with one `TestMain`, so moving `TestMain`
  to the external file (as `farms` and `periodtable` now do for their seeded tests) keeps `testdb.New` working for
  the in-package tests.
- Consequence: the JSON golden files are `internal/golden/testdata/periodtable/*.json` and
  `internal/golden/testdata/farms/*.json`, compared by `internal/golden`'s external tests (`json_test.go`), which
  already run under `seed.Main` and hold the id-token normaliser (M2 D9) every file shares. `-update` rewrites
  them. §11.8 names that location.

### cmd/api on the seeded data                         status: verified (2026-11-27, M2 T8)
- SPEC: §11.8 (contract tests), §11.6 (performance targets)
- Library / version: `internal/testdb/seed`, Go 1.27.4 test runner
- Checked: `go vet ./cmd/api`; `go test -race ./cmd/api`.
- Finding: `cmd/api` is `package main`, which nothing imports, so its in-package tests can use `seed.Main` without
  the import cycle that keeps other packages' seeded tests external (M1 above). The seeded template is built lazily,
  only by the tests that call `testdb.NewSeeded` (`TestFarmReadsOnSeededData`, `BenchmarkFarmReads`).
- Consequence: `cmd/api`'s TestMain is `seed.Main(m)`; every other test there keeps `testdb.New`.

### M2 read latency vs §11.6                           status: verified (2026-11-27, M2 T8)
- SPEC: §11.6 (p95: `GET /api/table` page ≤ 300 ms, load-more ≤ 200 ms, summary/home ≤ 400 ms)
- Library / version: `BenchmarkFarmReads` (cmd/api), PostgreSQL 16.16 in testcontainers (Docker Desktop), seeded data
- Checked: `go test -run '^$' -bench FarmReads -benchtime 200x ./cmd/api` (no `-race`), Apple M5 Max, the owner,
  200 requests each over a socket through the whole chain (session check, service, SQL, JSON), 18.11.2026.
- Finding (p50 / p95 per request):
  | read | p50 | p95 | §11.6 target |
  |---|---|---|---|
  | `GET /api/table` Hîrbovăț page 1 (SAPT 56–59, grain day) | 12.9 ms | 15.1 ms | ≤ 300 ms |
  | load-more `before=56` (SAPT 52–55, totals over 52–59) | 14.7 ms | 16.0 ms | ≤ 200 ms |
  | whole cycle, `grain=week&count=40` (SAPT 20–59) | 27.5 ms | 29.9 ms | – |
  | `GET /api/farms/{id}/page` Hîrbovăț | 7.5 ms | 8.0 ms | – |
  | `GET /api/farms/{id}/summary` Hîrbovăț (laying, readout series over 40 weeks) | 65.0 ms | 73.1 ms | ≤ 400 ms |
  | `GET /api/farms/{id}/summary` Telița (growth) | 17.7 ms | 22.1 ms | ≤ 400 ms |
  | `GET /api/bootstrap` | 1.1 ms | 1.8 ms | – |
- Consequence: every M2 read is well inside §11.6 on the seeded data; the laying summary (its many statements and
  the 40-week `WeekSeries`) is the slowest at about a fifth of its budget. §11.6's table target names detail
  "Compartimente", which arrives in M6: rerun the benchmark then (and on production-sized data, ≤ 5 years). Under
  `-race` the times are several times higher and are not a gate.

## M3

### pg_notify inside a transaction                     status: verified (2026-11-27, M3 T3)
- SPEC: §4.11, §9, §12.5 (M3 D1)
- Library / version: PostgreSQL 16.16 (testcontainers), pgx v5.13.0 `(*pgx.Conn).WaitForNotification`
- Checked: `internal/live` `TestEmitCommit` / `TestEmitRollback`: a separate connection runs `LISTEN live_event`;
  `live.Emit` in an open il_app transaction; `WaitForNotification` with a 300 ms timeout before the commit, 5 s after.
  pgx source (`pgconn.peekMessage`): a timeout ends the wait without closing the connection, so the same listener
  waits again.
- Finding: no notification (and no visible row) before the commit; one notification whose payload is the new
  `live_event.id` right after it; none after a rollback. `insert … returning id` and `pg_notify` run as one statement
  (`EmitLiveEvent`: a CTE with `cross join lateral pg_notify(…)`), which sqlc v1.31.1 accepts (`:one`, `int64`).
- Consequence: `live.Emit` writes one statement per event; the M11 Listener can rely on "notified ⇒ committed".

### A 23505 inside pgx.BeginTxFunc                     status: verified (2026-11-27, M3 T3)
- SPEC: §12.5 (M3 D2)
- Library / version: PostgreSQL 16.16, pgx v5.13.0, `internal/db.InTx`
- Checked: psql on PostgreSQL 16.16 (a duplicate insert, then `select 1` in the same transaction);
  `internal/entries` `TestCreateOnConflict` and `TestCreateKeyConstraint`.
- Finding: after a unique violation PostgreSQL answers every further statement of the transaction with
  `25P02 current transaction is aborted`, so no lookup can run inside it. `BeginTxFunc` rolls back and returns the
  callback's error unwrapped (`*pgconn.PgError`); `InTx` turns it into `*pgerr.ConstraintError` (`Constraint` = the
  index name, e.g. `entry_client_request_uq`, `farm_name_uq`), still `errors.As`-able to `*pgconn.PgError`.
- Consequence: `entries.Runner.Create` maps the key constraints (`entry_client_request_uq`, `request_replay_pkey`)
  and the form's own (`Create.OnConflict`, e.g. `feed_allocation_uq`) after `InTx` returns, on the pool.

### hashtextextended for the farm locks                status: verified (2026-11-27, M3 T3)
- SPEC: §12.1, §12.5 (`LockFarm`)
- Library / version: PostgreSQL 16.16
- Checked: `select hashtextextended(…, 0)` in psql and in `internal/ledger` `TestLockFarms` (asserts the two test
  ids differ); `pg_locks` for the advisory locks held.
- Finding: `hashtextextended(text, bigint) → bigint` exists in PostgreSQL 16; `LockFarms(b, a, b)` holds exactly two
  advisory locks, taken a then b; a second transaction locking `a` waits until the first commits.
- Consequence: the 64-bit key per farm id stays. Two farm ids whose hashes collide would only serialise more than
  needed (never a missed lock).

### request_replay.body and entry.created_at round trips   status: verified (2026-11-27, M3 T3)
- SPEC: §4.11, §7.0, §12.5 (M3 D3)
- Library / version: sqlc v1.31.1 (pgx/v5), pgx v5.13.0
- Checked: the generated `dbq` types; `internal/entries` `TestCreateSaves`, `TestCreateReplay`,
  `TestCreateConcurrentSameKey`.
- Finding: `bytea` maps to `[]byte` and comes back byte-exact (the stored body equals the 201 body, trailing newline
  of `httpx.Marshal` included, and a replay one minute later on the clock is the same bytes). `entry.created_at`
  from the frozen clock reads back equal; the version string is `2026-11-18T10:00:00.000000Z`, the same from the
  row's `coalesce(updated_at, created_at)`. The new queries' types: `uuid[]` → `[]uuid.UUID`, `jsonb` params →
  `[]byte` (nil = SQL null), `client_request_id` → `*uuid.UUID` in `InsertEntry`, `uuid.UUID` where cast `::uuid`,
  nullable `entry_kind` → `*dbq.EntryKind`, `status smallint` → `int16`.
- Consequence: the replay stores `httpx.Marshal` output and `WriteRaw` sends it unchanged. `entries.version`
  formats the version (fixed width, microseconds, UTC), as the SPEC §12.5 sketch and its "Version" note name it.

### numeric(6,1) rounds g silently (Q9)               status: verified (2026-11-27, M3 T4)
- SPEC: §5.15, §6.3 H1; M3 Q9
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`)
- Checked: `insert into t values (160.25), (160.35), (300.04)` into a `numeric(6,1) check (g between 1 and 300)`
  column, then `300.05`.
- Finding: the cast rounds half away from zero before the check: 160.25 → 160.3, 160.35 → 160.4, 300.04 → 300.0
  (accepted), 300.05 → 300.1 (refused by the check). Nothing tells the client its value changed.
- Consequence: `FeedDailyCreateRequest.Validate` refuses a g with more than one decimal (`rows[i].g`, `out_of_range`,
  "Datele trimise nu sunt valide.") and checks 1–300 on the value as sent, so the stored g always equals the typed
  one (`TestFeedDailyValidate`).

### Embedded WriteMeta in a create body under encoding/json/v2   status: verified (2026-11-27, M3 T4)
- SPEC: §7.0a (WriteMeta "fields are promoted in JSON"), §7.8
- Library / version: Go 1.27.4 `encoding/json/v2` with `json.DefaultOptionsV1()` (`httpx.Decode`)
- Checked: `TestFeedDailyHandler` and `TestCreateFeedDailySeeded` decode `{"farmId", "date", "clientRequestId",
  "rows"}` into `FeedDailyCreateRequest` (which embeds `httpx.WriteMeta` without a tag) and replay on the key;
  `{"rows":[{"grams":160}]}` gives `unknown_field` on `rows[0].grams`.
- Finding: an untagged embedded struct is inlined (its members are top-level JSON members), and
  `RejectUnknownMembers` still applies inside slices of structs with the full path.
- Consequence: every create request embeds `httpx.WriteMeta` as §7.8 shows; no `inline` tag is needed.

### Stock reader plan on the seeded data (D7 shape)       status: verified (2026-11-27, M3 T1; recorded in T8)
- SPEC: §5.8, §11.6; plan M3 D7, ARC-6
- Library / version: PostgreSQL 16.16 (testcontainers), seeded template (history import + dev seed)
- Checked (T1): `EXPLAIN ANALYZE` of `CalcStockEnd` (db/queries/calc.sql) for Hîrbovăț on 18.11.2026; the timings of
  `calc.ReadStockDays` (stock + window + consumption + days left) and `calc.StockSeries` over 01.01–18.11.2026.
- Finding: the D7 shape (Σ deliveries − Σ allocation kg + Σ adjustments with an explicit day; alive_start computed
  once per allocation as a window over the leaf deltas, not a per-row lateral sum; no `v_feed_stock`,
  `v_feed_consumption`, `v_section_sex_day`, no `app_today()`) runs over the farm's whole history in about 28.8 ms
  execution for `CalcStockEnd`; `ReadStockDays` takes about 32–40 ms; `StockSeries` 01.01–18.11 about 14 ms.
  `grep -nE "app_today|v_section_sex_day|v_farm_sex_day|v_egg_day|v_feed_consumption|v_feed_stock"` over the M3
  query files (`entries`, `forms`, `ledger`, `audit`, `live`, `replay`, `reports`) and `periodtable/feedsql.go`
  prints nothing.
- Consequence: H5 (the lowest stock from the save's date to today) and the stock rows of the form state, the summary
  and `reports/feed` read the whole history on every call and stay well inside §11.6 on the seeded data (latency
  below). A per-type `from` bound is the next step if production data makes them slow.

### Consum (view=report-feed) on the seeded data          status: verified (2026-11-27, M3 T7; recorded in T8)
- SPEC: §7.4 report-feed, §7.12, §5.7, §11.6; plan M3 D11, Q2, Q8
- Library / version: PostgreSQL 16.16, pgx v5.13.0 `QueryTracer`
- Checked: `internal/periodtable` `TestConsumStatements` (statement count per page), `TestConsumSeeded` (the board
  figures of SAPT 56–59), `BenchmarkFarmReads/consum-*` (below).
- Finding: a page is the cycle read, one Consum day statement (`feedsql.go`: per farm-day and per leaf section ×
  day the kg ♀ · ♂, the bird-days on fed days, the birds at the start and the missing keys), the guide weeks (only with a guide) and the settings: at most 4 statements
  (`CalcFarmCycles`, `PeriodTableFeedDays`, `CalcGuideWeeks`, `CalcSettings`). The farm day g is the register's g (Σ kg ÷ Σ kg/g, user answer to T7's question, §5.7), week,
  section and period g are kg ÷ bird-days. "lipsă" is computed on every day of the period, today's only from
  `missing.from_hour`; the D163 line is derived from the loaded days only, so it appears on the pages whose weeks
  hold those days (SAPT 56–57 for Hîrbovăț).
- Consequence: Consum costs about what the Rezumat page costs (below). `notes[]` varies with the loaded weeks, so the
  client shows the notes of the latest response.

### M3 latency vs §11.6                                   status: verified (2026-11-27, M3 T8)
- SPEC: §11.6 (p95: table page ≤ 300 ms, load-more ≤ 200 ms, summary/home ≤ 400 ms, any save ≤ 300 ms)
- Library / version: `BenchmarkFarmReads` (cmd/api), PostgreSQL 16.16 in testcontainers (Docker Desktop), seeded data
- Checked: `go test -run '^$' -bench FarmReads -benchtime 200x ./cmd/api` (no `-race`), Apple M5 Max, the owner,
  200 requests each over a socket through the whole chain, 18.11.2026. The save is a real save of Hîrbovăț's 8 rows
  of 18.11 (§7.8's example); before each request, outside the timed part, the day's live entry is soft-deleted (so
  soft-deleted rows pile up over the run, a slight pessimisation). The dry run is the same save rolled back.
  Other test binaries were running on the machine at the same time, so the p95s are noisy.
- Finding (p50 / p95 per request):
  | request | p50 | p95 | §11.6 target |
  |---|---|---|---|
  | `GET /api/forms/feed-daily` Hîrbovăț 18.11 (8 rows, stock) | 62.7 ms | 75.6 ms | – |
  | `POST /api/entries/feed-daily` 8 rows (lock, H2–H5, inserts, audit, live, replay) | 32.5 ms | 35.8 ms | ≤ 300 ms |
  | the same as a dry run (rolled back) | 31.3 ms | 37.5 ms | ≤ 300 ms |
  | `GET /api/reports/feed` owner, every farm | 40.4 ms | 61.5 ms | – |
  | `GET /api/table?view=report-feed` Hîrbovăț page 1 (SAPT 56–59) | 34.1 ms | 56.8 ms | ≤ 300 ms |
  | Consum load-more `before=56` | 34.5 ms | 53.1 ms | ≤ 200 ms |
  | `GET /api/farms/{id}/summary` Hîrbovăț (now with `feedDaysLeft`) | 105.0 ms | 130.4 ms | ≤ 400 ms |
  | `GET /api/table?view=farm` page 1 (M2, for comparison) | 20.6 ms | 32.3 ms | ≤ 300 ms |
- Consequence: every M3 route is well inside §11.6 on the seeded data. The laying summary grew from 65 ms (M2) to
  about 105 ms p50 with the stock and days-left reads; the form state is the heaviest M3 read (the section × sex
  rows plus the stock over the whole history). Rerun on production-sized data (≤ 5 years) before M6.

## M4

### `json.RawMessage` request fields: null vs absent        status: verified (2026-11-28, M4 T5)
- SPEC: §6.7 (a manager's request *containing* price fields → 403 `PRICE_FORBIDDEN`), M4 D5, Q9
- Library / version: Go 1.27.4 `encoding/json/v2` with `json.DefaultOptionsV1()` (the `httpx.Decode` options)
- Checked: a throwaway test decoding `{"b":1}`, `{"a":null}`, `{"a":0}`, `{"a":"x"}`, `{"a":{…}}`, `{"a":[1]}` into a
  struct with `A json.RawMessage` through `httpx.Decode`; kept as `entries.TestCreateDeliveryPriceFields` (manager
  with `"pricePerKg": null` → 403, owner with both null → 400 on both paths).
- Finding: an absent member leaves the field nil; any present member, `null` included, gives its raw bytes (`null` →
  `"null"`, length 4). No value is refused at decode time, so a price field is never an unknown-field 400 for a manager.
- Consequence: `DeliveryCreateRequest.PricePerKg` / `TotalLei` are `json.RawMessage`; "present" is `!= nil`.

### numeric(12,4) / numeric(14,2) on a price update        status: verified (2026-11-28, M4 T4)
- SPEC: §6.8, §7.13 (M4 D3: level-1 bounds before the update)
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`)
- Checked: a throwaway container: `insert` of `8.12345` into `numeric(12,4)`, `8000.125` into `numeric(14,2)`, `10^8`
  and `10^12` into each; `prices.TestSetValidation` (5 / 3 decimals, a value at 10^8 → 400 before any write).
- Finding: the column's typmod rounds **silently** (half away from zero): 8.12345 → 8.1235, 8000.125 → 8000.13. A value
  that rounds to 10^8 / 10^12 or more fails with `22003 numeric field overflow` ("A field with precision 12, scale 4
  must round to an absolute value less than 10^8").
- Consequence: `calc.DerivePrice` refuses more than 4 / 2 decimals and values outside the columns (typed or derived),
  so `PricesSet` / `PricesChange` never round or overflow; a `22003` reaching `WriteError` would be a bug (500).

### shopspring/decimal division and rounding for price derivation   status: verified (2026-11-28, M4 T2)
- SPEC: §6.8 (`price = total ÷ kg`, 4 decimals; `total = round(kg × price, 2)`), §5.15 (half away from zero)
- Library / version: `github.com/shopspring/decimal` v1.6.0
- Checked: `go doc decimal.Decimal.DivRound`, `Decimal.Round`, `Decimal.Truncate`; `TestDerivePrice` half cases.
- Finding: `DivRound(d2, 4)` divides exactly (quotient + remainder) and rounds the 5th decimal half away from zero,
  so it never double-rounds through `DivisionPrecision` (16 digits) the way `Div(…).Round(4)` could: 0,50 ÷ 10 000 →
  0,0001; 2 ÷ 3 → 0,6667; 199 000 ÷ 25 640 → 7,7613. `Mul` is exact, then `Round(2)` (half away from zero): 0,5 × 0,01
  → 0,01; 25 640 × 7,74 → 198 453,60. `v.Equal(v.Truncate(n))` tells "more than n decimals" apart from trailing
  zeros ("7.740000" has 2).
- Consequence: `calc.DerivePrice` uses `DivRound` for the price per kg and `Mul(…).Round(2)` for the total; a typed or
  derived value that rounds to 0 or reaches 10^8 lei/kg (`numeric(12,4)`) / 10^12 lei (`numeric(14,2)`) is
  `ErrPriceRange`, so the update never meets the column's overflow or `> 0` check.

### priced_at = audit_log.at after a round trip            status: verified (2026-11-28, M4 T4)
- SPEC: §7.13 price undo (M4 D3, D4: the undo matches "still the prices of this save" on the instant)
- Library / version: pgx/v5 v5.13.0, PostgreSQL 16.16
- Checked: the throwaway container above (`'… 12:00:00.123456789+02'` stored as `.123457`: PostgreSQL **rounds** to
  microseconds); `prices.TestSet` with a clock at 12:00:00.123456789: the two rows' `priced_at` equal the
  `price_set` row's `at` in SQL and the undo of that batch succeeds.
- Finding: both columns are written from the same Go `time.Time` in one transaction, so they are equal either way; the
  service truncates the clock to microseconds first (`Service.now`) so the Go value is also the stored one.
- Consequence: `PricesUndo` matches `priced_at = audit.at and priced_by = caller`; the Go check uses `time.Equal`.

### Price undo token expiry across DST                     status: verified (2026-11-28, M4 T4)
- SPEC: §8.5, §7.13 (valid until 23:59 of the save day), M4 D4
- Library / version: Go 1.27.4 `time.Date` with the embedded `Europe/Chisinau` zone (`timex.Chisinau`)
- Checked: `prices.TestUndoExpiry`: saves at 18.11 00:00 / 12:00 / 23:59:59, at 25.10.2026 01:30 +03:00 (the day
  clocks go back), at 25.10 12:00 +02:00 and at 29.03.2026 01:00 (clocks go forward).
- Finding: `timex.DayOf(now).AddDays(1).Start()` is 00:00 local of the next day in every case; 25.10.2026 lasts 25 h.
  `tokens.Verify` accepts while `now < exp`, so 23:59:59 is valid and 00:00 is `ErrExpired`.
- Consequence: `prices.undoExpiry`; an expired token is `409 STALE` "Nu se mai poate anula: ziua salvării s-a încheiat."
  (tested with the clock at 19.11 00:00).

### audit_log.id through sqlc `returning id`              status: verified (2026-11-28, M4 T1)
- SPEC: §4.10, §8.5 (the price undo token names its audit row, M4 D4)
- Library / version: sqlc v1.31.1, pgx/v5 v5.13.0
- Checked: the generated `dbq.InsertAuditLogID` (`:one … returning id`); `internal/audit` `TestWriteID` writes rows as
  `il_app` and reads them back by the returned id.
- Finding: `bigserial` is generated as `int64`; the id is the row's, later rows get larger ids, and `il_app` needs no
  sequence grant beyond `0002_roles.sql`'s (the insert already worked with the default). The generated
  `InsertAuditLogIDParams` has the same fields as `InsertAuditLogParams`, so `audit.WriteID` converts one into the other.
- Consequence: `audit.WriteID(ctx, q, Row) (int64, error)`; `audit.Write` keeps `InsertAuditLog` (so the M3 save
  tracers keep their statement names).

### select … for update on feed_delivery under il_app       status: verified (2026-11-28, M4 T4)
- SPEC: §12.1 (farm advisory locks), M4 D3
- Library / version: PostgreSQL 16.16, `0002_roles.sql` grants
- Checked: every `internal/prices` test runs as `il_app` (`testdb`); `TestSetConcurrent` sends two batches on one
  delivery through a barrier; `TestSetStatements` records the order.
- Finding: `select … for update of fd` needs `UPDATE` on `feed_delivery`, which `il_app` has; `of fd` keeps the lock off
  the joined `entry` and `feed_type` rows. The second batch waits on the farm advisory lock, then reads the row priced
  → `409 STALE`; exactly one 200, no deadlock, no 500. A batch is 9 statements: begin, `PricesDeliveryFarms`,
  `LockFarm` per farm, `PricesLockDeliveries`, one `PricesSet` for every row, `InsertAuditLogID`, `EmitLiveEvent`,
  commit (plus `PricesDeliveryRefs` before the transaction for the level-1 messages).
- Consequence: no migration; the farm lock comes first so the order is the same as every other save's.

### Series placement of migrated history                status: verified (2026-11-28, M4 T2)
- SPEC: §5.9 (series total ÷ series placement ♀ + ♂)
- Library / version: seeded test DB (`seed.Main`, extracts to 18.11.2026)
- Checked: `calc.SeriesPlacement`, `calc.ReadDeliveries`, `calc.EggsBetween` and `calc.FarmBase` on the seed (a
  throwaway seeded test, not kept; T8's goldens 29 and 31 keep the figures).
- Finding: the migration puts Telița's 07.10.2025 placement in its **migration** entry (`entry.series_id` null), so
  "Σ placement rows of the series' placement entries" reads 0. Linking by cycle (placement rows dated inside a cycle
  of the series at their farm; an app placement entry counts only for its own series) gives Seria 2026 ♀ 28 080 ·
  ♂ 3 510 = 31 590. On the same seed: Hîrbovăț's Seria 2026 range (29.01.2026–18.11.2026) has 69 deliveries,
  ♀ 1 114 110 · ♂ 78 530 kg, 65 priced 1 174 480 kg · 9 562 437 lei, 4 unpriced 18 160 kg (17.02 Breeder 2 2 000,
  17.02 Cocoși 1 000, 14.03 Cocoși 6 160, 12.11 Breeder 2 9 000); Telița (…–28.02.2026) 13 deliveries, 263 740 kg
  (type "ambele sexe"), all priced, 2 031 768 lei; eggs Hîrbovăț 5 073 155; `FarmBase` Telița 31 590 (28 080 · 3 510),
  Hîrbovăț 29 907 (26 883 · 3 024).
- Consequence: `CalcSeriesPlacement` joins `cycle` → `bird_event` (type `placement`) by farm and date. Golden 29 and
  the golden 31 inputs reproduce.

### calc.FarmBase for the Seria 2026 cycles              status: verified (2026-11-28, M4 T2; rechecked in T7)
- SPEC: §5.9 (lei/pasăre ÷ the birds at the cycle start = the §5.5 farm base), golden 31
- Library / version: seeded test DB (`seed.Main`), PostgreSQL 16.16
- Checked: T2's throwaway seeded test (entry above); in T7 a throwaway `cmd/api` test calling `calc.FarmBase` for
  Telița from 07.10.2025 and Hîrbovăț from 22.02.2026 to 18.11.2026; `TestDeliveryPriceChainSeeded`'s Cost lines.
- Finding: Telița ♀ 28 080 · ♂ 3 510 = 31 590 (the A11 register adjustments of its closing are not inflows);
  Hîrbovăț ♀ 26 883 · ♂ 3 024 = 29 907 (the transfers from Telița, 22–28.02). The Cost rows over HTTP give
  64,32 and 319,74 lei/pasăre, golden 31.
- Consequence: `reports` divides by `FarmBase` (batched in `ReportsCostInputs`); no change.

### calc.ReadStockDays on a farm without birds            status: verified (2026-11-28, M4 T7)
- SPEC: §5.8, §7.8 delivery form state (M4 Q14)
- Library / version: seeded test DB, PostgreSQL 16.16
- Checked: a throwaway `cmd/api` test calling `calc.ReadStockDays(Telița, 18.11.2026)` with the seeded settings;
  `entries.TestBuildDeliveryFormSeeded` and `TestFarmReadsOnSeededData` (`GET /api/forms/delivery` for Telița, 200).
- Finding: no error. With no section holding birds the window ends today (16–18.11) and every type's average is 0:
  Grower and Starter `days: null`, lamp oprit (`no_consumption`); Pre-ouat (below 0) `days 0`, run-out 18.11, lamp
  abatere (`stock_negative`). The delivery form never calls it for Telița (no open cycle → `stock: []`, `cycle: null`).
- Consequence: no guard needed; the form keeps `stock: []` for a farm without an open cycle (§5.8).

### Telița's computed stock now (the workbook's −716 kg)   status: verified (2026-11-28, M4 T7)
- SPEC: §5.8 (an empty farm's leftover is never shown), §6.7 (a delivery Toast shows the stock at the end of its date)
- Library / version: seeded test DB, PostgreSQL 16.16
- Checked: the throwaway test above, `calc.StockAt(Telița, 18.11.2026)`.
- Finding: Grower 14 637 kg (last move 19.01.2026), Pre-ouat −22 462 kg (26.02.2026), Starter 7 109 kg
  (13.11.2025): Σ −716 kg, the workbook's figure. No screen shows it, but a new delivery to Telița puts this
  leftover into its Toast (e.g. 9 000 kg Pre-ouat → "stoc Telița: −13 462 kg").
- Consequence: left as is (user answer 28.11.2026: logged for the end review, plan Risks).

### Livrări keyset page and the report's statements on the seed   status: verified (2026-11-28, M4 T3)
- SPEC: §7.12 (Livrări rows, `nextCursor`), M4 D6, Q7; T3 criterion 3 (≤ 8 statements for the first page, 2 for a
  cursor page)
- Library / version: PostgreSQL 16 (testcontainers `postgres:16`), seeded test DB (`seed.Main`), pgx/v5 tracer
- Checked: `EXPLAIN ANALYZE` of `ReportsDeliveryRows` on the seed (owner, both farms, Seria 2026 ranges, limit 13) in a
  throwaway test (not kept); `reports.TestFeedStatementsSeeded` (statement names through a `pgx.QueryTracer`);
  `reports.TestFeedPagesSeeded` (82 rows over 7 pages, no repeat); `reports.TestFeedPagesLimit` (three deliveries
  tied on date, farm and type, pages of one row).
- Finding: the plan is a bitmap scan of `feed_delivery_farm_type_date_idx` (82 live rows) hashed against the
  `unnest` ranges, then a top-N heapsort on `date desc, farm name_key, type name_key, id`: 0,7 ms execution. The
  keyset predicate `(f.name_key, ft.name_key, fd.id) > (…)` on the cursor day compares uuids bytewise (= their
  lowercase text order), so ties on (date, farm, type) are ordered by id and no page boundary drops or repeats a
  row. The owner's first page runs 8 statements (`ReportsFeedCycles`, `CalcSettings`, `CalcStockEnd`,
  `CalcFeedDayComplete`, `CalcConsumption`, `CalcDeliveries`, `ReportsDeliveryRows`, `ReportsCostInputs`), about
  48 ms per build on a laptop without `-race`; a cursor page 2 (`ReportsFeedCycles`, `ReportsDeliveryRows`).
- Consequence: no new index. `ReportsCostInputs` batches `calc.FarmBase`, `calc.EggsBetween` and
  `calc.SeriesPlacement` into one statement to stay within 8; `reports.TestCostInputsMatchCalc` keeps it equal to
  those readers on the seed (Telița 28 080 · 3 510, Hîrbovăț 26 883 · 3 024 and 5 073 155 eggs, series 31 590).

### Delivery stockAfter on the seed (the planner's 21 119,3)   status: verified (2026-11-28, M4 T5; over HTTP in T7)
- SPEC: §6.7 (stock at the end of the delivery date, M4 Q13)
- Library / version: seeded test DB, PostgreSQL 16.16
- Checked: `entries.TestCreateDeliverySeeded` (oracle `calc.StockAt(12.11)` after the save) and `cmd/api`
  `TestDeliveryPriceChainSeeded` (the same re-save as Ion Rusu through the whole server).
- Finding: with the seeded 12.11.2026 delivery soft-deleted, the form's Breeder 2 stock now is 22 664,9 kg
  (31 664,9 − 9 000); the re-save answers `stockAfter` 21 119,3 and "Livrare adăugată · 9 000 kg Breeder 2 · stoc
  Hîrbovăț: 21 119 kg · fără preț"; the stock now is golden 27's 31 664,9 again. The boards' 16 140 / 25 140 kg are
  D39/D73 state examples, not reproducible on the seed.
- Consequence: the tests use `calc.StockAt` as the oracle; SPEC §6.7 quotes 21 119,3 as the seed's figure.

### M4 latency vs §11.6                                   status: verified (2026-11-28, M4 T7)
- SPEC: §11.6 (p95: summary/home ≤ 400 ms, any save ≤ 300 ms; the series page and Rapoarte › Hrană are page reads,
  held to the summary's 400 ms, plan Architecture notes)
- Library / version: `BenchmarkFarmReads` (cmd/api), PostgreSQL 16.16 in testcontainers (Docker Desktop), seeded data
- Checked: `go test -run '^$' -bench FarmReads -benchtime 200x ./cmd/api` (no `-race`), Apple M5 Max, the owner, 200
  requests each over a socket through the whole chain, 18.11.2026; three runs for the series page. The delivery save
  is a real save (a new 9 000 kg Breeder 2 delivery on 18.11 each time); the price save prices the seeded 12.11
  delivery, its price cleared before each request outside the timed part. The writes run after every read.
- Finding (p50 / p95 per request, the full run):
  | request | p50 | p95 | §11.6 target |
  |---|---|---|---|
  | `GET /api/series/{id}/page` Seria 2026, owner (two lanes, two panels with `BuildCycleStats`) | 104.9 ms | 139.9 ms | ≤ 400 ms |
  | `GET /api/reports/feed` owner, every farm, first page (Stoc, Livrări, Cost; 8 statements) | 41.3 ms | 53.7 ms | ≤ 400 ms |
  | the same with `cursor` (page 2: 2 statements) | 0.9 ms | 1.1 ms | ≤ 200 ms |
  | `GET /api/forms/delivery` Hîrbovăț | 11.8 ms | 16.6 ms | – |
  | `GET /api/deliveries?priced=false` | 0.5 ms | 0.7 ms | – |
  | `POST /api/entries/delivery` (11 statements + begin/commit) | 6.4 ms | 7.1 ms | ≤ 300 ms |
  | `POST /api/deliveries/prices`, one delivery | 1.4 ms | 2.7 ms | ≤ 300 ms |
  | `GET /api/farms/{id}/summary` Hîrbovăț (M3, for comparison) | 97.8 ms | 108.0 ms | ≤ 400 ms |
  The series page varied between runs (p50 / p95: 41.9 / 130.6, 84.7 / 107.8, 104.9 / 139.9 ms); it is the summary's
  stats once per panel, so it costs about one laying summary plus one closed growth cycle's stats.
- Consequence: every M4 route is inside §11.6 on the seeded data, the series page with about 3× headroom at p95.
  If production-sized data (≤ 5 years) brings it near 400 ms, the plan's next step is a per-panel snapshot or a slimmer
  stats read (plan Risks). Rerun before M6.

## M5

### Delta-based `CheckCounts` vs the dense view, and its plan      status: verified (2026-11-28, M5 T2)
- SPEC: §6.1 steps 2–3, plan M5-D4 (ARC-6: no `v_section_sex_day`, explicit `today`)
- Library / version: PostgreSQL 16.15 (`postgres:16`), sqlc v1.31.1, the seeded test database
- Checked: `TestCheckCountsSeeded` and `TestCheckCountsMatchesView` (`internal/ledger/counts_seeded_test.go`): every
  Hîrbovăț bird-holding section × sex, `from` = 22.02, 01.06, 03.06, 05.06, 17.11 and 18.11.2026, against
  `v_section_sex_day.alive_end < 0` grouped per pair (first day and its count, last day, lowest count, today's count)
  with `app.today = 2026-11-18`; negative days added to the seed: a 4 289 sale on H5.2 ♀ 17.11 (§6.1's 4 292
  correction) and an H6.1 ♂ −100 000 / +100 000 adjustment pair on 01.06 / 05.06. `EXPLAIN (ANALYZE, BUFFERS)` of
  `NegativeCounts` for H5.2 ♀ from 22.02.2026 (a temporary test, not kept).
- Finding: on the plain seed both report no negative day. With the added rows both agree on every pair and `from`;
  H5.2 ♀ from 17.11 = first 17.11 at −6, last 18.11, lowest −8, today −8, so the bound for 4 292 is 4 284. sqlc does
  not resolve the multi-argument `unnest(a, b) with ordinality`, so the query indexes two parallel arrays with
  `generate_subscripts`, and the sex array is `text[]` cast to `sex` (pgx has no encode plan for an unregistered
  enum array). Plan: `section_id = any($ids)` is pushed into the view (index scan on
  `bird_event_section_sex_date_idx`, 541 rows for H5.2 ♀), 537 event days, one sort and one window; execution
  3.4 ms, planning 1.0 ms (≤ 30 ms asked). `TestCheckCountsSeededTiming` logs about 2 ms per call through pgx.
- Consequence: `ledger.CheckCounts(ctx, db dbq.DBTX, affected, from, today)` is the §6.1 check of every M5 write and
  of golden row 37; it never reads `app_today()`, so it holds under the frozen clock and inside the import tx.

### `audit_log.changes` with number / string / null values      status: verified (2026-11-28, M5 T1)
- SPEC: §4.10, §7.8 (`Change`), plan M5-D9, Q12
- Library / version: PostgreSQL 16 (`postgres:16`), `encoding/json` (Go 1.27.4), pgx v5 (`[]byte` ↔ `jsonb`)
- Checked: `TestChangesRoundTripJSONB` (`internal/audit/change_test.go`): `audit.Write` of four `audit.Change` rows
  (int 1 → 3, text "boală" → "șchiopătare", null → 67.04, −2 → null) as il_app, read back as `jsonb` bytes and decoded
  into `[]audit.Change`; `TestChangeSeedShape` against the M1 seed's private `auditChange`.
- Finding: jsonb keeps numbers as numbers (67.04, −2), strings as strings and `null` as `null`; key order changes
  (jsonb sorts keys) but decoding is by name, so every `Change` comes back equal. A `Value` holds a number, a string or
  null; a bool, an object or an array fails to decode. Numbers go out as `num.Num` (at most 4 decimals). The §4.10
  example encodes byte for byte as the seed's `auditChange` (`section`, `sex`, `field` present there, `omitzero`
  only drops them when empty).
- Consequence: corrections (T6, T8), deletes and restores (T7) write `[]audit.Change`; T8 can swap the seed's
  `auditChange` for `audit.Change` without changing the seeded JSON.

### Monotonic version bump and `ifVersion` round trip      status: verified (2026-11-28, M5 T3)
- SPEC: §7.0 optimistic concurrency, §12.5 Version, plan M5-D3
- Library / version: PostgreSQL 16 (`postgres:16`), pgx v5 (`time.Time` ↔ `timestamptz`), Go 1.27.4 `time.Parse`
- Checked: `TestUpdateHeaderVersions` (`internal/entries/change_test.go`): an entry created at the frozen 12:00, two
  `UpdateEntryHeader` calls at the same frozen instant, each with the version string the previous answer returned,
  parsed back with `entries.ParseVersion` (RFC 3339, up to ns); then the first version again.
- Finding: `greatest($now, coalesce(updated_at, created_at) + interval '1 microsecond')` keeps µs precision through
  pgx: the versions are `…10:00:00.000001Z` and `…10:00:00.000002Z`; a version string parses back to the exact stored
  instant and compares equal in SQL; the stale one updates 0 rows (409 STALE, nothing written).
- Consequence: every M5 change moves the version through `ChangeTx.UpdateHeader`; no query sets `updated_at` with a
  plain `$now`.

### Entry row lock after the farm advisory locks, as il_app      status: verified (2026-11-28, M5 T3)
- SPEC: §12.1, plan M5-D2
- Library / version: PostgreSQL 16 (`postgres:16`), the `il_app` role (`0002_roles.sql`: select, insert, update on
  `entry`)
- Checked: `TestChangeLocksThenReadsThenClock`: a transaction holds farm A's advisory lock; `Runner.Change` on an
  entry of farm A waits (one ungranted lock in `pg_locks`) while another session takes `select … for update nowait`
  on the entry row successfully; after the holder commits the change runs with the clock read after the wait.
- Finding: `select … for update of e` works for `il_app` inside `InTx` (UPDATE privilege suffices); the row lock is
  taken only after the advisory locks, so the order is always farms (ascending) → entry row, the same direction as
  the M4 price writes (farms → `feed_delivery` rows): no lock-order inversion.
- Consequence: `Runner.Change` reads the entry's farms without a lock, locks them, then locks and re-checks the row.

### Zilnic rows in one statement each (`jsonb_to_recordset`), `total_eggs` on insert      status: verified (2026-11-28, M5 T5)
- SPEC: §4.7, §4.8, §12.5 (child inserts), plan M5 T5 criterion 6 (≤ 14 statements per save)
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`), sqlc v1.31.1, pgx v5, `shopspring/decimal`
- Checked: `DailyInsertBirdEvents` / `DailyInsertEggProduction` (`db/queries/daily.sql`) through
  `TestCreateDailySaves`, `TestCreateDailyEggsOnly`, `TestCreateDailyStatements` and `TestDailyInsertConstraintNames`
  (`internal/entries/daily_test.go`) as `il_app`.
- Finding: sqlc accepts `jsonb_to_recordset(sqlc.arg(rows)::jsonb) as r(… sex sex, type bird_event_type …)` and
  generates a `[]byte` parameter; enum and uuid columns cast from their JSON strings, JSON `null` gives SQL NULL (an
  empty egg field, a missing cull reason), and a `decimal.Decimal` (encoded as a quoted string, `"67.04"`) lands in
  `numeric(5,2)` exactly. `total_eggs` is generated on insert (H5: 13 + 417 + 27 + 3 415 = 3 872). A save with a key,
  bird values and eggs is 14 statements besides begin and commit; the bird_event_daily_uq / egg_production_uq
  violation of a batch insert still carries the constraint name for the after-transaction mapping.
- Consequence: the Zilnic save inserts all its bird rows and all its egg rows in two statements, whatever the number
  of sections.

### Soft delete and restore of child rows by id; restore against the partial unique indexes      status: verified (2026-11-28, M5 T7)
- SPEC: §4.7 (soft delete), §7.8 (delete, restore), plan M5-D7
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`), sqlc v1.31.1, pgx v5, the `il_app` role
- Checked: `EntrySoftDeleteRows` / `EntryRestoreRows` (`db/queries/entrydelete.sql`: four data-modifying CTEs, one per
  child table, in one statement) through `TestDeleteByAuthor`, `TestDeleteSection`, `TestRestoreKeyRetaken` and
  `TestRestoreKeepsSupersededRows` (`internal/entries/delete_test.go`) as `il_app`.
- Finding: `update … returning 1` in four CTEs runs in one statement under `il_app` (UPDATE grants only) and the
  outer count is every row changed. Un-deleting a `bird_event` row whose (section, date, sex, type) another live row
  holds fails `bird_event_daily_uq` with 23505 and the constraint name, as an insert would; a row soft-deleted by an
  earlier edit at the same frozen instant stays deleted because the restore names row ids from the delete's
  `old_values`, never `deleted_at`.
- Consequence: a delete and a restore write their child rows in one statement each; a retaken key is mapped after
  the transaction to 409 ALREADY_ENTERED with the holder (`EntryRestoreHolder`).

### Child rows changed in place (`UPDATE … FROM jsonb_to_recordset`), `total_eggs` after an update      status: verified (2026-11-28, M5 T6)
- SPEC: §4.7, §4.8, §6.15, §7.8 (PUT), plan M5-D6, Verify "Partial unique indexes" and "`egg_production.total_eggs`"
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`), sqlc v1.31.1, pgx v5, the `il_app` role
- Checked: `EntryUpdateBirdRows` / `EntryUpdateEggRows` (`db/queries/entryupdate.sql`, `:execrows`) through
  `TestUpdateDailyAuthorEdit`, `TestUpdateDailyRows`, `TestUpdateDailyCullReason`, `TestUpdateDailyEggs` and the undo
  tests (`TestUndoEditRows`, `TestUndoUpdateConflicts`) in `internal/entries`, as `il_app`.
- Finding: sqlc accepts `update … from jsonb_to_recordset(sqlc.arg(rows)::jsonb) as r(id uuid, qty integer,
  cull_reason cull_reason)` and reports the rows changed; the enum casts from its JSON string, JSON `null` clears a
  column. A value changed in place keeps its row id and its `bird_event_daily_uq` / `egg_production_uq` entry (no
  delete + insert of the same key is ever needed: a key present before and after is always an in-place change).
  `total_eggs` is recomputed by the UPDATE of one category (13 → 15 gives 15 with the other three at 0) and is never in
  the SET list. An undo un-deletes a row whose key another live row took meanwhile → 23505 with the constraint name
  (mapped to 409 ALREADY_ENTERED by `EntryRestoreHolder`).
- Consequence: a Zilnic PUT writes soft deletes, in-place changes and inserts in at most one statement each; a
  correction is 15 statements besides begin and commit (`TestUpdateDailyStatements`: 14 + the one per-row write).

### Z5 against §6.1 on a correction (the S16 4 292 refusal)      status: verified (2026-11-28, M5 T6)
- SPEC: §6.1 (Corectează "removal raised"), §6.2 Z5, §11.8 "Rules", plan M5-D6, Assumptions (bound 4 284)
- Library / version: the seeded test database (`TestUpdateDailySeeded`, `internal/entries/update_seeded_test.go`)
- Checked: H5.2 ♀ 17.11.2026 corrected to 1 by the owner, then Ion Rusu's dry run 1 → 3 and a typed 4 292.
- Finding: 4 292 also breaks Z5 on 17.11 (4 286 birds at the start of the day: "… cel mult 4 286"), which would hide
  the §6.1 answer the spec and the S16 board give. The dry run reproduces the §7.8 effects ("… se schimbă cu −2.",
  "Mortalitate · morți ♀ −5 → −7", "Hîrbovăț · ♀ azi 12 563 → 12 561"), the alive rows 4 285 → 4 283 / 4 283 → 4 281,
  `checkedDays` 2 and golden 33's single warning; the save's Toast is "Corecție salvată · H5.2 ♀ 1 → 3 · în viață ♀
  4 281".
- Consequence: on a PUT, Z5 refusals alone don't stop the plan: the rows are written and §6.1 runs; a pair §6.1 finds
  below 0 answers §6.1's field sentence and bound ("H5.2 ♀ 4 292: ar lăsa −8 găini azi, 18.11.2026. Scrie cel mult
  4 284.", banner "Corecția ar lăsa …"), a Z5 refusal stays only for a pair §6.1 lets through (a positive sexing error
  the same day). Z3, Z4, Z7 and Z9 still stop before any write.

### Feed and delivery rows changed in place; `closed_series_on` in the feed reads      status: verified (2026-11-28, M5 T8)
- SPEC: §4.8, §6.3, §6.7, §6.8, §7.8 (PUT), plan M5-D6, D12, Q11, Verify "Partial unique indexes"
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`), sqlc v1.31.1, pgx v5, shopspring/decimal, the
  `il_app` role
- Checked: `EntryUpdateFeedRows`, `EntryInsertFeedRows`, `EntryUpdateDeliveryRow` (`db/queries/entryupdate.sql`)
  through `TestUpdateFeedDaily*`, `TestUndoFeedUpdateRows`, `TestUpdateDelivery*`, `TestUndoDeliveryUpdateKeepsNewPrice`
  and the seeded `TestUpdateFeedDailySeeded` (`internal/entries`); `EntriesFeedSaveContext` and `FormsFeedHead` with
  `closed_series_on` through the unchanged M3 feed tests (`TestCreateFeedDaily*`, `TestBuildFeedForm*`).
- Finding: a g or type changed in place keeps the row id and its `feed_allocation_uq` entry; `g` from a JSON number
  (`num.Num`) lands in `numeric(6,1)` unchanged; a JSON `null` `kg_recorded` clears it. A Hrană zilnică correction of
  the seed's 18.11 save (H5.1 ♀ −2 g) moves the save from 2 457,9 kg to 2 449,4 kg (2 g × 4 264 hens) and its undo
  back. A priced delivery re-derived by `calc.DerivePrice` satisfies `feed_delivery`'s price check (both values set,
  `priced_at` kept): 400 kg at 7,74 lei/kg typed → 3 096 lei; 3 870 lei typed → 9,675 lei/kg. `closed_series_on(farm,
  day)` gives the same answer as the former cycle join with `series.status = 'closed'` (the closed Seria 2025 of the
  M3 fixtures: SERIES_CLOSED and the form's `lockedReason` unchanged).
- Consequence: a feed PUT writes soft deletes, in-place changes and inserts in one statement each; a corrected g
  charges g × birds (an imported row's `kg_recorded` is cleared only when its g changes). A delivery's undo keeps the
  typed price the row has now (a price changed in Prețuri after the correction stays; the other value is derived again
  for the kg put back). A register price (no `price_input`) keeps its total lei on a kg change (assumption, C6
  "invoice total").

### A DELETE with a JSON body: decoder, middleware, Go client, Caddy      status: verified (2026-11-28, M5 T9)
- SPEC: §7.8 (`DELETE /api/entries/:id` `{ reason?, sectionId?, dryRun? }`), §7.0a, §11.4, plan M5 Verify "DELETE with
  a JSON body"
- Library / version: Go 1.27.4 `net/http` (client and ServeMux), `httpx.Decode`, `httpx.ContentType`, `httpx.CSRF`;
  Caddy 2 `reverse_proxy` (compose `proxy`)
- Checked: `TestM5WritesContract` and `TestEveryWriteRouteChecksContentType` (`cmd/api`): `http.NewRequest("DELETE",
  …, body)` through the whole chain, an unknown member, a 65 KiB body, the Origin / `Sec-Fetch-Site` / Content-Type
  refusals, a valid dry run; `scripts/e2e-login.sh` step 3b (`make e2e`): a DELETE with `{"dryRun":true,"e2e":1}`
  through `https://localhost:8443`.
- Finding: Go's client sends a DELETE body (Content-Length set from the reader); `httpx.Decode` reads it as for POST
  (unknown member → 400 naming it, over 64 KiB → 413); the Content-Type rule and the CSRF Origin rule cover DELETE
  (they key on the method, not on POST); Caddy's `reverse_proxy` forwards the body unchanged.
- Consequence: no special case for DELETE anywhere; the route sits on the same `authed` chain as the other writes.

### The seed's 18.11 Zilnic entries (Q13 keys, S15 times)      status: verified (2026-11-28, M5 T9)
- SPEC: §11.8 concurrency (M5 Q13), §6.15 (S15 "Se șterge rândul salvat la 08:15"), plan M5 Verify "The seed's
  18.11 Zilnic entries"
- Library / version: the seeded test database (`testdb.NewSeeded`), a temporary query test (not kept)
- Checked: every live `daily` entry of Hîrbovăț on 18.11.2026 with its author, local creation time, live bird rows,
  egg rows and audit rows; live `cull` / `sexing_error` rows of H6.2 ♂ on 18.11.
- Finding: two entries by Dr. Ceban: 08:15 mortality of all four compartments and both sexes (H5.1 ♀ −1, H5.2 ♀ −2,
  every other value 0, so H6.2 ♂ holds a 0 mortality row), and 08:27 the eggs of H5 and H6 (two `egg_production`
  rows, no bird row). H6.2 ♂ has no cull and no sexing-error row on 18.11, so the concurrency test's two keys are
  free. Neither entry has an audit row (the seed writes audit rows only for the corrected 17.11 save), so Dr. Ceban's
  undo of his own seeded 18.11 save answers 409 STALE and the entry read shows `undo: false`; his own creates through
  the API are undoable (`TestZilnicChainSeeded`).
- Consequence: the S15 08:15 figures and the Q13 keys hold as planned; tests that need an undoable seeded save
  create it through the API first.

### `entries.Actions` under the frozen clock      status: verified (2026-11-28, M5 T9)
- SPEC: §3.2 windows (D70, D71), plan M5 Verify "`entries.Actions` with `created_at` from the frozen clock"
- Library / version: `timex.FixedClock(2026-11-18T12:00 Europe/Chisinau)`, the seeded database
- Checked: `TestZilnicChainSeeded` (`cmd/api`): the entry read of Dr. Ceban's seeded 08:15 save as Dr. Ceban, of the
  seeded 17.11 save as the owner and Ion Rusu; Ion Rusu's form state of 18.11 (`existing`); `TestAuthMatrix`: the
  17.11 entry of another vet.
- Finding: an entry whose `created_at` local day is the clock's day (the seed's 08:15 save, or one created by a test at
  12:00) is `edit: true, delete: true` for its author and `correct` only for a manager or the owner; the seeded 17.11
  save is `edit: false, correct: true, delete: true` for the owner and nothing for Dr. Ceban (a past day).
- Consequence: the windows read only `created_at` and the injected clock, never `now()` or `app_today()`.

### READ COMMITTED and the missing-lock test (§11.8 (3))      status: verified (2026-11-28, M5 T10)
- SPEC: §11.8 concurrency (1) and (3), plan M5-D8, Q13, Verify "READ COMMITTED visibility proving test (3)"
- Library / version: PostgreSQL 16.16 (`postgres:16.16-bookworm`, one container via `TEST_DATABASE_URL`), pgx/v5 pool
  (4 connections per test database), the seeded database
- Checked: `internal/entries/concurrency_test.go`: two Zilnic saves of Ion Rusu on H6.2 ♂ 18.11.2026 started together
  (A Sacrificare 4 boală, B Eroare sexare −4; the fixture first asserts H6.2 ♂ 93 at the start and 5 at the end of
  18.11 and no live cull / sexing-error row there). `TestConcurrentZilnicSavesHoldTheCount`: the first save to reach
  `Tx.CheckCounts` (via `Runner.SetBeforeCheck`) waits until `pg_locks` shows an ungranted advisory lock in the test's
  database, i.e. the other save is blocked on the farm lock while the first sits between its insert and its §6.1
  check. `TestConcurrentZilnicSavesWithoutTheLockBreakTheCount`: `Runner.SetLock` no-op and a two-party barrier in
  `beforeCheck` (both saves inserted, neither committed). `go test -race -count=20 -run 'TestConcurrentZilnic'
  ./internal/entries` (the nightly job's form): 40 runs, all pass.
- Finding: with the lock, the second save waits on `pg_advisory_xact_lock` until the first commits, then its
  `CheckCounts` (a new statement, so a new READ COMMITTED snapshot) sees the committed cull: one 201, one 422 whose
  refusal is H6.2 ♂ "… Scrie cel mult 1." with `max 1`; H6.2 ♂ ends 18.11 at 1 and `v_section_sex_day` has no row
  below 0. Without the lock, each `CheckCounts` sees only its own uncommitted rows (5 − 4 = 1), both pass, both answer
  201, and H6.2 ♂ ends 18.11 at −3 (one negative section × sex day). The two keys are different (cull, sexing_error),
  so `bird_event_daily_uq` never serialises them.
- Consequence: the farm advisory lock is what holds §6.1 under concurrency; READ COMMITTED is enough behind it (no
  SERIALIZABLE). The nightly job runs both tests 20 times; the opposite-direction transfer test (2) comes with M7.

### Goldens 33 and 37 on the bare import and on the dev seed      status: verified (2026-11-28, M5 T10)
- SPEC: §11.7 rows 33, 37, §10.3 (Verify inside the import transaction), plan M5-D11
- Library / version: `go run ./cmd/migrate-history` against a fresh compose-style PostgreSQL 16.16 (`deploy/initdb`
  roles, `api migrate up`), then `APP_ENV=dev … --replace --seed-dev`; `TestLoad` (Verify on the committed bare
  import); `TestGolden` (the seed)
- Checked: where the 17.11.2026 Zilnic values live: on the seed in Dr. Ceban's corrected `daily` entry (latest audit
  row: Ion Rusu's `update`, changes `[{key "H5.2 · găini moarte", old 1, new 3}]`), on the bare import in the farm's
  `migration` entry (no author, no update audit row). The Zilnic form state (`entries.BuildDailyForm`) shows both as
  the day's saved values.
- Finding: the bare import holds the register's 3 for H5.2 ♀ and 4 for H6.1 ♀ on 17.11, the same as the seed, so
  golden 33 (one Z6 warning, H6.1 4 vs mean 0,857) holds on both. The old value 1 of golden 37 is illustrative
  (§11.7, `illustrative-events-hirbovat.json` corrections[0].old_values) and exists only in the seed's audit row.
  Both imports exit 0 ("imported and verified"); Verify runs 38 checks (35 goldens).
- Consequence: both rows read the saved values through the form state; golden 37 takes the old value from the
  latest `update` audit row of the entry holding H5.2's values, or the illustrative 1 when that entry has no author
  (the register). An authored entry without an update row is an error, so a seed that lost its correction fails.

### M5 latency vs §11.6                                   status: verified (2026-11-28, M5 T9)
- SPEC: §11.6 (p95: any save ≤ 300 ms incl. §6.1 + audit + live; the form state is held to the summary's 400 ms)
- Library / version: `BenchmarkFarmReads` (cmd/api), PostgreSQL 16.16 (`postgres:16.16-bookworm`, one container via
  `TEST_DATABASE_URL`, Docker Desktop), seeded data
- Checked: `go test -run '^$' -bench 'FarmReads/(summary$|daily|correction|delete|restore)' -benchtime 200x ./cmd/api`
  (no `-race`), Apple M5 Max, the owner, 200 requests each over a socket through the whole chain, two runs. The Zilnic
  save re-saves Hîrbovăț's seeded 18.11 mortality (4 sections) after its live rows are soft-deleted outside the timed
  part; the correction moves H5.2 ♀ of the corrected 17.11 save 3 → 4 → 3 (body with the version just read, built
  outside the timed part); the delete dry run is the whole delete path rolled back; the delete and the restore of that
  save alternate (the other one done outside the timed part).
- Finding (p50 / p95 per request, two runs):
  | request | p50 | p95 | §11.6 target |
  |---|---|---|---|
  | `GET /api/forms/daily` Hîrbovăț 18.11 | 17.7 ms | 18.6–19.0 ms | ≤ 400 ms |
  | `POST /api/entries/daily` (4 sections, §6.1, audit, 2 live events) | 18.1–18.2 ms | 19.0 ms | ≤ 300 ms |
  | `PUT /api/entries/{id}` Corectează 17.11 (§6.1 over 2 days) | 10.4–21.8 ms | 22.8 ms | ≤ 300 ms |
  | `DELETE /api/entries/{id}` dry run (rolled back) | 11.5–17.9 ms | 11.9–18.5 ms | ≤ 300 ms |
  | `DELETE /api/entries/{id}` with a Motiv | 8.4–14.0 ms | 8.9–14.8 ms | ≤ 300 ms |
  | `POST /api/entries/{id}/restore` | 9.2–15.7 ms | 9.7–18.0 ms | ≤ 300 ms |
  | `GET /api/farms/{id}/summary` Hîrbovăț (M2, for comparison) | 74.5 ms | 76.9 ms | ≤ 400 ms |
- Consequence: every M5 route is an order of magnitude inside §11.6 on the seeded data. Rerun before M6.

## M6

Index of the plan's "verify at implementation" items (plan M6) and where each is recorded:
1. Migrated transfer peers (`peer_section_id`) → "Migrated transfer peers and the hall-scope base" (T2).
2. H5 / H6 % cumulat on 18.11 → "H5 and H6 % cumulat on 18.11.2026 with the M6-D3 base" (T2).
3. Telița register g and fed days → "Hrană and Producție charts on the seed; Telița fed days" (T8).
4. Telița weighings, bird-weighted SAPT 21 = 2 530,7 → "Telița weighings and the growth readout series" (T9) and
   "Greutate and Producție tabs on the seed" (T6).
5. pgx scanning and the plan of the leaf query → "Leaf-first day query: pgx scanning and plan on the seed" (T2).
6. Jurnal keyset order → "Jurnal keyset order under the frozen clock" (T10).
7. The S4 Greutate board's "1 din 4 secțiuni cu păsări" → "Greutate: the board's '1 din 4 secțiuni'" (T12, below).
8. Benchmarks, seed and scaled, with the M2–M5 reruns → "M6 latency vs §11.6" and "Scaled fixture (Q17) and
   planner statistics" (T12, below).
Also in this section: the Seria 2026 deaths correction (2 225 ♀, T2), every tab's and chart tab's board figures
(T3–T8), the series page panel figures and ARC-4 (T11), the foot's % cumulat status (T12).

### Jurnal keyset order under the frozen clock      status: verified (2026-11-28, M6 T10)
- SPEC: §7.5 (plan M6-D9, verify item 6)
- Library / version: PostgreSQL 16.16 row comparison `(date, created_at, id) < (…)`; pgx v5 `timestamptz` ↔ `time.Time`
- Checked: `internal/farms/journal_test.go` (TestBuildJournalPages, the two 28.02 transfers of one day; cursor round
  trip at µs precision in TestJournalCursor) and `journal_seeded_test.go` on the dev seed.
- Finding: the seed's authored entries have distinct `created_at` instants, so the seeded page order is fixed
  (15 rows 18.11 13:16 … 14.11 12:17, as the plan computed; the window 12.11–18.11 holds 18 rows, not 19). The
  imported entries (source `migration`) all share the import instant: on one day they are ordered by `id`, which
  is random per import but stable in a database. Cycle marks sort with a fixed instant (start = 1970-01-01, the
  oldest row of its day; end = 9999-12-31, the newest). The cursor carries `created_at` as Unix µs, which
  round-trips `timestamptz` exactly; an empty first page with older rows gets a cursor just below its window's
  first day.
- Consequence: imported rows show `at: null` (their creation instant is the import's), and their order inside a
  day is not meaningful. Jurnal on the seed (InReadTx, 60 runs, local Docker PG16): page 1 p50 36 ms / p95 39 ms,
  page 2 p50 8 ms / p95 10 ms, limit 50 p95 13 ms (≤ 400 ms proposed budget). Page 1's cost is the "{n} din {m}"
  count of each Hrană zilnică row (birds at the start of its day over the farm's bird rows); it grows with the
  history, so the scaled run (Q17, T12) should include it.

### Migrated transfer peers and the hall-scope base      status: verified (2026-11-28, M6 T2)
- SPEC: §5.4, §5.5 (plan M6-D2, verify item 1)
- Library / version: PostgreSQL 16.16, the seed (`migrate-history --seed-dev`)
- Checked: every live `transfer` bird_event on the seed with its peer section, peer farm and entry farms (66 rows).
- Finding: `peer_section_id` is set on every transfer row: the Telița internal moves, the Telița → Hîrbovăț
  arrivals (22–28.02.2026, entry farm Telița, peer farm Hîrbovăț) and the 22.10 H7.2 → H7.1 ♂ 19 move. No row takes
  the peerless rule on the seed. Hall bases at 18.11 (placement + arrivals from outside the hall): H5 ♀ 9 000 ·
  ♂ 996, H6 ♀ 9 000 · ♂ 996, H7 ♀ 8 883 · ♂ 1 032 (the 22.10 move stays inside H7 and is not in its base).
- Consequence: the peerless rule (the other farm of the transfer entry: source for an arrival as `CalcFarmBase`,
  destination for a departure; outside the hall) is covered only by `TestReadLeafDaysPeerless`.

### H5 and H6 % cumulat on 18.11.2026 with the M6-D3 base      status: verified (2026-11-28, M6 T2)
- SPEC: §5.5 (plan M6-D3, verify item 2; the pe-hale board 5,1 · 33,2 and 6,0 · 32,5)
- Library / version: `periodtable.Rollup`, the seed
- Checked: `TestScopeFiguresSeeded` (whole cycle and its last page with the cycle cumulants in the seed rows).
- Finding: H5 deaths ♀ 456 · ♂ 331 over ♀ 9 000 · ♂ 996 = 5,0667 % · 33,2329 % → 5,1 · 33,2. H6 ♀ 539 · ♂ 324 over
  9 000 · 996 = 5,9889 % · 32,5301 % → 6,0 · 32,5. Alive H5 8 544 · 665, H6 4 017 · 129. Farm base ♀ 26 883 · ♂ 3 024
  (golden 9), deaths 1 521 · 1 048 (5,66 · 34,66).
- Consequence: the board figures hold with the hall base = what entered from outside the hall.

### Seria 2026 deaths: 2 225 ♀, not 2 224      status: verified (2026-11-28, M6 T2)
- SPEC: §5.5 (plan Assumptions, Series Seria 2026 "deaths ♀ 2 224 · ♂ 1 287", "Mortalitate 2 220 · 1 284")
- Library / version: `design/data/extracts/mortality-telita-daily.json` meta totals, the seed
- Checked: Telița mortality in its cycle 07.10.2025–28.02.2026 on the seed and in the extract meta; Hîrbovăț §5.5.
- Finding: Telița mortality ♀ 704 · ♂ 239 (extract meta `mortality_F` 704), no culls; Hîrbovăț mortality ♀ 1 517 ·
  ♂ 1 045, culls 4 · 3. Series deaths ♀ 2 225 · ♂ 1 287 (Mortalitate ♀ 2 221 · ♂ 1 284, Sacrificare 4 · 3) over
  placed 28 080 · 3 510 = 7,924 % · 36,667 % → the board's 7,92 · 36,67 still holds.
- Consequence: `TestScopeFiguresSeeded` pins 2 225. T4 and T13 should use ♀ 2 221 / 2 225, not the plan's 2 220 /
  2 224.

### Leaf-first day query: pgx scanning and plan on the seed      status: verified (2026-11-28, M6 T2)
- SPEC: §7.4 Performance (plan M6-D2, verify item 5)
- Library / version: pgx v5 `RowToStructByName`, PostgreSQL 16.16
- Checked: `leafsql_test.go` (all four levels scanned; NULL `section_id`, `unit_id`, `date`, `farm_type`, `chips`
  into pointers and a nil slice) and `EXPLAIN ANALYZE` of the statement on the seed (Hîrbovăț).
- Finding: the union's figure columns are 0, not NULL, outside their level (a bare `0` takes the integer or numeric
  type of the leaf branch), so only the key and meta columns are nullable. The first plan joined the dense day grid
  to the day's events on (section, sex, date) and the egg rows to the unit days: the CTE row estimates are 1 (the
  `unnest` window), so PostgreSQL chose a merge join filtering 860 000 rows and a nested loop re-aggregating the egg
  rows 810 times (385 ms for the whole cycle). The statement now unions the grid with the events (and the unit days
  with the egg rows) and groups them, with no join on the day: one pass over each table, entry and peer-section
  lookups by primary key, one `generate_series` per farm window. Whole Hîrbovăț cycle (22.02–18.11, 2 437 rows):
  74–79 ms, as the M2 farm statement (48–84 ms); a 4-week page (27.10–18.11): 11 ms.
- Consequence: `ReadDays` keeps its results (`TestReadDaysMatchesM2` against the M2 statement over four windows,
  both scopes, with and without chips). Benchmarks at scale stay with T12 (Q17).

### Telița weighings and the growth readout series      status: verified (2026-11-28, M6 T9)
- SPEC: §5.10, §5.13, §7.6 (plan M6 Q13, verify item 4)
- Library / version: the seed, `periodtable.ReadLeafDays` + `Rollup` (weights × birds at the end of the day)
- Checked: `TestGrowthReadoutSeeded` (`internal/farms/section_seeded_test.go`) on the dev seed.
- Finding: Telița's cycle has 20 weighing days (SAPT 2–21, one per week). The last, 24.02.2026, bird-weighted over
  H1, H2, H3 and H6 gives ♀ 2 530,7 g vs the SAPT 20 guide 2 370 → +6,8 %, abatere: "SAPT 21 · efectiv 2 531 g ·
  ghid 2 370 g · +6,8%" (the S3 Telița panel). The §7.6 `weight` stat stays H1's 2 553 g (first in hall order).
- Consequence: the growth readout is the last point of a per-weighing-day series (`date` on each point, proposed)
  and is `null` for a period without a ♀ weighing day; the M2 example 2 553 (H1) is superseded (SPEC §5.13, T12).
  The section summary of H5 on the seed: lay readout "SAPT 59 · efectiv 44,7% · ghid 57,6% · −12,9 pct", layToday
  45,3024 % (−12,2976, golden 14), alive 8 544 · 665 over the base 9 000 · 996 (5,0667 · 33,2329 %), feedToday
  ♀ 159,9977 · ♂ 143,4586 g.

### Section and series views of the table (T3 plumbing)   status: verified (2026-11-28, M6 T3)
- SPEC: §7.4 (plan M6 D4, D6, D7, Q5, Q7, Q19)
- Library / version: pgx v5 (`[]uuid.UUID(nil)` as a query argument); the dev seed
- Checked: `TestSectionView`, `TestDetailGroups`, `TestSeriesView`, `TestViewStatements`
  (`internal/periodtable/tab_test.go`, hand-built) and `TestSeededDetailGroups`, `TestSeededSectionView`,
  `TestSeededSeriesView` (`tab_seeded_test.go`, seed) with a test-double tab; every `table_farm_rezumat_*` JSON
  golden unchanged.
- Finding: pgx v5 sends a nil slice as SQL NULL, so the leaf query's new chip filter `$7::uuid[] is null or …`
  is a no-op for the farm and series views (their chips are unchanged) and limits a section page's chips to its
  own sections (H1.1 of the fixture: no `populare`; H5.1 on the seed: no `vanzare`). Seed figures through the
  framework: Hîrbovăț halls H5 8 544 · 665, H6 4 017 · 129, H7 `emptySince` 2026-11-14 (SAPT 58 level cells
  `empty_since:2026-11-14`, sales 8 996 kept; SAPT 59 `*@H7`); six compartments in tree order; the series
  Seria 2026 SAPT 1–59, base 28 080 · 3 510, cumulated deaths 2 225 · 1 287 at 18.11, SAPT 21 alive
  26 877 · 2 961, SAPT 20–21 farm "Telița · Hîrbovăț"; Seria 2025 "· SAPT 62–65 · 4 din 43" (legacy).
- Consequence: a section page is 3 statements (+ guide and settings), a series page 2 (+ one register-start
  read per cycle without a flock count), a detail page adds `CalcEmptySince` only when a shown hall or section
  is empty at the start of the loaded days though birds entered it earlier in the cycle.

### Păsări tab on the seed (T4)      status: verified (2026-11-28, M6 T4)
- SPEC: §5.3–§5.5, §5.14, §7.4 `pasari` (plan M6 Q2, Q7; the S4 Păsări, Păsări pe hale, VO-7 and S3 boards)
- Library / version: `periodtable` tab strategy (`tab_pasari.go`), the dev seed
- Checked: `TestPasariSeededFarm`, `TestPasariSeededHalls`, `TestPasariSeededSection`, `TestPasariSeededSeries`
  (`internal/periodtable/tab_pasari_seeded_test.go`) and the hand-built `TestPasariGroups`, `TestPasariCells`,
  `TestPasariCumPctStatus`, `TestPasariLegacy` (`tab_pasari_test.go`), with `TZ=UTC`.
- Finding: every Păsări figure of the plan's Assumptions comes out of the seed (farm SAPT 56–59, 11.11, foot
  534 · 76 / 0 · 1 / 12 801 · 1 182; H5, H6, H7 incl. `emptySince` 2026-11-14; VO-7 H5 SAPT 57 8 563 · 667,
  47 · 7, 4,9 · 33,0; series SAPT 59 7,9 · 36,7, foot SAPT 1–59 Mortalitate 2 221 · 1 284, Sacrificare 4 · 3,
  Populare 28 080 · 3 510, Vânzare 12 801 · 1 182). The Seria 2026 series view has an `eroare_sexare` group:
  Telița's real sexing errors (net ♀ 0 · ♂ −1 over the series, `mortality-telita-daily.json`); the Hîrbovăț
  farm view has none (the illustrative 19.05 error is not seeded). Seria 2025 over SAPT 23–65: Mortalitate
  ♀ 6 948 · ♂ 1 596, not the extract's ♂ 1 505, because the extract's 3 negative ♂ cells (−75, −6, −10, birds
  moved in) are skipped by the import (SPEC §10.3, Q-T4-1).
- Consequence: T11/T13 should expect Seria 2025 ♂ 1 596 on the seed wherever the plan quotes 1 505. The
  `% cumulat` status is set on day and week rows only: `rowCtx` carries no SAPT for the totals row, so the foot
  has no `cumPct` status (follow-up: give the totals row the SAPT of its last day if §5.14's "stare from the
  total's diff" should apply to % cumulat). Done in T12: see "The foot's % cumulat status" below.

### Hrană tab on the seed (T5)      status: verified (2026-11-28, M6 T5)
- SPEC: §5.7, §5.8, §7.4 `hrana` (plan M6 D5, D6, D7, Q3, Q16, Q18; the S4 Hrană board)
- Library / version: `periodtable` tab strategy (`tab_hrana.go`, `hranasql.go`, the `pageReader` hook in
  `tabpage.go`), sqlc v1.31.1 (`db/queries/tables.sql`), the dev seed
- Checked: `TestHranaSeededHirbovat`, `TestHranaSeededTelita` (`tab_hrana_seeded_test.go`) and the hand-built
  `TestHranaFarm`, `TestHranaMatchesConsum`, `TestHranaViewer`, `TestHranaScopes`, `TestHranaMissing`,
  `TestHranaStatements`, `TestHranaReadError` (`tab_hrana_test.go`), with `TZ=UTC`.
- Finding: every Hrană figure of the plan's Assumptions comes out of the seed (SAPT 59 g 160,0 · 142,7, guide
  157 · 156, kg 4 675,3 · 329,7, stock 31 664,9 · 1 781,0; 17.11 stock 33 968,1 · 1 935,7; SAPT 58 g 155,9 ·
  142,2, Livrări 34 640, lei 199 000; 12.11 9 000 kg, lei null `unpriced`, stock 21 119,3; 13.11 25 640 kg,
  199 000 lei; 03.11 g 161,2; SAPT 57 130,5; foot g 148,5 · 141,3, guide 158 · 154, kg 78 898,6 · 5 996,6,
  Livrări 69 100, lei 466 100). g, guide and status agree with Consum (report-feed) on every day and week of the
  cycle. The D163 note is built from the leaf query's rows (register birds ≠ fed birds marks a migrated row with
  kg and g) through Consum's `recordedKgNotes`, so it needs no Consum day query; it equals Consum's line on the
  seed and on the fixture. sqlc types `coalesce(sum(total_lei), 0)` as a non-null decimal, so an all-unpriced
  row is told by `unpriced_kg = kg`, not by a null lei.
- Consequence: a Hrană farm page is the table page's reads + `TablesFeedDeliveries` + `CalcStockSeries` (D6);
  the section and series views, a page whose `types` exclude hrana and every other tab read nothing more. A
  cycle without a guide adds `CalcSettings` only when the loaded rows have a D163 row (Build reads the settings
  only with a guide). Not covered: Consum also notes an unfed (0 kg) migrated row on a day without moves; the
  leaf rows can't see it and the register has none (0 kg rows are sell-out days).

### Greutate and Producție tabs on the seed (T6)      status: verified (2026-11-28, M6 T6)
- SPEC: §5.6, §5.10, §5.14, §7.4 `greutate`, `productie` (plan M6 Q4, Q5; verify items 4 and 7; the S4 Greutate
  and Producție boards)
- Library / version: `periodtable` tab strategy (`tab_greutate.go`, `tab_productie.go`, `tabdays.go`), the dev seed
- Checked: `TestSeededGreutate`, `TestSeededProductie`, `TestSeededProductieSeria2025` (seed) and the hand-built
  `TestGreutateFarm`, `TestGreutateGroupsWithoutGuide`, `TestGreutateDayRows`, `TestProductieFarm`,
  `TestProductieCompartments`, `TestProductieGroupsWithoutGuide`, `TestProductieLegacyCells`, `TestGreutateDays`,
  `TestSeededGreutateDays`, with `TZ=UTC`.
- Finding: Producție reproduces every board figure (SAPT 59 găini 14 826, 11 806 ouă, 40,4 % vs 57,6 → −17,2 pct
  abatere, Cat. 0,3 · 6,2 · 1,1, inc. 10 918 (92,5 %), jos 311 (2,6 %), 66,1 g; 18.11 14 395, 5 914, 41,1 %,
  −16,5, Cat. 0,4 · 8,9 · 1,0, 66,4 g; SAPT 58 25 408, 47 512, 30,4 %, 58,8, −28,4, 66,6 g; foot găini 25 896,
  226 472, 41,6 %, 59,9, −18,3, inc. 221 189 (97,7 %), jos 8 197 (3,6 %), 67,1 g). Seria 2025: Σ eggs per SAPT
  23–65 equal the register extract, the egg-weighted weight per SAPT too (SAPT 65 69,9 g), cycle Σ 4 606 935.
  Greutate: Hîrbovăț SAPT 58 ♀ 3 960 · ♂ 4 870, CV 8,1 · 9,4, unif. 79 · 74, guide null `no_guide` (the laying
  guide has no weight for SAPT 57); Telița farm SAPT 21 ♀ 2 530,72 g (bird-weighted, verify item 4) vs 2 370 →
  +6,78 %, abatere, CV 7,8, unif. 80,0 (♂ not weighed that week: `no_weighing`); Telița H1 SAPT 21 2 553 vs
  2 370 → +7,7 % abatere (golden 32). Verify item 7 (the board's "1 din 4 secțiuni cu păsări") is a Stats figure
  (T7), not a table cell.
- Consequence: Greutate lists only the weighing days (Hîrbovăț SAPT 56–59: 10.11), and a week without a weighing
  has one day row dated its last day with `cells {}` and `reasons {"*": "no_weighing"}`, through a `dayPicker`
  call in `build.go` `rowWriter.week` (interface in `tabdays.go`, as T5's `pageReader`); a tab that doesn't
  implement it lists every day, so the other tabs, their statements and the JSON goldens are unchanged.

### Păsări and Greutate charts on the seed (T7)      status: verified (2026-11-28, M6 T7)
- SPEC: §7.4b (plan M6-D8, Q8, Q9; T7 criteria 2–5)
- Library / version: `periodtable.BuildCharts`, the seed
- Checked: `TestSeededPasariCharts`, `TestSeededPasariChartsSeries`, `TestSeededGreutateCharts`.
- Finding: Hîrbovăț cumulative mortality ♀ 5,62 (SAPT 58) → 5,66 (59), ♂ 34,66; guide null for SAPT 20–22, 0,25 at 23,
  7,25 at 59 (`partialGuide`); alive at week end SAPT 20 ♀ 0 · ♂ 3 024, 21 26 877 · 2 961, 56 25 668 · 2 018 — every
  value of the S4 Păsări board's two tables, except SAPT 20 ♀ cumulative %: the board shows 0,00 %, the chart gives
  null, because no hen had arrived yet (base 0; §5.5 "null when the base is 0", as the table's % cumulat). Stats
  (cycle): deaths 1 521 · 1 048, culls 4 · 3 (boala 2 · 2, schiopatare 1 · 1, altul 1 · 0), sold 12 801 · 1 182,
  transfers in 26 883 · 3 024, out 0. Series Seria 2026: 7,92 · 36,67 at SAPT 59, no guide, `noGuide` false; its
  SAPT 20 week end is Telița's birds (27 103 · 3 590). Telița weighings: 20 dates, the last ♀ 2 530,7 vs 2 370
  (+6,8 %, abatere); 14.10 and 21.10.2025 have no CV and no uniformity in the register (`weighings-weekly.json`),
  so those charts have 18 points. Hîrbovăț: one weighing day (10.11), guide null, sample 60 · 40 = 1,4 % · 11,7 % of
  H5.1's birds (the board's figures).
- Consequence: the culls by reason are one extra statement (`PeriodTableCullReasons`) on the Păsări charts only;
  the statement list is pinned in `TestBuildChartsStatements`. Bench of the charts (§11.6 ≤ 400 ms) is T12's.

### Hrană and Producție charts on the seed; Telița fed days (T8, verify item 3)      status: verified (2026-11-28, M6 T8)
- SPEC: §7.4b, §5.7, §7.6 (plan M6-D8, Q8, Q9, D46, D58; T8 criteria 1–4)
- Library / version: `periodtable.BuildCharts`, the seed, `feed-daily-telita.json`, `guide-growth.json`,
  `mortality-telita-daily.json`
- Checked: `TestSeededHranaCharts`, `TestSeededHranaTelita`, `TestSeededProductieCharts`,
  `TestSeededProductieChartsSeria2025`; statement lists in `TestHranaChartsStatements`.
- Finding: Telița has three days without a typed g: 07.10 (the placement day: no bird at the start, so not a fed day
  under the Q9 rule), 08.10 (♀ 340 kg, ♂ 40 kg, no g: register g = 1 000 × kg ÷ the birds at the start, ♀ 27 799 →
  12,23 g, ♂ 3 488 → 11,47 g) and ♀ 26.02 (0 kg, not fed). So ♀ has 141 fed days and ♂ 142, out of the 143 days
  with feed (`days` 143, kg 231 420 · 33 036). Like for like: Σ register g ♀ 8 413,85 · ♂ 10 154,44 against Σ guide
  ♀ 8 937 · ♂ 10 800 → −5,85 % · −5,98 %, în normă. The day register g (1 000 × Σ kg ÷ Σ kg/g per section) equals the
  extract's per-section oracle to 4 decimals. The S3 board's 8 401 · 10 142 g leaves out 08.10, and its guide
  9 065 · 10 835 counts all 143 days (07.10 and ♀ 26.02 too): that is the board's non-like-for-like figure (Risk).
  Hîrbovăț: feedG SAPT 20 ♀ null, ♂ 98,0, guide ♀ 103; SAPT 58 155,9 · 142,2 vs 158 · 155; SAPT 59 160,0 · 142,7 vs
  157 · 156; stock 12.11 Breeder 2 21 119,3, 17.11 33 968,1 · 1 935,7, 18.11 31 664,9 · 1 781,0; Consum · ciclu
  1 079 145,1 · 79 749 kg; Livrări 1 189 640 kg, 9 562 437 lei (2 unpriced, 15 160 kg); SAPT 56–59 69 100 kg,
  466 100 lei; feedToday and feedDaysLeft equal the farm summary's (golden file). Producție: lay SAPT 59 40,4 vs 57,6,
  SAPT 30 90,3 (= golden 23, 168 122 ÷ 186 088, the peak); egg weight SAPT 58 66,6, 59 66,1, guide null (partial);
  % incubabile SAPT 56–59 98,3 · 98,7 · 96,3 · 92,5; cycle eggs 5 073 155. Seria 2025: 4 606 935 eggs over 300 days,
  incubabile 4 371 341 (94,9 %), egg weight SAPT 65 69,9 g; no lay chart, lay `no_flock_count`.
- Consequence: `consumption.days` counts the days with feed (Σ kg > 0) and g/guide sum only the fed days of each sex
  (kg > 0 and birds at the start). The Hrană charts read the farm's deliveries and stock series (two statements,
  `readFarmFeed`), and, when the cycle is open and the period ends today, the settings, the three stock-days reads
  and `CalcEmptySince` (feedToday's note); the section and series views read nothing more.

### Series page panel figures and ARC-4 (T11)      status: verified (2026-11-28, M6 T11)
- SPEC: §7.3 series page panels, §11.6 (plan M6-D13, Q15, ARC-4; T11 criteria 2–3)
- Library / version: `BenchmarkFarmReads/series-page` (cmd/api), PostgreSQL 16.16 (`postgres:16.16-bookworm` via
  `TEST_DATABASE_URL`), the seed, Apple M5 Max, no `-race`
- Checked: `go test -run '^$' -bench 'FarmReads/series-page' -benchtime 200x ./cmd/api` before the change, with
  one `BuildCharts` per tab per panel, and with `periodtable.BuildLeafStats`; per-call timings of `BuildCharts`
  and `ReadLeafDays` over each cycle; `TestPanelTabStatsSeria2026`, `TestPanelTabStatsSeria2025`,
  `TestPanelTabStatsViewer`, `TestBuildLeafStats*`.
- Finding (p50 / p95, Seria 2026 owner, two panels):
  | series page | p50 | p95 |
  |---|---|---|
  | §7.6 stats only (M4 shape, today's code) | 89.0 ms | 97.2 ms |
  | + tab Stats, one `BuildCharts` per tab (Telița hrana + greutate, Hîrbovăț hrana + productie) | 343.8 ms | 351.1 ms |
  | + tab Stats, `BuildLeafStats`: one leaf query per panel, no tab reads, no charts | 168.9 ms | 179.2 ms |
  The leaf query over a whole cycle is the cost: Telița 26 ms, Hîrbovăț 47 ms; the Hîrbovăț Hrană charts take
  128 ms because the open cycle adds the deliveries, stock series, stock days and `CalcEmptySince` reads that
  `consumption` doesn't use. One leaf query over both farms' windows takes 71 ms, the same as the two per-farm
  queries (73 ms), and would make each farm scope's transfer edge the set of both farms (Telița → Hîrbovăț moves
  netting to 0, M6-D3), so the batch is one leaf query **per panel** serving every tab Stat, not one over the
  series' farms. Figures: Telița `consumption` kg 231 420 · 33 036, 143 days, g 8 413,85 · 10 154,44 vs 8 937 ·
  10 800 (−5,85 · −5,98 %, în normă, T8's oracle), `weighings` 24.02.2026 SAPT 21 ♀ 2 530,7 vs 2 370 (+6,8 %,
  abatere); Hîrbovăț `eggs` 5 073 155; Seria 2025 Hîrbovăț `deaths` ♀ 6 948 · ♂ 1 596, `eggs` 4 606 935 / 300
  days, `incPct` 94,9 (4 371 341), `eggWeight` SAPT 65 69,9 g, no `consumption` (no feed row).
- Consequence: ARC-4 is done as a per-panel batch: `BuildLeafStats` reads the cycle, one leaf query, the guide and
  the thresholds once per panel (`TestBuildLeafStatsStatements`); the page stays sequential over panels. p95
  179 ms is under the 200 ms trigger and the 400 ms §11.6 budget. On production-sized data (Q17) the leaf query
  grows with the cycle's days, not with the history, so the panel cost should hold; T12's scaled run rechecks it.

### The foot's % cumulat status (T4 follow-up)      status: verified (2026-11-28, M6 T12)
- SPEC: §5.14 ("stare … from the total's diff"; % cumulat "at the latest loaded day"), §7.4 `pasari`
- Library / version: `periodtable` (`rowCtx.lastSapt`, `tab_pasari.go`)
- Checked: `TestPasariCumPctStatus` (fixture: foot SAPT 24–27 2,8 % vs SAPT 27's 2,5 → abatere; one week loaded,
  SAPT 26: 0,8 % ≤ 5 → in_norma) and `TestPasariSeededFarm` (Hîrbovăț foot SAPT 56–59: 5,66 % vs SAPT 59's 7,25 →
  in_norma), with `TZ=UTC`; every `table_farm_rezumat_*` and `table_report_feed_*` JSON golden unchanged.
- Finding: the totals row had SAPT 0, so the % cumulat status could not find its guide week. Every row now carries
  `lastSapt`, the SAPT of its last day (a day's or week's own SAPT; the totals' newest loaded week), and the Păsări
  status compares the % cumulat at that day with that week's `mortality_cum_pct`. The other tabs still read `sapt`
  (their totals compare weighted guides, not one week's), so their cells are unchanged.
- Consequence: the Păsări foot has `status["cumPct.F"]`; a scope emptied before the foot's day has none (its level
  cells are `empty_since`).

### Greutate: the board's "1 din 4 secțiuni"      status: verified (2026-11-28, M6 T12; verify item 7)
- SPEC: §7.4 `greutate`, §7.4b `weighings` (plan M6 verify item 7; Risks)
- Library / version: the seed, `periodtable` Greutate tab and charts
- Checked: T6's `TestSeededGreutate` and T7's `TestSeededGreutateCharts` on Hîrbovăț 10.11.2026.
- Finding: on 10.11 six sections of Hîrbovăț had birds (H5.1, H5.2, H6.1, H6.2, H7.1, H7.2; H7 emptied on 14.11)
  and one was weighed (H5.1). The board's "1 din 4 secțiuni cu păsări" counts four, which matches no reading of the
  seed. No served figure carries that count: the Greutate table lists the weighing day's values, and the
  `weighings` Stat gives `days`, `sample` (60 · 40) and `sampleShare` (1,4 % · 11,7 % of H5.1's birds).
- Consequence: nothing served disagrees with the seed; the board text is the illustrative one (Risk). If the client
  needs "1 din N secțiuni", it is a new Stat field *(to propose)*: N = 6 on the seed.

### Scaled fixture (Q17) and planner statistics      status: verified (2026-11-28, M6 T12)
- SPEC: §11.6 ("production data ≤ 5 years"), plan M6 Q17, D13
- Library / version: `BenchmarkScaledReads` + `scaleSeed` (`cmd/api/bench_test.go`), PostgreSQL 16.16
  (`postgres:16.16-bookworm`, one container via `TEST_DATABASE_URL`, `fsync=off`), Apple M5 Max, no `-race`
- Checked: `IL_BENCH_SCALED=1 go test -run '^$' -bench ScaledReads -benchtime 100x ./cmd/api` (4 copies) and the
  same with `IL_BENCH_COPIES=0` (the seed itself, analyzed); `BenchmarkFarmReads` (the seed copy as testdb makes
  it) for comparison.
- Finding: the fixture copies Hîrbovăț's and Telița's history 4 times (Q17), each into a new farm pair with every
  date shifted back k = 1–4 years (sections, closed series and cycles, entries, bird events with their peers, eggs,
  feed, deliveries with prices, stock adjustments, weighings, legacy mortality), then runs `analyze`: 0,45 s, giving
  20 230 bird events, 19 500 feed allocations, 8 225 egg rows and 245 entries (five times the seed). Every M6 read
  stays well inside §11.6 (table below). The scaled run is *faster* than `BenchmarkFarmReads` on the seed because
  of the `analyze`: a seeded copy has no planner statistics until autovacuum reaches it, and the same seed analyzed
  (copies 0) gives the scaled figures within a few ms (Jurnal page 1 36,3 → 8,7 ms, farm summary 143 → 75 ms,
  section summary 106 → 62 ms, Hrană charts 113 → 67 ms, series page 184 → 113 ms). The reads filter by farm and
  cycle through the indexes, so four more farm pairs barely move them (copies 0 → 4: summary 75 → 83 ms, series
  page 113 → 128 ms, Jurnal 8,7 → 8,9 ms; Rapoarte › Hrană over every farm 32 → 28 ms).
- Consequence: production (autovacuum on) should see the analyzed figures. The fixture grows the database, not one
  farm's history: a farm with five years of its own cycles was not built (its shifted copies would leave birds
  alive across cycles); the per-cycle reads (table pages, charts, summaries) are bounded by one cycle, and the
  Jurnal pages by the keyset index, so neither grows with older cycles. Not a CI gate.

### M6 latency vs §11.6      status: verified (2026-11-28, M6 T12)
- SPEC: §11.6 (p95: table page with detail ≤ 300 ms, load-more ≤ 200 ms, summary/home ≤ 400 ms; charts, the Jurnal,
  the section page and summary and the series page are page reads held to the summary's 400 ms, plan M6 Q8, D13)
- Library / version: `BenchmarkFarmReads` (cmd/api; M6 cases in `scopeBenchCases`, `bench_test.go`),
  PostgreSQL 16.16 (`postgres:16.16-bookworm`, one container via `TEST_DATABASE_URL`, `fsync=off`), the seed,
  Apple M5 Max, no `-race`
- Checked: `go test -run '^$' -bench FarmReads -benchtime 200x ./cmd/api` (the owner, 200 requests each over a
  socket through the whole chain, 18.11.2026; the M6 reads run after the M2 reads and before any write) and the
  scaled run above (100 requests each).
- Finding (p50 / p95 per request, ms; "scaled" = 4 copies, analyzed):
  | request (Hîrbovăț, owner) | seed p50 | seed p95 | scaled p50 | scaled p95 | §11.6 |
  |---|---|---|---|---|---|
  | `/api/table` Păsări `detail=sections` page 1 | 15.9 | 18.3 | 15.2 | 16.9 | ≤ 300 |
  | the same, load-more `before=56` | 21.1 | 24.1 | 19.8 | 21.7 | ≤ 200 |
  | Hrană `detail=sections` page 1 / load-more | 37.8 / 44.6 | 39.6 / 47.7 | 24.5 / 29.1 | 26.9 / 36.0 | ≤ 300 / 200 |
  | Greutate `detail=sections` page 1 / load-more | 15.5 / 20.4 | 17.8 / 22.5 | 15.2 / 19.5 | 17.8 / 21.4 | ≤ 300 / 200 |
  | Producție `detail=sections` page 1 / load-more | 17.3 / 21.2 | 19.5 / 23.4 | 15.6 / 20.5 | 18.0 / 22.2 | ≤ 300 / 200 |
  | section view H5: Păsări · Hrană · Greutate · Producție | 15.5 · 15.6 · 15.2 · 15.9 | 18.3 · 18.1 · 17.4 · 17.9 | 14.2 · 14.7 · 13.6 · 14.6 | 16.8 · 17.0 · 16.1 · 16.8 | ≤ 300 |
  | series view Seria 2026: Păsări · Hrană · Greutate · Producție | 15.8 · 16.0 · 15.6 · 16.2 | 18.3 · 18.4 · 18.0 · 18.7 | 14.3 · 14.4 · 14.2 · 14.7 | 16.9 · 16.7 · 16.3 · 16.9 | ≤ 300 |
  | `/api/charts` farm: Păsări · Hrană · Greutate · Producție | 53.5 · 113.1 · 51.2 · 52.2 | 56.8 · 116.2 · 53.7 · 54.9 | 50.8 · 70.8 · 49.3 · 50.4 | 53.9 · 75.1 · 52.0 · 54.3 | ≤ 400 |
  | `/api/charts` Păsări: section H5 · series Seria 2026 | 53.5 · 76.8 | 56.6 · 79.5 | 50.2 · 71.4 | 54.5 · 74.4 | ≤ 400 |
  | `/api/farms/{id}/journal` page 1 · page 2 | 36.3 · 8.3 | 37.1 · 8.9 | 8.9 · 6.0 | 9.3 · 6.6 | ≤ 400 |
  | `/api/sections/{id}/page` H5 | 6.4 | 7.2 | 6.9 | 7.2 | – |
  | `/api/sections/{id}/summary` H5 · H5.1 | 106.3 · 105.5 | 110.9 · 108.6 | 66.2 · 65.9 | 69.4 · 74.4 | ≤ 400 |
  | `/api/farms/{id}/summary` (with `latest`, growth readout series) | 143.2 | 150.0 | 82.9 | 87.8 | ≤ 400 |
  | `/api/farms/{id}/summary` Telița (growth) | 44.4 | 48.4 | 39.2 | 42.6 | ≤ 400 |
  | `/api/series/{id}/page` Seria 2026 (panels with tab Stats) | 184.0 | 190.1 | 127.6 | 133.1 | ≤ 400 |
  M2–M5 reruns on the same seed run (p50 / p95, ms; the previous milestone's figure in brackets): table page
  15.2 / 17.6 (M3 20.6 / 32.3), load-more 19.9 / 22.1, whole cycle by week 53.8 / 57.0 (M2 27.5 / 29.9: the leaf
  query reads every leaf × day of 40 weeks), farm page 8.1 / 9.0, bootstrap 1.6 / 1.8, feed form 46.8 / 47.9 (M3
  62.7 / 75.6), feed save 26.4 / 27.3, reports/feed 32.1 / 34.2, Consum page 17.7 / 19.1, series page 184.0 / 190.1
  (M4 104.9 / 139.9; T11 168.9 / 179.2), delivery save 8.4 / 8.8, price save 2.4 / 3.0, daily form 10.6 / 11.6,
  daily save 12.2 / 13.7, correction 14.5 / 16.0, delete dry run 13.8 / 14.3, delete 10.8 / 11.3, restore
  12.2 / 12.8. The farm summary is 143 / 150 (M5 74.5 / 76.9; T9 noted ~175 p50 under load): `latest` and the
  section-scope readers added about 70 ms on the unanalyzed copy; analyzed, the whole summary is 75 / 82.
- Consequence: every M6 read is inside §11.6 on the seed and on the scaled fixture, the slowest (the series page,
  p95 190 ms on the seed copy) at under half its 400 ms budget; ARC-4's batching stays as T11 left it. `fsync=off`
  only speeds the writes; the reads are what M6 measures.
- ARC-6 oracle SQL (T2 criterion 5): `TestLeafAliveMatchesDenseView` reads the dense-view query from `internal/periodtable/testdata/dense_alive.sql` by design, so the plan's ARC-6 grep over `internal/periodtable/*.go` stays clean; the file is part of the M6 commit.


## M7

Index of the plan's "verify at implementation" items (plan M7) and where each is recorded:
1. Migrated transfer shapes → "Migrated transfer shapes on the seed" (T15, below).
2. Reconcile is a no-op on the seed → "Seed no-op of ReconcileCycles" (T3).
3. Telița's farm guide → "Telița's guide and the S9 auto cycle" (T5).
4. Index review: EXPLAIN (ANALYZE) of the M7 reads → "Index review: M7 read plans on the seed" (T15, below).
5. Lock order → "Lock order under concurrency" (T14).
6. Constraint order inside one transaction → "Constraint order: close, then insert" (T3, T11).
7. Benchmarks (§11.6) and the M6 read reruns → "M7 latency vs §11.6" (T15, below).
8. `EntriesFarmSections` flags → "Section lists of the entry forms" (T6).
9. The seeded 18.11 sale's creator and instant → "The seeded 18.11 sale's creator and instant" (T15, below).
Also in this section: the statement budget of Zilnic create and update (D2), and the sqlc quirk (CTE alias, `end`).

### Seed no-op of ReconcileCycles                  status: recorded from T3 (test not re-run here)
- SPEC: §6.4 (plan M7-D2, verify item 2)
- Library / version: PostgreSQL 16 (exclusion constraint `cycle_no_overlap`); sqlc v1.31.1
- Checked: `internal/ledger/cycles_seeded_test.go` `TestReconcileCyclesSeededNoOp` (both seeded farms, from every
  cycle start and from 18.11.2026) on the dev seed.
- Finding: ReconcileCycles changes no cycle on the seed. Telița's cycle ends 28.02.2026 by the seed's adjustment;
  Hîrbovăț's Seria 2025 migration cycle is untouched.
- Consequence: the seeded boards keep their cycles; the Zilnic save's reconcile runs on every save with no effect
  on the seed.

### Telița's guide and the S9 auto cycle            status: verified in part (2026-12-02, T15; T5 test not re-run)
- SPEC: §6.4, §6.5 (plan M7-D3, verify item 3)
- Library / version: PostgreSQL 16 seed database (`farm.guide_id`)
- Checked: `select f.name, g.name from farm f join guide g on g.id = f.guide_id` on the seed template: Telița has
  "Ross 308 creștere" (growth), Hîrbovăț "Ross 308 ouat" (laying). `internal/entries/transfer_seeded_test.go`
  `TestTransferCiclulNouSeeded` (T5) checks that the auto cycle S9 ciclu nou opens copies Telița's guide.
- Finding: Telița's guide is non-null on the seed, so the auto cycle copies a guide (not "fără ghid").
- Consequence: the S9 board's guide line shows the growth guide; the guide snapshot is `cycle.guide_id` at open (B4).

### Migrated transfer shapes on the seed            status: verified (2026-12-02, T15)
- SPEC: §6.5, §7.8 (plan M7-D5, verify item 1)
- Library / version: PostgreSQL 16 seed database (template `il_t_…_seed`), read only
- Checked: every live `transfer` entry's live bird rows, grouped by shape (Din rows, În rows, sexes, sections):
  22 live transfer entries. 16 are one pair of one sex (one Din row, one În row); 1 is a sex-changing pair (♀ out,
  ♂ in); 5 are multi-pair (3 with one Din section and two În sections, 1 with 3 pairs, 1 with 7 pairs). The
  28.02.2026 transfer is one entry (f15c929e…) with four rows over three sections: Telița H2 → Hîrbovăț H7.1 ♀ 2 618
  and H7.2 ♀ 4 383. The 4 383 move is not a single-pair entry.
- Finding: the S16 single-pair assumption does not hold for the 28.02 transfer on the seed. Its "Din" row is shared
  by two În sections.
- Consequence: `transferOf` serves only the single pair with matching sexes; the sex-changing and multi-pair
  transfers answer `ErrKindNotServed` (404 on the entry routes, `TestTransferShapeNotServed`, Q7). The M6 Jurnal's
  actions on them stay carried to M9 (Risks, Q7).

### Index review: M7 read plans on the seed         status: verified (2026-12-02, T15)
- SPEC: §11.6 (plan M7-D4, verify item 4)
- Library / version: PostgreSQL 16 EXPLAIN (ANALYZE, BUFFERS) on the seed template, read only; the queries are
  `db/queries/ledger.sql` (LedgerFarmDays, LedgerFarmAliveBefore, NegativeCounts), `cycles.sql` (CyclesLastRecord),
  `transfer.sql` (TransferSections), with the parameters substituted (Hîrbovăț; from 1.1.2026; today 18.11.2026)
- Checked: the plan of each query, the time with timing on (planning excluded)
- Finding:
  - LedgerFarmDays 1.57 ms, LedgerFarmAliveBefore 0.89 ms, NegativeCounts 3.53 ms, CyclesLastRecord 1.80 ms,
    TransferSections 0.04 ms. None scans `bird_event` or `entry` sequentially: they use `bird_event_entry_idx` and
    `entry_farm_date_idx` through the views (per-entry index lookups in nested loops).
  - CyclesLastRecord has sequential scans of `egg_production` (829 rows kept of 1 645 scanned), `feed_allocation`
    (3 184 kept of 3 900 scanned) and `weighing` (2 of 100), each with its farm and date filter, on the seed's size.
    They are not `bird_event` or `entry`.
- Consequence: no `0004_*.sql` is proposed for these reads. The egg and feed scans grow with the farm's history and
  are for the lead's review at scale (the M6 scaled fixture, BenchmarkScaledReads with IL_BENCH_SCALED=1, not run
  here).

### M7 latency vs §11.6                              status: verified (2026-12-02, T15)
- SPEC: §11.6 (plan M7-D14, verify item 7; a gate: each new write's p95 ≤ 300 ms)
- Library / version: `go test -bench` (no -race), Go 1.27.4, Apple M5 Max, local Docker PostgreSQL 16, a fresh seed
  copy per benchmark function, 30 iterations each (write benches), 20 (reads)
- Checked: `cmd/api/bench_test.go` BenchmarkM7Moves and BenchmarkM7Cycles; the M6 reads rerun by BenchmarkFarmReads
  (contract_test.go; no gate). Each case checks its status (a mismatch fails the bench).
- Finding (ms, p50 / p95):

  | Case | p50 | p95 |
  |---|---|---|
  | Transfer dry run (H5.1 → H5.2, 1 ♀) | 62.5 | 70.4 |
  | Vânzare dry run (H5.1, 1 ♀) | 66.3 | 72.2 |
  | Transfer save | 77.1 | 80.6 |
  | Vânzare save | 90.8 | 95.5 |
  | Manual cycle dry run (Hîrbovăț) | 20.0 | 23.8 |
  | Manual cycle save (Telița, undone by before) | 2.6 | 3.8 |
  | Guide change (open cycle of Hîrbovăț, alternating) | 2.6 | 3.7 |
  | Zilnic save with reconcile (Hîrbovăț, seeded day) | 74.9 | 87.5 |

  The M6 reads rerun (no gate; same machine, 20 iterations): table page 15.1 / 17.2; load-more 19.8 / 22.9; whole
  cycle by week 53.1 / 55.0; farm page 9.6 / 10.5; summary 170.8 / 182.4 (M6 143 / 150); summary growth 40.5 / 42.9;
  bootstrap 1.3 / 1.8; charts (pasări) 52.5 / 61.2; journal 47.2 / 48.6; journal page 2 8.0 / 8.6; section summary
  H5 121.6 / 130.6; reports feed 41.7 / 43.4; series page 182.7 / 203.5 (M6 184 / 190); feed form 61.8 / 72.5;
  feed save 30.6 / 31.3; delivery form 36.1 / 36.5; delivery save 18.9 / 23.2; price save 2.8 / 4.5; daily form 30.8 /
  33.9; Zilnic save 81.9 / 93.0 (M5 12.2 / 13.7: the reconcile reads, D2); correction 93.5 / 105.2; delete dry run
  88.6 / 97.5; delete 72.3 / 83.4; restore 74.3 / 86.7.
- Consequence: every new write's p95 is at or under 96 ms on the seed (budget 300 ms). The Zilnic save's cost
  rose by the three ReconcileCycles reads (statement budget 14 → 17, D2); it stays far under budget. The
  `summary` read is above M6's figure on this machine; it is reported, not gated.

### The seeded 18.11 sale's creator and instant      status: verified (2026-12-02, T15, with T8)
- SPEC: §6.6 (plan M7-D6, verify item 9)
- Library / version: PostgreSQL 16 seed template, read only
- Checked: the seed's seven sale entries; the 18.11.2026 sale (2bf0e758…) has `created_by` Ion Rusu and `created_at`
  13:16 in Europe/Chisinau. The seed has no `audit_log` rows for its entries (none for any sale).
- Finding: the delete Dialog's "introdusă de Ion Rusu la 13:16" comes from `entry.created_by` and `entry.created_at`,
  not from an audit row.
- Consequence: the delete and undo texts read the entry row; a seeded entry without an audit row still gets its
  creator and time.

### Lock order under concurrency                    status: verified (2026-12-09, M7 review round 1)
- SPEC: §12.1 (plan M7-D3, verify item 5)
- Checked: `internal/ledger/lock.go` (`LockFarms` sorts by UUID bytes); `internal/entries/concurrency_move_test.go`
  TestConcurrentSalesHoldTheCount, TestConcurrentSalesWithoutTheLockBreakTheCount and
  TestConcurrentOppositeTransfers (no deadlock under the 5 s timeout), run with `-count=20 -race`: pass.
- Consequence: the ascending farm-id lock order holds for opposite transfers; the stubbed lock breaks the count, so the
  test detects a missing lock.

### Constraint order: close, then insert            status: verified (2026-12-09, M7 review round 1)
- SPEC: §6.4 (plan M7-D2, verify item 6)
- Checked: `internal/farms/cycle_new_seeded_test.go` `TestManualCycleGuideWrongType` (the trigger's 23514 for a manual
  cycle with a guide of the wrong type; the Go check runs first) and TestManualCycleSaveHirbovat; the close-then-insert
  order (`cycle_one_open_per_farm`, `cycle_no_overlap`) in `internal/ledger/cycles.go` is exercised by
  TestCycleManualStartAndSaleClose (`internal/entries/cycles_seeded_test.go`) and TestReconcileFailureWritesNothing (`internal/ledger/cycles_test.go`)
  (a failed reconcile rolls the whole save back).
- Consequence: the wrong-type guide gives the Go refusal before the trigger; the order of the close and insert holds
  inside one transaction.

### Section lists of the entry forms               status: verified (2026-12-02, T15, read of the SQL)
- SPEC: §7.8 (plan M7-D7, verify item 8)
- Checked: `db/queries/entries.sql` `EntriesFarmSections` (lines 12–20) returns the farm's section id and code only.
- Finding: it has no leaf or retired flag. T6 added `SaleSections` (`db/queries/sale.sql`, leaf and retired) and
  T5 `TransferSections` (`db/queries/transfer.sql`, `is_leaf` and `retired`).
- Consequence: the Vânzare and the Transfer read their own sections; the Zilnic and the entry validation keep
  `EntriesFarmSections`.

### Statement budget of Zilnic create and update    status: recorded from T4 (not re-run here)
- SPEC: §11.6 (plan M7-D2)
- Checked: the lead's record of T4's statement-budget tests in `internal/entries`: 14 → 17 statements for the create
  and the update (three ReconcileCycles reads, D2).
- Consequence: BenchmarkFarmReads daily-save is 82 ms p50 on the seed (above).

### sqlc: CTE alias and the reserved `end`         status: recorded from T3 (lead notes)
- Library / version: sqlc v1.31.1
- Finding: a CTE alias compared to a date is written `sqlc.arg(p)::date` (the lead's note on T3's queries), and `end`
  is a reserved word, so it is not used as a bare identifier.
- Consequence: the M7 queries under `db/queries` use `sqlc.arg(...)::date` for CTE comparisons.

### Nightly concurrency job (CI)                    status: verified (2026-12-02, T15)
- SPEC: §11.8 (plan M7 T15 criterion 5)
- Checked: `.github/workflows/backend.yml` runs `go test -race -count=20 -run 'Concurrent' ./internal/entries/...`.
  The concurrency tests in `internal/entries` (`concurrency_test.go`, `change_concurrency_test.go`, `concurrency_move_test.go`) have
  `Concurrent` in their names (TestConcurrentZilnicSavesHoldTheCount, TestConcurrentPutsSameVersion, TestConcurrentSalesHoldTheCount, TestConcurrentOppositeTransfers), so the job
  covers them and the workflow needs no change.
- Consequence: the ledger lock test (`internal/ledger/lock_test.go`) is outside the nightly job, as before M7.

## M8

Index of the plan's "verify at implementation" items (plan M8) and where each is recorded:
1. Zilnic completeness in the window → "Zilnic completeness in the window 10.11–18.11" (T3).
2. Missing-row figures → "Missing-row figures: alive_end and the day before's g" (T3).
3. Lay since → "Lay since: H5 and H6 run from 01.11.2026" (T3).
4. No feed alert on 18.11 → "No feed alert on 18.11" (T3).
5. Stock lamps → "Stock lamps: no stock alert" (T3).
6. Window frame and EXPLAIN → "AlertsSectionWindow and AlertsUnpriced plans" (T3).
7. sqlc output types → "sqlc types of the M8 queries" (T3).
8. Benchmarks → "M8 latency vs §11.6" (T8, below).
9. The unpriced set equals golden 29 → "The unpriced set against golden 29" (T3, T8 note).
Also in this section: the viewer's S2 sub line for a one-farm viewer (T7).
T3 entries are recorded from `.claude/team/backend/M8-verify-results.md` (T3's run; not re-run here).

### Zilnic completeness in the window 10.11–18.11   status: verified (2026-12-09, T3)
- SPEC: §5.11 (plan M8, verify item 1)
- Library / version: PostgreSQL 16 seed database, `AlertsSectionWindow`
- Checked: every section × sex × day of 10.11–18.11.2026 with birds against the live mortality rows.
- Finding: pass. 0 section × sex × day with birds and no live mortality row, so there are no Zilnic missing rows.
  Golden 34 has only Hrană rows (H7.1 ♀ 4 224 and H7.2 ♀ 2 691 on 13.11, `LastG` 155).
- Consequence: the Zilnic rule is unchanged; the seeded home shows only Hrană rows in Lipsesc date.

### Missing-row figures: alive_end and the day before's g   status: verified (2026-12-09, T3)
- SPEC: §5.11, §7.7 (plan M8, verify item 2)
- Checked: the board's "♀ 4 224 în viață · ieri 155 g" (H7.1) and "♀ 2 691" (H7.2) on 13.11.2026 against the T3 query.
- Finding: the board figures are `alive_end` and the 12.11 typed g (golden 34: 4 224, 2 691, `LastG` 155).
- Consequence: `Alive` is `alive_end` and `lastG` the day before's typed g, omitted when none.

### Lay since: H5 and H6 run from 01.11.2026       status: verified (2026-12-09, T3)
- SPEC: §5.12 (plan M8-D7, verify item 3, golden 14)
- Checked: each hall's run walking back from 18.11 over `periodtable` hall days (one 28-day chunk).
- Finding: both runs start on 01.11 and last 18 days, with an egg entry every day. H5: 31.10 is 67,3 % vs guide 61,1
  (above the guide), 01.11 is 57,5 %, the first day below. H6: 31.10 is 60,8 % (−0,3, inside the band), 01.11 is 47,0 %.
- Consequence: the run rule of M8-D7 gives "sub ghid din 01.11.2026" for both halls, as the board.

### No feed alert on 18.11                         status: verified (2026-12-09, T3)
- SPEC: §5.12 (plan M8, verify item 4)
- Finding: the largest feed deviation on 18.11 is −9,6 % (H6.2 ♂, 141 g vs 156 g), under the 10 % threshold.
- Consequence: no `feed` item on the seed, as the boards.

### Stock lamps: no stock alert                    status: verified (2026-12-09, T3)
- SPEC: §5.12 (plan M8, verify item 5)
- Finding: Breeder 2 (13,2 days) and Cocoși (10,4 days) are in norm; the stock alert list is empty.
- Consequence: no `stock` item on the seed.

### AlertsSectionWindow and AlertsUnpriced plans   status: verified (2026-12-09, T3)
- SPEC: §11.6 (plan M8-D6, verify item 6)
- Library / version: PostgreSQL 16, `EXPLAIN (ANALYZE)` on the seed
- Finding: `AlertsSectionWindow` 29 ms; `AlertsUnpriced` 0.5 ms with an index scan on
  `feed_delivery_farm_type_date_idx`. No sequential scan on `bird_event`. The equivalence test with
  `calc.SectionsOnDay` holds on 10.11–18.11 for both farms. The window frame
  `rows between unbounded preceding and 1 preceding` gives null on the first row (hence the `coalesce`).
- Consequence: no `0004_*.sql` index migration.

### sqlc types of the M8 queries                    status: verified (2026-12-09, T3)
- SPEC: §12.3 (plan M8, verify item 7)
- Library / version: sqlc v1.31.1
- Finding: `AlertsSectionWindow.Sex` is `dbq.Sex`, `G` is `decimal.NullDecimal`, `AlertsUnpricedRow.ForSex` is `*dbq.Sex`.
- Consequence: the alert code reads them as such.

### The unpriced set against golden 29             status: verified in part (2026-12-09, T3)
- SPEC: §5.12 (plan M8-D8, verify item 9)
- Finding: `AlertsUnpriced` sums to 4 deliveries / 18 160 kg (Breeder 2: 2 · 11 000; Cocoși: 2 · 7 160), 17.02–12.11.2026.
  The ids were not compared with `prices.BuildUnpriced` in T3; the home and summary goldens (T9) carry the same
  count and kg.

### S2 viewer sub line for a one-farm viewer       status: open (owner decision, M8; T7)
- SPEC: §7.7 (proposed)
- Finding: the viewer of one farm gets the De verificat sub line "4 alerte · Hîrbovăț · 18.11.2026" (`builder.scope`: a caller who is
  not the owner and has one farm gets its name, else "fermele tale"), while the S2 viewer board shows "4 alerte · fermele tale · 18.11.2026".
- Consequence: the build follows the T7 rule; the user decides at the end whether a viewer always gets "fermele tale".

### M8 latency vs §11.6                            status: verified (2026-12-09, T8)
- SPEC: §11.6 (plan M8, verify item 8)
- Checked: `go test -count=1 -p 1 ./cmd/api -run '^$' -bench 'FarmReads/(home|summary$)' -benchtime 100x`
  (no `-race`; Apple M5 Max, `TEST_DATABASE_URL` postgres:16), through the whole server, on the seed.
- Finding:

| Case | p50 ms | p95 ms |
|---|---|---|
| home-owner | 146,7 | 153,2 |
| home-manager | 84,0 | 98,5 |
| home-vet | 16,0 | 17,4 |
| home-viewer | 149,0 | 161,1 |
| summary (now with alerts) | 198,4 | 205,6 |

- Consequence: every p95 is under the 400 ms budget; no index migration and no cut of the farm cards.

## M9

### NFD marks of Romanian letters (textkey.ASCII)   status: verified (2026-12-09, T3)
- SPEC: §10.2 (plan M9 verify item 3)
- Library / version: golang.org/x/text v0.44.0 `unicode/norm`
- Checked: a throwaway test printing `norm.NFD` of each letter and `unicode.Is(unicode.Mn, …)` of each part.
- Finding: ș U+0219 → s + U+0326; ț U+021B → t + U+0326; î → i + U+0302; ă → a + U+0306; â → a + U+0302;
  ş U+015F → s + U+0327; ţ U+0163 → t + U+0327. Every combining mark is in `unicode.Mn`; the base letters are not.
- Consequence: `textkey.ASCII` drops the Mn runes and keeps case; `Key` now builds on it (same results, tests green);
  `Slug` lower-cases and joins non-`[a-z0-9]` runs with `-`.

### Weighing comparison vs the Greutate table       status: verified (2026-12-09, T3; closed by T16)
- SPEC: §5.10, D157 (plan M9 verify item 8)
- Checked: `calc.CompareWeight` table test on golden 32 figures (2 553 g vs guide 2 370 g at week 20).
- Finding: DiffPct 7.72 at 2 dp, status abatere; exactly +5 % is in_norma. It uses the same `DeviationPct` and
  `StatusOf` as `periodtable/tab_greutate.go`.
- Consequence: equality with the table row on the seed is checked by `TestM9FiguresMatchGoldens` (`internal/golden/json_m9_test.go`): `calc.CompareWeight` on Telița H1 of 24.02.2026 is the Greutate row of golden 32 (+7,7 %, abatere).

### excelize supply chain                           status: verified (2026-12-09, M9 T4)
- SPEC: §10.1 (plan M9 verify item 1)
- Library / version: `github.com/xuri/excelize/v2 v2.11.1`
- Checked: `go list -m -versions` (v2.11.1 is the latest); `go list -m -json ...@v2.11.1` (Time 2026-11-02T00:16:17Z,
  GoVersion 1.26.0); `go mod verify` ("all modules verified", sum.golang.org default, no GONOSUMDB / insecure flags);
  `go mod tidy` leaves no further diff; LICENSE files in the module cache. govulncheck not run.
- Finding: excelize is BSD-3-Clause. New indirect modules: `richardlehane/mscfb v1.0.9` (Apache-2.0),
  `richardlehane/msoleps v1.0.6` (Apache-2.0), `tiendc/go-deepcopy v1.7.2` (MIT),
  `xuri/efp v0.0.3-0.20260924042702-217b81952dec` (BSD-3-Clause), `xuri/nfp v0.0.2-0.20250530014748-2ddeb826f9a9`
  (BSD-3-Clause), `golang.org/x/net v0.62.0` (BSD-3-Clause). `golang.org/x/text` stays v0.44.0 and
  `golang.org/x/crypto` v0.58.0 (MVS). `go mod tidy` also lists `github.com/stretchr/testify` as direct: another M9
  task's test imports it (not T4).
- Consequence: `go.mod` requires excelize v2.11.1; `go.sum` has the `h1:` and `/go.mod` lines.

### excelize StreamWriter API                       status: verified (2026-12-09, M9 T4)
- SPEC: §10.1 (plan M9 verify item 2)
- Library / version: `github.com/xuri/excelize/v2 v2.11.1`
- Checked: `go doc` for each name, and the round-trip test `TestTableSheetRoundTrip` (reopen with `OpenReader`).
- Finding: `(*File).NewStreamWriter(sheet)`, `(*StreamWriter).SetRow(cell string, values []interface{}, opts ...RowOpts)`
  (an `excelize.Cell{StyleID, Formula, Value}` value carries the style), `MergeCell(topLeft, bottomRight)`,
  `SetColWidth(min, max int, width float64)` (before the first `SetRow`), `Flush()`. `NewStyle(*Style)` takes
  `CustomNumFmt *string` and `Font{Bold}`. `SetSheetName("Sheet1", name)` renames the default sheet, `NewSheet` adds
  more, `(*File).Write(io.Writer)` and `Close()`. `CoordinatesToCellName(col, row)`. A `time.Time` value is stored as a
  serial number (2026-11-17 → 46343) shown through the date style as "17.11.2026"; a nil `Cell.Value` leaves the cell
  empty. A one-cell `MergeCell` is not used (groups of one leaf are not merged). Tests read `GetStyle(id)` for the
  bold flag and the number format, and `GetCellValue(..., RawCellValue)` for the number.
- Consequence: `internal/export` (workbook.go, table.go, rows.go) uses exactly these calls.

### All weeks in one Build                           status: verified (2026-12-09, M9 T7)
- SPEC: §7.14 (plan M9 verify item 4)
- Library / version: `internal/periodtable`, `calc.Paginate`
- Checked: `TestPageExportOwner` (seeded Hîrbovăț, period cycle, grain day): every sheet has the weeks of SAPT 20–59
  (the Păsări foot is "Total SAPT 20–59"; the SAPT 20 day rows are present).
- Finding: `FromSapt = 1` with `Before = nil` is clipped to the period's first week by `calc.Paginate`, so one
  `periodtable.Build` per tab returns every week of the period, with no `count` cap. The export uses `1` rather than a
  `period.SaptFrom` read first, which saves a probe build.
- Consequence: no `Input.AllWeeks` flag is needed.

### S14 rows against the board                       status: verified (2026-12-09, M9 T5)
- SPEC: §7.4 view=report-production (plan M9 verify items 4 and 7)
- Library / version: `internal/periodtable` (`reportproduction.go`)
- Checked: `TestReportProductionSeeded`, `TestReportProductionSeria2025` (seeded Hîrbovăț, newest 4 weeks; whole cycle
  with `FromSapt = period.SaptFrom`: 40 weeks, no `more`).
- Finding: every figure of the SAPT 58 / 59 farm rows, the H5 / H6 / H7 rows and the foot matches the board and
  goldens 20 and 24. One difference: the board's Mortalitate (36 / 8, foot 534 / 77) is mortality + culls (the
  Rezumat "Morți"); the Păsări tab's own mortality.M is 7 (76 on the foot) with the cull in its own group. The report
  adds the culls to its Mortalitate cells. The board's "4 din 40 săptămâni pe ecran" is screen-reader text; `more.label`
  is the existing "… · 4 din 40".
- Consequence: the hall rows are the hall Rollup of the same leaf pass as the farm rows (one SQL pass per page).

### Golden 23 stat vs the readout table at SAPT 30   status: verified (2026-12-09, M9 T8)
- SPEC: §7.11 Producție stats, golden 23 (plan M9 verify item 6)
- Library / version: `internal/reports` (`production_stats.go`), `periodtable.Series`
- Checked: `TestProductionOwnerSeeded` (seeded Hîrbovăț, the readout series and the peakLay stat).
- Finding: the readout point of SAPT 30 and the stat hold the same exact ratio, 168 122 ÷ 186 088 = 90,3454…, so both
  print 90,3 (guide 88,1, +2,2 pct). Nothing in the computed data gives the board's 90,4. The board's 90,4 on its
  axis table is not reproduced by any basis tried; the board figure is the illustrative one.
- Consequence: neither figure is changed. The readout series carries full precision and the client rounds it.
- Same test, a second board difference: "fără 5 119 ouă fără masă" (eggWeightCycle) is the eggs of the days before the
  first weighed day (15.03); counting every egg without a mass gives 5 616 (497 more after 15.03). The stat uses the
  board's rule (days before the first weighed day).

### sqlc types of the Istoric queries                status: verified (2026-12-09, M9 T10)
- SPEC: §7.10 (plan M9 verify item 9)
- Library / version: sqlc v1.31.1, `internal/db/dbq/history.sql.go`
- Checked: the generated `HistoryRowsRow`, `HistoryCountRow`, `HistoryUsersRow`, `HistoryEntryHeadRow`.
- Finding: `audit_log.id` → `int64`; `record_date` → `*timex.Day`; `farm_ids` / `record_types` stay parameters
  (`[]uuid.UUID`, `[]string`); the row's `farm_names` is `[]string`; `changes` is `[]byte`. A scalar subquery
  (`sapt(...)`) is typed non-null by sqlc and would fail on a row without a cycle, so the query returns the series
  (`placement_date`, `age_at_placement_days`, both pointers through the left joins) and Go computes `calc.SAPT`.
- Consequence: `history.toRow` is the one place that turns the stored row into the JSON row.

### Seeded audit summary changes no golden             status: verified (2026-12-09, M9 T10)
- SPEC: §4.10 D178 (plan M9-D14, verify item 10)
- Library / version: `internal/migratehistory/seeddev.go`
- Checked: `go test ./internal/golden/` after `seeddev.correction` sets `Summary` ("Mortalitate · 4 secțiuni") on the
  two seeded rows; `go test ./internal/migratehistory/...`.
- Finding: `TestGolden` and every JSON golden except `TestJSONGoldenM6Farms` pass unchanged. That one differs only in
  the Jurnal `actions` of imported rows (8 lines `correct`/`delete` true → false), which is T13's change, not the
  summary. No reader returned the null summary.
- Consequence: none; the seeded rows now carry the Jurnal name Istoric shows.

### EXPLAIN (ANALYZE) of the Istoric queries           status: verified (2026-12-09, M9 T10)
- SPEC: §7.10 (plan M9 verify item 14)
- Library / version: PostgreSQL 16, `db/queries/history.sql`
- Checked: `explain (analyze)` of `HistoryRows` (owner, manager; window 22.10–18.11) and `HistoryChipTypes` (owner,
  same window) on the dev seed through the il_app pool.
- Finding: `HistoryRows` uses `audit_log_at_idx` (range on `at`) with an incremental sort on (at, id), then primary-key
  and `cycle_no_overlap` lookups: 0.36 ms owner, 0.06 ms manager (the audit table has 4 rows on the seed). The
  manager's `farm_ids &&` is a filter on the already narrowed window rows (the GIN index is not chosen at this size).
  `HistoryChipTypes` reads `bird_event_farm_date_idx`, `egg_production_farm_date_idx`, `feed_allocation_farm_date_idx`,
  `feed_delivery_farm_type_date_idx`, `weighing_farm_date_idx` and `audit_log_at_idx`, no sequential scan on
  `bird_event` or any record table: 0.28 ms for 751 rows. The one `Seq Scan` is `farm` (2 rows) for the farm names.
- Consequence: no index is needed; no `0004_*.sql`.

### sqlc types of the Cântărire and Introdus azi queries   status: verified (2026-12-09, M9 T15)
- SPEC: §12.3 (plan M9 verify item 9; the Istoric part is recorded above)
- Library / version: sqlc v1.31.1, `internal/db/dbq/weighing.sql.go`, `today.sql.go`
- Checked: the generated `InsertWeighing` params and the Today row types.
- Finding: `weighing.avg_weight_g` → `decimal.Decimal`; `cv_pct`, `uniformity_pct` → `decimal.NullDecimal`; `sample_size` →
  `*int32`. The Today queries return `uuid.UUID`, `Sex`, `BirdEventType`, `int32` (signed `qty`) and `decimal.Decimal` kg,
  and no price column.
- Consequence: `entries` converts the nullable weighing fields through `num.Num` pointers; nothing is hand-typed.

### Jurnal rows that lost their actions               status: verified (2026-12-09, M9 T15)
- SPEC: §7.5 (plan M9 verify item 11, M9-D2)
- Library / version: `internal/farms` (T13), `GET /api/farms/{id}/journal` as the owner on the seed
- Checked: a throwaway test walked every page of the default period of each farm and counted the rows that have an
  `entryId` and all four actions false.
- Finding: Hîrbovăț 34 rows, 5 of them imported transfers (`transfer`, source `migration`) with no actions; Telița 23
  rows, 6 of them. They are the migration entries and the multi-pair transfers (6 of the 22 live transfers). The first
  page of Hîrbovăț (15 rows) has none. The golden files that change are those of `TestJSONGoldenM6Farms` (8
  `correct`/`delete` lines true → false) and the three `home/` files (`today`); T16 pastes the diffs.
- Consequence: no other row kind changes; a simple transfer keeps its actions (`TestJournalSeededActionsUnserved`).

### Introdus azi figures against the boards              status: verified (2026-12-09, M9 T15)
- SPEC: §7.8 (plan M9 verify item 12, D98–D100)
- Library / version: `internal/entries` (`today_seeded_test.go`)
- Checked: `TestToday…` on the seed (clock 18.11.2026 12:00).
- Finding: Dr. Ceban "3 salvări, 7 înregistrări"; H5.1 "în viață ♀ 4 263 · ♂ 342"; H5 "3 872 ouă", "incubabile 3 415 ·
  ouat 45,3% · ghid 57,6% · −12,3 puncte abatere"; Hrană "8 din 8 rânduri · 2 457,9 kg", "♀ 160 g · ♂ 141–144 g"; Ion
  Rusu "1 salvare, 1 înregistrare", Vânzare "salvat la 13:16 · ♀ −1 831 · ♂ −289", included although the clock reads
  12:00 (it is listed by `created_at` on today's date).
- Consequence: none; the figures are the boards'.

### Content-Disposition of the export                  status: verified (2026-12-09, M9 T15)
- SPEC: §7.14 (plan M9 verify item 13)
- Library / version: `internal/export` (`filename.go`), `TestPageExportOwner`, `TestM9ExportContract`
- Checked: the header of a real response.
- Finding: `attachment; filename="Hirbovat-Pasari-SAPT20-59.xlsx"`. The name is ASCII (`textkey.Slug`), so no
  `filename*` is sent. Content-Type is `application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`, and
  Cache-Control is `no-store`.
- Consequence: none.

### M9 latency vs §11.6                                status: verified (2026-12-09, M9 T15)
- SPEC: §11.6, §12.6 M9 "Done when" (plan M9 verify item 5)
- Library / version: `BenchmarkFarmReads` (`cmd/api/contract_test.go`), seeded Hîrbovăț, owner unless named, over the
  socket and the whole chain, the whole body read; `-benchtime 40x`, no `-race`, Apple M5 Max, local PostgreSQL 16.
- Checked: `go test -run '^$' -bench 'FarmReads/(export|audit-owner|today-vet|reports-production|forms-weighing|journal$|home)'
  -benchtime 40x ./cmd/api`.
- Finding (p50 / p95, ms):

  | Case | p50 | p95 | Budget |
  |---|---|---|---|
  | export-cycle-all-tabs (period=cycle, grain=day, five sheets) | 413 | 456 | 3 000 |
  | export-production | 127 | 133 | 3 000 |
  | export-feed | 139 | 142 | 3 000 |
  | audit-owner | 1,5 | 1,9 | 400 |
  | today-vet | 30 | 31 | 400 |
  | reports-production | 65 | 69 | 400 |
  | forms-weighing | 9,5 | 10 | 400 |
  | journal (after T13) | 48 | 63 | 400 |
  | home-owner / manager / vet / viewer | 190 / 113 / 49 / 209 | 201 / 116 / 50 / 275 | 400 |

  Heap during one export of the whole cycle (`runtime.MemStats.HeapInuse`, sampled every 5 ms, server in the same
  process): 4 600 KiB before, 17 744 KiB peak; the file is 126 KiB.
- Consequence: no profile was needed; every sheet stays. Seed-sized only: the audit table has 4 rows.

### Interim matrix failure                             status: verified (2026-12-09, M9 T15)
- SPEC: §3.3 (plan M9 verify item 15)
- Checked: `TestAuthMatrix`, `TestRoutesRecorded` after the routes were mounted and the rows added.
- Finding: green. `TestAuthMatrix` has a row for each of the eight new routes (weighing form and save, today, audit,
  production, the three exports) and a weighing case on `GET`, `PUT`, `DELETE /api/entries/{id}`.
- Consequence: none.
