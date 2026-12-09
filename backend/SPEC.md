# Impex Line · Backend specification

Status: 27.11.2026 · written after design round 3 (voice, D199); stack parts rewritten for **Go + PostgreSQL** (D202, user 27.11.2026) · for the Claude Code agent that builds the backend.
Companion file: `backend/schema.sql` (PostgreSQL 16 DDL; the goose baseline migration `0001`, sqlc-friendly; loads clean in one transaction; its views reproduce the golden values of §11.7 on the Hîrbovăț extract).
Stack in one line: **a Go API service (net/http, pgx/v5 + sqlc, goose) on PostgreSQL 16; the Vue/Nuxt online-only PWA is only the front end and calls it over `/api`** (§1, §12).

---

## 0. How to use this document

**Reading order.** §1 scope and stack → §2 glossary → §3 roles → §4 data model with `schema.sql` open beside it → §5 calculations → §6 rules and refusals → §7 API (JSON conventions and Go types in §7.0) → §8 voice → §9 live updates → §10 exports/imports → §11 non-functional + golden tests → §12 Go implementation (stack, module layout, sqlc, worked example, build plan) → §13 open questions. §5, §6 and §11.7 are the parts tests are written against; §1–§11 say *what*, §12 says *how in Go*.

**Source-of-truth files** (all paths from the repo root; read them for detail, this spec wins where it is more precise):

| File | What it decides |
|---|---|
| `design/kit/decisions-current.md` | Every decision `Dnn` cited here. **Later decisions win** over older ones and over spec text (e.g. D200 observer sees no prices; D201 manual cycle may pick the series; D151 week rule replaces D02/D26; D172 whole-save corrections replace D101; D183 egg categories replace D164; D184 guide lay % replaces RealGhid). |
| `design/kit/PRODUCT.md` | Product, users, constraints (online only, Romanian, counts from events). |
| `design/kit/data-model.md` | Logical tables, cycle rules, "calculated, not stored" formulas (round 2 text is current). |
| `design/kit/spec.md` | Functional spec per feature (A1–A2, B1–B4, C1–C9, D1–D6, E1–E2, F1 voice §8 with the 81-intent catalogue). |
| `design/kit/screens.md` | Screens S1–S22, what each shows per role. |
| `design/kit/components.md` | Exact UI rules where the backend must compute what a component shows (EntryCard refusal bounds, StockReadout, CostBlock, GuideImportPreview). |
| `design/kit/open-questions.md` | Unresolved product questions 1–21 (see §13). |
| `design/data/extracts/*.json` + `README.md` + `key-figures-18-11.md` | Real data to 18.11.2026 ("today" on every board, D152); seed and golden values. |
| `design/data/scripts/data03_build.py`, `data03_check.py` | Workbook → data mapping, sale/death split (D155), lay basis (D156/D159), Cat 1–3 (D183), stock pairing; the reference for the one-time migration (§10.3). They stay Python (workbook → extracts, already run); the Go command `cmd/migrate-history` reads their output. |
| `design/canvas/scripts/realdata.py` | Reference implementation of every derived figure the screens show (alive, lay, feed g, stock days, alerts, missing). Python reference only: port the formulas to Go (`internal/calc`), don't call it. |
| `design/canvas/project/*.dc.html` | The boards; exact Romanian copy of every message quoted in §6 was taken from them. |

**Conventions in this document.** "Romanian strings" in `"…"` are returned or shown verbatim (keep diacritics: ă â î ș ț, the comma-below forms). `{x}` are placeholders filled with formatted values (§11.3). Copy marked *(proposed)* has no board yet: keep it, the user reviews it. Figures are the real Hîrbovăț Seria 2026 data at 18.11.2026 unless marked *illustrative*.

---

## 1. Scope and non-goals

**Stack and deployment (D202, user 27.11.2026)**
- **Backend = one Go service** (`cmd/api`, §12) on **PostgreSQL 16**. Every rule of §3–§11 lives in it: auth, permissions, calculations, validation, audit, live events, voice, exports. It is a separate deployable with its own Dockerfile (§11.13) and its own repo directory (`backend/`, a Go module).
- **Front end = Vue/Nuxt, an online-only PWA** (D08). Nuxt only renders and calls the Go API over HTTPS JSON (+ one SSE stream, + one WebSocket for voice). Nuxt has **no** server API routes, no database access and no business rules; whether Nuxt runs SSR or ships a static build is a front-end decision. Client-side form checks are a convenience: the Go API re-validates everything.
- **Same origin (recommended)**: one public origin, e.g. `https://app.example`, behind a reverse proxy (Caddy, nginx or a managed load balancer): `/api/*` → Go, everything else → Nuxt. The `il_session` cookie is then first-party, `SameSite=Lax` works, no CORS is needed, the CSP stays `'self'`. The proxy must: pass `/api/live` unbuffered and without a short read timeout (SSE, §9), pass the WebSocket upgrade on `/api/voice/stream` (§8.2), forward `X-Forwarded-For`/`X-Forwarded-Proto` (the Go side trusts them only from `TRUSTED_PROXIES`, §11.10), and keep request bodies ≤ 2 MB.
- **If the API must live on another origin** (e.g. `https://api.example` beside `https://app.example`): it must be the **same site** (same registrable domain), otherwise browsers treat `il_session` as a third-party cookie and drop it; a different site is not supported. CORS on the Go side, for the configured `APP_ORIGIN` only: `Access-Control-Allow-Origin: <APP_ORIGIN>` (never `*`), `Access-Control-Allow-Credentials: true`, `Vary: Origin`, allowed methods `GET, POST, PUT, PATCH, DELETE`, allowed headers `Content-Type, Last-Event-ID, X-Voice-Run`, preflight `Access-Control-Max-Age: 600`; preflights from any other origin get no CORS headers. The front end sends `credentials: 'include'` and opens SSE with `new EventSource(url, { withCredentials: true })`. The cookie stays host-only on the API host (no `Domain=`), `SameSite=Lax`. The Origin checks of §11.4 compare against `APP_ORIGIN` exactly as on one origin.

**In scope (MVP)**
- Sign-in, users, farm access (A1, A2, S1, S22).
- Setup: farms, sections (halls/compartments), guides with import, feed types, series with placement, cycles (B1–B4, S18–S21).
- Entry: Zilnic (mortality, culls with reason, sexing errors, eggs: total via Cat. 1–3 + Incubabile, Jos, egg weight), Hrană zilnică (g/bird per section × sex), Cântărire, Transfer, Vânzare, Livrare hrană, Prețuri hrană (C1–C7), Introdus azi, Lipsesc date (C8, C9).
- Views: series, farm (cycle), section pages with tabs Rezumat · Păsări · Hrană · Greutate · Producție, each table-first (PeriodTable), reports Producție and Hrană (Stoc · Livrări · Consum · Cost), Acasă per role (D1–D4, S2–S5, S11, S14).
- Corrections of past data with Motiv and the change log Istoric modificări (E1, E2, S16, S17).
- Export of every table to .xlsx (D5, D191).
- Voice commands (F1, D199): navigate/filter/answer at once, prefill forms, never save.
- Live updates of open pages (D197).
- Egg categories Cat. 1, Cat. 2, Cat. 3 as counts per hall per day, shown as % of eggs in reports (D183, D186).
- One-time developer migration of the history (D09) from the two workbooks via the extracts.

**Out of scope** (do not build tables, endpoints or flags for them)
- Offline entry, background sync, service-worker data caches (D08; PWA install only).
- Notifications of any kind (push, e-mail, Telegram) — alerts are shown in the app only.
- Incubator: `Incubare` batches and `BD Incubator` history (D182).
- An import screen for history (D09) and for anything but guides.
- Voice: wake word / always-on listening, any language but Romanian, voice before sign-in, speech synthesis (spec §7, §8).
- Compare cycles (D6 "later"), egg/hen and hatchability guide lines (D184).
- Self-service password reset (A1).

---

## 2. Glossary (Romanian ↔ English ↔ code)

| Romanian (UI) | English | Code / column |
|---|---|---|
| fermă | farm | `farm`; `type` growth/laying |
| creștere / ouat | growth / laying (farm and guide type) | `farm_type` `growth`/`laying` |
| hală | hall (holds compartments; eggs are counted per hall) | `section` with children |
| secțiune / compartiment | section / compartment (holds birds) | `section` without children (`H5.1`, Telița `H1`, `H5-1`) |
| serie (Seria 2026) | series = one yearly flock | `series` |
| ciclu (deschis / închis) | cycle = one stay of a series in a farm (open / closed) | `cycle` |
| Începe ciclu nou | start a new cycle manually | `cycle.started_by = manual` |
| populare | placement (birds put into the growth farm) | `bird_event.type = placement` |
| transfer / Mută păsări | transfer between sections (any farms) | `transfer` (2 rows per sex) |
| vânzare / golire | sale / emptying (emptying is a sale, D155) | `sale` |
| mortalitate / morți | deaths | `mortality` |
| sacrificare (motiv: boală, șchiopătare, altul) | cull with reason | `cull`, `cull_reason` |
| eroare sexare | sexing error (signed per sex) | `sexing_error` |
| diferență registru | register difference (migration only) | `adjustment` |
| în viață / vii | alive | derived (`v_section_sex_day`) |
| la începutul zilei | at the start of the day (= end of the previous day) | `alive_start` |
| găini ♀ / cocoși ♂ | hens / roosters | `sex` `F` / `M` |
| hrană zilnică, g/pasăre | daily feed, grams per bird | `feed_allocation.g_per_bird` |
| livrare hrană, kg, preț lei/kg, total lei, fără preț | feed delivery, kg, price, invoice total, unpriced | `feed_delivery` |
| stoc, zile rămase, se termină | stock, days left, run-out date | derived (§5.9) |
| tip de hrană (Breeder 2, Cocoși, Starter…) | feed type | `feed_type` |
| cântărire, masă medie, CV, uniformitate, mărime probă | weighing, mean weight g, CV %, uniformity %, sample size | `weighing` |
| ouă (total), incubabile, jos, Cat. 1 / 2 / 3, masa medie | eggs (total = Cat. 1+2+3 + incubabile), hatching eggs, floor eggs (apart), categories, mean egg weight | `egg_production` |
| % ouat | lay % | §5.5 |
| ghid | guide (targets by age week and sex) | `guide`, `guide_week` |
| SAPT / sapt. | the birds' age week | §5.1 |
| Vârstă (zile), vârstă la populare | age in days, age at placement | §5.1, `series.age_at_placement_days` |
| în normă / abatere / refuzat / informație / lipsă / oprit | status words: in norm / deviation / refused / info / missing / off | §5.12, §6 |
| Motiv | reason (≤ 200 characters) | `audit_log.reason` |
| Corectează / corectat / modificat de | correct / corrected / changed by | §7.9 |
| Istoric modificări | change log | `audit_log`, §7.10 |
| Introdus azi | entered today | §7.8 |
| Lipsesc date | missing entries | §5.11 |
| De verificat | to check (alerts) | §5.12 |
| Proprietar / Manager / Veterinar (Medic veterinar) / Observator | owner / manager / vet / viewer | `user_role` |
| din voce | filled from voice (VoiceMark) | §8 |

---

## 3. Roles and permissions

### 3.1 Scope
- **owner** sees and acts on every farm, including farms added later; has no `user_farm` rows.
- **vet, viewer, manager** see and act only on farms in `user_farm` (D03). Every endpoint filters by it; a request naming another farm gets `403 FARM_FORBIDDEN` "Nu ai acces la această fermă." (VO-6, S4 fără acces). A user with no farm gets the S2 state "Nu ai acces la nicio fermă."
- A **transfer** touches two farms: the manager needs both.
- **Series pages** show only the cycles on the user's farms.
- **Prices** (lei/kg, total lei, Cost, lei columns, price endpoints): owner read/write; manager read-only; **viewer (Observator) none anywhere; vet none** (D200, user 26.11.2026, supersedes D91's observer-price part; D06, D64, spec §1 table, the S11 Observator board). The *count* "n livrări fără preț" is not a price and is shown to the owner (Acasă) and on S11 to manager and viewer.
- **Closed series** are read-only for everyone ("nu mai primește înregistrări sau corecții", S18 Închide seria Dialog): writes dated inside a cycle of a closed series → `409 SERIES_CLOSED` *(proposed)* "Seria 2025 e închisă: nu mai primește înregistrări sau corecții."

### 3.2 Time windows (all on the Europe/Chisinau day, §11.1)
| Who | Create | Edit / delete without Motiv | Edit / delete with Motiv (Corectează / Șterge) |
|---|---|---|---|
| vet | only `date = today` (D07, spec C1 "Pentru zilele trecute cere managerului.") | own entries while `today = local date of created_at` (until 23:59, D07); logged with `same_day_author=true`, no reason (D70 A) | never (D71: no action on others' entries; own past entries show "blocat") |
| manager | any `date ≤ today` on own farms (past days: filling missing rows, D65) | own entries the same creation day (D70 B) | any entry on own farms, any past date, Motiv required (E1); someone else's entry from today also goes through Corectează (D70 B) |
| owner | any `date ≤ today` | own entries the same creation day | any entry, Motiv required |
| viewer | – | – | – |

- Future dates are refused for every role: "{date} e în viitor. Alege o dată până la {today}." (S17/S18 boards; also the D37 form "Alege o dată până la 18.11.2026.").
- Undo on a save Toast ("Anulează", D84/D108/D122) = the author deletes or restores within the same window; logged `action=undo`.
- Price undo (S12 Toast) returns the priced deliveries to "fără preț" the same day (D122); later price changes need a Motiv (C6, D69).

### 3.3 Permission matrix (✓ allowed · – refused with 403 · ○ read-only)
| Resource · action | vet | viewer | manager | owner | Notes |
|---|---|---|---|---|---|
| Acasă (S2) | ✓ vet layout | ✓ viewer layout (D89) | ✓ manager layout | ✓ owner layout | §7.6 |
| Zilnic, Hrană zilnică, Cântărire: create | ✓ today | – | ✓ | ✓ | §3.2 |
| Transfer, Vânzare, Livrare hrană: create | – | – | ✓ | ✓ | C3–C5 |
| Livrare: price set / change | – | – | ○ (sees, cannot set) | ✓ | C6, D69 |
| Introdus azi (S15) | ✓ | – | ✓ | ✓ | the caller's own entries |
| Corectează / Șterge with Motiv (S16) | – | – | ✓ | ✓ | E1, D70 |
| Scope pages S3–S5, tabs, tables | – (D64: vets never reach them) | ✓ | ✓ | ✓ | vets read only through entry forms and Acasă; includes `/api/charts`, the Jurnal and the section page and summary *(proposed, M6)* |
| Rapoarte Producție (S14) | – | ✓ | ✓ | ✓ | |
| Rapoarte Hrană (S11): Stoc, Livrări (kg), Consum | – | ✓ | ✓ | ✓ | |
| Rapoarte Hrană: lei, Cost block, price endpoints | – | – | ○ | ✓ | D64, D200 |
| Prețuri hrană (S12) | – | – | – | ✓ | C6 |
| Export .xlsx | – | ✓ (no lei columns) | ✓ | ✓ | where Exportă exists |
| Istoric modificări (S17) | – "Nu ai acces la Istoric modificări." | – same | ✓ rows touching own farms | ✓ all | D104 |
| "modificat de …" mark on a record | plain text | plain text | link to S17 | link | D105, D178 |
| Începe ciclu nou, Schimbă ghidul ciclului | – | – | ✓ | ✓ | B4 |
| Serii: list, Serie nouă, age change, Închide seria | – | – | – | ✓ | D107; "Nu ai acces la Serii." |
| Ferme și secțiuni, Ghiduri, Tipuri de hrană, Utilizatori (write) | – | – | – | ✓ | "Nu ai acces la Ferme și secțiuni." / "… la Ghiduri." / "… la Tipuri de hrană." / "… la Utilizatori." |
| Voice commands | ✓ within the rows above | ✓ | ✓ | ✓ | §8: voice never adds a power |

### 3.4 Voice limits
Voice resolves to the same permission checks (§8.6). In addition, voice **never**: saves, deletes, deactivates, reactivates, retires, closes a series, resets/sets/reveals a password, undoes a saved record, opens or confirms a confirm Dialog, signs in; it never shows prices to vet/viewer or attaches a price to a manager's delivery ("Prețul îl adaugă proprietarul în Prețuri hrană.").

---

## 4. Data model

The DDL is `backend/schema.sql`. This section explains every table, the choices behind it and the rules the DDL cannot express (enforced in the service layer).

### 4.1 Overview
```
app_user ─< user_farm >─ farm ─< section (hall ─< compartment)
                          │  └─ guide_id → guide ─< guide_week (week × sex)
series ─< cycle >─ farm      cycle.guide_id → guide
entry (one save) ─< bird_event · egg_production · feed_allocation · weighing · feed_delivery · feed_stock_adjustment · legacy_mortality
feed_type ─< feed_delivery, feed_allocation
audit_log (one row per save action) · live_event (SSE outbox) · request_replay (idempotent replies) · voice_usage · app_setting · user_session · login_attempt
```
IDs are UUID v4 (`gen_random_uuid()`), so the client can create an idempotency key before saving.

### 4.2 Counts are derived, never stored (D01)
- Birds alive for a section, sex and day = Σ `bird_event.qty` of live rows up to and including that day (`v_section_sex_day.alive_end`). Start of day = end of the previous day (`alive_start`).
- Hall / farm / series totals = sums of their sections (D156: never a register "Total" row).
- `bird_event.qty` is signed: placement +; mortality, cull, sale −; transfer −out/+in; sexing_error ± as recorded; adjustment ± (migration only).
- Optional cache (not needed at this scale: ~13 sections × 2 sexes × 400 days ≈ 10 k rows; the dense view answers in ~25 ms): a table `section_day_snapshot(section_id, sex, date, alive_end, …)` may be added later; it must be rebuilt for `(section, sex, date ≥ D)` in the same transaction as any write dated D, and a nightly job compares it with the view and alerts on drift. Never read a cache for validation.

### 4.3 Users and access
| Table | Key columns | Why |
|---|---|---|
| `app_user` | `login` unique `[a-z0-9.]{3,40}`; `name` ≤ 60; `role`; `active`; `password_hash` argon2id; `password_generated_at/by`; `last_login_at` | A2, D78, D118. Users are never deleted (entries point to them). Login is read-only after creation (D118). |
| `user_farm` | (user_id, farm_id) | D03. Owners have no rows. |
| `user_session` | `token_hash` (sha256 of a 32-byte random cookie), `expires_at` (sliding 30 days), `revoked_at` | A1 "session lasts 30 days on that device"; each slide re-sends the cookie with a fresh `Max-Age`, so an active device stays signed in (user answer Q2, 27.11.2026). Revoked on logout, password reset, deactivation, and **any change of the user's role or farms (all of that user's sessions are revoked; the user signs in again)**. |
| `login_attempt` | login, ip, at, success | A1: 5 failures → 5 min wait. |

**One-time passwords** (D78, D118, D119) need no table: the server generates the password, stores only its argon2id hash, returns the plain text once in the create/reset response, and never again. There is no forced change at first sign-in (A1 has none).

### 4.4 Farms and sections
- `farm`: `name` unique ignoring case and diacritics (`name_key` = lower-case, diacritics removed: "Hirbovat" collides with "Hîrbovăț", D111). `type` growth/laying; changeable only while the farm has no open cycle (D110). `guide_id` nullable ("fără ghid"), composite FK `(guide_id, type) → guide(id, type)` enforces "same type" (B1). A guide change applies to the **next** cycle only (B1).
- `section`: `code` (`H1`, `H5-1`, `H5`, `H5.1`), unique per farm among active sections, case-insensitive. `parent_id` = the hall (one level only, D75; parent in the same farm via composite FK). `sort_order` for reorder among siblings (D75). `retired_at`: retire never deletes, no reactivation (D75; "O secțiune retrasă nu se mai poate reactiva.").
- **Roles of a section** (derived, `v_section_label`): a section **with children is a hall**: it never holds birds, it carries the hall's eggs; a section **without children holds birds**. **Egg unit** of a laying farm = the hall, or the section itself when it has neither parent nor children (`v_egg_unit`).
- Real codes (D152): Telița `H1 H2 H3 H6 H5-1 H5-2` (no halls); Hîrbovăț halls `H5 H6 H7` with compartments `H5.1 H5.2 H6.1 H6.2 H7.1 H7.2` (old codes H1/H3/H4 map by position).

### 4.5 Guides
- `guide(name, name_key unique, type)`; `guide_week(guide_id, week, sex)` PK = "duplicate week + sex refused" (B2). Columns: `feed_g`, `body_weight_g` (weight at the **end** of that week, week 1 = day 7, D157), `mortality_cum_pct` (cumulative; laying guide counts from the start of lay, D161), `lay_pct` (laying ♀ only; Productivitate col I, D184), `hatching_pct` (% incubabile of all eggs, not hatchability, D153), `egg_weight_g`. Null = "– fără date în ghid" (D29).
- `week` = the birds' **age week** SAPT, no offset (D151): "Ross 308 ouat" SAPT 19–65 (lay % 23–62), "Ross 308 creștere" SAPT 1–25 (guide names illustrative, D22).
- **Replace** (Înlocuiește ghidul, D113) replaces all rows in place; every cycle using the guide compares against the new rows from then on; type stays fixed while used. **Delete** only when no cycle uses it ("Folosit de 2 cicluri: îl poți înlocui, nu șterge.").

### 4.6 Series and cycles
- `series(name unique, year unique, status, placement_date, placement_farm_id, placement_inferred, age_at_placement_days 0–140)`. `placement_date` = the date of the first placement (stored because the history has an inferred one: Seria 2025 = 01.11.2024, D36). A closed series is read-only.
- `cycle(series_id, farm_id, guide_id, start_date, end_date, started_by auto|manual|migration, start_inferred, ended_by emptied|manual|migration, start_reason)`.
  - DB guarantees: one open cycle per farm (partial unique index); no two cycles of a farm overlap (`exclude using gist` on `daterange(start,end,'[]')`).
  - A dated record of a farm belongs to the cycle whose `[start_date, end_date]` contains its date (open cycle: up to today). Records do **not** store `cycle_id`: when a correction moves a boundary, the records follow automatically.
  - `guide_id` is copied from `farm.guide_id` when the cycle opens; "Schimbă ghidul ciclului" changes it for the whole cycle ("applies from the cycle start", B4) and is audited.
- The week belongs to the birds (series), not to the cycle: a new cycle never restarts SAPT (D151).
- Auto open/close is maintained by `reconcileCycles` (§6.4) after every write that moves birds.

### 4.7 Entries: one save = one record (D168, D172, D178)
`entry` is the header of one form save. Its figures are child rows pointing to it:

| `entry.kind` | Form | Child rows |
|---|---|---|
| `daily` | Zilnic (S6) for one farm and day; any subset of its sections | `bird_event` (mortality, cull + reason, sexing_error) per section × sex; `egg_production` per hall |
| `feed_daily` | Hrană zilnică (S7) | `feed_allocation` per section × sex (only confirmed rows, D13) |
| `weighing` | Cântărire (S8) | one `weighing` |
| `transfer` | Transfer (S9): one Din, one În, ♀ and ♂ | 2 `bird_event` rows per sex with a count (−n at Din, +n at În, `peer_section_id` = the other side); `farm_id` = Din farm, `peer_farm_id` = În farm |
| `sale` | Vânzare (S10): one farm, rows per section, buyer, note | `bird_event` type `sale` per section × sex |
| `delivery` | Livrare hrană (S13) | one `feed_delivery` |
| `placement` | Serie nouă (S18) placement rows | `bird_event` type `placement` per section × sex; `series_id` set |
| `migration` | one-time import | anything |

- **Uniqueness of daily values**: at most one live value per (section, day, sex, type) for mortality/cull/sexing_error (`bird_event_daily_uq`), per (egg unit, day) for eggs, per (section, day, sex) for feed and weighings. A second create for a key that already has a live value is refused with `409 ALREADY_ENTERED` + the owning `entryId`, and the client opens that entry in Editează or Corectează (spec C1 "A second save replaces the earlier entry"; D77 "deja introdus"). Two people can therefore save different sections of the same farm-day as two entries.
- **Empty is null, never 0**: a field left empty creates no row; "Fără pierderi azi" creates rows with 0 (D53).
- **Soft delete**: `entry.deleted_at/by/delete_reason`; the same transaction sets `deleted_at` on every child row. An edit that removes a value soft-deletes its child row; a changed value is updated in place; a new value inserts a row. Old/new values live in `audit_log` (§4.10).
- `entry.source = 'voice'` when the save still carried at least one "din voce" mark (D199 note); `client_request_id` = the form draft's idempotency key (§7.0).
- `entry.corrected = true` after a Corectează (Tag "corectat"; EventRow "modificat de Ion Rusu · 18.11.2026, 10:12").

### 4.8 Birds, eggs, feed, weighings
- `bird_event`: `(entry_id, farm_id, section_id, date, sex, type, qty, cull_reason, peer_section_id, note, deleted_at)`. Only sections without children; never on a retired section. `cull_reason` required when a cull qty ≠ 0 (stored ASCII `boala|schiopatare|altul`, shown "boală / șchiopătare / altul").
- `egg_production`: per egg unit and day: `floor_eggs` (Jos), `cat1`, `cat2`, `cat3`, `hatching_eggs` (Incubabile), `avg_egg_weight_g`; `total_eggs` is a generated column = Cat. 1 + Cat. 2 + Cat. 3 + Incubabile, null until all four are filled (D18, D53, D183). Only at laying farms.
- `feed_type(name unique ignoring case/diacritics, for_sex nullable = ambele sexe, active)`: global list (D116). For-sex fixed once used; retire refused while any farm has stock; delete only when unused.
- `feed_delivery(farm, feed_type, date, qty_kg > 0, note, price_per_kg, total_lei, price_input, priced_by, priced_at, price_from_register)`: the manager enters type/date/kg (no price, C5); the owner adds lei/kg **or** total lei and the other is derived (C6). Both price columns null = "fără preț".
- `feed_stock_adjustment`: migration only (the workbook's −300 kg and the 3 000 kg ♀→♂ move, DATA03).
- `feed_allocation(section, date, sex, feed_type, g_per_bird 1–300, kg_recorded)`: kg is **derived** (§5.8) unless `kg_recorded` (migration: the register's typed kg, D163) is set.
- `weighing(section, date, sex, avg_weight_g, cv_pct, uniformity_pct, sample_size)`; CV, uniformity, sample optional (D95).
- `legacy_mortality`: deaths per compartment-day of past cycles that have no flock count (Seria 2025, D54), display only; `emptying` rows are never shown as mortality (D52/D92).

### 4.9 Indexes and why
All per-farm reads filter `deleted_at is null` and a date range: partial indexes `(farm_id, date)` on every child table, `(section_id, sex, date)` on `bird_event` for the running count, `(created_by, created_at)` on `entry` for Introdus azi, GIN on `audit_log.farm_ids` for the manager's Istoric filter, `(at)` on `live_event` for SSE replay.

### 4.10 Audit log (E1, E2, D70, D172, D178, D199)
One row per **save action** (not per field):
| Column | Content |
|---|---|
| `action` | `create`, `update`, `delete`, `undo`, `restore`, `price_set`, `price_change`, `cycle_*`, `series_*`, `setup_change`, `user_change`, `password_reset`, `user_deactivate`, `user_reactivate` |
| `entity`, `entity_id`, `entry_id`, `entry_kind` | what changed |
| `record_types` | the S17 chips this row matches: `mortalitate`, `sacrificare`, `eroare_sexare`, `transfer`, `populare`, `vanzare`, `hrana`, `livrare`, `pret`, `cantarire`, `oua`, `ciclu`, `setari` (D178: a move between sections counts as Transfer, a priced delivery as Preț hrană) |
| `farm_ids` | every farm the change touches (transfer: both) |
| `record_date` | the record's day |
| `reason` | Motiv; null only for same-day author edits (D70 A) and system rows (auto cycle open/close) |
| `same_day_author` | "editat"/"șters" before 23:59 by the author |
| `summary` | the Jurnal name of the save: "Mortalitate · 4 secțiuni" (D178) |
| `changes` | `[{ "key": "H5.2 · găini moarte", "section": "H5.2", "sex": "F", "field": "mortality", "old": 1, "new": 3 }]` — the old → new pairs Istoric shows |
| `old_values` / `new_values` | full JSON snapshot of the save (child rows) before/after |
| `source`, `voice_transcript` | `voice` + the command text only when the saved form still carried a "din voce" mark (D199) |

Rules: every write is logged, creates included (needed for "who entered what" and for voice transcripts). Istoric (§7.10) lists every action except plain `create` from the forms, but it does list a `create` that carries a voice transcript (the first-use notice promises the text "rămâne în Istoric modificări") *(assumption, open question 18)*. Price set and price change are logged (C6): one `price_set` row per batch *(proposed, M4 Q10)*: entity `feed_delivery`, `entity_id` = the first item's delivery, `record_date` = the earliest delivery date, `record_types {pret}`, summary *(proposed)* "Prețuri · 4 livrări · 18 160 kg", `changes` per delivery `{ "key": "Breeder 2 · 12.11.2026 · lei/kg", "field": "pricePerKg", "old": null, "new": 7.74 }` and the *(proposed)* `"Breeder 2 · 12.11.2026 · total lei"` / `totalLei` pair, `new_values` = the deliveries with their prices (the price undo reads them back). *(proposed, M4 Q11, Q12)* A price undo writes `undo` (`same_day_author`, the batch's summary, `changes` new → null, `old_values` = the prices); a price change writes `price_change` with summary *(proposed)* "Preț schimbat · Breeder 2 · 13.11.2026" (no price in the summary, as the batch's), the Motiv in `reason`, the lei/kg and total pairs in `changes` and `old_values` = the replaced price, who set it and whether it was "din registru". A Livrare hrană save writes `create` with summary *(proposed)* "Livrare · 9 000 kg Breeder 2" (§6.7).

*(proposed, M5 Q12, D7, D9)* Entry changes (edit, correction, delete, undo, restore of `daily`, `feed_daily`, `delivery` entries):
- **`changes`** is a list of `audit.Change` `{ "key", "section"?, "sex"?, "field"?, "old", "new" }`; `old` and `new` are always present and each is a JSON number, a string or `null` (null = the field was empty / is cleared). A text value is the shown word: the cull reasons "boală", "șchiopătare", "altul", a feed type's name, a note. Keys: "H5.2 · găini moarte", "H5.2 · cocoși morți", "H5.2 · găini sacrificate", "H5.2 · cocoși sacrificați", "H5.2 · motiv sacrificare găini", "H5.2 · motiv sacrificare cocoși", "H5.2 · eroare sexare găini", "H5.2 · eroare sexare cocoși", "H5 · ouă jos", "H5 · Cat. 1", "H5 · Cat. 2", "H5 · Cat. 3", "H5 · incubabile", "H5 · masa medie g", "H5.1 · g găini", "H5.1 · g cocoși", "H5.1 · tip hrană găini", "H5.1 · tip hrană cocoși", "Livrare · kg", "Livrare · tip", "Livrare · notă", and for a priced delivery whose kg changed the re-derived pair under M4's keys ("Breeder 2 · 12.11.2026 · lei/kg" / "· total lei"). `field` is the value's JSON field (`mortality`, `cull`, `cullReason`, `sexingError`, `floor`, `cat1`, …, `g`, `feedTypeId`, `qtyKg`, `note`). An edit or correction lists its diff in document order, the undo of one the diff back (new → old); a delete, the undo of a create and a restore list none.
- **`old_values` / `new_values`** are a snapshot of the entry's child rows, every row with its id, under its table's name, with its section code and feed type name, tables without rows left out: `{ "birdEvents": [ {id, sectionId, section, sex, type, qty, cullReason?} ], "eggProduction": [ {id, sectionId, section, floor, cat1, cat2, cat3, hatching, avgWeightG} ], "feedAllocations": [ {id, sectionId, section, sex, feedTypeId, type, g, kgRecorded?} ], "feedDeliveries": [ {id, feedTypeId, type, kg, note, pricePerKg?, totalLei?, priceInput?, pricedBy?, pricedAt?, priceFromRegister?} ] }` (`qty` is the stored signed delta; `total_eggs` is generated and never stored). An `update` row's `old_values` adds `"corrected"` (the flag before; an undo puts the rows and the flag back); its `new_values` is the new save. A `delete` (and an undone create) stores in `old_values` exactly the rows it soft-deleted, plus `"sectionId"` for a per-section delete (D98); `new_values` is null. A `restore` reads the caller's latest `delete` row of the entry and un-deletes exactly those row ids (and the entry after a whole-save delete), so rows an earlier edit superseded stay deleted; its `new_values` = the rows restored. No migration is needed: soft delete is an UPDATE (`il_app` has it on these tables).
- **Rows**: `update` with `same_day_author = true` and `reason` null for an author's edit on the creation day; with the Motiv for a correction. `delete` with `same_day_author` for the author's, else with the Motiv (also in `entry.delete_reason`). `undo` (`same_day_author`, no Motiv: the reason stays on the update row). `restore` (`same_day_author`, no Motiv). Summary = the save's (§6.2), a per-section delete "Mortalitate · H5.2".

Auto cycle open/close are logged with `user_id = null`. The table is append-only (revoke UPDATE/DELETE from the app role).

### 4.11 Live outbox, voice usage, settings
- `live_event(id bigserial, at, farm_ids[], type, payload)`: written in the same transaction as the change together with `select pg_notify('live_event', id::text)` (PostgreSQL delivers a notification only when the transaction commits, and drops it on rollback); the SSE handler replays from `Last-Event-ID` (24 h retention). §9.
- `voice_usage(user_id, day, commands, audio_seconds, llm_tokens_in/out)`: cost tracking without text (§8.9).
- `app_setting`: D19 thresholds and limits (seeded in `schema.sql`); code reads them once per request.
- `request_replay(client_request_id pk, user_id, route, status, body bytea, created_at)`: the exact response bytes of every create that carried a `clientRequestId`, written in the save's transaction; a repeat returns them unchanged (§7.0, §12.5). `bytea`, not `jsonb`, so key order and spacing never drift. Purged after 7 days by the maintenance role; `entry.client_request_id` keeps the key, so a repeat after the purge gets `409 ALREADY_ENTERED` with that `entryId` instead of a new save, when the caller created that entry and it is of the route's kind; otherwise `409 STALE` *(M3 review SEC-1)*.

### 4.12 Views in `schema.sql`
| View | Columns (main) | Used for |
|---|---|---|
| `v_cycle` | cycle + series name, `age_days_start`, `sapt_start`, `sapt_end_or_today`, `is_open` | cycle lists, track, "SAPT 20–59" spans |
| `v_bird_event` | live events + `count_removed` | event log (Jurnal) |
| `v_section_sex_delta` | per section × sex × day: placed, deaths, culls, sexing_error, transfer_in, transfer_out, sold, adjustment, delta | daily rows |
| `v_section_sex_day` | dense days (first event → max(last event, today)) with the above + `alive_start`, `alive_end` | every count, the never-below-0 check |
| `v_farm_sex_day` | farm sums | farm tables |
| `v_egg_unit`, `v_egg_day` | eggs per unit/day + `hens_start`, `lay_pct` | Producție |
| `v_feed_consumption` | allocation + `birds_start`, `kg` | Hrană, stock |
| `v_feed_stock` | per farm × feed type × movement day: delivered, consumed, adjusted, `stock_end` | Stoc, days left |
| `v_section_label` | code, hall code, is_hall, retired | labels and audit keys |
SQL functions: `app_today()`, `age_days(series, date)`, `sapt(series, date)`.

---

## 5. Derived calculations

Notation: `d` a local day; `s` a section; `x` a sex; `scope` = farm, hall, section or series; Σ over live rows only. Every formula below is computed **server-side** from full-precision values and rounded **once, at the end**, half away from zero (D82; §5.15). Reference values are real (Hîrbovăț, Seria 2026) unless marked.

### 5.1 Age, week, week boundaries (D151, D159)
```
age_days(series, d) = series.age_at_placement_days + (d − series.placement_date)      -- integer days, 0 on placement day
SAPT(series, d)     = floor(age_days / 7) + 1                                          -- 13 d → 2, 14 d → 3
week_first_day(k)   = series.placement_date + 7·(k − 1) − age_at_placement_days
week_last_day(k)    = week_first_day(k) + 6
```
- Seria 2026: placed 07.10.2025 (a Tuesday), age 0 → weeks run Tue–Mon; 18.11.2026 = age **407**, **SAPT 59**; SAPT 59 = 17.11–23.11.2026; 24.02.2026 = age 140, SAPT 21; Hîrbovăț cycle start 22.02.2026 = age 138, SAPT 20.
- The table column "Vârstă (zile)" = `age_days` (407), not the workbook's Zile (408 = age_days + 1, D159).
- The week of a page/scope = the week of the series of the cycle shown. On the series page every row uses the series' week. A record's SAPT never depends on the farm or the cycle (transfers keep age; a new cycle doesn't restart it).
- Weekday labels in day rows: `Lu Ma Mi Jo Vi Sâ Du` ("Ma 17.11 · 406 · 59").
- **Partial week**: a week row covers only the days that are inside the period **and** the cycle **and** ≤ today; it carries `daysInRow` and the label "2 din 7 zile" (SAPT 59 on 18.11.2026; Hîrbovăț's first week SAPT 20 holds 22.02–23.02 = 2 din 7). Sums cover those days; rates use those days only.
- **Age change** (B3, owner): changing `age_at_placement_days` from a to b gives `age_days'(d) = age_days(d) + (b − a)` and `SAPT'(d) = floor(age_days'(d) / 7) + 1` for every day of the series (Seria 2026, 0 → 7: today age 407 → 414, SAPT 59 → 60); every comparison is re-read from the guides by the new SAPT. Nothing is stored per week, so nothing else changes.

### 5.2 Periods (FilterBar, D191, D192, D45)
| Period | Weeks/days covered |
|---|---|
| `cycle` "Ciclul curent" (default on S4, S5, S11, S14) | SAPT(cycle.start) … SAPT(min(cycle.end, today)); days clipped to the cycle |
| `cycle` on a past cycle ("Tot ciclul", D52) | the whole closed cycle |
| `weeks:n` ("4 săpt.", "8 săpt.", "13 săpt.") | the current SAPT and the n − 1 before it, clipped to the cycle ("4 săpt." on 18.11.2026 = SAPT 56–59) |
| `interval:from,to` | days from..to (to ≤ today, else "Până la {to} e în viitor. Alege o dată până la {today}."); weeks touched; partial weeks clipped; label = the §11.3 range "01.11–15.11.2026" *(proposed)* |
| series page (no FilterBar, D63) | the whole series: SAPT of the first placement … today/last day |
- Every table opens on the **last 4 weeks** of the period; older weeks load 4 at a time (§7.12).
- The record-type chips/column groups of a period = the record types that have at least one live record in the **whole period** (D45, D192 note), so columns don't change while weeks load.

### 5.3 Birds alive (D01, D53, D162)
```
alive_end(s, x, d)   = Σ bird_event.qty  (section s, sex x, date ≤ d)            -- v_section_sex_day.alive_end
alive_start(s, x, d) = alive_end(s, x, d − 1)
alive(scope)         = Σ over the sections of the scope
```
- Day row "În viață" = `alive_end` of that day. Week row = `alive_end` of the week row's last day. Foot total = `alive_end` of the latest loaded day.
- Entry forms show "în viață la începutul zilei" = `alive_start` (D53, D181); "Toate" in Transfer/Vânzare fills the current count = `alive_start + today's movements already saved`.
- 18.11.2026: start ♀ 14 395 · ♂ 1 083 → end ♀ 12 561 · ♂ 794 (H5.1 4 263 · 342, H5.2 4 281 · 323, H6.1 3 542 · 124, H6.2 475 · 5, H7 0 · 0).
- A section emptied in the period shows `–` after its last day with the group head "goală din 14.11" (H7, D158/D161); `empty_since(scope)` = the last day its count went from > 0 to 0 and stayed 0.
- **Sexes present** in a section on d = sexes with `alive_start > 0` (or a movement that day). Forms show only those ("H1 are doar găini.").

### 5.4 Deaths, culls, sales, transfers (D155, D165)
| Column | Day value | Week / total |
|---|---|---|
| Morți (Mortalitate) | Σ −qty of `mortality` | Σ days |
| Sacrificare | Σ −qty of `cull` (reason in the event log) | Σ |
| Eroare sexare | Σ qty of `sexing_error`, signed as recorded | Σ |
| Transfer | Σ qty of `transfer`, signed (+ in, − out); on the farm scope internal moves net to 0 | Σ |
| Populare | Σ qty of `placement` | Σ |
| Vânzare / vândute | Σ −qty of `sale` | Σ |
| Rezumat "Morți" | mortality **+ culls** (as the register counts them, D165) | Σ |
- **Sales are never mortality** (D155). Mortality % excludes sales. Alive falls by both.
- Migration rule only (not an app rule): Hîrbovăț compartment-days from 12.11.2026 with ≥ 40 birds booked as mortality are sales (DATA03): 12–18.11 ♀ 12 801 · ♂ 1 182 sold; 18.11 real deaths ♀ 3 · ♂ 0; sold ♀ 1 831 · ♂ 289.

### 5.5 Cumulative mortality % (D161, D162)
```
base(scope, x, cycle)   = Σ birds that ENTERED the scope from outside it during the cycle
                           (placement + transfer in whose peer section is outside the scope), up to d
deaths(scope, x, d)     = Σ mortality + Σ culls of the scope in [cycle.start, d]        -- real deaths only, never sales
cum_mort_pct(scope,x,d) = 100 × deaths / base          (null when base = 0)
```
- Hîrbovăț to 18.11.2026: ♀ 1 521 ÷ 26 883 = **5,66 %**, ♂ 1 048 ÷ 3 024 = **34,66 %** (cycle deaths from arrival; the culls of the real data are inside these deaths).
- Shown on Păsări week rows and day rows (group "% cumulat", one decimal "5,7%") and as the Stat "Mortalitate cumulată".
- Guide: `guide_week.mortality_cum_pct` for SAPT(d), ♀ (laying ♀ only: 7,25 at SAPT 59). Status: actual > guide → `abatere`, else `în normă`; the Stat adds "(ghid din intrarea în ouat)" because the guide counts from the start of lay (D161). No ♂ guide → "– fără date în ghid".
- A past cycle without a flock count (Seria 2025) shows deaths as counts from `legacy_mortality` (emptying days excluded) and `–` for the % with the reason (D54).

*(proposed, M7 D11)* Opening balance (the §5.5 base). The birds alive at the end of the day before a cycle's start count in that cycle's base (`calc.FarmBase`, `SectionsScopeBase`, `ReportsCostInputs` and the leaf query). It is 0 for every auto cycle (opened on an empty farm) and for migration cycles, so the seeded figures do not move.

### 5.6 Lay %, eggs, categories, egg weight (D18, D156, D159, D162, D176, D183, D184, D186)
```
eggs(u, d)          = egg_production.total_eggs = cat1 + cat2 + cat3 + hatching_eggs      (Jos apart, D18)
hens_start(u, d)    = Σ alive_start(s, F, d) over the compartments of egg unit u
lay_day(u, d)       = 100 × eggs(u,d) / hens_start(u,d)                                     -- D156: START of day
hen_days(u, W)      = Σ_{d ∈ W, eggs(u,d) not null or hens_end(u,d) = 0} hens_start(u, d)  -- D159; M2 Q1: the emptying day counts
lay_week(u, W)      = 100 × Σ_{d ∈ W} eggs(u,d) / hen_days(u, W)                            -- never the mean of daily %
farm / hall         = the same with Σ over egg units (section sums, never a register Total row)
inc_pct  = 100 × Σ hatching_eggs / Σ eggs        jos_pct  = 100 × Σ floor_eggs / Σ eggs
catk_pct = 100 × Σ catk / Σ eggs                  (cat1_pct + cat2_pct + cat3_pct + inc_pct = 100)
egg_weight(W)       = Σ (eggs × avg_egg_weight_g) / Σ eggs   over unit-days with both values  -- D176, empty days excluded
guide_lay(d)        = guide_week.lay_pct for (cycle.guide, SAPT(d), F)                       -- Productivitate col I (D184)
guide_lay(period)   = Σ guide_lay(d) × hens_start(d) / Σ hens_start(d)                       -- weighted by hen-days (D162)
diff_pts            = lay − guide_lay        status = |diff_pts| > 3 → abatere, else în normă (D19)
```
- 18.11.2026 farm: 5 914 ÷ 14 395 = **41,1 %** (guide 57,6 % → −16,5 pct, abatere); H5 45,3 % (−12,3), H6 34,9 % (−22,7). The workbook's 47,1 % (end-of-day count) is not used.
- A unit-day is a hen-day when the unit has eggs that day **or** its hens are gone at the end of the day (the sale/emptying day, like §5.11): H7 on 14.11.2026 (6 915 hens at the start, sold out, no egg entry) counts, so SAPT 58 is 156 418 hen-days and the foot SAPT 56–59 545 038 (M2 Q1). A week without any egg entry has no lay % (`–`), even with hens.
- SAPT 59 (17–18.11, 2 din 7 zile): 11 806 ÷ 29 221 hen-days = **40,4 %** (between its days 39,7 % and 41,1 %; the end-of-day basis 43,8 % is rejected). SAPT 58: 47 512 ÷ 156 418 = 30,4 %.
- Eggs 18.11: 5 914 · incubabile 5 308 (89,8 %) · jos 158 (2,7 %). Categories 18.11: H5 Cat. 1 13 · Cat. 2 417 · Cat. 3 27 + Incubabile 3 415 = 3 872; H6 8 · 110 · 31 + 1 893 = 2 042; farm SAPT 59 Cat. 0,3 % · 6,2 % · 1,1 %.
- Egg weight 18.11 farm = (3 872 × 67,04 + 2 042 × 65,08) ÷ 5 914 = 66,4 g; SAPT 58 H7 66,3 g, farm 66,6 g.
- "Găini" on a Producție week row = hens at the **start of the week** (D162); on a day row = `hens_start`.
- Egg data only exist per egg unit: a compartment's Producție shows its hall's figures with the note "ouăle se numără pe hală (H5)".

### 5.7 Feed: kg, g/bird, guide (D38, D46, D163, D165)
```
kg(row)              = g_per_bird × alive_start(s, x, d) / 1000      (or kg_recorded for migrated rows)   -- start of day (DATA03)
kg(scope, x, d)      = Σ kg(row)
g_day(section, x, d) = the typed g_per_bird
g_day(scope, x, d)   = 1000 × Σ kg / Σ alive_start over the fed rows of that day                         -- bird-weighted (D38)
g_week(scope, x, W)  = 1000 × Σ_W kg / Σ_W bird-days on fed days (kg > 0)                                -- D38, D165
guide_g(x, d)        = guide_week.feed_g for (cycle.guide, SAPT(d), x);  period: weighted by bird-days
deviation_pct        = 100 × (g / guide_g − 1);  |deviation| > 10 → abatere (D19)
```
- 18.11.2026: ♀ 14 395 × 160 g = **2 303,2 kg**; ♂ 154,7 kg (144/143/142/141 g by section); guide SAPT 59 ♀ 157 g · ♂ 156 g. SAPT 58: ♀ 22 230,9 kg · ♂ 1 682,7 kg, g ♀ 155,9 · ♂ 142,2.
- A day with no allocation for a section × sex with birds is **missing**, never carried over (data-model). An allocation of 0 kg (the register's row on H7's sell-out day 14.11.2026) is not a fed day: SAPT 58 ♀ = 142 583 bird-days. Week rows cover fed days only and name the gap ("6 din 7 zile").
- Like-for-like totals (D46): Σ daily g over the fed days vs the guide over the same days.
- Migrated anomaly kept as typed: 02–06.11.2026 kg = 460 per compartment while g × birds ≈ 690 (D163, open question 12); the Hrană foot note says so.
- *(proposed, M3 T7)* The Consum farm **day row** (`view=report-feed`, §7.4) shows the register's g ("zi = g din registru", its foot note, §7.12): `g = 1000 × Σ kg / Σ birds(row)` over the fed rows of that day, with `birds(row) = 1000 × kg(row) / g_per_bird` (`alive_start` for a row without g; equal to `alive_start` for app rows), the birds the row's kg was rationed for. So a migrated kg far from g × alive_start (D163) or a register kg on a sale day (H6.2 ♀ 15.11.2026: 428 kg) keeps the typed g. Hîrbovăț ♀: 03.11.2026 161,2 g (not 2 760 kg ÷ 25 668 birds = 107,5), 05.11 145,5, 15.11 160,0. Week, section and period rows stay `g_week` (kg ÷ bird-days): SAPT 57 ♀ 130,5 g.

### 5.8 Stock, days left, run-out (data-model; SYS04; D40, D49, D50)
```
stock(farm, type, d)   = Σ deliveries(date ≤ d) − Σ kg of allocations of that type in the farm's sections (date ≤ d) + Σ adjustments(date ≤ d)
avg_daily(farm, type)  = Σ consumption over the last 3 complete days ÷ 3
                         (window ends today when every row with birds has today's Hrană zilnică, else yesterday)
days_left              = stock ÷ avg_daily        (one decimal)
run_out_date           = window_end + floor(days_left) days
```
- 18.11.2026: Breeder 2 **31 664,9 kg** (= 1 114 110 delivered − 300 − 3 000 adjusted − 1 079 145,1 consumed), avg 16–18.11 2 392 kg/zi → **13,2 zile**, se termină 01.12.2026; Cocoși **1 781 kg**, 171 kg/zi → 10,4 zile, 28.11.2026.
- Lamp: stock < 0 → `abatere` "stoc sub 0 · verifică livrările"; days_left < 5 → `abatere` "sub pragul de 5 zile"; avg = 0 → `oprit` "– fără consum în ultimele 3 zile"; farm without an open cycle → `oprit` "fără ciclu deschis" (Telița never shows its workbook −716 kg).
- Hrană zilnică "Stoc după azi" = stock at the end of today including the form's confirmed rows (draft), "din {stock now} kg".
- *(proposed, M3 D7)* Computed with an explicit day, never from the dense views (`v_feed_stock`, `v_feed_consumption`, `v_section_sex_day` stop at `app_today()`): Σ deliveries − Σ allocation kg (the migrated `kg_recorded`, else g × alive_start as a running sum of the leaf deltas) + Σ adjustments. The window is the last `alert.stock_avg_days` (3) complete days; it ends today when every section × sex with `has_birds(today)` (§5.11) has a live allocation, else yesterday; one window per farm, shared by its types. `days_left` is clamped at 0 when the stock is below 0 (S7 "stoc sub 0": "0,0 zile · se termină azi", run-out = window end); `run_out_date` and the `alert.stock_days_min` (5) lamp threshold use the full-precision days (13,237 → shown 13,2, run-out 18.11 + 13); avg = 0 → `days_left` and `run_out_date` null. A type with no movement up to the day is left out; a farm with no cycle at all has no "ultimul ciclu" sub line. Plurals *(proposed)*: "sub pragul de 1 zi", "sub pragul de 20 de zile", "– fără consum în ultima zi" (a 1-day window).
- *(proposed, M3 Q5)* The form state's "stoc acum" (`stock[].kg`) and a save's `byType[].stockAfter` are always the stock at the **end of today** (after the save), for a past-day save too; the save Toast's "stoc Breeder 2: …" therefore always means "now". H5 still checks every day from the saved date to today.

### 5.9 Feed cost (D05, D49, CostBlock)
```
deliveries(cycle)  = farm deliveries dated in (end_date of the farm's previous cycle, cycle.end_date or today]   -- pre-stocking before the first birds belongs to the cycle
lei(cycle)         = Σ total_lei of priced deliveries;  kg_priced = Σ their kg
unpriced(cycle)    = count, Σ kg, first–last date of deliveries without a price ("fără preț")
lei_per_bird       = lei ÷ birds at the cycle start (placed, or arrived by transfer: base ♀ + ♂ of §5.5 at the farm)
lei_per_egg        = lei ÷ Σ eggs of the cycle to date        (growth: "–" "creștere, fără ouă")
series total       = Σ lei ÷ series placement (♀ + ♂);  ÷ Σ eggs of the series
```
*(proposed, M4 Q6)* In Rapoarte › Hrană the window follows the FilterBar period per farm, on the farm's shown cycle (open, else latest): `cycle` = the window above; `weeks:n` = that cycle's resolved weeks; `interval` = the typed days, not clipped to the cycle; `lei_per_egg` then divides by the eggs in that window ("fără ouă în perioadă" *(proposed)* when a laying cycle has none). The series total appears only when the rows cover every farm with a cycle of that one series (§7.12).

Whole lei for totals, 2 decimals for unit costs. Seria 2026: Telița 263 740 kg · 2 031 768 lei · 64,32 lei/pasăre (÷ 31 590); Hîrbovăț 1 174 480 kg priced · 9 562 437 lei · **319,74 lei/pasăre** (÷ 29 907) · **1,88 lei/ou** (÷ 5 073 155 eggs to 18.11) + 18 160 kg fără preț (4 livrări, 17.02–12.11.2026); total 11 594 205 lei · 367,02 lei/pasăre · 2,29 lei/ou.

### 5.10 Weighing vs guide (D157)
```
guide_weight = guide_week.body_weight_g for (cycle.guide, SAPT(d) − 1, x)       -- weight at the END of the week just ended
diff_pct     = 100 × (avg_weight_g − guide_weight) / guide_weight               -- one decimal
status       = |diff_pct| > 5 → abatere, else în normă;  no guide row → "– fără date în ghid"
```
- 24.02.2026 Telița H1 ♀ 2 553 g, SAPT 21 → guide week 20 2 370 g → **+7,7 %, abatere** (the old D95 comparison with week 21 is superseded).
- A Greutate week row shows that week's weighing; at farm/hall scope several sections' weighings of the same sex in a week are combined as the bird-weighted mean (weights × `alive_end` on the weighing day) *(assumption)*. A week without one opens to one muted row "fără cântărire în această săptămână" (D167).

### 5.11 Missing entries · Lipsesc date (C9, D65, D181)
For each day d in [today − 7, today] (today only from 12:00 local), each section s with birds and each kind:
```
has_birds(s, x, d)  = alive_start(s, x, d) > 0 and alive_end(s, x, d) > 0          -- the sale day that empties s is not missing
zilnic missing      = ∃ x with has_birds and no live mortality row for (s, x, d)      -- one row per section × day
hrana  missing      = has_birds(s, x, d) and no live allocation for (s, x, d)         -- one row per section × sex × day
```
An allocation is keyed by section × sex × day and carries exactly **one** feed type (unique index `feed_allocation_uq`; one ration per row, so a section × sex can't split a day over two types — assumption A15). Hence a Hrană missing row is section × sex × day (its feed type, if shown, is the row's last-used type), and stock per feed type sums the allocations of that type. One row per section × kind (× sex for Hrană) × day, newest first; each row opens its form at that day (manager) or shows Tag "blocat" + "o completează managerul" for a vet on a past day (D65). Example: H7.1 / H7.2 ♀ Hrană zilnică 13.11.2026 (g in the register, no kg).

*(proposed, M8)* **Window read and rows.** The window is `from = today − missing.days_back` to `today` (`missing.from_hour` cuts today off before 12:00 local; before it the sub line shows the clock time, "Hîrbovăț · 10:40 · ultimele 7 zile"). One range query (`AlertsSectionWindow`, from `from − 1` to `today`) gives, per bird-holding section × sex × day, `alive_start`, `alive_end`, whether a live mortality row exists and the typed g; a seeded test proves it equal to `CalcSectionFeedDay` per day. The empty farm has no rows. Row order: day descending, then the farm's section tree order, Zilnic before Hrană, ♀ before ♂; S2 lists the farms in name order.
- Manager and vet row (`alerts.MissingRow`): title "H7.1 · Hrană zilnică ♀ găini" ("♂ cocoși" for M); sub "13.11.2026 · SAPT 58 · ♀ 4 224 în viață · ieri 155 g" (`alive` = `alive_end` of that sex; `lastG` = the day before's typed g, "ieri {g} g" and the key omitted when it has none); action "Completează". A vet's row for a day before today is `locked: true` with `tag` "blocat", no `action`, sub "13.11.2026 · SAPT 58 · zi trecută · o completează managerul".
- Zilnic row copy: title "H5.1 · Zilnic"; sub "13.11.2026 · SAPT 58 · ♀ 4 224 · ♂ 120 în viață" (`sex` omitted, `alive` carries both sexes). The seed has no Zilnic gap in the window, so golden 34 has Hrană rows only.
- `lastG` and `alive` are plain numbers (`alive` `{ "F", "M" }`, the other sex's is 0 on a Hrană row); the client formats them.

### 5.12 Alerts · De verificat (D19, D169, D181, realdata.alerts)
One alert set per farm and day, computed once; S2 shows all the user's farms, S4 Rezumat the farm's subset. Display order:
| Kind | Condition (day d) | Title example | Roles |
|---|---|---|---|
| `lay` | hall daily lay < guide − 3 pts; `since` = first day of the uninterrupted run | "H5 · ouat 45,3% · ghid 57,6% · −12,3 pct" / "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026" · link "Vezi producția" · Lamp abatere | all but vet |
| `feed` | section × sex g deviates > 10 % from guide | "H5.2 ♂ · 173 g · ghid 156 g · +11%" *(illustrative)* | all but vet |
| `missing` | §5.11 rows | "H7.1 · hrană ♀ – lipsă" / "13.11.2026 · SAPT 58" | owner, viewer (manager and vet have the Lipsesc date block instead, D86, D169) |
| `stock` | days_left < 5 or stock < 0 | "Breeder 2 · 3,8 zile" *(illustrative)*, "consumul depășește livrările" · "Deschide stocul" | owner, manager, viewer |
| `unpriced` | any delivery without price | "4 livrări fără preț · 18 160 kg" | owner only (own UnpricedCount block) |
Guide-based kinds are skipped when the cycle has no guide. An empty farm shows "nimic de verificat" + "Telița e goală din 28.02.2026; alertele apar cu ciclul nou."

*(proposed, M8)* **Rules and shape.**
- **Lay `since` (M8-D7, golden 14, `realdata.lay_below_since`).** Walk back from today, one hall at a time. A day continues the run only if the hall has an egg entry that day, the guide has a lay % for that day's SAPT and lay − guide < −`tolerance.lay_pts`; the first day that fails ends the run (an absent entry or a day within the band ends it). The cycle start bounds the walk; hall days are read newest first in 28-day chunks until the run ends. H5 and H6 on the seed: since 01.11.2026 (18 days).
- **`Item`** (S2 and S4): `{ kind, farm: {id, name}, date, sapt?, lamp, title, sub, link: {label, to, farmId?, tab?, sectionId?}, … }` with the kind-specific keys omitted when they don't apply: `lay` `sectionId` (the hall), `section`, `value` (%), `guide`, `diff` (pts), `since`; `feed` `sectionId`, `section`, `sex`, `value` (g), `guide`, `diff` (%); `missing` `sectionId`, `section`, `form` (`daily` | `feed-daily`), `sex` (Hrană only); `stock` `type`, `forSex`, `value` (kg), `daysLeft`, `runOut`; `unpriced` `count`, `kg`, `from`, `to` (no `sapt`, no lei). Numbers are full precision, dates ISO; the client rounds (§5.15). `title` never holds the farm name: S2 shows "{farm.name} · {title}" (the client composes it).
- **Lamps**: `abatere` (lay, feed, stock), `lipsa` (missing, the tile lamp), `informatie` (unpriced). **Links** (`link.to`): `farm` + `tab` (`productie` for lay, `hrana` for feed; "Vezi producția", "Vezi hrana"), `section` ("Deschide secțiunea", missing), `stock` (Rapoarte › Hrană, `farmId`; "Deschide stocul"), `prices` (Prețuri hrană; "Adaugă prețurile").
- **Order**: kind-major (lay, feed, missing, stock, unpriced), each kind in the farm's hall and section tree order; S2 puts every farm's items of a kind before the next kind, farms in name order.
- **Per view**: S2 (`home`) shows the role's kinds above; the farm summary (S4) the farm's items by the same roles' kinds, the manager without `missing` (§5.12 Roles; S4 has no Lipsesc date block, Q5); the section summary (Q6) the lay item of the scope's hall and the feed and missing items of the scope's sections, no stock and no unpriced. The `lay` row of a compartment is its hall's.
- **Unpriced set (M8-D8)**: the S12 list: live deliveries with `total_lei is null` and `closed_series_on(farm_id, date) is null`, grouped per farm × feed type; the kind and block do not depend on an open cycle (Q7). Count and kg only, never lei.
- **Copy**: feed "H5.2 ♂ · 173 g · ghid 156 g · +11%" (whole g and whole percent), sub "18.11.2026 · SAPT 59"; stock "Breeder 2 · 3,8 zile" / "18.11.2026 · se termină 22.11.2026", below zero "Breeder 2 · stoc −1 240 kg · sub 0" / "18.11.2026 · consumul depășește livrările"; missing "H7.1 · hrană ♀ – lipsă" / "13.11.2026 · SAPT 58" and "H5.1 · zilnic – lipsă"; unpriced "Hrană · 4 livrări fără preț · 18 160 kg" (singular "1 livrare") / "17.02–12.11.2026 · așteaptă prețul". On the seed there is no feed alert (largest deviation −9,6 %) and no stock alert (Breeder 2 13,2 days, Cocoși 10,4).

### 5.13 Rezumat readout, stats and section tiles (S4)
- **Key readout**: laying → current week lay % vs guide ("SAPT 59 · efectiv 40,4% · ghid 57,6% · −17,2 pct") with the weekly series for the chart; growth → latest ♀ weight vs guide (SAPT − 1): "SAPT 21 · efectiv 2 531 g · ghid 2 370 g · +6,8%" *(proposed; M6 Q13: the farm's bird-weighted ♀ weight on its latest weighing day, the last point of the per-weighing-day series, as the S3 Telița panel; replaces the M2 example 2 553 g, which was H1 alone)*. Cycle without a guide: "SAPT 59 · efectiv 40,4% · ghid – fără ghid" (S4 board; growth "SAPT 21 · efectiv 2 531 g · ghid – fără ghid" *(proposed)*); guide without a row for that week: "SAPT 59 · efectiv 40,4% · ghid – fără date în ghid" / "SAPT 21 · efectiv 2 531 g · ghid – fără date în ghid" *(proposed)*.
- **Stats** (follow the period, cycle by default, D191): alive ♀ · ♂; cumulative mortality ♀ · ♂ vs guide ♀; weight ♀ / ♂ (latest weighing, its date and section); feed g today ♀ · ♂ (bird-weighted) vs guide; feed days left; % lay today vs guide.
- **Section tiles** (per hall group, D41): code, ♀ · ♂ alive, deaths this SAPT, g today, weight vs guide, hall lay % today; lamps "lipsă" (any missing kind today) and "abatere" (lay/feed); an empty hall is one muted line "goală din 14.11.2026 · H7.1, H7.2" (D161).
- **Latest records**: the last 15 event-log rows (§7.5 Jurnal) of the shown cycle up to the period's last day *(proposed, M6 Q10)*.

### 5.14 PeriodTable figures per row type (D154, D159, D162, D166, D190–D192)
| Column type | Day row | Week row | Foot "Total SAPT a–b" (loaded weeks) |
|---|---|---|---|
| counts (deaths, culls, sexing, transfer, placed, sold, eggs, incubabile, jos, Cat. counts, kg, deliveries kg, lei) | the day | Σ days in row | Σ loaded weeks |
| levels (în viață, stoc) | end of day | end of the row's last day | end of the latest loaded day |
| Găini (Producție) | start of day | start of the week | start of the oldest loaded week *(assumption)* |
| rates (% ouat, % incub., % jos, % Cat., g/pasăre, egg weight) | the day | Σnum ÷ Σden over the row's days | Σnum ÷ Σden over all loaded days |
| guide columns | guide of SAPT(d) | weighted by hen-/bird-days | weighted by hen-/bird-days |
| % cumulat | at end of day | at the row's last day | at the latest loaded day |
| stare (status lamp) | from the day's diff | from the week's diff | from the total's diff |
| Greutate | weighing of that day | the week's weighing | – |
Reference: foot "Total SAPT 56–59" (Hîrbovăț): eggs 226 472 · hen-days 545 038 · lay 41,6 % · guide 59,9 % · deaths ♀ 534 · ♂ 77 · sold ♀ 12 801 · ♂ 1 182 · % incub. 97,7 % · kg ♀ 78 898,6 · ♂ 5 996,6 · alive ♀ 12 561 · ♂ 794.

### 5.15 Rounding and units
- Counts: integers. Grams per bird: 1 decimal max (`160`, `141`). kg: one decimal where a record is named ("2 457,9 kg", D181), whole kg in stock readouts and the Rezumat feed column (S4N default). Lei: totals whole, unit prices 2 decimals (lei/kg shows 2: "7,76"; stored 4). Percentages: 1 decimal ("41,1%"), guide mortality 2 decimals ("7,25", D180), weight diff 1 decimal, points 1 decimal ("−16,5 pct").
- Round half away from zero (D82) from full precision; never round an intermediate (SAPT 30 peak 168 122 ÷ 186 088 = 90,345… → **90,3 %**; rounding the stored 90,35 first would give 90,4).
- "Shown parts add up to shown totals" (D82): when a table shows parts and their total (kg ♀ + ♂), round the parts, then show their sum as the total *(rule for the client formatter; the API returns full precision)*.
- The API returns numbers at full precision (decimals as JSON numbers with ≤ 4 decimals) plus, where a label is needed server-side (voice answers, xlsx head lines, Toast text), preformatted strings.

---

## 6. Business rules and validation

Conventions: **refuse** = HTTP 422 with `refusals[]`, nothing saved; **warn** = saved (or saveable), `warnings[]` returned; every message names the section, the number and the fix (spec §1 copy voice). `{sex_word}`: găini/cocoși; agreement "cele {n} găini" / "cei {n} cocoși". Dates `dd.mm.yyyy`, numbers with U+202F thousands (§11.3).

### 6.1 Counts never below 0 (PRODUCT; spec §1, C3, E1; D53)
Applies to **every** write that changes `bird_event` rows: create, edit, correction, delete, undo, restore, series age is not affected.
Algorithm (inside the write transaction, after applying the change, before commit):
0. **Lock first**: `select pg_advisory_xact_lock(hashtextextended(farm_id::text, 0))` for every farm the write touches, **in ascending farm-id order** (a transfer locks both farms in that order; no deadlock), before reading counts. The check, `reconcileCycles` and the write then see a stable farm; two saves on the same farm serialize, saves on different farms run in parallel. The lock is released at commit/rollback.
1. `affected` = every (section, sex) whose rows changed; `from` = the earliest changed date.
2. `bad` = rows of `v_section_sex_day` for `affected` with `date ≥ from and alive_end < 0`. *(M5 D4)* The code computes the same set as `ledger.CheckCounts(ctx, q, affected, from, today)`: one statement over the per-event deltas (`v_section_sex_delta`, a running sum per section × sex over every day, kept from `from` up to the caller's `today`), never the dense view, which stops at `app_today()`; a test proves it equals `v_section_sex_day.alive_end < 0` on the seed for every Hîrbovăț section × sex from 22.02.2026. A count that only rises is never checked.
3. If `bad` is empty → commit. Else roll back and return 422 with, per (section, sex): `firstNegativeDate`, `lastNegativeDate`, `minAliveEnd`, and the bound for the edited field: `max = typed + min(alive_end over date ≥ from)` for a removal (min is negative: 4 292 + (−8) = 4 284), `min = typed − min(…)` for an inflow being lowered (4 381 − (−2) = 4 383).

Messages:
| Form | Field message | Banner |
|---|---|---|
| Zilnic (per-day bound = `alive_start`, D53) | "H5.2 ♂: Mortalitate + Sacrificare + Eroare sexare = 3 230, peste cei 323 cocoși în viață pe 18.11.2026. La Mortalitate scrie cel mult 323." | SaveBar "refuzat · H5.2 ♂ 3 230 · cel mult 323" |
| Transfer | "H2: 4 500 depășește cele 4 383 găini în viață la Telița pe 28.02.2026. Introdu cel mult 4 383." | "Transfer refuzat: Telița › H2 ar ajunge la ♀ −117 pe 28.02.2026. Nicio secțiune nu poate scădea sub 0." |
| Vânzare | "H6.2: 98 depășește cei 93 cocoși în viață pe 18.11.2026. Introdu cel mult 93." | "Vânzare refuzată: Hîrbovăț › H6.2 ar ajunge la ♂ −5 pe 18.11.2026. Nicio secțiune nu poate scădea sub 0." |
| Corectează (removal raised) | "H5.2 ♀ 4 292: ar lăsa −8 găini azi, 18.11.2026. Scrie cel mult 4 284." | "Corecția ar lăsa H5.2 cu −6 găini pe 17.11.2026 și cu −8 găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." (short form, spec E1: "Corecția ar lăsa H6 cu −4 găini pe 16.02.2026.") |
| Corectează (inflow lowered) | "H7.2 ♀ 4 381: vânzarea din 14.11.2026 a scos 2 691 găini din H7.2. Scrie cel puțin 4 383." | "Corecția ar lăsa Hîrbovăț H7.2 cu −2 găini de pe 14.11.2026 până azi: vânzarea din 14.11.2026 a golit secțiunea. Nicio secțiune nu poate scădea sub 0." |
| Șterge / undo / restore | – | *(proposed)* "Ștergerea ar lăsa {section} cu {n} {sex_word} pe {date}. Nicio secțiune nu poate scădea sub 0." |
| *(proposed, M5 Q4)* Zilnic save, author edit | the Corectează field form: "H6.2 ♂ 4: ar lăsa −3 cocoși azi, 18.11.2026. Scrie cel mult 1." | "Salvarea ar lăsa H6.2 cu −3 cocoși azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." |
| *(proposed, M5 Q4)* Șterge, undo of a create or of an edit / correction | – (or the field form when the undone change holds the removal) | "Ștergerea ar lăsa H6.2 cu −1 cocoș pe 17.11.2026. Nicio secțiune nu poate scădea sub 0." |
| *(proposed, M5 Q4)* Restaurează | – | "Restaurarea ar lăsa H5.2 cu −20 de găini pe 16.11.2026 și cu −2 găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." |
*(proposed, M7 D4)* Transfer and Vânzare (§6.5, §6.6) run the same check after their rows are inserted, on the removal pairs (Din × sex for a transfer, section × sex for a sale). For each negative pair `max = typed + MinAliveEnd` (the most the field may hold; `MinAliveEnd` is the lowest count from the date on), and the field names `max` as the birds "în viață" on `MinDate`, the day of the lowest count. The banner names the first negative pair's `FirstDate` and `FirstAliveEnd`. Refusal fields: a transfer's `F` / `M`; a sale's `rows[i].F` / `rows[i].M`. A lowered transfer inflow whose first negative day holds a live sale of that pair after the entry date uses the sale form (`InflowBoundSale`, "Scrie cel puțin {min}" and `NegativeBannerSale`); every other bound uses the Corectează forms above.

Zilnic's per-day rule: for each section × sex, `mortality + cull + max(0, −sexing_error) ≤ alive_start(d) + inflows saved that day`.

*(proposed, M5 Q4)* The §6.1 messages of every write that runs `CheckCounts` (Zilnic save, edit, correction, delete, undo, restore; Transfer and Vânzare keep their own rows above):
- **Banner** (`error.message` = the banner of the first negative pair, in `affected` order), by the action's subject "Corecția", "Salvarea" (create, author edit), "Ștergerea" (delete, undo), "Restaurarea" (restore): the first negative day only → "Corecția ar lăsa H6 cu −4 găini pe 16.02.2026. Nicio secțiune nu poate scădea sub 0."; first day before today and still negative today → "Corecția ar lăsa H5.2 cu −6 găini pe 17.11.2026 și cu −8 găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0."; negative today only → "Corecția ar lăsa H5.2 cu −8 găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0.". Agreement as everywhere ("1 cocoș", "20 de găini").
- **Field** (`refusals[]`, one per negative section × sex, with `field`, `sectionCode`, `sex`, `max` or `min`, `firstNegativeDate`, `lastNegativeDate`, `minAliveEnd`): the removal form names the last negative day, today while still negative ("H5.2 ♀ 4 292: ar lăsa −8 găini azi, 18.11.2026. Scrie cel mult 4 284."), else that day ("H6 ♀ 4 292: ar lăsa −4 găini pe 16.02.2026. Scrie cel mult 4 288."); the lowered-inflow form in M5 (a positive sexing error lowered) is "H7.2 ♀ 4 381: ar lăsa −2 găini azi, 18.11.2026. Scrie cel puțin 4 383." ("H5.2 ♂ 4: ar lăsa −1 cocoș pe 16.11.2026. Scrie cel puțin 5.") The form naming the sale that emptied the section is in the M7 D4 paragraph below.
- **Which field carries the bound** (a Zilnic pair has up to three removals): the first removal field in the Z5 order Mortalitate, Sacrificare, Eroare sexare whose typed count + `minAliveEnd` ≥ 0, i.e. the first that can bring the count back to 0 alone, with `max` = that sum; when none can alone, the first removal field with `max` 0 ("… Scrie cel mult 0."). A pair the change holds no removal for (it only lost an inflow, or was already negative) gets the banner as its message and no bound.
- **Correction vs Z5** (golden 37): on the same section × sex, §6.1's bound over every day from the entry date wins over Z5's bound for the day itself; a Z5 refusal of a corrected value stays only for a pair §6.1 lets through. Typing 4 292 for H5.2 ♀ on 17.11 is refused with "Scrie cel mult 4 284" (−6 on 17.11, −8 today).

### 6.2 Zilnic (C1, D18, D36, D53, D77, D79, D183)
| # | Condition | Effect | Message |
|---|---|---|---|
| Z1 | vet and `date ≠ today` | refuse 403 `PAST_DAY_VET` | "Pentru zilele trecute cere managerului." |
| Z2 | values not integers ≥ 0 (sexing error: integer, signed) | refuse | *(proposed)* "{sec} {sex}: scrie un număr întreg." |
| Z3 | a value for a section × sex without birds that day, or on a hall / retired section | refuse 422 | *(proposed)* "{sec} nu are {sex_word} pe {date}." |
| Z4 | cull > 0 without reason | refuse | "H5.1 ♀: Motiv lipsă pentru 2 găini sacrificate pe 18.11.2026. Alege motivul: boală, șchiopătare sau altul." |
| Z5 | §6.1 per-day bound | refuse | see §6.1 |
| Z6 | `mortality > 3 × mean7` where `mean7` = Σ deaths of that section × sex over the 7 days before d ÷ 7 (one decimal; literal: a 0,0 mean warns on any death, D53) | warn | "H6.1: 4 găini moarte, de peste 3 ori media pe 7 zile (0,9). Verifică numărătoarea; poți salva." |
| Z7 | eggs on a section that isn't the egg unit, or at a growth farm | refuse 422 | *(proposed)* "Ouăle se scriu pe hală: {hall}." |
| Z8 | egg counts not integers ≥ 0; Masa medie outside 20–120 g | refuse | *(proposed)* "{hall}: masa medie {v} g e în afara limitei. Scrie o valoare între 20 și 120 g." |
| Z9 | value key already live in another entry | refuse 409 `ALREADY_ENTERED` + `entryId` | client opens Editează / Corectează |
| Z10 | hall lay today vs guide | info (not a warning): Lamp + "ghid 57,6% · −12,3 puncte" | – |
| – | "Fără pierderi azi" | rows with 0 for mortality and cull for the sexes present | Toast "Zilnic salvat · 4 secțiuni · ♀ −3 · ♂ 0" |
Hints the form needs (returned by the form-state endpoint, §7.7): `alive_start` ♀ · ♂, yesterday's deaths and `mean7` ("ieri ♀ 3 · media 7 zile 1,0"), guide lay % for SAPT(d).

*(proposed, M5 Q3, Q5, Q15)* Rule details and copy:
- **Z2** (level 1, 400 on the field): "H5.1 ♀: scrie un număr întreg." / "H6.2 ♂: scrie un număr întreg."; an egg count "H5: scrie un număr întreg.". Counts within int32; `avgWeightG` at most 2 decimals; a `cullReason` without a cull value, or `noLosses` with a typed mortality or cull of that section → 400 "Datele trimise nu sunt valide.".
- **Z3** (level 2, 422) refuses any non-null value (0 included) for a section × sex without birds at the start of the day and without an inflow that day, on a hall or on a retired section: "H7.1 nu are găini pe 18.11.2026." / "H7.2 nu are cocoși pe 18.11.2026."; eggs on an egg unit with no hens at the start of the day (H7 after 14.11) "H7 nu are găini pe 18.11.2026." (the emptying day itself is allowed, §5.6). `noLosses` writes 0 rows only for the sexes present.
- **Z4** agreement: "H5.1 ♀: Motiv lipsă pentru 1 găină sacrificată pe 18.11.2026. Alege motivul: boală, șchiopătare sau altul.", "H5.1 ♂: Motiv lipsă pentru 1 cocoș sacrificat pe 18.11.2026. Alege motivul: boală, șchiopătare sau altul.", "H5.1 ♂: Motiv lipsă pentru 20 de cocoși sacrificați pe 18.11.2026. Alege motivul: boală, șchiopătare sau altul.". Z4 stays level 2 (422).
- **Z5** names Mortalitate when it has a value, else Sacrificare, else Eroare sexare; `max` = available − the other two removal fields: "H5.2 ♀: Mortalitate + Sacrificare + Eroare sexare = 4 300, peste cele 4 283 găini în viață pe 18.11.2026. La Sacrificare scrie cel mult 4 280.", "H6.2 ♂: Mortalitate + Sacrificare + Eroare sexare = 2, peste cel 1 cocoș în viață pe 18.11.2026. La Eroare sexare scrie cel mult 0.", "H6.2 ♀: Mortalitate + Sacrificare + Eroare sexare = 2, peste cea 1 găină în viață pe 18.11.2026. La Mortalitate scrie cel mult 1.". After the inserts, §6.1 runs over every day from the date to today (a past-day save can break a later day: "Salvarea ar lăsa …", §6.1).
- **Z6**: deaths for `mean7` and `yesterday` = mortality + cull (§5.4 "Morți", D165); the compared value is the typed mortality; the comparison is at full precision (as H4), the mean shown with one decimal; the factor is `alert.mortality_factor`. Agreement: "H5.1: 1 găină moartă, de peste 3 ori media pe 7 zile (0,0). Verifică numărătoarea; poți salva.", "H5.1: 1 cocoș mort, de peste 3 ori media pe 7 zile (0,1). Verifică numărătoarea; poți salva.", "H5.1: 3 cocoși morți, de peste 3 ori media pe 7 zile (0,3). Verifică numărătoarea; poți salva.", "H6.2: 20 de cocoși morți, de peste 3 ori media pe 7 zile (1,0). Verifică numărătoarea; poți salva."; a decimal factor "H6.1: 4 găini moarte, de peste 2,5 ori media pe 7 zile (0,9). Verifică numărătoarea; poți salva.". Warning code `MORTALITY_SPIKE` with `sectionCode` and `sex`.
- **Z7**: "Ouăle se scriu pe hală: H5."; at a growth farm "Telița e fermă de creștere; ouăle se scriu doar la fermele de ouat.".
- **Z8**: "H5: masa medie 130 g e în afara limitei. Scrie o valoare între 20 și 120 g." ("H6: masa medie 19,5 g e în afara limitei. Scrie o valoare între 20 și 120 g.").
- **Z9** (409 `ALREADY_ENTERED` + the holder's `entryId`): "H5.1 ♀ are deja valori introduse pe 18.11.2026 la 08:15. Apasă Editează ca să schimbi valorile."; eggs "H5 are deja ouăle introduse pe 18.11.2026 la 08:15. Apasă Editează ca să schimbi valorile."; a migrated holder (no author, no time) "Valorile acestei zile sunt deja introduse. Deschide înregistrarea ca să le modifici.".
- **Toast**: bird values "Zilnic salvat · 4 secțiuni · ♀ −3 · ♂ 0" (Σ signed qty per sex over the save; sections = those with a bird value; "Zilnic salvat · 1 secțiune · ♀ +2 · ♂ −2", "Zilnic salvat · 20 de secțiuni · ♀ −1 234 · ♂ −5"); eggs only "Zilnic salvat · 2 hale · 5 914 ouă" ("Zilnic salvat · 1 hală · 3 872 ouă").
- **Summary** (Jurnal, audit, live): "Mortalitate · 4 secțiuni" (D178); eggs only "Ouă · H5, H6 · 5 914 ouă" (S4 board; M6 Q11, was "Ouă · 2 hale"; "1 ou", "20 de ouă"); both "Mortalitate · 4 secțiuni · Ouă · H5, H6 · 5 914 ouă" *(proposed)*; a per-section delete "Mortalitate · H5.2", a hall's eggs "Ouă · H5".
- **`record_types`**: `mortalitate` (any mortality value, 0 included), `sacrificare`, `eroare_sexare`, `oua` (any value of that kind). `new_values` = the save in the create shape as written ("Fără pierderi azi" expanded into its 0 values) with the section codes.

### 6.3 Hrană zilnică (C2, D13, D40, D50, D57, D62)
| # | Condition | Effect | Message |
|---|---|---|---|
| H1 | g outside 1–300 | refuse | "H1.1 ♀: 350 g e peste limită. Scrie o valoare între 1 și 300 g." (SaveBar "scrie 1–300 g") |
| H2 | feed type inactive, or `for_sex` ≠ row sex | refuse | *(proposed)* "{type} nu e pentru {sex_word}. Alege alt tip." |
| H3 | row for a section × sex without birds at the start of the day | refuse | *(proposed)* "{sec} nu are {sex_word} la începutul zilei {date}." |
| H4 | `|g / guide − 1| > 10 %` | warn | "H5.2 ♂: 173 g, cu 11% peste ghidul de 156 g. Verifică gramajul; se poate salva." ("sub ghidul" when below) |
| H5 | stock of a type at the end of d (or any later day) < 0 | warn (D40) | "Stocul de Breeder 2 la Hîrbovăț ar ajunge la −1 240 kg. Verifică livrările." |
| H6 | vet past day | refuse | "Pentru zilele trecute cere managerului." |
- Only confirmed rows are sent (an unconfirmed suggestion is not saved; the section stays missing, D13). The suggestion source = yesterday's g and feed type per row (`GET` form state).
- Toast: "Hrană zilnică salvată · 8 rânduri · 2 457,9 kg · stoc Breeder 2: 31 665 kg". *(proposed, M3 D6)* It names the type with the largest kg in the save, its stock at the end of today (§5.8, Q5); "1 rând", "20 de rânduri". The audit `summary` and Jurnal name *(proposed, S4 board)*: "Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg" (the save's rows out of the section × sex rows with birds that day).
- *(proposed)* H1 below 1: "H1.1 ♀: 0,5 g e sub limită. Scrie o valoare între 1 și 300 g." H1 is level 1 (`400 VALIDATION`, `rows[i].g`, `out_of_range`). A g with more than one decimal → the same issue with "Datele trimise nu sunt valide." (M3 Q9: the `numeric(6,1)` column would round 160,25 to 160,3 silently).
- *(proposed, M3 Q4)* H2 for an inactive (retired) type: "Breeder 1 e retras. Alege alt tip."; the wrong-sex sentence is for `for_sex` ≠ row sex ("Cocoși nu e pentru găini. Alege alt tip.").
- H3 also refuses a row for a hall or a retired section ("H7.1 nu are găini la începutul zilei 18.11.2026."). H2–H6 are level 2 (inside the transaction after the farm lock); every refusal of one save comes back together in `refusals[]`, in document order, `error.message` = the first one's (M3 D5).
- *(proposed, M3 Q3)* A row whose (section, day, sex) already has a live allocation in another entry → `409 ALREADY_ENTERED` with the `entryId` of the first colliding row's entry: "H5.1 ♀ are deja hrana introdusă pe 18.11.2026 la 08:44. Apasă Editează ca să schimbi valorile." (the time is the owning entry's creation time). An owning entry without an author (the history import, `source = migration`) has no such time: its 409 uses the sentence "Valorile acestei zile sunt deja introduse. Deschide înregistrarea ca să le modifici." *(M3 review COR-1)*. `feed_allocation_uq` is the safety net for a concurrent save (§12.5).
- H4 and H5 (M3 D6): H4 compares on full precision and shows a whole percent, rounded half away from zero; no guide or no guide row → no H4. H5 (`STOCK_NEGATIVE`) takes, per saved type, the **lowest** stock at the end of any day in [date, today] after the save, in whole kg.

### 6.4 Cycles (B4, data-model Cycle rules, D17, D54, D63)
**reconcileCycles(farm, from)** — run in the same transaction after every write that adds, changes or removes `bird_event` rows of the farm (both farms for a transfer):
1. Load farm totals `T(d) = Σ alive_end` for d ≥ the start of the cycle containing `from` (or the first event).
2. Walk days. Open auto cycle C: if `T(d) = 0` and the farm had birds earlier in C → set `C.end_date = d`, `ended_by = emptied` (unless a manual cycle starts on d+1).
3. No open cycle and an inflow (placement or transfer in from another farm) on d with `T(d) > 0` → open a cycle: `start_date = d`, `series` = the series of the arriving birds (placement entry's series; transfer: the series of the source cycle), `guide_id = farm.guide_id`, `started_by = auto`. Audit `cycle_auto_open`; live event; Toast/preview "Ciclu nou la Hîrbovăț · Seria 2026 · sapt. 20 de la 22.02.2026 · ghid Ross 308 ouat."
4. A previously emptied cycle whose farm no longer reaches 0 (a correction raised a count) → `end_date = null` (reopen; audit `cycle_reopen`), **unless** a later cycle of that farm exists → refuse the write *(proposed)* "Corecția ar redeschide ciclul {series} la {farm}, dar ferma are un ciclu nou din {date}. Corectează întâi ciclul nou."
5. Manual cycles (`started_by = manual`) keep their dates; reconcile never moves a manual start.
Refusals and rules:
| # | Rule | Message |
|---|---|---|
| C1 | One open cycle per farm; a series has at most one open cycle per farm | (DB) |
| C2 | Inflow (transfer in) of birds of **another series** than the farm's open cycle into a farm that holds birds. Passes when the open cycle's series = the arriving birds' series — e.g. after a manual new cycle that picked that series (D201) | *(proposed)* "{farm} are încă {n} păsări din {series}. Mută-le sau vinde-le înainte, sau începe un ciclu nou manual." |
| C3 | Începe ciclu nou (manager, owner): date ≤ today, ≥ the farm's last event of the previous cycle, Motiv required; guide of the farm's type | "A cycle can't start before the farm's last event of the previous cycle" → *(proposed)* "Ciclul nou poate începe cel mai devreme pe {date}, după ultima înregistrare a ciclului curent." |
| C4 | Manual start on date X: old cycle `end_date = X − 1`, `ended_by = manual`; new cycle `start_date = X`, `started_by = manual`, `series_id` = the series the user picks (default: the open cycle's series; any **active** series, D201). From X every record of the farm — including the birds that remain from the old series — is counted in the new cycle and dated by the new series' age (SAPT) | dialog note: "Ciclul curent (sapt. 59) se închide pe 18.11.2026. Săptămâna rămâne cea de vârstă a păsărilor." (the close is effective from X) |
| C5 | Schimbă ghidul ciclului: guide of the farm's type or none; applies from the cycle start (all comparisons recomputed) | "Ghidul „Ross 308 ouat” este pentru ouat. Ferma Telița este de creștere. Alege un ghid de creștere sau schimbă tipul." |
| C6 | Empty farm state | "Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21." / no cycle ever: "Ferma nu are încă niciun ciclu." + "Ciclul pornește la prima populare sau transfer." *(proposed, M2 Q4 c; was "Ferma e goală.")* |

*(proposed, M7 D2, D3, D9, D10)* `ledger.ReconcileCycles` (the rules Q2 a–f, run by every write that changes `bird_event` rows, both farms for a transfer):
- (a) C is the farm's latest cycle that starts on or before the change's earliest date.
- (b) C is fixed when it is a migration cycle, a manual start, ended by `manual` or `migration`, or in a closed series; a fixed C never changes.
- (c) Otherwise the event days of C are walked. The first day the farm holds 0 after birds were there closes C (`ended_by emptied`), or moves an ended C's end. This applies to auto and manual cycles alike.
- (d) With no such day: an auto cycle that never held birds is removed; an ended cycle that holds birds again is reopened (`end_date` cleared). When a later cycle exists, the write is refused: "{Salvarea|Corecția|Ștergerea|Restaurarea} ar redeschide ciclul {series} la {farm}, dar ferma are un ciclu nou din {date}. Corectează întâi ciclul nou." *(proposed)*
- (e) With no open cycle left, the first later day with an inflow from outside the farm and birds > 0 opens an auto cycle (series from the placement or the source cycle, `guide_id` = the farm's guide). The walk continues, at most 10 times. An opening that runs into a later cycle is refused: "{Salvarea|Corecția|Ștergerea|Restaurarea} ar suprapune două cicluri ale fermei. Corectează întâi ciclul următor." *(proposed)*
- (f) Writes run in date order, a close before an open.

On the seed the reconcile changes no cycle from any day (NOTES-verify, M7). *(proposed, M7 D9)* A manual start's earliest date is the latest live record (bird, egg, feed or weighing) of the open cycle or the open cycle's start + 1, whichever is later; without an open cycle, the latest cycle's end + 1. Before it, C3's copy. *(proposed, M7 D10)* A guide change is for the open cycle only: a closed cycle answers 422 "Ghidul se schimbă doar pentru ciclul deschis." (C5 for a guide of the other type; the same guide is 200 with no audit and no event).

### 6.5 Transfer (C3, D83, S9)
| # | Condition | Message |
|---|---|---|
| T1 | Din = În, Din/În a hall or retired, ♀ + ♂ = 0 | *(proposed)* "Alege Din, În și câte păsări muți." (board hint text) |
| T2 | manager without both farms | "Nu ai acces la această fermă." |
| T3 | count > alive (§6.1) | see §6.1 |
| T4 | C2 (other series at the destination) | see §6.4 |
Preview (dry-run) lines, one per farm: "Ciclu închis la Telița, sapt. 21" + "ferma ajunge la 0 păsări"; "Ciclul la Hîrbovăț continuă, sapt. 21"; "Ciclu nou la Telița, sapt. 59" + "ferma e goală"; per section "rămân ♀ 12 086 · ♂ 789". Toast: "Transfer salvat · ♀ 4 383 · Telița H2 → Hîrbovăț H7.2 · ciclul Telița închis". Undo the same day (manager).

*(proposed, M7 D5)* The transfer dry run answers 200 `MoveDryRun {effects, sections, warnings, refusals, confirm?}`. Effects are one line per farm and cycle change, `{farm, line, sub, cycle}`, as in the preview below. The save answers 201 `MoveWriteResponse {entry, effects, sections, warnings, toast, asOf}`; `sections` lists Din then În, before → after, with no `alive`. The audit `create` has `record_types ["transfer"]` and both farms. Live: `entry.created`, `transfer.created`, one `counts.changed` per farm, then the cycle events (§9). A dry run never answers 409.

### 6.6 Vânzare (C4, D84, D85, D155, D158b, D168)
- One farm, one date, rows per section (each section once), counts ≥ 0, total > 0 ("Scrie câte vinzi"); buyer ≤ 120, note ≤ 500 optional; §6.1 bounds.
- Preview: "Ciclul la Hîrbovăț continuă, sapt. 59" + "rămân ♀ 12 561 · ♂ 794", or when every section of the farm reaches 0: "Hîrbovăț: ♀ 12 561 · ♂ 794 → 0 · ciclul se închide" and the client shows the confirm Dialog "Înregistrează vânzarea și închide ciclul la Hîrbovăț" / "Vinzi toate păsările din Hîrbovăț pe 18.11.2026: ♀ 12 561 · ♂ 794. Ferma ajunge la 0 păsări și ciclul ei se închide." The API requires `confirmEmptiesFarm: true` in that case (409 `CONFIRM_REQUIRED` otherwise) — voice can never set it.
- Toast: "Vânzare înregistrată · ♀ 1 831 · ♂ 289 · Hîrbovăț · ciclul continuă".

*(proposed, M7 D6)* A Vânzare's save answers 201 `MoveWriteResponse` with `alive` = the farm at the end of today and no `sections`. A save that empties the farm without `confirmEmptiesFarm: true` answers 409 `CONFIRM_REQUIRED`, with `message` = the Dialog title and `error.dialog {title, body}`; a dry run carries `confirm {title, body}` instead. A raised sale that empties the farm needs no confirmation on a PUT (the Dialog is for creates).

### 6.7 Livrare hrană (C5, D73)
- Farm (manager's farms), date ≤ today, active feed type, `qty_kg > 0` ("Scrie câte kg de Breeder 2 s-au livrat la Hîrbovăț."), note ≤ 200. A manager's request containing price fields → 403 `PRICE_FORBIDDEN` ("Prețul îl adaugă proprietarul în Prețuri hrană.").
- Toast: "Livrare adăugată · 9 000 kg Breeder 2 · stoc Hîrbovăț: 25 140 kg · fără preț" (stock of that type at the end of the delivery date).
- *(proposed, M4 D5, Q9, Q16)* Order: decode (64 KiB) → role (vet, viewer → 403 `FORBIDDEN`) → farm (`FARM_FORBIDDEN`; an owner's unknown farm 404) → price fields → level 1 → level 2 in the transaction after the farm lock. `pricePerKg` / `totalLei` count as sent with any value, `null` included: a manager → 403 `PRICE_FORBIDDEN`, the owner → 400 `unknown_field` (a delivery is created without a price; prices are set only in Prețuri, §6.8). Level 1 (400): `farmId`, `date`, `feedTypeId` required (an unknown type → `out_of_range`); `qtyKg` missing or ≤ 0 → the sentence above naming the type and the farm; more than 1 decimal or outside `numeric(12,1)` → "Datele trimise nu sunt valide."; `note` trimmed (`""` = none), over 200 → `too_long` "Datele trimise nu sunt valide.". Level 2: a future date → 422 `REFUSED` (§3.2 sentence); a date inside a cycle of a closed series → 409 `SERIES_CLOSED`; a retired type → 422 "Breeder 1 e retras. Alege alt tip.". Two deliveries of one type on one day are legal (no uniqueness key). A manager enters past days without a Motiv (§3.2).
- *(proposed, M4 Q13)* The Toast's stock and `stockAfter` are the type's stock at the end of the delivery date after the save, whole kg in the Toast, full precision in `stockAfter` (seed: the 12.11.2026 delivery re-entered → 21 119,3 kg, "stoc Hîrbovăț: 21 119 kg"); the Toast always ends "· fără preț". On a farm without an open cycle that stock includes the closed cycle's computed leftover (§5.8 never shows it elsewhere; open for the user's review). Audit `create`, `record_types {livrare}`, summary *(proposed)* "Livrare · 9 000 kg Breeder 2", `new_values { feedTypeId, type, date, kg, note }`.

### 6.8 Prețuri (C6, D67–D69, D72, D122)
- Owner only. Each item: exactly one of `pricePerKg > 0` or `totalLei > 0`; the other = `total = round(kg × price, 2)` or `price = total ÷ kg` (4 decimals). Partial batches allowed ("Poți completa doar o parte din rânduri.").
- Changing an existing price: Motiv required, ≤ 200; logged `price_change` with old/new ("Prețul vechi (7,76 lei/kg), cel nou și motivul rămân în jurnal, în Istoric modificări."). Hint text: "Preț salvat: 7,76 lei/kg · 199 000 lei. Scrie prețul nou în lei/kg sau totalul; celălalt se calculează din 25 640 kg."
- Toast: "Prețuri salvate · 4 livrări · 18 160 kg intră în cost" (+ Anulează the same day). Empty list: "Toate livrările au preț." Plurals *(proposed, M4 Q15)*: "1 livrare", "4 livrări", "20 de livrări" (the Toasts and the audit summaries of §7.13 and §4.10); kg up to 1 decimal.

### 6.9 Cântărire (C7, D95–D97, D157)
| # | Condition | Effect / message |
|---|---|---|
| W1 | section without birds of that sex at the start or the end of the day *(proposed, M9)* | refuse *(proposed)* "{sec} nu are {sex_word} pe {date}." (one-sex section hint "H1 are doar găini."); the form lists a sex under the same rule |
| W2 | weight missing or outside 1–10 000 g, or with more than one decimal *(proposed, M9: `numeric(7,1)`, a longer value is refused, not rounded)* | refuse *(proposed range)* "Scrie masa medie în grame." (more than one decimal: 400 `out_of_range` with the generic "Datele trimise nu sunt valide.") |
| W3 | CV or uniformitate outside 0–100 (*(proposed, M9)* at most two decimals) | refuse "H5.1 ♀: uniformitate 790% e peste limită. Scrie o valoare între 0 și 100%." |
| W4 | |diff vs guide SAPT − 1| > 5 % | warn "H1 ♀: 2 553 g, cu 7,7% peste ghidul de 2 370 g de la sfârșitul SAPT 20 (prag ±5%). Verifică proba; poți salva." |
| W5 | key already live | 409 `ALREADY_ENTERED` |
Live comparison line: "ghid la sfârșitul SAPT 20: 2 370 g · 2 553 g (+7,7%)"; no guide: "ghid la sfârșitul SAPT 57: – fără date în ghid". Toast "Cântărire salvată · H5.1 ♀ 3 960 g".
- *(proposed, M9)* A weighing is one entry of kind `weighing` per save; W1–W5 run per row, W4 is a warning (never blocks), W5 is the 409 `ALREADY_ENTERED` "H5.1 ♀ are deja cântărirea introdusă pe 10.11.2026 la 09:15. Apasă Editează ca să schimbi valorile." The previous weighing is labelled "Săpt. trecută" (7 days back) or "Cântărirea anterioară". Correction, delete, undo and restore Toasts: "Corecție salvată · H5.1 ♀ masă medie 3 960 → 3 980 g", "Cântărire ștearsă · 10.11.2026 · H5.1 ♀", "Cântărire anulată · H5.1 ♀", "Cântărire restaurată · H5.1 ♀ 3 960 g". Vet: same day only (PAST_DAY_VET).

### 6.10 Users (A2, D78, D118–D120)
| # | Rule | Message |
|---|---|---|
| U1 | name required, ≤ 60 | "Scrie numele persoanei, cum vrei să apară în listă, de exemplu Ion Rusu." |
| U2 | login `[a-z0-9.]{3,40}` | hint "Cu el intră în aplicație: litere mici fără diacritice, cifre și punct, 3–40 caractere, de exemplu ion.rusu." |
| U3 | login unique (deactivated included) | "Loginul „petrea” este deja folosit, de contul dezactivat al lui Petrea. Reactivează-l din listă sau alege alt login, de exemplu petrea.2." (active holder: "Loginul „petrea” este deja folosit.") |
| U4 | role required | "Alege rolul: Veterinar, Observator, Manager sau Proprietar. De el depinde ce vede și ce introduce." |
| U5 | ≥ 1 farm unless owner | *(hint)* "Vede și introduce doar la fermele bifate; cel puțin una." |
| U6 | at least one active owner; the only active owner can't change own role | "Ești singurul proprietar activ, așa că rolul tău rămâne Proprietar. Ca să-l schimbi, dă întâi rolul Proprietar altui utilizator, de exemplu lui Ion Rusu." |
| U7 | can't deactivate yourself | "Nu îți poți dezactiva propriul cont." |
| U8 | a deactivated user can't get a new password | "Contul e dezactivat. Reactivează-l ca să-i dai o parolă nouă." |
| U9 | login is read-only after creation | "Loginul nu se schimbă după ce contul e creat." |
- Password: generated, 12 characters from `abcdefghjkmnpqrstuvwxyz23456789` (a–z without i, l, o + 2–9), CSPRNG; returned once; reset revokes all sessions ("Parola de acum nu va mai merge."). Deactivate revokes sessions ("Petrea nu va mai putea intra. Datele introduse de el rămân. Poți reactiva contul oricând."). Reactivate keeps the old password ("Contul lui Petrea e activ din nou · intră cu parola lui de dinainte").

### 6.11 Farms and sections (B1, D75, D110–D112)
| # | Rule | Message |
|---|---|---|
| F1 | name required | "Scrie numele fermei, de exemplu Telița 2." |
| F2 | name unique ignoring case/diacritics | "Numele e deja folosit de ferma Hîrbovăț (literele mari și diacriticele nu contează). Alege alt nume." |
| F3 | type required | "Alege tipul fermei: Creștere sau Ouat. Lista de ghiduri depinde de el." |
| F4 | type change while a cycle is open | "Tipul se schimbă doar cât ferma e goală: ciclul de ouat e deschis din 22.02.2026." |
| F5 | guide of the other type | "Ghidul „Ross 308 ouat” este pentru ouat. Ferma Telița este de creștere. Alege un ghid de creștere sau schimbă tipul." |
| F6 | section code unique in the farm (active) | "H5.2 există deja în H5. Scrie alt cod, de exemplu H5.3." |
| F7 | section code empty on rename | "Scrie codul nou al secțiunii H5-2 sau apasă Anulează." |
| F8 | retire a section with birds (now or on any later dated record) | "H5.1 are păsări. O poți retrage când e goală." |
| F9 | retire a hall with active compartments | "H7 are compartimente active (H7.1, H7.2). O poți retrage după ce le retragi pe ele." / with birds "H5 are compartimente cu păsări. O poți retrage după ce le retragi pe ele." |
| F10 | one compartment level; a compartment's parent must be a hall without birds of its own | *(proposed)* "Un compartiment nu poate avea compartimente." |
| F11 | adding a compartment under a section that holds birds (it would become a hall) | refuse *(proposed)* "{code} are păsări: mută-le întâi în compartimente." |
- Toast: "Telița salvată · ghid Ross 308 creștere de la următorul ciclu al fermei". Farms are not retired or deleted (D110).

### 6.12 Guides: import and preview (B2, D76, D113–D115, D180, D184, D185)
Accepted input: `.xlsx` (first sheet), `.csv` (`,` or `;`), or a pasted TSV table. First non-empty row = header. Header matching ignores case, diacritics, spaces and units; required `SAPT` and `Sex`; optional `Hrană g`, `Greutate g`, `Mortalitate %`, `Ouat %`, `Incubabile %`, `Masă ou g`. Each data row = one preview row with the file's own line number (D76 B).
| # | Check (per row unless noted) | Result | Message |
|---|---|---|---|
| G1 | file not .xlsx/.csv | file refused | "Ross 308 creștere.pdf nu se poate citi. Încarcă un fișier .xlsx sau .csv, sau lipește tabelul." |
| G2 | no header with SAPT and Sex | file refused | "Ross 308 creștere.csv nu are antetul cu coloanele SAPT și Sex. Pune pe primul rând numele coloanelor de sub chenar și încarcă fișierul din nou." |
| G3 | header only | file empty | "Ross 308 creștere.csv are doar antetul, niciun rând de ghid." + "Scrie rândurile ghidului sub antet sau alege alt fișier." |
| G4 | SAPT not an integer 1–120 | row refused | *(proposed)* "SAPT „{v}” nu e o săptămână. Scrie un număr întreg de la 1." |
| G5 | Sex missing/unknown (accepted: G/C, F/M, ♀/♂, găini/cocoși) | row refused | "Lipsește sexul. Scrie G (♀ găini) sau C (♂ cocoși)." |
| G6 | duplicate SAPT + Sex | row refused (both cells marked) | "Rândul 8 are deja sapt. 4 ♀. Păstrează un singur rând." |
| G7 | number cell not a number | row refused | "Greutatea „#REF!” nu e număr. Scrie greutatea în grame." |
| G8 | a % > 100 or < 0 | row refused | "Ouat % „645” e peste 100. Scrie procentul cu virgulă, între 0 și 100." |
| G9 | blank cells, absent columns | info, saveable | "Lipsurile nu blochează salvarea. Greutatea lipsește la sapt. 24–25 (rândurile 48–51), iar fișierul nu are coloanele Mortalitate %, Ouat %, Incubabile % și Masă ou g. În ghid apar ca „–” fără date în ghid." |
| G10 | type = ouat and the first row is SAPT 1 | file-level warn, saveable (D180) | "Ghidul de ouat începe la SAPT 1. Săptămâna 1 e prima săptămână de viață. Ghidurile de ouat încep de obicei la SAPT 19–23; verifică dacă fișierul numără săptămânile de la transfer." |
| G11 | any refused row | save blocked (D76 A) | "1 rând refuzat. Corectează-l în tabel și lipește-l din nou; până atunci ghidul nu se poate salva." / "3 rânduri refuzate. Corectează-le în fișier și încarcă-l din nou; până atunci ghidul nu se poate salva." |
| G12 | name empty / duplicate (ignoring case and diacritics) | refuse | "Scrie numele ghidului, de exemplu Ross 308 ouat 2027." / "Numele e deja folosit de ghidul Ross 308 ouat (literele mari și diacriticele nu contează). Scrie alt nume, de exemplu cu anul ediției, sau deschide Ross 308 ouat și apasă Înlocuiește ghidul." |
| G13 | type empty | refuse | "Alege tipul ghidului: Creștere sau Ouat. De el depinde cum se citește tabelul." |
| G14 | replace: type fixed while used | info | "Tipul rămâne ouat: ghidul e folosit de Hîrbovăț." |
| G15 | delete a used guide | refuse | "Folosit de 2 cicluri: îl poți înlocui, nu șterge." |
Number parsing: decimal comma or point, thousands separators (space, U+202F, `.` when followed by 3 digits and a comma decimal), a trailing `%` or `g`. Lay % and mortality on ♂ rows are ignored (shown `–`). Counts line "51 rânduri citite · 48 valide · 3 refuzate". Save Toast: "Ross 308 creștere salvat · 50 de rânduri înlocuite · Telița · Seria 2026 se compară cu ele".

### 6.13 Feed types (D116, D117)
| # | Rule | Message |
|---|---|---|
| FT1 | name required | "Scrie numele tipului, de exemplu Breeder 3." |
| FT2 | unique ignoring case/diacritics | "Numele e deja folosit de tipul Cocoși (literele mari și diacriticele nu contează). Alege alt nume, de exemplu Cocoși 2, sau editează Cocoși din listă." |
| FT3 | for-sex required while new/unused; fixed once used | "Alege pentru cine e hrana: ambele sexe, găini sau cocoși. În Hrană zilnică apare doar la sexul ales." / "Nu se mai schimbă: Breeder 2 are livrări la Hîrbovăț. Pentru alt sex, adaugă un tip nou." |
| FT4 | retire while any farm's stock of it > 0 | "Breeder 2 nu se poate retrage: Hîrbovăț mai are 31 665 kg în stoc. Bifează Activ la loc; îl retragi când stocul ajunge la 0 kg." |
| FT5 | delete a used type | "Are livrări: rămâne în rapoarte, așa că nu se poate șterge, doar retrage." |
Toasts: "Breeder 3 adăugat · pentru găini, apare în Livrare hrană și Hrană zilnică"; "Starter activ din nou · pentru ambele sexe, apare în Livrare hrană și Hrană zilnică".

### 6.14 Series (B3, D107–D109, D151, D179)
| # | Rule | Message |
|---|---|---|
| S1 | name required, unique | "Scrie numele seriei, de exemplu Seria 2027." |
| S2 | year unique | "Anul 2026 e deja folosit de Seria 2026. Scrie anul seriei noi, de exemplu 2027." |
| S3 | farm = growth farm | (list shows growth farms only) |
| S4 | date ≤ today | "19.11.2026 e în viitor. Alege Azi, …" (S18 board) |
| S5 | age at placement required, whole, 0–140 | "Scrie vârsta la populare în zile, 0 pentru pui de o zi." / "Vârsta la populare e 160 de zile. Scrie o valoare între 0 și 140." / "Scrie un număr întreg de zile, de exemplu 0." |
| S6 | ≥ 1 placement row with a count; each section once | "Niciun rând completat. Scrie câte găini sau cocoși intră în cel puțin o secțiune a Teliței." / "H1 e deja în listă. Alege altă secțiune sau elimină rândul." |
| S7 | farm holds birds | "Telița are încă 29 907 păsări din Seria 2026. Mută-le sau vinde-le înainte, sau începe un ciclu nou manual." (text kept, D201). The third option: the request may carry `manualCycle: { reason }`; then the creation closes the farm's open cycle on `date − 1` and opens a **manual** cycle for the new series from `date` in the same transaction (D201 applied at creation; Claude detail, to review) |
| S8 | Închide seria while a cycle of it is open | "Seria 2026 se poate închide după ce se încheie ciclul de la Telița (deschis, sapt. 59)." |
| S9 | age change: owner, Motiv | preview "Toate săptămânile Seriei 2026 se renumerotează (0 → 7 zile: azi SAPT 59 → SAPT 60) și se recompară cu ghidurile." |
Live line: "La populare: vârstă 0 zile · SAPT 1." (21 → "vârstă 21 de zile · SAPT 4"). Toast: "Seria 2026 creată · ciclu nou la Telița · sapt. 1 de la 07.10.2025 · ghid Ross 308 creștere".

### 6.15 Motiv, corrections, deletes (E1, D101–D103, D172, D173)
- Motiv required for every correction, delete by a non-author or after the author window, price change, Începe ciclu nou, series age change; trimmed length 1–200.
  - missing: "Motiv lipsă. Scrie de ce se schimbă H5.2 ♀ din 1 în 3; fără motiv corecția nu se salvează."
  - too long (soft limit, never truncated): "Motivul are 212 caractere; cel mult 200. Scurtează-l cu 12 ca să poți salva."
- A correction covers the whole save (D172): any figure of any section × sex in it; the date is not editable; §6.1 runs over every later day; a correction that changes nothing → 422 *(proposed)* "Nu ai schimbat nicio cifră."
- Effect preview lines (dry-run): per change and day "H2 · găini în viață de pe 03.11.2026 se schimbă cu +12." and the totals "morți ♀ −5 → −7" and "Hîrbovăț ♀ azi 12 563 → 12 561".
- Delete Dialog text (whole save): "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:07: 4 secțiuni · ♀ −5 · ♂ 0. Găini în viață azi în Hîrbovăț: ♀ 12 563 → ♀ 12 568. Ștergerea rămâne în Istoric modificări."
- Vet same-day delete of a section's rows from Introdus azi (D98): removes that section's Zilnic values only (mortality, culls, sexing errors; eggs have their own row).
- *(proposed, M5 Q7, Q9, Q10, Q15)* Copy of the M5 changes (the figures of the feed and delivery examples are illustrative; the code computes them):
  - Motiv missing, by what changes: eggs "Motiv lipsă. Scrie de ce se schimbă H5 Cat. 1 din 13 în 15; fără motiv corecția nu se salvează.", feed "Motiv lipsă. Scrie de ce se schimbă H5.1 ♀ din 160 în 158 g; fără motiv corecția nu se salvează.", delivery "Motiv lipsă. Scrie de ce se schimbă livrarea din 9 000 în 8 000 kg; fără motiv corecția nu se salvează.", a text value "Motiv lipsă. Scrie de ce se schimbă H5.2 ♂ motiv sacrificare din boală în șchiopătare; fără motiv corecția nu se salvează.", an added value "Motiv lipsă. Scrie de ce se schimbă H5.2 ♀ sacrificare din – în 2; fără motiv corecția nu se salvează.", several values "Motiv lipsă. Scrie de ce se schimbă 3 valori; fără motiv corecția nu se salvează."; a delete "Motiv lipsă. Scrie de ce ștergi salvarea; fără motiv nu se șterge." (400 on `reason`; a dry run doesn't ask for it).
  - A vet on his own entry after its creation day (403 `FORBIDDEN`, S16): "Poți modifica sau șterge ce ai introdus doar în aceeași zi, până la 23:59. Pentru o corecție, spune-i managerului; el o salvează cu motiv."; a vet on someone else's entry and a viewer: "Nu ai acces la această pagină.".
  - Correction Toasts: one bird value "Corecție salvată · H5.2 ♀ 1 → 3 · în viață ♀ 4 281" ("Corecție salvată · H6.2 ♂ eroare sexare −2 → – · în viață ♂ 95"), several with birds "Corecție salvată · 3 valori · în viață azi ♀ 12 561 · ♂ 794", several without "Corecție salvată · 2 valori", one non-bird value "Corecție salvată · H5 Cat. 1 13 → 15", "Corecție salvată · H5 masa medie 67,04 → 67,4 g", "Corecție salvată · H5.1 ♂ 141 → 144,5 g", "Corecție salvată · H5.1 ♀ tip hrană Breeder 1 → Breeder 2", "Corecție salvată · Livrare 9 000 → 8 000 kg", "Corecție salvată · Livrare notă – → sac rupt". An author's same-day edit answers the form's create Toast ("Zilnic salvat · …", "Hrană zilnică salvată · …", a delivery "Livrare salvată · 9 000 kg Breeder 2 · stoc Hîrbovăț: 21 119 kg").
  - Preview lines (§7.8 `CorrectionPreview`): "H5.2 · găini în viață de pe 17.11.2026 se schimbă cu −2." (a rise "H2 · găini în viață de pe 03.11.2026 se schimbă cu +12."), "Mortalitate · morți ♀ −5 → −7", "Hîrbovăț · ♀ azi 12 563 → 12 561"; the checked days line the client shows from `checkedDays` "Verificat pe 2 zile, până azi: nicio zi sub 0." ("Verificat pe 1 zi, până azi: nicio zi sub 0.", "Verificat pe 270 de zile, până azi: nicio zi sub 0.").
  - Delete Dialog (a delete dry run's `effects[0]`): a corrected save "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:07 și corectată de Ion Rusu pe 18.11.2026: 4 secțiuni · ♀ −7 · ♂ 0. Găini în viață azi în Hîrbovăț: ♀ 12 561 → ♀ 12 568. Ștergerea rămâne în Istoric modificări."; both sexes and eggs "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:15: 4 secțiuni · ♀ −3 · ♂ −2 · 2 hale · 5 914 ouă. Păsări în viață azi în Hîrbovăț: ♀ 12 561 → ♀ 12 564 · ♂ 794 → ♂ 796. Ștergerea rămâne în Istoric modificări."; roosters only "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:15: 1 secțiune · ♀ 0 · ♂ −1. Cocoși în viață azi în Hîrbovăț: ♂ 794 → ♂ 795. Ștergerea rămâne în Istoric modificări."; eggs only "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:27: 1 hală · 3 872 ouă. Ștergerea rămâne în Istoric modificări."; one section (S15, `sectionId`) "Se șterge rândul salvat la 08:15: ♀ −2 · ♂ 0. În viață în H5.2: ♀ 4 281 → 4 283. Ștergerea rămâne în Istoric modificări." ("Se șterge rândul salvat la 08:15: ♀ −1 · ♂ −2. În viață în H6.2: ♀ 1 629 → 1 630 · ♂ 5 → 7. Ștergerea rămâne în Istoric modificări.", a row of zeros "Se șterge rândul salvat la 08:15: ♀ 0 · ♂ 0. Ștergerea rămâne în Istoric modificări."); a hall's eggs "Se șterge rândul salvat la 08:27: 3 872 ouă. Ștergerea rămâne în Istoric modificări."; Hrană zilnică "Se șterge salvarea Hrană zilnică introdusă de Dr. Ceban la 08:44: 8 rânduri · 2 457,9 kg. Ștergerea rămâne în Istoric modificări." ("Se șterge salvarea Hrană zilnică introdusă de Dr. Ceban la 08:44 și corectată de Ion Rusu pe 18.11.2026: 1 rând · 98,4 kg. Ștergerea rămâne în Istoric modificări."); a delivery "Se șterge livrarea introdusă de Ion Rusu la 10:30: 9 000 kg Breeder 2. Ștergerea rămâne în Istoric modificări.".
  - Delete Toasts: "Mortalitate ștearsă · 17.11.2026 · 4 secțiuni · în viață azi ♀ 12 568" ("Mortalitate ștearsă · 17.11.2026 · 1 secțiune · în viață azi ♀ 12 568 · ♂ 796"), one section "Mortalitate ștearsă · H5.2 · în viață ♀ 4 283" ("Mortalitate ștearsă · H6.2 · în viață ♂ 7"), eggs "Ouă șterse · 18.11.2026 · H5" ("Ouă șterse · 18.11.2026 · H5, H6"), "Hrană zilnică ștearsă · 18.11.2026 · 8 rânduri · stoc Breeder 2: 33 968 kg", "Livrare ștearsă · 9 000 kg Breeder 2 · stoc Hîrbovăț: 22 665 kg".
  - Undo Toasts: "Zilnic anulat · 18.11.2026", "Hrană zilnică anulată · 18.11.2026", "Livrare anulată · 9 000 kg Breeder 2", an update "Corecție anulată · H5.2 ♀ 3 → 1" ("Corecție anulată · 20 de valori").
  - Restore Toasts: "Mortalitate restaurată · 17.11.2026 · 4 secțiuni · în viață azi ♀ 12 561", "Mortalitate restaurată · H5.2 · în viață ♀ 4 281", "Ouă restaurate · 18.11.2026 · H5", "Hrană zilnică restaurată · 18.11.2026 · 8 rânduri · stoc Breeder 2: 31 665 kg", "Livrare restaurată · 9 000 kg Breeder 2 · stoc Hîrbovăț: 25 140 kg".

- *(proposed, M9)* The Introdus azi delete (§7.8) and the weighing texts above follow the same Motiv rules; the delete Dialog of a weighing reads "Se șterge cântărirea introdusă de Dr. Ceban la 09:15: H5.1 ♀ 3 960 g. Ștergerea rămâne în Istoric modificări." (corrected: "… la 09:15 și corectată de Ion Rusu pe 18.11.2026: …").

### 6.16 Sign-in (A1, D80)
| Condition | HTTP | Message |
|---|---|---|
| empty login / password | 400 `VALIDATION`, an issue on each empty field; `error.message` = the first issue's | "Scrie loginul." / "Scrie parola." |
| wrong login or password (also a login that doesn't match `[a-z0-9.]{3,40}`: no hint) | 401 `UNAUTHENTICATED` | "Login sau parolă greșită." |
| 5 failures for the login (or 20 for the IP) within 15 min | 429 `RATE_LIMITED` + `retryAfterSeconds` | "Prea multe încercări. Încearcă din nou peste 5 minute." |
| deactivated | 403 `ACCOUNT_DISABLED` | "Contul tău este dezactivat. Vorbește cu administratorul." |
| offline (client only) | – | "Nu există conexiune. Verifică internetul și încearcă din nou." |
The deactivated check runs only after a correct password (no account probing). The typed login is trimmed and lower-cased before anything else (user answer Q4, 27.11.2026). Length rules (password ≥ 8) apply on creation only (generated passwords are 12).

---

## 7. API

### 7.0 Conventions
- **Transport**: JSON over HTTPS, served by the Go API under `/api` (routes registered on the stdlib `http.ServeMux`, module layout §12.3); the Nuxt front end calls it same-origin through the reverse proxy (§1). Request and response bodies are camelCase. Dates `YYYY-MM-DD` (local days), timestamps ISO 8601 with offset (`2026-11-18T13:16:00+02:00`). Sex `"F"`/`"M"`. Numbers are JSON numbers at full precision (≤ 4 decimals); formatting is client-side (§11.3) except the few preformatted strings named below (`toast`, `message`, `label`). The Go realisation of these conventions is §7.0a; validation §7.0b.
- **Auth**: HttpOnly cookie `il_session` (§11.4). Every route except `POST /api/auth/login` requires it → `401 UNAUTHENTICATED`.
- **Authorization**: §3 on every route; farm-scoped routes check `farmId` (and `peerFarmId`) against the caller's farms → `403 FARM_FORBIDDEN` "Nu ai acces la această fermă.".
- **Errors**: one envelope:
```json
{ "error": { "code": "REFUSED", "message": "Transfer refuzat: Telița › H2 ar ajunge la ♀ −117 pe 28.02.2026. Nicio secțiune nu poate scădea sub 0.",
  "refusals": [ { "field": "F", "sectionCode": "H2", "sex": "F", "max": 4383,
                  "message": "H2: 4 500 depășește cele 4 383 găini în viață la Telița pe 28.02.2026. Introdu cel mult 4 383." } ],
  "warnings": [] } }
```
  Codes: `VALIDATION` 400 (shape: malformed JSON, unknown field, wrong type, missing required field; the problems in `issues[]`, §7.0b; an issue with no §6 sentence uses *(proposed)* "Datele trimise nu sunt valide."), `UNAUTHENTICATED` 401 (no, expired or revoked session: *(proposed)* "Sesiunea a expirat. Intră din nou în cont."), `FORBIDDEN` (Origin/CSRF/Content-Type refusals, §11.4: *(proposed)* "Cererea a fost refuzată. Reîncarcă pagina și încearcă din nou."; a route the caller's role may not use, `auth.RequireRole`: *(proposed)* "Nu ai acces la această pagină.", except where §3.3 or a screen gives its own sentence, e.g. "Nu ai acces la Serii.", which wins when that route lands) / `FARM_FORBIDDEN` / `PAST_DAY_VET` / `PRICE_FORBIDDEN` / `ACCOUNT_DISABLED` 403, `NOT_FOUND` 404 (an `/api` path no route serves: *(proposed)* "Adresa cerută nu există."), *(proposed)* `METHOD_NOT_ALLOWED` 405 (an `/api` route called with a method it doesn't serve, with the `Allow` header: *(proposed)* "Operația nu este permisă la această adresă."; `httpx.MuxFallback`, paths outside `/api` keep the mux's plain answers), `ALREADY_ENTERED` / `CONFIRM_REQUIRED` / `SERIES_CLOSED` / `STALE` 409, `PAYLOAD_TOO_LARGE` 413 (body over the route's limit: 64 KiB JSON, 2 MB guide file, 1 MB audio; *(proposed)* "Datele trimise sunt prea mari."), `REFUSED` 422 (business rules §6), `RATE_LIMITED` 429 (+ `retryAfterSeconds`), `VOICE_UNAVAILABLE` 503, `UNAVAILABLE` 503 (a deadline ran out, `context.DeadlineExceeded`: *(proposed)* "Serviciul nu răspunde acum. Încearcă din nou.").
- **Warnings** never block: successful responses carry `warnings: [{ code, sectionCode?, sex?, message }]`.
- **Dry run**: every write that shows an effect preview accepts `"dryRun": true` and returns `{ effects, warnings, refusals }` without writing (transfer, sale, correction, delete, new cycle, series create, series age change, guide save; the entry creates accept it too). A dry run answers **200** with the refusals **in the body** (never 422): the server runs the real writes and checks in a transaction (child rows, §6.1 counts, `ReconcileCycles`) and then rolls it back, so the preview is exactly what a save would do. The preview inserts its entry **without** the `clientRequestId` (null key), so it never collides with, or waits on, the real save of the same draft. No audit, live event or replay row survives it. The client calls it on change (debounced 300 ms).
- **Idempotency**: create requests carry `clientRequestId` (UUID generated when the form draft starts). A repeat with the same id returns the first result (`200` with the same body, byte for byte: the original response is stored with the key in `request_replay`, §4.11, §12.5), so "Reîncearcă" never saves twice. The same key from another user or on another route → `409 STALE`; a key whose stored reply was purged (> 7 days) → `409 ALREADY_ENTERED` with the `entryId` that holds it, *(proposed)* "Valorile acestei zile sunt deja introduse. Deschide înregistrarea ca să le modifici.", when the caller created that entry and it is of the route's kind; another user's entry or another kind → `409 STALE` (a key never names another user's entry, *M3 review SEC-1*).
- **Optimistic concurrency**: entry reads return `version` (= `updated_at ?? created_at`); edits send `ifVersion`; mismatch → `409 STALE` *(proposed)* "Înregistrarea s-a schimbat între timp. Reîncarcă și încearcă din nou."
- **Every successful write** returns `toast` (the exact Toast text), the affected entity, `asOf`, and emits live events (§9).
- **Pagination**: cursor-based (`cursor` opaque, `nextCursor` null at the end) except the PeriodTable, whose cursor is the oldest loaded SAPT (§7.4).

### 7.0a JSON in Go (struct tags, numbers, dates, null vs omitted)
Every request and response body is a named Go struct in the module's `dto.go` (§12.3) with an explicit `json:"…"` tag on **every** field; sqlc row types (§12.4) never reach the wire. `encoding/json` from the standard library is the codec: responses use its v1 API; `httpx.Decode` calls `encoding/json/v2` with `json.DefaultOptionsV1()` (v1 semantics), `json.ReportErrorsWithLegacySemantics(false)` (so errors from a type's own `UnmarshalJSON`, e.g. `num.Num`, `timex.Day`, keep their JSON path) and `jsonv2.RejectUnknownMembers(true)` (NOTES-verify.md).
| Topic | Rule (Go) |
|---|---|
| Names | camelCase tags exactly as the JSON in this spec (`json:"clientRequestId"`, `json:"F"`, `json:"M"`); no reliance on Go field names. Maps only where the keys are data: PeriodTable `cells`/`status`/`reasons` (keys `"{leaf}"`, `"{leaf}@{sectionCode}"`), `voice` `args`, `form.values`. |
| Decoding | One helper `httpx.Decode[T](w, r, maxBytes)`: `http.MaxBytesReader` (64 KiB for JSON bodies; 2 MB guide upload §7.17; 1 MB audio §8.2), `Content-Type` must be `application/json`, unknown members refused (a misspelt field is a 400, not silently ignored), exactly one JSON value (trailing data is an error). Decode errors become `400 VALIDATION` with one issue naming the JSON path (`sections[1].F.mortality`) and the code `unknown_field`, `bad_type`, `bad_date`, *(proposed)* `malformed` (not one JSON value: syntax error, empty body, a second value) or *(proposed)* `bad_content_type` (not `application/json`); a body over the limit (`*http.MaxBytesError`) becomes `413 PAYLOAD_TOO_LARGE`. |
| Encoding | One helper `httpx.JSON(w, status, v)`: `Content-Type: application/json; charset=utf-8`, `enc.SetEscapeHTML(false)` (keeps `›`, `<`, `&` readable in toasts), `Cache-Control: no-store` on every `/api` response. |
| Integers | Counts, eggs, SAPT, age days: `int` (fits `int32` in the DB). In **requests**, user-typed counts decode into `*num.Num` (below) so that `2.5` reaches `Validate()` and gets the Romanian sentence naming the section (Z2) instead of a generic decode error; `Validate()` converts to `int32`. |
| Decimals | Type `num.Num` (wraps `shopspring/decimal.Decimal`, §11.2): `MarshalJSON` writes a **JSON number** (never quoted) rounded half away from zero to ≤ 4 decimals, trailing zeros dropped (`40.4024…` → `40.4024`, `2303.2`); `UnmarshalJSON` accepts a JSON number only (a string is a 400). No `float64` for kg, lei, grams or percentages anywhere on the server; charts too use `num.Num`. |
| Days | Type `timex.Day` (a civil date, no time zone): JSON `"YYYY-MM-DD"`, parsed with `time.Parse("2006-01-02", s)` and checked (`2026-02-30` → 400). It implements the pgx date scanner/valuer interfaces so sqlc can map `date` to it (verify the interface names at implementation). Never a `time.Time` for a local day (a UTC midnight shifts the day). |
| Instants | `time.Time` in Go and `timestamptz` in SQL, stored UTC. Type `timex.LocalTime` marshals `t.In(timex.Chisinau).Format(time.RFC3339)` → `"2026-11-18T13:16:00+02:00"` (seconds, offset, no fraction, never `Z`). `asOf`, `at`, `createdAt`, `now` use it. |
| Enums | `"F"`/`"M"`, roles, kinds, statuses are Go string types generated by sqlc from the PostgreSQL enums (`dbq.Sex`, `dbq.UserRole`, …) or small string types in the DTO package; requests check membership in `Validate()`. |
| IDs | `uuid.UUID` (`github.com/google/uuid`), JSON string. |
| `null` vs omitted | **`null`** = the value exists in the shape but is unknown or empty: the client shows `–` (`"endDate": null`, `"pricePerKg": null` on an unpriced delivery for owner/manager, table cells, `"more": null`, `"start": null`). Go: a pointer (`*num.Num`, `*timex.Day`, `*uuid.UUID`, `*string`) **without** an omit option. **Omitted** = the field doesn't apply to this row/state (`partial`, `startInferred`, `emptySince`, `tag`, `noGuide`, `empty`): tag option `omitzero` (Go ≥ 1.24; omits the zero value, so a nil slice/map is omitted but an empty non-nil one is written as `[]`/`{}`). **Never sent** = fields the caller may not see (lei for vet/viewer, D200): not a nil pointer but a **different struct type** chosen by role (`reports.DeliveryRow` vs `reports.DeliveryRowPriced`, which embeds it and adds `PricePerKg`, `TotalLei` and the `pricedBy`/`actions` fields), so a forgotten check can't leak a price; tests assert the viewer JSON has no `pricePerKg`, `totalLei`, `lei*`, `cost`, `price*` key and no "fără preț" value. *(proposed, M4 D2)* The viewer's Livrări `unpriced` is `{ "count": 4 }` only (the count is not a price, D64); manager and owner get `{ count, kg, dates }`. |
| Lists | Always `[]`, never `null` (`warnings: []`, `weeks: []`): constructors initialise slices with `make([]T, 0)`; a test walks every golden response and fails on a JSON `null` array. |
| Requests: absent vs `null` | For create bodies both mean "empty" (spec C1: empty is null, never 0): a nil pointer creates no row, `0` creates a 0 row. For PATCH bodies where absent = "leave as is" and `null` = "clear" (`PATCH /api/cycles/:id/guide { guideId \| null }`, `PATCH /api/farms/:id { guideId? }`) use `httpx.Optional[T]` (`Set bool; Null bool; V T`; its `UnmarshalJSONFrom` (encoding/json/v2) sets `Set` when the key appears and decodes `V` on the same decoder, so unknown members inside it are still refused and errors keep their path). |

Shared Go types used below (package `httpx` unless named):
```go
type ErrorBody struct {
	Error APIError `json:"error"`
}
type APIError struct {
	Code              string     `json:"code"`                       // VALIDATION, REFUSED, FARM_FORBIDDEN, …
	Message           string     `json:"message"`                    // the Romanian sentence (Banner / SaveBar)
	Refusals          []Refusal  `json:"refusals,omitzero"`          // REFUSED: always non-nil (written as [] when empty)
	Warnings          []Warning  `json:"warnings,omitzero"`          // REFUSED: always non-nil
	Issues            []Issue    `json:"issues,omitzero"`            // VALIDATION
	EntryID           *uuid.UUID `json:"entryId,omitzero"`           // ALREADY_ENTERED
	Dialog            *Dialog    `json:"dialog,omitzero"`            // CONFIRM_REQUIRED (§6.6 title/body)
	RetryAfterSeconds *int       `json:"retryAfterSeconds,omitzero"` // RATE_LIMITED
}
type Refusal struct {
	Field             string     `json:"field,omitzero"` // form path ("F", "sections[2].F.mortality")
	SectionCode       string     `json:"sectionCode,omitzero"`
	Sex               string     `json:"sex,omitzero"`
	Max               *int       `json:"max,omitzero"` // §6.1 bound for a removal
	Min               *int       `json:"min,omitzero"` // §6.1 bound for a lowered inflow
	FirstNegativeDate *timex.Day `json:"firstNegativeDate,omitzero"`
	LastNegativeDate  *timex.Day `json:"lastNegativeDate,omitzero"`
	MinAliveEnd       *int       `json:"minAliveEnd,omitzero"`
	Message           string     `json:"message"`
}
type Warning struct {
	Code        string `json:"code"` // MORTALITY_SPIKE, FEED_GUIDE, STOCK_NEGATIVE, WEIGHT_GUIDE, …
	SectionCode string `json:"sectionCode,omitzero"`
	Sex         string `json:"sex,omitzero"`
	Message     string `json:"message"`
}
type Issue struct {
	Path    string `json:"path"`    // JSON path: "sections[0].F.mortality"
	Code    string `json:"code"`    // not_integer, out_of_range, required, unknown_field, bad_date, bad_type, too_long, malformed (proposed), bad_content_type (proposed)
	Message string `json:"message"` // Romanian: the §6 sentence where one exists, else a short generic one
}
type SexPair[T any] struct {
	F T `json:"F"`
	M T `json:"M"`
}
type WriteMeta struct { // embedded in every create body (fields are promoted in JSON)
	ClientRequestID *uuid.UUID `json:"clientRequestId"`
	Source          string     `json:"source"` // "manual" (default) | "voice"
	VoiceTranscript *string    `json:"voiceTranscript"`
	VoiceToken      *string    `json:"voiceToken"`
	DryRun          bool       `json:"dryRun"`
}
type EntryRef struct {
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Version string    `json:"version"` // coalesce(updated_at, created_at) as RFC 3339 with microseconds (opaque to the client)
}
```
`httpx.WriteError(w, err)` is the only way errors leave a handler: it maps typed Go errors (`*httpx.Error` and any module error implementing `httpx.HTTPError`, e.g. `*entries.RefusedError`; `*http.MaxBytesError` → 413; `context.DeadlineExceeded` → `503 UNAVAILABLE`) to the envelope. Constraint violations (`pgconn.PgError` `23505` → `ALREADY_ENTERED` or a name clash by constraint name, `23P01` → cycle overlap refusal) are mapped by the **service** that expects them (`pgerr.AsConstraint`, package `internal/db/pgerr`), because the envelope needs data only the service has (the `entryId`, the clashing name); it returns an `httpx.HTTPError`. A violation that reaches `WriteError` unmapped is a 500, logged with the constraint name (`pgerr.MapError`), never the row values; anything unexpected → `500 INTERNAL` "A apărut o eroare. Încearcă din nou." *(proposed)*, logged with the request id, no details to the client.

### 7.0b Validation (one approach: explicit `Validate()` methods)
Every request struct has a method `Validate(v *httpx.Validator)` written in plain Go; **go-playground/validator is not used**. Why: the messages are exact Romanian sentences with section codes, sex-word agreement ("cele 4 383 găini" / "cei 93 cocoși"), formatted numbers and dates (§6, §11.3); struct tags can express "1 ≤ g ≤ 300" but not "H1.1 ♀: 350 g e peste limită. Scrie o valoare între 1 și 300 g.", so tags would need a second translation layer keyed by field and tag, which is where messages drift. Plain methods keep each rule next to its sentence and are trivially table-tested.
- **Level 1 — shape, no database** (`Validate()` on the decoded struct): required fields, enums, integrality, fixed ranges (g 1–300, % 0–100, Motiv 1–200 trimmed, buyer ≤ 120, login pattern), no duplicate sections in one body. Failures → `400 VALIDATION` with `issues[]`; the `message` of each issue is the §6 sentence when §6 has one (e.g. H1 "H1.1 ♀: 350 g e peste limită. Scrie o valoare între 1 și 300 g." needs the section code, so the handler reads the farm's section codes after the role and farm checks and passes them to `Validate`, so no code of another farm leaks; M3 D5) and the `error.message` is the first issue's message.
- **Level 2 — business rules with database state** (in the service, inside the write transaction, after the farm lock): §6.1 counts, Z3/Z4/Z6, H2–H5, cycle rules, uniqueness (`ALREADY_ENTERED`), time windows. Failures → `422 REFUSED` with `refusals[]`/`warnings[]`, or the specific 403/409 code of §6/§7.0.
- **Messages**: every Romanian string of §6–§8 is a Go function in `internal/platform/messages/ro.go` with typed parameters (`messages.FeedOutOfRange(section string, sex dbq.Sex, g num.Num) string`); the formatters of §11.3 (`fmtx.Int`, `fmtx.Dec1`, `fmtx.Day`, `fmtx.SexWord`) live beside them. Tests snapshot each function's output against the exact strings quoted in this spec.
- The validator collects all issues (it doesn't stop at the first), in document order, so the client can mark every field at once.

### 7.1 Auth (A1, S1)
| Method · path | Body / response | Notes |
|---|---|---|
| `POST /api/auth/login` | `{ "login": "ceban", "password": "…" }` → `200 { user, farms, today }` + Set-Cookie | §6.16 errors; updates `last_login_at`; records `login_attempt` |
| `POST /api/auth/logout` | → `204` | revokes the session |
| `GET /api/auth/me` | → `{ "user": { "id", "name": "Dr. Ceban", "login": "ceban", "role": "vet" }, "farms": [{ "id", "name": "Hîrbovăț", "type": "laying" }], "today": "2026-11-18", "now": "2026-11-18T08:20:00+02:00", "startPage": "/acasa" }` | also the shell's "Cont". `startPage` is `"/acasa"` for every role (A1 step 3, D121); `farms` = every farm for the owner, the `user_farm` farms for others, ordered by `name_key` (user answer Q7, 27.11.2026). The login response `{ user, farms, today }` uses the same item shapes (D13). |

### 7.2 Shell bootstrap
`GET /api/bootstrap` → everything the shell, selectors and the voice context need, scoped to the caller:
```json
{ "farms": [{ "id": "…", "name": "Hîrbovăț", "type": "laying", "guide": { "id": "…", "name": "Ross 308 ouat" },
              "openCycle": { "id": "…", "seriesId": "…", "seriesName": "Seria 2026", "startDate": "2026-02-22", "saptStart": 20, "saptToday": 59, "ageDaysToday": 407 },
              "sections": [{ "id": "…", "code": "H5", "isHall": true, "children": [{ "id": "…", "code": "H5.1" }, { "id": "…", "code": "H5.2" }] }] }],
  "series": [{ "id": "…", "name": "Seria 2026", "status": "active", "saptSpan": [1, 59] }, { "id": "…", "name": "Seria 2025", "status": "closed", "saptSpan": [19, 65] }],
  "feedTypes": [{ "id": "…", "name": "Breeder 2", "forSex": "F", "active": true }],
  "settings": { "toleranceWeightPct": 5, "toleranceLayPts": 3, "toleranceFeedPct": 10, "stockDaysMin": 5 } }
```
Rules (M2 D7): every role gets 200. `farms` = every farm for the owner, the `user_farm` farms for others, ordered by `name_key`; `guide` = the farm's own guide (the one its next cycle copies), `null` without one; `openCycle` `null` when the farm has no open cycle; `sections` = the active top-level sections (siblings by sort order, then code), `isHall` when the section has compartments, `children` = its active compartments (`[]` otherwise). `series` = the series with a cycle on those farms, newest first; `saptSpan` = SAPT(first cycle start) … SAPT(last cycle end, or today while one is open) over those farms' cycles (owner: Seria 2026 [1, 59]; a user of Hîrbovăț only: [20, 59]). `feedTypes` = the active ones (`forSex` `null` = both sexes). `settings` from `app_setting`.

### 7.3 Scope pages: series, farm, section headers (S3, S4, S5)
| Route | Returns |
|---|---|
| `GET /api/series/:id/page` | header (name, alive ♀ · ♂ across the user's farms, SAPT today), **cycle track** (`lanes[]` per farm: cycles with start/end, `startInferred`, open, SAPT span, transfer links `{date, fromFarm, toFarm, F, M}`, `today`), farm summaries (type, guide, cycle SAPT span, alive, key figures vs guide), tabs available |
| `GET /api/farms/:id/page?cycleId=` | header: name, type, guide tag (or "fără ghid"), alive ♀ · ♂, SAPT, "din 22.02.2026"; `cycles[]` (CycleSelector: every cycle of any series at this farm, newest first, with lamps deschis/închis); compact farm track; actions allowed for the caller (`move`, `sell`, `newCycle`, `changeGuide`); tabs (Producție only for laying cycles); empty-farm state ("Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21.") |
| `GET /api/sections/:id/page?cycleId=` | the same for a compartment (one group) or a hall ("Hîrbovăț › H5": compartments summed, Producție = hall eggs) |

Example (`GET /api/farms/hirbovat/page`, 18.11.2026):
```json
{ "farm": { "id": "…", "name": "Hîrbovăț", "type": "laying", "guide": { "id": "…", "name": "Ross 308 ouat" } },
  "cycle": { "id": "…", "series": "Seria 2026", "startDate": "2026-02-22", "endDate": null, "saptStart": 20, "saptToday": 59, "ageDaysToday": 407, "weeks": 40 },
  "alive": { "F": 12561, "M": 794 },
  "cycles": [ { "id": "…", "series": "Seria 2026", "label": "22.02.2026–azi · SAPT 20–59", "open": true },
              { "id": "…", "series": "Seria 2025", "label": "07.03.2025–28.01.2026 · SAPT 19–65", "open": false, "startInferred": true } ],
  "actions": { "move": true, "sell": true, "newCycle": true, "changeGuide": true }, "tabs": ["rezumat", "pasari", "hrana", "greutate", "productie"], "asOf": "2026-11-18T13:16:04+02:00" }
```
Farm page rules (M2 D4, D5, Q4):
- Vet → `403 FORBIDDEN` "Nu ai acces la această pagină."; a farm outside the caller's farms → `403 FARM_FORBIDDEN` (an unknown id too, except for the owner, who gets `404 NOT_FOUND`); a `cycleId` that is not a cycle of this farm → `404 NOT_FOUND`; a malformed id, an unknown or repeated parameter → `400 VALIDATION`.
- Shown cycle: `cycleId`, else the open cycle, else the latest; `cycle` is `null` for a farm that never had one. `saptToday`/`ageDaysToday` are taken on the cycle's last shown day (today while open, else its end); `weeks` = `saptToday − saptStart + 1`. `farm.guide` = the shown cycle's guide (its snapshot, B4), the farm's own guide when no cycle is shown, `null` = "fără ghid".
- `alive` = the farm's count at the end of the shown cycle's last day; `null` without a cycle or for a cycle without a flock count (Seria 2025).
- `actions`: manager/owner get `move` and `newCycle`, `sell` only while the farm has birds today, `changeGuide` only while a cycle is open; viewer gets all `false`. `tabs` omit `productie` for growth cycles; `[]` without a cycle.
- `track` *(proposed, M2 Q4 a)*: the compact farm track, one lane (this farm) in the series-page lane shape: `{ "lanes": [{ "farm": { "id", "name" }, "cycles": [{ "id", "series", "startDate", "endDate", "open", "startInferred"?, "saptSpan": [20, 59] }] (oldest first), "transfers": [{ "date": "2026-02-22", "fromFarm": "Telița", "toFarm": "Hîrbovăț", "F": …, "M": … }] }], "today": "2026-11-18" }`; transfers = the live transfers between this farm and another one, one per day and direction, with the birds that arrived.
- `empty` *(proposed, M2 Q4 b, c)*, present while the farm has no open cycle: `{ "since": "2026-02-28", "label": "Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21.", "hint": "Ciclul pornește la prima populare sau transfer." }` (`since` = the latest cycle's end); a farm that never had a cycle: `{ "label": "Ferma nu are încă niciun ciclu.", "hint": "Ciclul pornește la prima populare sau transfer." }`. The `hint` belongs to both empty states (user answer, 27.11.2026).

Section page (`GET /api/sections/:id/page?cycleId=`) *(proposed, M6 D10, Q12)*, H5 of Hîrbovăț on 18.11.2026:
```json
{ "farm": { "id": "…", "name": "Hîrbovăț", "type": "laying", "guide": { "id": "…", "name": "Ross 308 ouat" } },
  "section": { "id": "…", "code": "H5", "kind": "hall", "hall": null, "compartments": [ { "id": "…", "code": "H5.1" }, { "id": "…", "code": "H5.2" } ], "retired": false },
  "cycle": { "id": "…", "series": "Seria 2026", "startDate": "2026-02-22", "endDate": null, "saptStart": 20, "saptToday": 59, "ageDaysToday": 407, "weeks": 40 },
  "alive": { "F": 8544, "M": 665 },
  "cycles": [ "…the farm's, as the farm page…" ],
  "actions": { "move": true, "sell": true, "newCycle": false, "changeGuide": false },
  "tabs": ["rezumat", "pasari", "hrana", "greutate", "productie"], "asOf": "2026-11-18T13:16:04+02:00" }
```
Section page rules *(proposed, M6 D10, Q12)*:
- Access as the farm page on the section's farm: vet `403 FORBIDDEN`; a section of a farm outside the caller's farms `403 FARM_FORBIDDEN`; an unknown section `404 NOT_FOUND` for the owner, `403 FARM_FORBIDDEN` for anyone else; a `cycleId` that is not a cycle of the section's farm `404`; a malformed id, an unknown or repeated parameter `400 VALIDATION`. A retired section is still served (`retired: true`).
- `section.kind`: `hall` (a section with compartments: its compartments summed), `compartment` (a section of a hall; `hall` names it), `section` (no parent, no compartments: its own egg unit). `compartments` = a hall's, retired ones included, in tree order (`[]` otherwise); `hall` is `null` except for a compartment.
- `farm`, `cycle`, `cycles` and the shown cycle are the farm page's (`cycleId`, else the open cycle, else the latest). `alive` = the scope's count at the end of the shown cycle's last day, `null` without a cycle or for a cycle without a flock count. `emptySince` *(present only then)* = the day the scope's count went to 0 when it is 0 at that day and it emptied inside the shown cycle (H7: `"2026-11-14"`, "goală din 14.11").
- `actions`: manager and owner get `move`, and `sell` while the scope has birds today; `newCycle` and `changeGuide` are farm actions and always `false` here; viewer gets all `false`. `tabs` as the farm page's (Producție only for laying cycles; a compartment's Producție is its hall's eggs). No `track` (S5 has none).

Series page (`GET /api/series/:id/page`) *(proposed, M4 Q1–Q5, D7)*:
```json
{ "series": { "id": "…", "name": "Seria 2026", "status": "active", "placementDate": "2025-10-07", "placementInferred": false, "ageAtPlacementDays": 0 },
  "alive": { "F": 12561, "M": 794 }, "ownFarmsOnly": false, "saptToday": 59, "saptSpan": [1, 59],
  "placement": { "date": "2025-10-07", "inferred": false, "farm": "Telița", "placed": { "F": 28080, "M": 3510 } },
  "track": { "lanes": [
      { "farm": { "id": "…", "name": "Telița" },
        "cycles": [{ "id": "…", "series": "Seria 2026", "startDate": "2025-10-07", "endDate": "2026-02-28", "open": false, "saptSpan": [1, 21], "type": "growth" }],
        "transfers": [{ "date": "2026-02-22", "fromFarm": "Telița", "toFarm": "Hîrbovăț", "F": 0, "M": 3024 }, …] },
      { "farm": { "id": "…", "name": "Hîrbovăț" }, "cycles": [{ …, "open": true, "saptSpan": [20, 59], "type": "laying" }], "transfers": [] } ],
    "today": "2026-11-18" },
  "farms": [
      { "farm": { "id": "…", "name": "Telița", "type": "growth" }, "access": true, "guide": { "id": "…", "name": "Ross 308 creștere" },
        "cycle": { "id": "…", "startDate": "2025-10-07", "endDate": "2026-02-28", "open": false, "saptSpan": [1, 21] }, "stats": [ … ] },
      { "farm": { "id": "…", "name": "Hîrbovăț", "type": "laying" }, "access": true, … } ],
  "tabs": ["pasari", "hrana", "greutate", "productie"], "asOf": "2026-11-18T13:16:04+02:00" }
```
Series page rules *(proposed, M4 Q1–Q5, D7)*:
- Access (Q4): vet → `403 FORBIDDEN`; an unknown series, or a series with no cycle on the caller's farms → `404 NOT_FOUND` for every role (the bootstrap lists only series with a cycle on the caller's farms); a malformed id or any query parameter → `400 VALIDATION`. All reads run in one read snapshot.
- Farms (Q5): lanes and panels = every farm the caller sees, those without a cycle of the series included (Seria 2025: Telița lane `cycles: []`, panel `cycle: null`, `guide: null`, `stats: []`), growth farms first, then laying, each by name. A farm with a cycle of the series that the caller can't see appears only in `farms`, in the same order, as `{ "farm": { "name": "Telița" }, "access": false }`, and sets `ownFarmsOnly: true` ("la fermele tale").
- Track: a lane's `cycles` = the farm's cycles of the series, oldest first, with their `type` (the guide's, else the farm's); `transfers` = the live transfers between two farms the caller sees, dated inside a cycle of the series at either farm, one per day and direction, with the birds that arrived. Each link is listed once, on its source farm's lane.
- Header: `alive` = Σ the count at the end of today over the caller's farms whose open cycle is of the series, `null` for a closed series; `saptToday` = the series' SAPT today, `null` for a closed series; `saptSpan` = SAPT of the first start … SAPT of the latest end (today for an open cycle) over the caller's cycles of the series. `placement` = the series' first cycle (its start, its farm, `inferred` = that start is inferred) with `placed` = Σ the live placement events inside the series' cycles at the caller's farms (birds placed at a farm the caller can't see are never counted), `null` without any (Seria 2025: `{ "date": "2025-03-07", "inferred": true, "farm": "Hîrbovăț", "placed": null }`); omitted when the caller can't see that farm. `end`, closed series only: the latest end of the caller's cycles of the series and how that cycle ended, `"emptied"` or `"manual"` (a cycle closed by the history import counts as emptied: Seria 2025 `{ "date": "2026-01-28", "by": "emptied" }`).
- Panels (Q3): `cycle` = the farm's cycle of the series (the open one, else the latest); `guide` = that cycle's guide snapshot (`null` without a guide or without a cycle); `stats` = that cycle's §7.6 `stats` over the whole cycle (`period=cycle`; no readout, tiles, alerts or latest), followed by its §7.4b tab Stats over the whole cycle, in this order *(proposed, M6 Q15)*: `deaths` (Păsări, only for a cycle without a flock count, whose `cumMortality` has no deaths: Seria 2025 ♀ 6 948 · ♂ 1 596, without the emptying), `consumption` (Hrană totală; a cycle with feed rows), `eggs`, `incPct`, `eggWeight` (laying cycles: Ouă în ciclu, Incubabile, Masă medie ou) or `weighings` (growth cycles: Greutate ♀ la transfer). Each equals the same Stat of `GET /api/charts` for that farm and cycle; they come from one leaf query per panel (ARC-4).
- `tabs`: `pasari`, `hrana`, `greutate`, and `productie` when one of the caller's cycles of the series is laying (S3 has no Rezumat). The cycle texts ("Început prin populare…", "încheiat prin transfer…") are client copy built from these fields.

### 7.4 PeriodTable (D154, D159, D162, D165–D167, D190–D192)
`GET /api/table` — the one endpoint behind every table on S3, S4, S5, S11 Consum and S14.

| Param | Values | Default |
|---|---|---|
| `view` | `farm` · `section` · `series` · `report-production` · `report-feed` | – |
| `farmId` / `sectionId` / `seriesId` | ids per view (`report-*` take `farmId`) | – |
| `cycleId` | a farm cycle | the open cycle, else the latest |
| `tab` | `rezumat` · `pasari` · `hrana` · `greutate` · `productie` | per screen: farm and section views `rezumat`; series view (S3 has no Rezumat) `pasari`, its first tab; `report-*` ignore it |
| `period` | `cycle` · `weeks:n` (any integer n ≥ 1: the FilterBar offers 4, 8 and 13, and load-more widens it by 4) · `interval:2026-11-01,2026-11-15` | `cycle` (series view: whole series, no param) |
| `detail` | `farm` · `halls` · `sections` (not on `rezumat`, not on section/series views) | `farm` |
| `types` | comma list of chips: `mortalitate,sacrificare,eroare_sexare,transfer,populare,vanzare,hrana,cantarire,oua` (phone sends one) | every type of the period |
| `grain` | `day` · `week` (week = no `days[]`) | `day` (D166) |
| `before` | cursor: the oldest SAPT already loaded (exclusive); absent = the newest 4 weeks | – |
| `count` | weeks per page | 4 |
| `sapt` | one week only: returns that week with its `days[]` (grain Săpt. opening one week, D166; voice F09); no `more` and no `start`, also on the cycle's first week: it opens one week of a table already on screen *(proposed, M6)* | – |
| `fromSapt` | load every week from `fromSapt` up to the newest not yet loaded (with `before`) — voice F08 "până la începutul ciclului" and F10 "arată ziua de 14 noiembrie" (the client sends the SAPT of that day) | – |

Response:
```json
{ "scope": { "view": "farm", "farmId": "…", "cycleId": "…", "seriesId": "…", "label": "Total fermă" },
  "period": { "kind": "cycle", "label": "Ciclul curent", "saptFrom": 20, "saptTo": 59, "from": "2026-02-22", "to": "2026-11-18", "weeksTotal": 40 },
  "chips": ["mortalitate", "sacrificare", "eroare_sexare", "transfer", "vanzare", "hrana", "cantarire", "oua"],
  "groups": [
    { "id": "vii", "record": "vii", "label": "În viață", "scope": "farm", "leaves": [ { "id": "alive.F", "label": "♀", "kind": "level" }, { "id": "alive.M", "label": "♂", "kind": "level" } ] },
    { "id": "morti", "record": "mortalitate", "label": "Morți", "scope": "farm", "leaves": [ { "id": "deaths.F", "kind": "count" }, { "id": "deaths.M", "kind": "count" } ] },
    { "id": "ouat", "record": "oua", "label": "Ouat", "scope": "farm", "leaves": [
        { "id": "egg.total", "label": "ouă" }, { "id": "egg.layPct", "label": "% ouat" }, { "id": "egg.guide", "label": "ghid" },
        { "id": "egg.inc", "label": "incub." }, { "id": "egg.incPct", "label": "% incub." }, { "id": "egg.jos", "label": "jos" }, { "id": "egg.josPct", "label": "% jos" } ] },
    { "id": "hranaKg", "record": "hrana", "label": "Hrană kg", "scope": "farm", "leaves": [ { "id": "feed.kg.F" }, { "id": "feed.kg.M" } ] },
    { "id": "vanzare", "record": "vanzare", "label": "Vânzare", "scope": "farm", "leaves": [ { "id": "sold.F" }, { "id": "sold.M" } ] } ],
  "weeks": [
    { "sapt": 59, "from": "2026-11-17", "to": "2026-11-18", "daysInRow": 2, "partial": true, "label": "SAPT 59 · 17.11–18.11 · 2 din 7 zile",
      "cells": { "alive.F": 12561, "alive.M": 794, "deaths.F": 10, "deaths.M": 0, "egg.total": 11806, "egg.layPct": 40.40, "egg.guide": 57.6,
                 "egg.inc": 10918, "egg.incPct": 92.48, "egg.jos": 311, "egg.josPct": 2.63, "feed.kg.F": 4675.3, "feed.kg.M": 329.7, "sold.F": 2255, "sold.M": 433 },
      "status": { "egg.layPct": "abatere" }, "reasons": {},
      "days": [
        { "date": "2026-11-17", "ageDays": 406, "sapt": 59, "weekday": "Ma",
          "cells": { "alive.F": 14395, "alive.M": 1083, "deaths.F": 7, "deaths.M": 0, "egg.total": 5892, "egg.layPct": 39.74, "egg.guide": 57.6, "egg.inc": 5610, "egg.incPct": 95.21, "egg.jos": 153, "egg.josPct": 2.60, "feed.kg.F": 2372.1, "feed.kg.M": 175.0, "sold.F": 424, "sold.M": 144 } },
        { "date": "2026-11-18", "ageDays": 407, "sapt": 59, "weekday": "Mi",
          "cells": { "alive.F": 12561, "alive.M": 794, "deaths.F": 3, "deaths.M": 0, "egg.total": 5914, "egg.layPct": 41.08, "egg.guide": 57.6, "egg.inc": 5308, "egg.incPct": 89.75, "egg.jos": 158, "egg.josPct": 2.67, "feed.kg.F": 2303.2, "feed.kg.M": 154.7, "sold.F": 1831, "sold.M": 289 } } ] },
    { "sapt": 58, "from": "2026-11-10", "to": "2026-11-16", "daysInRow": 7, "label": "SAPT 58 · 10.11–16.11",
      "cells": { "alive.F": 14826, "alive.M": 1227, "deaths.F": 36, "deaths.M": 8, "egg.total": 47512, "egg.layPct": 30.38, "egg.guide": 58.8, "egg.inc": 45745, "egg.incPct": 96.28, "egg.jos": 1221, "egg.josPct": 2.57, "feed.kg.F": 22230.9, "feed.kg.M": 1682.7, "sold.F": 10546, "sold.M": 749 }, "days": ["…7 day rows…"] },
    "…SAPT 57, 56…" ],
  "loaded": { "saptFrom": 56, "saptTo": 59, "weeks": 4 },
  "more": { "before": 56, "remaining": 36, "label": "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 40" },
  "start": null,
  "totals": { "label": "Total SAPT 56–59", "cells": { "alive.F": 12561, "alive.M": 794, "deaths.F": 534, "deaths.M": 77, "egg.total": 226472, "egg.layPct": 41.55, "egg.guide": 59.9, "sold.F": 12801, "sold.M": 1182, "feed.kg.F": 78898.6, "feed.kg.M": 5996.6 } },
  "notes": [ "Morți include sacrificările, ca în registru." ], "asOf": "2026-11-18T13:16:04+02:00" }
```
Rules:
- **Weeks newest first; days inside a week by date** (D159). Every returned week has its `days[]` when `grain=day` (D166: every week open).
- **Load more** (D190–D192): the client calls again with `before = loaded.saptFrom`; the response contains only the next (older) ≤ 4 weeks **plus `totals` recomputed over every loaded week** (`saptFrom` = the new oldest, `saptTo` = the period's newest) and the new `more`. When the period has a set length (`weeks:n`, `interval`) the client widens it by 4 weeks ("4 săpt." → "8 săpt.", Interval start − 28 days) and sends the widened period with `before`. Fewer than 4 left → label "Încarcă încă 3 săptămâni"; one left → "Încarcă încă o săptămână · SAPT 21–59 · 39 din 40" *(proposed)*; 20 or more (`count` ≥ 20) → "Încarcă încă 20 de săptămâni · SAPT 40–59 · 20 din 40" *(proposed)*; at the first week `more = null` and `start = { "label": "Începutul ciclului · SAPT 20" }` (series view: "Începutul seriei · SAPT 1"). Live announcement text is client copy: "Au fost adăugate SAPT 52–55." One loaded week (`sapt`) is labelled "Total SAPT 58"; a one-day week row "SAPT 59 · 17.11 · 1 din 7 zile" *(proposed)*.
- **Groups per tab** (order: spine → `vii` first → record groups → `vanzare` last, D167):
  - `rezumat`: vii · morti (mortality + culls) · ouat (laying: ouă · % ouat · ghid · incub. · % incub. · jos · % jos) or growth: g/pasăre ♀ · ♂ (efectiv · ghid) + Greutate ♀ (weighing weeks) · hranaKg · vanzare (only when the period has sales). No `detail`. Growth labels *(proposed)*: groups "g/pasăre" and "Greutate ♀"; leaves "♀ efectiv", "♀ ghid", "♂ efectiv", "♂ ghid", "medie g", "față de ghid". Growth cell keys *(proposed)*: `feed.g.F`, `feed.g.guide.F`, `feed.g.M`, `feed.g.guide.M` (g = kg ÷ bird-days on fed days, guide weighted by them), `weight.F`, `weight.guide.F` (SAPT − 1), `weight.diffPct.F` (the week's ♀ weighings, bird-weighted; a week without one `no_weighing`; the totals `–`). A past cycle without a flock count (Seria 2025, D52, D54, M2 Q7): no vii, morti from `legacy_mortality` (a sex with only emptying rows that day/week → `null` + `emptying`), ouat without % ouat and guide; its weeks run from the first register day, so Seria 2025 shows SAPT 23–65, `weeksTotal` 43, "… · SAPT 62–65 · 4 din 43", start note "Începutul ciclului · SAPT 23".
  - `pasari`: vii (end of day) · mortalitate (morți ♀ · ♂) + `cumPct` group "% cumulat" ♀ · ♂ · sacrificare · eroare_sexare · transfer · populare · vanzare. Ids, keys and copy *(proposed, M6 Q2)*: groups (label = the board head) `vii` "În viață" (`alive.F|M`, kind `level`; none on a past cycle without a flock count), `mortalitate` "Mortalitate" (`mortality.F|M`: mortality only, never culls; `null` + `missing` when the row had birds and no mortality row; a past cycle without a flock count takes the register's deaths as Rezumat's `morti`, `emptying` included), `cumPct` "% cumulat" (`cumPct.F|M`, kind `rate`: §5.5 at the row's last day, `null` when the base is 0; `status["cumPct.F"]` compares ♀ with the guide's `mortality_cum_pct` of that day's SAPT, the totals with the newest loaded week's, §5.14; a past cycle without a flock count: `null` + `no_flock_count`), `sacrificare` "Sacrificare" (`cull.F|M`), `eroare_sexare` "Eroare sexare" (`sexing.F|M`, signed), `transfer` "Transfer" (`transfer.F|M` = in − out across the scope's edge: the farm for the farm view and its farm group, the hall for a hall, the compartment for a compartment, so internal moves net to 0, §5.4), `populare` "Populare" (`placed.F|M`), `vanzare` "Vânzare" (`sold.F|M`). Each record group rides with its chip (`cumPct` with `mortalitate`); Rezumat's `deaths.*` stays mortality + culls (Mortalitate + Sacrificare = Rezumat's Morți, goldens 20, 24). `notes`: "Mortalitate = doar morți reali. % cumulat = morți din sosire ÷ păsări sosite." (series view: "Mortalitate = doar morți reali. % cumulat = morți din populare ÷ păsări populate."), then "Sacrificările sunt separate de mortalitate." when the period has culls *(proposed)*.
  - `hrana`: g/pasăre efectiv · ghid ♀ · ♂, kg ♀ · ♂; farm group adds Livrări kg per feed type, lei (owner, manager only; never viewer, D64) and Stoc kg (end of day). Ids, keys and copy *(proposed, M6 Q3, Q16, Q18)*: `gPasare` "Hrană · g/pasăre" (`feed.g.F` "♀ efectiv", `feed.g.guide.F` "♀ ghid", the same for ♂; a day row's g is the register's, 1 000 × Σ kg ÷ Σ the birds the kg was rationed for, the Consum day rule of §5.7; week and totals = kg ÷ fed bird-days; the guide weighted by fed bird-days; `status["feed.g.F|M"]` against `tolerance.feed_pct`), `hranaKg` "Hrană · kg" (`feed.kg.F|M`, `null` + `missing` when the row had birds and no ration); on the farm view's own group set only (not on detail groups, the section or the series view): `livrari` "Livrări kg" (one leaf per feed type delivered in the period, `delivery.kg.{feedTypeId}`, label = the type's name, `sex` = its `for_sex`, omitted for ambele sexe; Σ kg of the row, 0 without a delivery), `lei` "Lei" (one leaf `delivery.lei`, owner and manager only: for the viewer the group, the leaf, its cells, reasons, note and Stat don't exist, D5/D200; Σ `total_lei` of the row's priced deliveries; `null` + `unpriced` ("fără preț") when every delivery of the row is unpriced; 0 without a delivery), `stoc` "Stoc kg" (one leaf per feed type with a movement up to the period's end, `stock.kg.{feedTypeId}`, kind `level`, the stock at the end of the row's last day, §5.8). Every group rides with the `hrana` chip. `notes`: "g/pasăre: zi = g din registru (media pe păsări a secțiunilor hrănite); săptămână și perioadă = kg ÷ zile-pasăre hrănite. Stoc la sfârșitul zilei, al săptămânii." (S4 board); for the owner and the manager, when the loaded days have unpriced deliveries, "Lei fără livrarea fără preț din 12.11 (9 000 kg)." (one) or "Lei fără cele 4 livrări fără preț (18 160 kg)." (several) *(proposed)*: a row mixing priced and unpriced deliveries shows the priced Σ; then the D163 line (§7.12) when a loaded row has one (farm and section views).
  - `greutate`: per sex medie g · ghid (SAPT − 1) · față de ghid % · CV % · uniformitate %; weeks without a weighing → one day row with `reasons: { "*": "no_weighing" }` ("fără cântărire în această săptămână"). Ids and keys *(proposed, M6 Q4)*: one group `cantarire` "Cântărire" (rides with the `cantarire` chip) with, ♀ then ♂, `weight.F` "♀ medie g" (kind `level`), `weight.guide.F` "♀ ghid", `weight.diffPct.F` "♀ față de ghid" (%), `weight.cv.F` "♀ CV %", `weight.unif.F` "♀ unif. %", the same for `.M`; without a guide (none, a past cycle without a flock count, the series view) the ghid and față de ghid leaves are left out. Values are bird-weighted over the row's weighings of that sex (Σ value × birds at the end of the weighing day ÷ Σ those birds; §5.10 for the weight, *(proposed)* for CV and uniformity); the guide is the weight at the end of SAPT − 1 (D157), `null` + `no_guide` without a guide row; `status["weight.diffPct.F|M"]` against `tolerance.weight_pct`; a sex not weighed in the row → its leaves `null` + `no_weighing`. A week lists only its weighing days as day rows; a week without one has **one** day row dated the week's last day with `cells: {}` and `reasons: { "*": "no_weighing" }`, and its week cells are `null` + `no_weighing`. The totals are `–` (`null`, no reason, §5.14), although the S4 board shows the weighed values in the foot. No notes.
  - `productie` (laying only): găini (start) · ouă · % ouat · ghid · față de ghid (pct) · stare · % Cat. 1 · % Cat. 2 · % Cat. 3 · incubabile n · % · jos n · % · masă ou g (D183, D186). Ids and keys *(proposed, M6 Q5)*: `gaini` "Găini" (`hens`, kind `level`: ♀ at the start of the row's first day; always shown, as vii), `ouat` "Ouat" (`egg.total` "ouă", `egg.layPct` "% ouat" (Σ eggs ÷ Σ hen-days), `egg.guide` "ghid" (weighted by hen-days), `egg.diffPts` "față de ghid" (points), `egg.state` "stare" (kind `status`: no cell, its lamp is `status["egg.layPct"]` against `tolerance.lay_pts`), `egg.cat1Pct` "% Cat. 1", `egg.cat2Pct`, `egg.cat3Pct` (category ÷ eggs)), `incubabile` "Incubabile" (`egg.inc` "ouă", `egg.incPct` "%"), `jos` "Jos" (`egg.jos` "ouă", `egg.josPct` "%"), `masaOu` "Masă ou g" (`egg.weightG`, egg-weighted, D176); the egg groups ride with the `oua` chip; without a guide ghid, față de ghid and stare are left out. A past cycle without a flock count: `hens` and `egg.layPct` `null` + `no_flock_count`. `notes` (with a guide only): "% ouat: zi = ouă ÷ găini la început de zi; săptămână și perioadă = ouă ÷ zile-găină. Găini = la început de zi (săptămâna: la începutul ei). Stare: ±3 pct față de ghid. % Cat. 1–3 = ouăle categoriei ÷ ouă." (S4 board; the 3 is `tolerance.lay_pts`).
  - `detail=halls|sections` adds one group per hall/compartment after "Total fermă" (scope = the section id); Producție with `sections` repeats the hall figures with `reasons: "hall_eggs"` ("ouăle se numără pe hală"). Rules *(proposed, M6 D7, Q6)*: farm view, every tab but Rezumat. `halls` = one group set per egg unit (a hall, or a section without parent and children), `sections` = one per leaf section, in tree order; a hall or section is shown when it held birds on some day of the shown cycle up to the period's end (or has a record there, for a past cycle without a flock count), retired ones included. Each set repeats the tab's groups with ids `{groupId}@{code}` and leaf ids `{leaf}@{code}`, `label` = the code ("H5", "H5.1"), `scope` = the section id, and `emptySince` = the day the scope emptied (§5.3) when it is empty at the end of the loaded days. After that day: level cells (alive, % cumulat, găini) are `null` with `reasons["alive.F@H7"] = "empty_since:2026-11-14"`; a day or week entirely after it has no cells of that set and `reasons["*@H7"] = "empty_since:2026-11-14"`; the counts of a week that started before the day keep their sums. Hrană detail sets hold `gPasare` and `hranaKg` only (Livrări, lei and Stoc are farm figures). A compartment's Producție set (and Rezumat's `ouat` on a compartment's section view) shows its hall's figures, găini included, with `reasons["*@H5.1"] = "hall_eggs"`.
  - `series` view: one "Total serie" group + a text column `farm` per day ("Telița", "Hîrbovăț", both in transfer weeks SAPT 20–21; each bird counted once: in Telița until its batch arrives), every group of the series' types (Eroare sexare and Populare included, D45). Rules *(proposed, M6 Q7)*: tabs `pasari` (default), `hrana`, `greutate`, `productie`; `period`, `cycleId` and `detail` → `400 out_of_range` (S3 has no FilterBar, D63), `types` allowed. The scope is the caller's farms with a cycle of the series (`seriesId` with none of them → `404`), each counted only inside its cycle of the series; the period is the whole series (`period.kind` `cycle`, `period.label` = the series name, "Seria 2026"; weeks are the series' SAPT, SAPT 1–59) and the start note "Începutul seriei · SAPT 1". No guide leaves, statuses or `noGuide` (the guide compares per farm, S3); no `transfer` group (moves between the series' farms net to 0); `farm` is also on week rows and `totals` (`WeekRow.farm`, `Totals.farm`): the farms whose cycle meets the row's days, in track order, joined with " · ". The § 5.5 base is what entered the series' farms from outside them (placements), so % cumulat is "din populare". A series whose every cycle has no flock count is the past-cycle variant (Seria 2025: "… · SAPT 62–65 · 4 din 43").
  - `section` view (S5) *(proposed, M6 Q5, Q19)*: `sectionId` (a hall, a compartment or a section without parent and children; a retired one is served), every tab, no `detail`; access on the section's farm (403 `FARM_FORBIDDEN` outside the caller's farms, an unknown section is 404 for the owner, 403 `FARM_FORBIDDEN` for anyone else). `scope.label` = the code, `scope.farmId` and `scope.sectionId` set. A hall sums its compartments; a compartment's egg groups are its hall's with `reasons["*"] = "hall_eggs"` and the note "ouăle se numără pe hală (H5)"; a section without parent is its own egg unit. Transfers, the § 5.5 base and `empty_since` are the scope's own (§5.4: in from outside the scope). `chips` are the record types with a live row in the period **on the scope's own sections** (D45 per scope, Q19).
  - `report-production` (S14): per week the farm week row → its 7 farm day rows → the hall **week** rows (`halls[]` inside the week, no hall days); columns găini · ouă · Ouat (efectiv · ghid · față de ghid · stare) · % Cat. 1–3 · incubabile (n · %) · masă ou · mortalitate ♀ · ♂ · vândute ♀ (weeks with sales) · hrană g/găină (efectiv · ghid).
  - `report-feed` (S11 Consum): farm week row (kg ♀ · ♂, g vs guide) → 7 farm day rows → section week rows. *(proposed, M3 Q2, D11)* Params: `view, farmId, cycleId, period, grain, before, count, sapt, fromSapt`; `tab` is ignored, `detail` and `types` → 400 `out_of_range`. Groups: "Hrană · kg" (`feed.kg.F`, `feed.kg.M`) and "Hrană · g/pasăre" (`feed.g.F` "♀ efectiv", `feed.g.guide.F` "♀ ghid", `feed.g.diffPct.F` "♀ față de ghid", the same for ♂, then `feed.state` "stare", kind `status`, which has no cell); without a guide the ghid and față de ghid leaves are left out. `status["feed.g.F" | "feed.g.M"]` is `abatere` when |diff| > `tolerance.feed_pct`. Each week row carries its section week rows in `sections[]` (tree order, `code` = the section code); a hall emptied in the cycle whose sections have nothing that week is one row `{ "code": "H7", "label": "goală din 14.11.2026 · H7.1, H7.2", "cells": {}, "reasons": { "*": "empty_since:2026-11-14" } }`. Week, day and section rows and `totals` carry `missing: { "rows": 2, "days": ["2026-11-13"], "keys": [ { "code": "H7.1", "sex": "F", "date": "2026-11-13" }, … ] }` (omitted when none) for the section × sex × day rows with `has_birds` (§5.11) and no live allocation, on **every** day of the period (today's only from `missing.from_hour`); the client's "stare" shows "lipsă" when `missing` is present, else `abatere` when any status is, else "în normă". "Toate fermele" is composed by the client, one call per farm. `notes` = the §7.12 foot note, plus the D163 line (§7.12) when the loaded days have one.
- **`cells` keys** are `"{leaf}"` for the scope group and `"{leaf}@{sectionCode}"` for detail groups (`"alive.F@H5"`). `null` = `–`; its reason in `reasons[key]`: `missing` ("lipsă"), `empty_since:2026-11-14` ("goală din 14.11"), `no_guide` ("fără date în ghid"), `no_weighing`, `not_in_register` ("– fără hrană în registru"), `hall_eggs`, `no_flock_count` (past cycle without counts), `emptying` ("– golire, nu mortalitate": a past cycle's emptying removals, never mortality) *(proposed)*, `unpriced` ("fără preț", Hrană lei, owner and manager only) *(proposed, M6 Q3)*. `reasons["*"]` (`"*@H7"` for a detail set) applies to every cell of the row (`no_weighing`, `empty_since:…`, `hall_eggs`). `status[key]` ∈ `in_norma|abatere` for guide comparisons.
- **Phone** sends a single `types` chip; the server still returns `vii` (and for Producție `găini`).
- **States**: no data in the period → `weeks: []`, `chips: []`, `empty: { "next": "Alege ciclul curent" }`; no guide → guide leaves omitted and `noGuide: true` (header Tag "fără ghid"); partial guide → null + `no_guide`.
- **Performance**: one SQL pass per page (deltas grouped by day for the page's weeks + one running-count seed at the page start), §11.6. *(proposed, M6 D2, D3)* The pass is leaf-first: one row per leaf section × day (counts, transfers split by edge, feed, weighings, legacy mortality) and per egg unit × day, seeded with the running count and the cycle cumulants (deaths, entries from outside) at the page start, then rolled up per shown scope (the view's, one per detail set). Each tab adds only what the leaf rows can't hold, through optional hooks of its strategy: a page reader (Hrană farm view: deliveries per day and type, and the stock series, two statements) and a day picker (Greutate: a week lists its weighing days only).

Go types (package `periodtable`; the query string is parsed by hand into `TableQuery`, unknown params → 400):
```go
type TableQuery struct {
	View      string     // farm | section | series | report-production | report-feed
	FarmID    *uuid.UUID // farmId
	SectionID *uuid.UUID // sectionId
	SeriesID  *uuid.UUID // seriesId
	CycleID   *uuid.UUID // cycleId (nil = open cycle, else the latest)
	Tab       string     // rezumat | pasari | hrana | greutate | productie ("" = per-view default)
	Period    Period     // parsed from "cycle" | "weeks:4" | "interval:2026-11-01,2026-11-15"
	Detail    string     // farm | halls | sections
	Types     []string   // chips; nil = every type of the period
	Grain     string     // day | week
	Before    *int       // oldest SAPT already loaded (exclusive)
	Count     int        // weeks per page, default 4
	Sapt      *int       // one week only
	FromSapt  *int       // load every week from here up to the newest not yet loaded
}
type Period struct {
	Kind     string    // cycle | weeks | interval
	Weeks    int       // weeks:n
	From, To timex.Day // interval
}

type TableResponse struct {
	Scope   Scope           `json:"scope"`
	Period  PeriodInfo      `json:"period"`
	Chips   []string        `json:"chips"`
	Groups  []Group         `json:"groups"`
	Weeks   []WeekRow       `json:"weeks"`
	Loaded  *Loaded         `json:"loaded,omitzero"` // absent when weeks is empty
	More    *More           `json:"more"`            // null at the first week of the period
	Start   *StartNote      `json:"start"`           // null until the first week is loaded
	Totals  *Totals         `json:"totals,omitzero"`
	Notes   []string        `json:"notes"`
	Empty   *EmptyState     `json:"empty,omitzero"` // { "next": "Alege ciclul curent" }
	NoGuide bool            `json:"noGuide,omitzero"`
	AsOf    timex.LocalTime `json:"asOf"`
}
type Scope struct {
	View      string     `json:"view"`
	FarmID    *uuid.UUID `json:"farmId,omitzero"`
	SectionID *uuid.UUID `json:"sectionId,omitzero"`
	CycleID   *uuid.UUID `json:"cycleId,omitzero"`
	SeriesID  *uuid.UUID `json:"seriesId,omitzero"`
	Label     string     `json:"label"`
}
type PeriodInfo struct {
	Kind       string    `json:"kind"`
	Label      string    `json:"label"`
	SaptFrom   int       `json:"saptFrom"`
	SaptTo     int       `json:"saptTo"`
	From       timex.Day `json:"from"`
	To         timex.Day `json:"to"`
	WeeksTotal int       `json:"weeksTotal"`
}
type Group struct {
	ID         string     `json:"id"`
	Record     string     `json:"record"`
	Label      string     `json:"label"`
	Scope      string     `json:"scope"` // "farm" or a section id for detail groups
	Leaves     []Leaf     `json:"leaves"`
	EmptySince *timex.Day `json:"emptySince,omitzero"` // detail set emptied (§5.3, M6 D7, proposed)
}
type Leaf struct {
	ID    string `json:"id"` // "alive.F", "egg.layPct", …
	Label string `json:"label,omitzero"`
	Kind  string `json:"kind,omitzero"` // count | level | rate | guide | status | text
	Sex   string `json:"sex,omitzero"`  // "F" | "M": a Hrană per-type leaf's for_sex (M6 Q3, proposed)
}
type Cells map[string]*num.Num // nil value = "–"; its reason is in Reasons[key]

type WeekRow struct {
	Code      string            `json:"code,omitzero"` // report-feed section rows: the section's (or emptied hall's) code
	Farm      string            `json:"farm,omitzero"` // series view text column (M6 Q7, proposed)
	Sapt      int               `json:"sapt"`
	From      timex.Day         `json:"from"`
	To        timex.Day         `json:"to"`
	DaysInRow int               `json:"daysInRow"`
	Partial   bool              `json:"partial,omitzero"`
	Label     string            `json:"label"`
	Cells     Cells             `json:"cells"`
	Status    map[string]string `json:"status,omitzero"`  // key → in_norma | abatere
	Reasons   map[string]string `json:"reasons,omitzero"` // key → missing | empty_since:2026-11-14 | no_guide | …
	Missing   *Missing          `json:"missing,omitzero"`  // report-feed: rations not entered (also on DayRow, Totals)
	Days      []DayRow          `json:"days,omitzero"`     // grain=day
	Sections  []WeekRow         `json:"sections,omitzero"` // report-feed: section week rows
	Halls     []WeekRow         `json:"halls,omitzero"`    // report-production: hall week rows
}
type Missing struct { // report-feed (M3 Q2, proposed)
	Rows int          `json:"rows"` // len(Keys)
	Days []timex.Day  `json:"days"` // oldest first, once each
	Keys []MissingKey `json:"keys"` // { code, sex, date }: by day, then tree order, ♀ before ♂
}
type DayRow struct {
	Date    timex.Day         `json:"date"`
	AgeDays int               `json:"ageDays"`
	Sapt    int               `json:"sapt"`
	Weekday string            `json:"weekday"`       // Lu Ma Mi Jo Vi Sâ Du
	Farm    string            `json:"farm,omitzero"` // series view text column
	Cells   Cells             `json:"cells"`
	Status  map[string]string `json:"status,omitzero"`
	Reasons map[string]string `json:"reasons,omitzero"`
}
type Loaded struct{ SaptFrom, SaptTo, Weeks int } // tags: saptFrom, saptTo, weeks
type More struct {
	Before, Remaining int
	Label             string
}                                     // tags: before, remaining, label
type StartNote struct{ Label string } // tag: label
type Totals struct {
	Label string
	Farm  string // series view text column (M6 Q7, proposed)
	Cells Cells
} // tags: label, farm (omitzero), cells (+ status/reasons like WeekRow)
```
(`Loaded`, `More`, `StartNote`, `Totals` are written on one line here; in code every field carries its camelCase tag like the others.) Cells hold full-precision `num.Num` values: counts are integral decimals (`12561`), rates keep ≤ 4 decimals (the example above shows 2 for brevity).

### 7.4b Tab charts and Stats (D154 "charts after the table", D191 Stats follow the period)
`GET /api/charts?<view, ids, cycleId, tab, period, detail>` — same scope params as `/api/table`, whole period (not paged) →
| Tab | `charts[]` (series per point: `{ sapt | date, value, guide? }`) | `stats[]` (follow the period; cycle by default) |
|---|---|---|
| rezumat | see §7.6 (readout + guide chart) | §7.6 stats |
| pasari | alive ♀ · ♂ per day; deaths per week ♀ · ♂; cumulative mortality % per week vs guide ♀ | "Morți · ciclu" ♀ · ♂, mortality cum. % vs guide, culls by reason, sexing errors, sold ♀ · ♂, transfers |
| hrana | g/pasăre per week ♀ · ♂ vs guide (±10 % band); kg/zi ♀ · ♂ per day (two lines, caption lamp vs guide g × birds, D58); stock per feed type per day + days left (farm) | "Consum · ciclu" kg ♀ · ♂, "Livrări · ciclu" kg (lei: owner, manager), g vs guide like-for-like (D46), days left |
| greutate | weight per weighing ♀ · ♂ vs guide SAPT − 1 (±5 % band); CV %, uniformitate % | "Cântăriri · ciclu" count, latest weight vs guide, CV, uniformity |
| productie | lay % per week vs guide (±3 pts band); egg weight per week; % incubabile per week | eggs in the period, lay % (hen-days), vs guide, peak (SAPT 30 90,3 %), egg weight (egg-weighted), % incub., % Cat. 1–3 |
Each chart also returns `table` rows for the screen-reader data table and `noGuide`/`partialGuide` flags (guide lines dropped or `null` points).

Response *(proposed, M6 D8, Q8, Q9)* (`GET /api/charts?view=farm&farmId=hirbovat&tab=pasari`, 18.11.2026, abridged):
```json
{ "scope": { "view": "farm", "farmId": "…", "cycleId": "…", "label": "Total fermă" },
  "period": { "kind": "cycle", "label": "Ciclul curent", "saptFrom": 20, "saptTo": 59, "from": "2026-02-22", "to": "2026-11-18", "weeksTotal": 40 },
  "noGuide": false, "asOf": "2026-11-18T13:16:04+02:00",
  "charts": [
    { "id": "alive", "axis": "date", "unit": "count", "band": null, "noGuide": false, "partialGuide": false,
      "series": [ { "id": "F", "points": [ { "date": "2026-02-22", "value": 0 }, "…", { "date": "2026-11-18", "value": 12561 } ] }, { "id": "M", "points": [ "…" ] } ],
      "table": [ { "sapt": 20, "cells": { "F": 0, "M": 3024 } }, { "sapt": 21, "cells": { "F": 26877, "M": 2961 } }, "…" ] },
    { "id": "deaths", "axis": "sapt", "unit": "count", "band": null, "…": "…" },
    { "id": "cumMortality", "axis": "sapt", "unit": "pct", "band": null, "noGuide": false, "partialGuide": true,
      "series": [ { "id": "F", "points": [ { "sapt": 20, "value": null, "guide": null }, "…", { "sapt": 59, "value": 5.6579, "guide": 7.25 } ] },
                  { "id": "M", "points": [ "…", { "sapt": 59, "value": 34.6561 } ] } ],
      "table": [ "…", { "sapt": 59, "cells": { "F": 5.6579, "F.guide": 7.25, "M": 34.6561 } } ] } ],
  "stats": [ { "id": "deaths", "F": 1521, "M": 1048 },
             { "id": "cumMortality", "F": 5.6579, "M": 34.6561, "guideF": 7.25, "status": "in_norma", "note": "(ghid din intrarea în ouat)", "deaths": { "F": 1521, "M": 1048 } },
             { "id": "culls", "F": 4, "M": 3, "byReason": [ { "reason": "boala", "F": 2, "M": 2 }, { "reason": "schiopatare", "F": 1, "M": 1 }, { "reason": "altul", "F": 1, "M": 0 } ] },
             { "id": "sexingErrors", "F": 0, "M": 0 }, { "id": "sold", "F": 12801, "M": 1182 },
             { "id": "transfers", "in": { "F": 26883, "M": 3024 }, "out": { "F": 0, "M": 0 } } ] }
```
Rules *(proposed, M6 D8, Q8, Q9)*:
- Parameters: `view` (`farm` · `section` · `series`), its id, `cycleId`, `tab`, `period`, `detail`, read and checked as `/api/table` reads them (series view: no `period`, `cycleId`, `detail`). `detail` is accepted and ignored: every chart draws the scope total. `tab` is required on the farm and section views (series: `pasari` by default); `tab=rezumat` → `400 out_of_range` (its chart is the §7.6 readout); `view=report-feed` → `400 out_of_range`. The paging parameters (`before`, `count`, `sapt`, `fromSapt`), `grain` and `types` → `400 unknown_field`: the charts cover the whole period. Access and errors as `/api/table` (vet 403 `FORBIDDEN`, another farm 403 `FARM_FORBIDDEN`, …); one read snapshot; ≤ 400 ms (§11.6, the summary's budget).
- `charts[]`: `{ id, axis: "sapt" | "date", unit: "count" | "pct" | "g" | "kg", band: { kind: "pct" | "pts", value } | null, series: [ { id: "F" | "M" | <feedTypeId>, label?, sex?, points: [ { sapt | date, value, guide? } ] } ], status?, noGuide, partialGuide, table: [ { sapt | date, farm?, cells: { "F": …, "M": …, "F.guide": … }, reasons? } ] }`. `value` and `guide` are full-precision numbers or `null`; `guide` is absent on a series without a guide line and `null` where the guide has no figure (`reasons["F.guide"] = "no_guide"` in the table). `band` = the tolerance around the guide line from `app_setting` (feed ±`tolerance.feed_pct` %, weight ±`tolerance.weight_pct` %, lay ±`tolerance.lay_pts` pts), `null` without a guide line. `noGuide`: the cycle has no guide (guide lines dropped); `partialGuide`: the guide line has `null` points. `table` = the screen-reader table, one row per x value (the alive chart: one row per SAPT, at the week's end); the series view adds the `farm` column (§7.4). The series view never draws a guide line (Q7), nor does a past cycle without a flock count. Lists are never `null`.
- Chart ids per tab (points per SAPT unless said): `pasari` — `alive` (♀ · ♂ at the end of each day, axis date), `deaths` (mortality + culls per week, §5.5; a past cycle without a flock count: the register's mortality, a week with only emptying rows `null` + `emptying`, and no other chart), `cumMortality` (§5.5 at each week's end, ♀ vs the guide's `mortality_cum_pct`, ♂ without guide; `null` while the base is 0: Hîrbovăț SAPT 20 ♀). `hrana` — `feedG` (g/pasăre per week ♀ · ♂ = kg ÷ fed bird-days vs the guide's `feed_g` weighted by fed bird-days, band feed %), `feedKg` (kg per day ♀ · ♂, axis date, no guide line; `status` = the D58 caption lamp: Σ kg vs Σ guide g × birds at the start of the fed days, the worse sex), `stock` (farm view only: one series per feed type with a movement, `id` = the type id, `label` = its name, `sex` = its `for_sex`, the stock at the end of each day, axis date, unit kg). `greutate` — `weight` (per weighing day, axis date: ♀ · ♂ bird-weighted mean vs the guide's weight at the end of SAPT − 1, band weight %), `cv`, `uniformity` (per weighing day, no guide line); a sex has a point on the days it was weighed, the table one row per weighing day (a sex not weighed `null` + `no_weighing`). `productie` — `lay` (% ouat by hen-days vs the guide weighted by hen-days, band lay pts; series id `F`; none for a past cycle without a flock count), `eggWeight` (egg-weighted mean vs the guide's `egg_weight_g`), `incPct` (% incubabile, no guide line). A compartment's Producție charts are its hall's.
- `stats[]` follow the period (cycle by default, D191), one object per id, in this order. `pasari`: `deaths {F, M}` (mortality + culls; a past cycle without a flock count: the register's mortality), `cumMortality` (the §7.6 shape at the period's last day; the series view: since the series' start, no guide), `culls {F, M, byReason: [{reason, F, M}]}` (reasons with a cull, in the order boala · schiopatare · altul), `sexingErrors {F, M}` (signed), `sold {F, M}`, `transfers {in {F, M}, out {F, M}}` (across the scope's edge). A past cycle without a flock count has `null` per sex for every bird-event figure (M3 Q10). `hrana`: `consumption {kg {F, M}, g {F, M}, guide {F, M}, diffPct {F, M}, status?, reason?, days}` — kg of the period; like for like (D46) g = Σ the day register g over the sex's fed days (kg > 0 and birds at the start) and guide = Σ the guide's `feed_g` over the **same** days, diffPct and status against `tolerance.feed_pct` (the worse sex); `days` = the days with feed (Telița 143); a fed day the guide lacks → that sex's guide `null` + `reason: "no_guide"`; then, farm view only, `deliveries {byType: [{feedTypeId, type, sex?, kg}], kg, lei?, note?}` (the types delivered, by name; `lei` = Σ the priced deliveries and `note` = the Hrană lei note, owner and manager only, absent for the viewer, D200); then, when the cycle is open and the period ends today, `feedToday` (the §7.6 shape) and, farm view only, `feedDaysLeft` (the §7.6 shape). `greutate`: `weighings {days, latest: {date, sapt, F, M, guideF, guideM, diffPctF, diffPctM, status?, reason?} | null, cv {F, M}, unif {F, M}, sample {F, M}, sampleShare {F, M}, reason?}` — the weighing days of the period and the latest of them (bird-weighted per sex vs SAPT − 1; `reason: "no_guide"` when a weighed sex has no guide figure), with its CV, uniformity, sample and the sample's share of the weighed sections' birds at the end of that day (%); without a weighing `latest: null` and `reason: "no_weighing"`. `productie`: `eggs {total, days}` (days with an egg entry), `lay {pct, guide, diffPts, status?, reason?}` (hen-days; `no_flock_count` for a past cycle without a flock count, `no_guide`), `peak {sapt, pct}` (the week with the highest lay %, the first on a tie: SAPT 30 90,3 %, golden 23), `eggWeight {g, sapt}` (the latest week with an egg weight, egg-weighted), `incPct {pct, eggs}` (% incubabile and their count), `catPct {cat1, cat2, cat3}`. Figures are full precision, `null` without a base.
- Reads: the table's over the whole period (the view's reads, the leaf day query once, the guide and thresholds when the cycle has a guide, `calc.EmptySince` for a scope emptied before the period), plus Păsări's culls by reason (one statement) and Hrană's deliveries and stock (farm view; with today, the settings, the stock days and the sections' `empty_since`).

### 7.5 Event log · Jurnal (S4 Păsări, Rezumat latest records; D81, D82, D168, D178)
`GET /api/farms/:id/journal?sectionId=&types=&cursor=&limit=15` (+ `cycleId` *(proposed, M6 Q10)*)
- Page 1 = the last 7 days; `nextCursor` = "Mai vechi". Rows = one per **entry** (one save), newest first: `{ entryId, kind, at, date, sapt, author, summary: "Mortalitate · 4 secțiuni", figures: { F: -5, M: 0 }, sections: ["H5.1","H5.2","H6.1","H6.2"], corrected: { by: "Ion Rusu", at: "2026-11-18T10:12:00+02:00" } | null, actions: { edit: false, correct: true, delete: true } }`.
- Sale rows list their sections (`"Vânzare · H6.1, H6.2 · ♀ 1 831 · ♂ 289"`; *(proposed, M6 Q10)*: `summary` is `"Vânzare · H6.1, H6.2"` and the counts come in `figures`, ♀ −1 831 · ♂ −289, for the client to write); cycle rows (open/close) carry `cycleMark: "start" | "end"` and no actions.
- `actions` is computed for the caller (§3.2): vet → none on others' rows (D71), `locked: true` ("blocat") on own past rows; viewer → none; owner → correct + delete on every row incl. today's vet entries (D81).

Response and rules *(proposed, M6 D9, Q10, Q11)*:
```json
{ "rows": [
    { "entryId": "…", "kind": "sale", "at": "2026-11-18T13:16:00+02:00", "date": "2026-11-18", "sapt": 59, "author": "Ion Rusu", "source": "manual",
      "summary": "Vânzare · H6.1, H6.2", "figures": { "F": -1831, "M": -289 }, "sections": ["H6.1", "H6.2"], "corrected": null,
      "actions": { "edit": false, "correct": true, "delete": true } },
    { "entryId": "…", "kind": "feed_daily", "…": "…", "summary": "Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg", "figures": { "kg": 2457.9 } },
    { "entryId": "…", "kind": "daily", "at": "2026-11-18T08:27:00+02:00", "…": "…", "summary": "Ouă · H5, H6 · 5 914 ouă", "figures": { "eggs": 5914 }, "sections": ["H5", "H6"] },
    { "entryId": "…", "kind": "daily", "date": "2026-11-17", "summary": "Mortalitate · 4 secțiuni", "figures": { "F": -7, "M": 0 },
      "corrected": { "by": "Ion Rusu", "at": "2026-11-18T10:12:00+02:00" }, "…": "…" },
    "…15 rows…" ],
  "nextCursor": "MjAyNi0xMS0xNHwxNzk…", "asOf": "2026-11-18T13:16:04+02:00" }
```
- Parameters: `sectionId` (a section of the farm, else `404`), `types` (comma list of §7.4 chips, else `400 out_of_range`), `cursor` (opaque: base64url of the row's date, sort instant and id; malformed → `400 bad_type`), `limit` (1–50, default 15, else `400`), `cycleId` (a cycle of the farm, else `404`); an unknown or repeated parameter → `400 VALIDATION`. Access as the farm page (vet `403 FORBIDDEN`, another farm `403 FARM_FORBIDDEN`, an owner's unknown farm `404`). One read snapshot.
- Paging: page 1 = the rows dated in the 7 days ending today (with `cycleId`: ending on that cycle's last day, today while open), newest first, at most `limit`; `nextCursor` is set when any older row exists (`null` otherwise; an empty first page with older rows still gets one). Later pages = the next `limit` rows after the cursor, without a day window. Order: `date` desc, then the entry's `created_at` desc, then `id` desc (a cycle start mark sorts as the oldest row of its day, an end mark as the newest). With `cycleId` every row is dated inside that cycle.
- Rows: every live entry with a live child row on this farm (a transfer between farms shows on both, each with its own side), never the `migration` entry of the imported history; plus the farm's cycle marks, `{ cycleId, kind: "cycle", cycleMark: "start" | "end", date (the cycle's start / end), summary: "Ciclu început · Seria 2026" | "Ciclu încheiat · Seria 2026", at: null, author: null, corrected: null, sections: [], figures: {} }` with no `actions`, shown whatever the `types` and not under a `sectionId`. `at` = the entry's creation instant, `null` for an imported entry (its instant is the import's) and for cycle rows; `author` `null` with `source: "migration"` for imported entries; `sapt` = the SAPT of the row's day in the farm's cycle holding it (`null` outside a cycle).
- `summary` (names, D178; quoted in §6.2 for Zilnic): Zilnic "Mortalitate · {n secțiuni}" when the save has a mortality value, else "Sacrificare · H5.2" (culls), else "Eroare sexare · H6.2", then " · Ouă · H5, H6 · 5 914 ouă" for its eggs ("Mortalitate · 4 secțiuni · Ouă · H5, H6 · 5 914 ouă"); Hrană zilnică "Hrană zilnică · 8 din 8 rânduri · 2 457,9 kg" (§7.8); Vânzare "Vânzare · H6.1, H6.2"; Transfer within the farm "Transfer · H7.2 → H7.1", between farms "Transfer · Telița → Hîrbovăț · 4 secțiuni"; Populare "Populare · 6 secțiuni"; Cântărire "Cântărire · H5.1"; Livrare "Livrare · 9 000 kg Breeder 2" (kg only, never a price) *(proposed, except the S4-board names "Mortalitate · 4 secțiuni", "Ouă · H5, H6 · 5 914 ouă", "Vânzare · H6.1, H6.2")*. Section codes come in tree order.
- `figures {F?, M?, eggs?, kg?, weight? {F?, M?}}`: F and M = the signed Σ qty of the save's bird rows per sex on this farm (present for a sex with a row); eggs = Σ its egg rows; kg = the feed save's kg (rationed rule) or the delivery's; weight = the weighing's mean per sex.
- `types`: a row matches when it has a child row of one of those chips (`hrana` also matches deliveries). `sectionId`: rows with a child row on that section or, for a hall, on its compartments (a hall's own rows are its eggs).
- `corrected` follows the entry read's rule (M5 COR-1, §7.8): the entry's latest correction, an `update` audit row not by the author in the creation-day window and not undone, with its user and instant; `null` without one. That is the Jurnal's only `audit_log` read: it never returns an audit row, and no row carries a price for any role (settles the M9 carry-forward "hide price audit rows from vet/viewer" for the farm Jurnal). `actions` come from `entries.Actions` (§3.2, the entry read's). *(proposed, M9)* A row whose entry has no adapter on the entry routes (an imported migration entry, a multi-pair or sex-changing transfer: on the seed Hîrbovăț 5 of 34 rows, Telița 6 of 23) has all four actions `false`, so the client never offers a button that would answer 404.

### 7.6 Rezumat summary (S4 b–f, S5)
`GET /api/farms/:id/summary?cycleId=&period=` (sections: `/api/sections/:id/summary`) →
```json
{ "readout": { "kind": "lay", "label": "SAPT 59 · efectiv 40,4% · ghid 57,6% · −17,2 pct", "value": 40.40, "guide": 57.6, "status": "abatere",
               "series": [ { "sapt": 20, "value": null, "guide": null }, "…", { "sapt": 59, "value": 40.40, "guide": 57.6 } ] },
  "stats": [ { "id": "alive", "F": 12561, "M": 794 },
             { "id": "cumMortality", "F": 5.66, "M": 34.66, "guideF": 7.25, "status": "in_norma", "note": "(ghid din intrarea în ouat)", "deaths": { "F": 1521, "M": 1048 } },
             { "id": "weight", "F": 3960, "M": 4870, "guide": null, "reason": "no_guide", "at": "2026-11-10", "section": "H5.1" },
             { "id": "feedToday", "F": 160, "M": 142.8, "guideF": 157, "guideM": 156, "status": "in_norma", "note": "H7 goală din 14.11" },
             { "id": "feedDaysLeft", "items": [ { "type": "Breeder 2", "forSex": "F", "days": 13.2, "runOut": "2026-12-01", "kg": 31664.9, "lamp": "in_norma" },
                                                { "type": "Cocoși", "forSex": "M", "days": 10.4, "runOut": "2026-11-28", "kg": 1781.0, "lamp": "in_norma" } ] },
             { "id": "layToday", "value": 41.08, "guide": 57.6, "diffPts": -16.52, "status": "abatere", "eggs": 5914, "halls": 2 } ],
  "tiles": [ { "hall": "H5", "sections": [ { "code": "H5.1", "alive": { "F": 4263, "M": 342 }, "deathsWeek": { "F": 1, "M": 0 }, "gToday": { "F": 160, "M": 144 }, "layHall": 45.30, "lamps": ["abatere"] } ] },
             { "hall": "H7", "emptySince": "2026-11-14", "label": "goală din 14.11.2026 · H7.1, H7.2" } ],
  "alerts": [ "…§5.12 items for this farm…" ],
  "latest": [ "…15 journal rows…" ] }
```
(The weight stat on Hîrbovăț uses the two *illustrative* 10.11.2026 weighings; the real workbook has none.)

Rules (M2 D4, D6, Q3, Q5):
- Access as the farm page (§7.3 rules); `period` takes the §7.4 values, a future interval end → `400 VALIDATION` on `period` "Până la {to} e în viitor. Alege o dată până la {today}.". Cycle: `cycleId`, else the open one, else the latest. Everything is taken on the period's last day (today for the open cycle); the counts that build up (arrivals, deaths, sales, the latest weighing) run from the cycle start. A farm without a cycle, or a period with no day in the cycle: `{ "readout": null, "stats": [], "tiles": [], "alerts": [], "latest": [] }`.
- `readout`: laying = the latest week of the `WeekSeries` with a lay %; growth (`"kind": "weight"`) = the latest ♀ weighing vs the guide of SAPT − 1, its `series` `[]` until the Greutate charts (M6); `null` when there is nothing to show. *(M6 Q13, proposed)* The growth `series` is one point per weighing day of the period, `{ "sapt": 21, "date": "2026-02-24", "value": 2530.72, "guide": 2370 }`: the scope's ♀ weight bird-weighted over that day's weighings (birds at the end of the day, §5.10 farm rule) vs the guide of SAPT − 1; the readout's value and label are its last point (Telița "SAPT 21 · efectiv 2 531 g · ghid 2 370 g · +6,8%", the S3 panel), `null` for a period without a ♀ weighing day. The `weight` stat is unchanged (the latest weighing of the first section in hall order: Telița H1 2 553 g). `status` is present only when there is a guide value.
- A missing guide figure is `null` with `"reason": "no_guide"` (a cycle without a guide too; the page's guide tag tells them apart); `status` is omitted when nothing was compared. `feedToday.status` is `abatere` when either sex is off by more than `tolerance.feed_pct`. A missing weighing: `weight` values `null`, `"reason": "no_weighing"`.
- `alive` adds *(proposed, M2 Q5)* `"arrivals": { "F": 26883, "M": 3024 }` (the §5.5 base, "la sosire") and `"sold": { "F": 12801, "M": 1182 }` (sales since the cycle start, "vânzări").
- A past cycle without a flock count (Seria 2025, D52, D54): the period is resolved on the cycle as the PeriodTable counts it, from its first register day (SAPT 23–65, M2 Q7), so a period before that day is the empty summary as the table's is empty; `alive` and `cumMortality` have `"F": null, "M": null` (no counts, no §5.5 base), like the page's `alive` (M2 D5); *(proposed, M3 Q10)* so do their `arrivals`, `sold` and `deaths` (`{ "F": null, "M": null }`, not 0).
- `weight`: when several sections weighed the shown sex on the same (latest) day, `at` and `section` are those of the first of them in hall order (hall, then compartment).
- `feedToday.note` names the halls emptied in the cycle ("H7 goală din 14.11", several joined with ", "). `layToday` (laying only): `halls` = the egg units with an egg entry that day. *(proposed, M8)* `alerts` = the §5.12 `Item`s of the shown farm for the caller's role (S4 "De verificat"; owner on the seed: the H5 and H6 lay items, the H7.1 and H7.2 Hrană lipsă items, the unpriced item; manager: no `missing`, no `unpriced`; viewer: no `unpriced`; `[]` when none or without an open cycle), the same set as Acasă (D181). `latest` came with M6 (M2 Q3). *(M6 Q10, proposed)* `latest` = the 15 newest Jurnal rows (§7.5 shape, `actions` for the caller) dated in the shown cycle up to the period's last day, without the 7-day window, cycle marks included (Seria 2025: "Ciclu încheiat · Seria 2025", "Ciclu început · Seria 2025"); `[]` without a cycle.
- Section summary `GET /api/sections/:id/summary?cycleId=&period=` *(proposed, M6 D10, Q12)*: the farm summary's pipeline on the section's scope (a hall sums its compartments), for a cycle of the section's farm, with the section page's access and errors and the period rules above. `readout` and `stats` are the scope's: `alive` with its §5.5 base (`arrivals` = what entered from outside the scope) and its `sold`, `cumMortality` over that base, the scope's latest `weight`, its `feedToday` and, laying, its `layToday`. A compartment's lay readout and `layToday` are its hall's and say so with `"hall": "H5"` (omitted otherwise). `tiles: []`, no `feedDaysLeft` (a farm figure), `alerts` *(proposed, M8, Q6)* = the §5.12 items of the scope (the lay item of its hall, the feed and missing items of its sections; H5 on the seed: its lay item), `latest` = the Jurnal rows touching the section (the Jurnal's `sectionId` rule). H5 on the seed: readout "SAPT 59 · efectiv 44,7% · ghid 57,6% · −12,9 pct", `alive` ♀ 8 544 · ♂ 665 over the base ♀ 9 000 · ♂ 996 (5,07 % · 33,23 %), `layToday` 45,3 % (−12,3, golden 14).
- *(proposed, M3 Q7, D10)* `feedDaysLeft`: present only when the shown cycle is the open one and the period ends today, between `feedToday` and `layToday` (past cycles, Seria 2025, Telița and a period ending before today have none). Items `{ type, forSex, days, runOut, kg, lamp, reason? }`, one per feed type of the farm's stock (§5.8), in type-name order (the client puts the lowest days first): `forSex` null = ambele sexe; `days` full precision, 0 below a stock of 0, null without consumption in the window (and then `runOut` null); `lamp` and `reason` as §5.8 (`reason` absent when `in_norma`).
- Tiles: per hall in tree order, its sections with birds at the start or end of the day; a laying farm's section adds `layHall` (the hall's lay % that day, `null` without an egg entry). A hall emptied in the cycle is one `{ hall, emptySince, label }` line; a hall without birds in this cycle is left out. Each section adds *(proposed, M2 Q5)* `"weight": { "F": 3960, "at": "2026-11-10", "guide": null, "reason": "no_guide" }` (its latest ♀ weighing in the cycle, guide of SAPT − 1), `null` when it has none ("– necântărit"). `lamps` *(proposed values)*: `"lipsa"` = a §5.11 gap of the section that day, only today from `missing.from_hour`; `"abatere"` = the hall's lay % below guide − `tolerance.lay_pts`, or a section × sex g more than `tolerance.feed_pct` off the guide.

### 7.7 Acasă (S2; D65, D86–D89, D169, D181)
`GET /api/home` → blocks by role:
| Role | Blocks (in order) |
|---|---|
| vet | `header` ("18.11.2026 · Hîrbovăț · SAPT 59"), `missing` (Lipsesc date rows, past days `locked: true`), `entryKeys` (Zilnic, Hrană zilnică, Cântărire), `today` (Introdus azi, §7.8) |
| manager | `header`, `alerts` (no missing/unpriced rows), `missing`, `feedDays` (per farm × type: kg, days, run-out, lamp), `entryKeys` (+ Transfer, Vânzare, Livrare hrană), `today` |
| owner | `track` (compact cycle track of the active series: lanes, blocks, SAPT readout, today line), `alerts` (incl. missing rows), `unpriced` ({ count: 4, kg: 18160, byType: [Breeder 2 11 000, Cocoși 7 160], from: "2026-02-17" }), `stock`, `farms` (FarmSummary per farm: type, guide, cycle SAPT span, alive, % lay, cumulative mortality vs guide) |
| viewer | `track`, `alerts` (incl. missing rows, read-only, no form links), `stock`, `farms` (no prices, no entry keys) |
Missing rows appear for today only from 12:00 (`app_setting missing.from_hour`). An empty farm: "Telița e goală din 28.02.2026; alertele apar cu ciclul nou."

*(proposed, M8)* **Shapes.** `GET /api/home` takes no query parameter: any is `400 VALIDATION` with the parameter's name as `issues[0].path`. Every body has `role` and `asOf`; the response is one of four typed bodies (the viewer's and the vet's have no field that can hold a price) or the no-farm body. Block keys in the §7.7 order:
```jsonc
// owner (viewer: the same without "unpriced"; "track" and "farms" over the viewer's farms)
{ "role": "owner", "header": "Seria 2026 · 18.11.2026 · 2 ferme",
  "track": { "series": { "id", "name" }, "saptToday": 59, "lanes": [ /* §7.3 Lane */ ], "today": "2026-11-18" },   // null without an active series
  "alerts": { "sub": "4 alerte · toate fermele · 18.11.2026", "items": [ /* §5.12 Item */ ] },
  "unpriced": { "count": 4, "kg": 18160, "from": "2026-02-17", "note": "Cea mai veche din 17.02.2026. Kg fără preț nu intră în cost.",
                "byType": [ { "farm": "Hîrbovăț", "type": "Breeder 2", "forSex": "F", "count": 2, "kg": 11000 }, … ] },
  "stock": [ /* §7.12 stock rows */ ], "farms": [ /* FarmCard */ ], "asOf": "…" }
// manager
{ "role": "manager", "header": "Seria 2026 · 18.11.2026 · Hîrbovăț SAPT 59",
  "alerts": { "sub", "items" }, "missing": { "sub": "fermele tale · azi de la 12:00 · ultimele 7 zile", "rows": [ /* MissingRow */ ] },
  "feedDays": [ /* §7.12 stock rows */ ], "entryKeys": [ /* EntryKey */ ], "today": [], "asOf": "…" }
// vet
{ "role": "vet", "header": "18.11.2026 · Hîrbovăț · SAPT 59", "missing": { "sub", "rows" }, "entryKeys": [ … ], "today": [], "asOf": "…" }
// a non-owner without a farm (D88)
{ "role": "vet", "header": "18.11.2026", "empty": { "label": "Nu ai acces la nicio fermă.", "hint": "Cere proprietarului să te adauge la ferma la care lucrezi." }, "asOf": "…" }
```
- **`header` per role**: owner "Seria 2026 · 18.11.2026 · 2 ferme" ("1 fermă"; without an active series "18.11.2026 · 2 ferme"); viewer as the owner's over their farms; manager "Seria 2026 · 18.11.2026 · Hîrbovăț SAPT 59" (the farms with an open cycle, joined with " · "); a manager of one empty farm "Telița · 18.11.2026"; vet "18.11.2026 · Hîrbovăț · SAPT 59" (a farm without an open cycle adds only its name; the board writes the farm first, the SPEC order wins, Q2). The client upper-cases where the board does.
- **Block objects**: `alerts` and `missing` carry `sub` and `items` / `rows` and, when the list is empty, `empty: { label, hint? }` next to `items: []` / `rows: []` ("nimic de verificat" with "Telița e goală din 28.02.2026; alertele apar cu ciclul nou."; "nimic lipsă" with "Telița e goală din 28.02.2026. Aici apar doar secțiunile cu păsări."). `alerts.sub` = "{n} alerte · {scope} · 18.11.2026" ("1 alertă"; without items "{scope} · 18.11.2026"), scope "toate fermele" for the owner, the farm's name for a non-owner with one farm, else "fermele tale". `missing.sub` = "{scope} · azi de la 12:00 · ultimele 7 zile", before 12:00 "{scope} · 10:40 · ultimele 7 zile". `unpriced` with none: `count: 0, kg: 0, from: null, byType: [], note: "Toate livrările au preț."`; `byType[].forSex` is `F`, `M` or null (both sexes).
- **`EntryKey`** = `{ key: "daily" | "feed-daily" | "weighing" | "transfer" | "sale" | "delivery", label, hint, enabled, reason? }`. Vet: daily "Zilnic" / "Mortalitate, sacrificare, ouă", feed-daily "Hrană zilnică" / "Grame pe găină și cocoș", weighing "Cântărire" / "Greutate, CV, uniformitate"; manager adds transfer "Transfer" / "Între secțiuni sau ferme", sale "Vânzare" / "Păsări vândute pe secțiuni", delivery "Livrare hrană" / "Kg pe tip de hrană". For an empty farm the keys are disabled with `reason` "Telița e goală din 28.02.2026. Intrările se deschid cu ciclul nou.".
- **`FarmCard`** = `{ farm: { id, name, type }, guide: { id, name } | null, state: "open" | "empty" | "none", cycle: { id, series, startDate, endDate, open, saptSpan } | null, stats: [ §7.6 stats: alive, layToday | weight, cumMortality ], empty: { since?, label, hint } | null }`; the empty label is the farm page's ("Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21.").
- **`track`** = the series page's compact track (§7.3 lanes) of the active series over the caller's farms, `saptToday` and `today`.
- **`today`** is the vet's Introdus azi (§7.8, M9; the groups of today's saves, `[]` when none). `feedDays` and `stock` rows are the §7.12 stock rows (an empty farm one "fără ciclu deschis" row). Alerts for the vet: none (D200). No `entryKeys` or `today` for the owner and the viewer.
- Open (owner decision, M8): a viewer or manager of one farm gets the sub line "4 alerte · Hîrbovăț · 18.11.2026"; the S2 viewer board shows "4 alerte · fermele tale · 18.11.2026".

### 7.8 Entry forms and saves (C1–C5, C7, C8; S6–S10, S13, S15)
**Form state** (read before editing; also feeds voice prefill):
| Route | Returns |
|---|---|
| `GET /api/forms/daily?farmId&date` | `sections[]` with birds (`aliveStart {F,M}`, `yesterday {F,M}`, `mean7 {F,M}`, hall code), `eggUnits[]` (hall, hens start, guide lay %), `existing[]` (entries already holding values for that day, with `editable`, `correctable`, author, time), `lockedReason` ("Pentru zilele trecute cere managerului." for a vet on a past day), `sapt`, `ageDays`. *(proposed, M5 Q2)* Grouped by hall: `{ farm: {id, name, type}, date, sapt, ageDays, cycle: {id, series, startDate} \| null, lockedReason, empty?: {since?, label, hint}, halls: [ { hall: {id, code} \| null, sections: [ {sectionId, code, sexes: ["F","M"], aliveStart: {F, M}, yesterday: {F, M}, mean7: {F, M}, saved: { F: {mortality, cull, cullReason, sexingError} \| null, M: … } \| null} ], eggs: {sectionId, code, hensStart, guideLayPct, saved: {floor, cat1, cat2, cat3, hatching, avgWeightG} \| null} \| null } ], emptyHalls: [ {hall, emptySince, label} ], existing: [ {entryId, author, at, sections: ["H5.1", …], eggs: ["H5"], editable, correctable} ], asOf }`. `halls` in tree order: a hall with its shown compartments, or a section without parent and children alone (`hall` null); shown sections = active leaf sections with birds at the start of the day or an inflow that day, plus any section holding a saved value; `sexes` per §5.3 plus any sex holding a saved value; `yesterday` and `mean7` count deaths = mortality + culls (Q3), `mean7` with up to 4 decimals (the client shows one); `saved` in the create shape (counts positive, the sexing error signed). `eggs` = the group's egg unit (`hensStart` = Σ ♀ at the start of the day of its compartments, D156; `guideLayPct` the guide's lay % for SAPT(date), null without a cycle, guide or cell), null at a growth farm and for a unit without saved eggs that has no hens or is retired. `empty` only when no cycle contains the date (the farm page's label and hint, M2 Q4: "Ferma e goală din 28.02.2026. Ultimul ciclu: Seria 2026, SAPT 1–21."), then `cycle` null (`halls` still lists any section with birds or a saved value). `existing` = the entries holding Zilnic values of the day, oldest first, with the caller's §3.2 actions (both false for the migration entry, Q1). No warnings (D77: saved days are not re-checked). Vet, manager, owner on their farms; viewer 403 `FORBIDDEN`; another farm 403 `FARM_FORBIDDEN`, an owner's unknown farm 404; a future `date` → 400 on `date` (§3.2 sentence); an unknown or repeated parameter → 400; a vet's past day or a closed series → 200 with `lockedReason`. One read snapshot |
| `GET /api/forms/feed-daily?farmId&date` | *(proposed, M3 Q1, D8)* `{ farm: {id, name, type}, date, sapt, ageDays, cycle: {id, series, startDate} \| null, guide: {F, M} \| null, lockedReason, rows: [ {sectionId, code, hallCode, sex, birdsStart, guideG, suggestion: {g, feedTypeId}, existing: {entryId, g, feedTypeId, kg} \| null} ], emptyHalls: [ {hall, emptySince, label} ], existing: [ {entryId, author, at, rows, editable, correctable} ], stock: [ {feedTypeId, type, forSex, kg, avgDaily, window, daysLeft, runOut, lamp, reason?} ], feedTypes: [ {id, name, forSex} ], asOf }`. `rows` = every active leaf section × sex with `alive_start > 0` that day, in tree order (`[]` without birds); `suggestion.g` = yesterday's typed g (null when none or kg-only), `suggestion.feedTypeId` = the row's last used type on any earlier day; `guide` / `guideG` = the guide's g of SAPT(date), null without a guide or a guide row. `stock` = the §7.12 stock rows on saved data at the end of today (Q5), `[]` without an open cycle; the client derives "Stoc după azi" = `kg` − the draft's kg of the type (the dry run gives the server's figures). `feedTypes` = the active types (the client filters by sex). `existing` = the entries holding a row of the day with the caller's §3.2 actions (`editable`, `correctable`); *(proposed, M5 SPEC-2)* both false for an entry of a kind the change routes don't serve (the import's migration entry, M5 Q1). Vet, manager, owner on their farms; viewer 403 `FORBIDDEN`; a future `date` → 400 `VALIDATION` on `date` (§3.2 sentence); a vet's past day or a closed series → 200 with `lockedReason` |
| `GET /api/forms/weighing?farmId&date&sectionId&sex` | alive, sexes present, guide weight SAPT − 1, previous weighing, existing. *(proposed, M9)* `{ farm: {id, name}, date, sapt \| null, lockedReason \| null, sections: [ {sectionId, code, hallCode, sexes: ["F","M"], alive: {F, M}} ], selected: {sectionId, sex, sexFixed, sexHint \| null, alive, guide: {week, g} \| null, guideLine \| null, previous: {date, avgWeightG, label} \| null, existing: {entryId, author \| null, at \| null, note, values: {avgWeightG, cvPct, uniformityPct, sampleSize}, actions: {edit, correct}} \| null} \| null, asOf }`. `farmId` required; `date` default today; `sectionId` and `sex` optional (`selected` is `null` until a section is picked). `sections` = the farm's leaf sections with `sexes` = those with birds at the start or the end of the day, `alive` at its end. `sexFixed` is true for a one-sex section (`sexHint` "H1 are doar găini."). `guide` = the guide weight at the end of week SAPT − 1; `guideLine` = "ghid la sfârșitul SAPT 20: 2 370 g" (null without a cycle on the day); `previous` = the latest earlier weighing of that section × sex in the cycle, `label` "Săpt. trecută" (7 days back) or "Cântărirea anterioară"; `existing` = the live weighing on the key (author and `at` null for an imported one, which is not served by the entry routes: `actions` false). A repeated, unknown or malformed parameter 400 `VALIDATION`; manager, owner and vet on their farms, viewer 403 `FORBIDDEN`, another farm 403 `FARM_FORBIDDEN`. |
| `GET /api/forms/transfer?date` | sections of the caller's farms with current alive ♀ · ♂ (Din list), open cycles |
| `GET /api/forms/sale?farmId&date` | sections with current alive, farm total ("ouat · 6 secțiuni · 4 cu păsări · în viață ♀ 12 561 · ♂ 794") |
| `GET /api/forms/delivery?farmId` | active feed types, stock per type now. *(proposed, M4 Q14)* `{ farm: {id, name, type}, today, cycle: {id, series, startDate, saptToday} \| null, feedTypes: [ {id, name, forSex} ], stock: [ the feed form's stock rows at the end of today ], asOf }`; `cycle` = the farm's open cycle; `feedTypes` = the active types by name; `stock` is `[]` without an open cycle (§5.8: the leftover is never shown). The client derives "după livrare" = `kg` + the typed kg and "ajunge X zile" = that ÷ `avgDaily`. No `date` parameter (any other parameter → 400). Manager and owner on their farms; vet and viewer 403 `FORBIDDEN`; another farm 403 `FARM_FORBIDDEN`, an owner's unknown farm 404. One read snapshot |

**Creates** (all accept `clientRequestId`, `source: "manual" | "voice"`, `voiceTranscript?` + `voiceToken?`, `dryRun?`). `voiceTranscript` is stored only with a valid `voiceToken` (§8.9: HMAC over runId + userId + form + sha256(transcript), 10 min); otherwise it is ignored and the save is recorded as `manual`:
```http
POST /api/entries/daily
{ "farmId": "…", "date": "2026-11-18", "clientRequestId": "6f1c…", "source": "voice", "voiceTranscript": "pune 3 găini moarte la ha cinci punct unu", "voiceToken": "<from the prefill action>",
  "sections": [ { "sectionId": "…H5.1", "F": { "mortality": 1, "cull": null, "cullReason": null, "sexingError": null }, "M": { "mortality": 0 } },
                { "sectionId": "…H6.2", "noLosses": true } ],
  "eggs": [ { "sectionId": "…H5", "floor": 98, "cat1": 13, "cat2": 417, "cat3": 27, "hatching": 3415, "avgWeightG": 67.04 } ] }
→ 201 { "entry": { "id": "…", "kind": "daily", "version": "…" }, "warnings": [],
        "toast": "Zilnic salvat · 4 secțiuni · ♀ −3 · ♂ 0", "alive": { "F": 12561, "M": 794 }, "asOf": "…" }
```
Go types (package `entries`; the full handler is the worked example of §12.5):
```go
type DailyCreateRequest struct {
	httpx.WriteMeta                // clientRequestId, source, voiceTranscript, voiceToken, dryRun
	FarmID          uuid.UUID      `json:"farmId"`
	Date            timex.Day      `json:"date"`
	Sections        []DailySection `json:"sections"`
	Eggs            []DailyEggs    `json:"eggs"`
}
type DailySection struct {
	SectionID uuid.UUID `json:"sectionId"`
	NoLosses  bool      `json:"noLosses"` // "Fără pierderi azi": 0 rows for mortality and cull of the sexes present
	F         *DailySex `json:"F"`
	M         *DailySex `json:"M"`
}
type DailySex struct { // nil = field left empty → no row (empty is null, never 0)
	Mortality   *num.Num `json:"mortality"`
	Cull        *num.Num `json:"cull"`
	CullReason  *string  `json:"cullReason"`  // boala | schiopatare | altul
	SexingError *num.Num `json:"sexingError"` // signed
}
type DailyEggs struct { // sectionId = the egg unit (hall, or a section without parent and children)
	SectionID  uuid.UUID `json:"sectionId"`
	Floor      *num.Num  `json:"floor"`
	Cat1       *num.Num  `json:"cat1"`
	Cat2       *num.Num  `json:"cat2"`
	Cat3       *num.Num  `json:"cat3"`
	Hatching   *num.Num  `json:"hatching"`
	AvgWeightG *num.Num  `json:"avgWeightG"`
}
type EntryWriteResponse struct { // shared by every entry create / edit / correction / delete / undo / restore
	Entry    httpx.EntryRef      `json:"entry"`
	Warnings []httpx.Warning     `json:"warnings"`
	Toast    string              `json:"toast"`
	Alive    *httpx.SexPair[int] `json:"alive,omitzero"` // farm alive after the save (Zilnic, Transfer, Vânzare, corrections)
	AsOf     timex.LocalTime     `json:"asOf"`
}
```
`DailyCreateRequest.Validate` (level 1, §7.0b): date parses; ≥ 1 section or egg row; each `sectionId` once; counts integral and ≥ 0 except `sexingError` (Z2); `cullReason` in the enum; `noLosses` not combined with typed mortality/cull for the same section; egg counts integral ≥ 0, `avgWeightG` 20–120 (Z8). Everything else (Z1, Z3–Z7, Z9, §6.1) is level 2 inside the transaction.
*(proposed, M5 D13)* Zilnic save: handler order decode (64 KiB) → role (viewer 403 `FORBIDDEN`) → farm (`FARM_FORBIDDEN`; an owner's unknown farm 404) → the farm's section codes → `Validate` (level 1: also a section of this farm, values within int32, `avgWeightG` at most 2 decimals, a `cullReason` only with a cull value) → service on the shared runner (`Runner.Create`, kind `daily`). Level 2, after the farm lock: a future date → 422 (§3.2); a vet and `date ≠ today` → 403 `PAST_DAY_VET` (Z1); a closed series → 409 `SERIES_CLOSED`; Z3, Z9, Z4, Z5, Z7 in document order (a held key → 409 `ALREADY_ENTERED` with the holder; any other → 422 `REFUSED` with all of them); the Z6 warnings; the inserts; §6.1 over every day from the date to today (`Tx.CheckCounts`, "Salvarea ar lăsa …"). The 201 is `EntryWriteResponse` with `alive` = the farm's birds at the end of today after the save (a running-sum reader, not `v_farm_sex_day`); a dry run answers 200 `{ "effects": [], "warnings": [...], "refusals": [...] }`; the same `clientRequestId` again answers the first response byte for byte (200). The save writes one audit row (`create`, `record_types`, summary and `new_values` per §6.2) and the live events `entry.created` and, when it has bird values, `counts.changed` (§9). `ReconcileCycles` joins this save in M7 (Q14).
```http
POST /api/entries/feed-daily
{ "farmId": "…", "date": "2026-11-18", "rows": [ { "sectionId": "…H5.1", "sex": "F", "feedTypeId": "…breeder2", "g": 160 }, "…8 rows…" ] }
→ 201 { "entry": {…}, "kgTotal": 2457.9, "byType": [ { "type": "Breeder 2", "kg": 2303.2, "stockAfter": 31664.9 }, { "type": "Cocoși", "kg": 154.7, "stockAfter": 1781.0 } ],
        "toast": "Hrană zilnică salvată · 8 rânduri · 2 457,9 kg · stoc Breeder 2: 31 665 kg", "warnings": [], "asOf": "2026-11-18T12:00:00+02:00" }
```
*(proposed, M3 D5, D6)* Feed save: handler order decode (64 KiB) → role (viewer 403 `FORBIDDEN`) → farm (`FARM_FORBIDDEN`; an owner's unknown farm 404) → the farm's section codes → `Validate` (level 1: `farmId`, `date`, ≥ 1 row, each (sectionId, sex) once, `sex` F/M, a section of this farm and an existing type, H1 and Q9 on `g`) → service (level 2, §6.3). `kgTotal`, `byType[].kg` and `byType[].stockAfter` are full precision; `byType` is in type-name order; `stockAfter` per §5.8 Q5. A dry run answers 200 `{ "effects": [], "warnings": [], "refusals": [] }` (a feed save has no cycle effects). The save writes one audit row (`record_types {hrana}`, `new_values` = the rows {section, sex, feedTypeId, g, kg}, `changes` `[]`) and one `entry.created` live event (no `counts.changed`: no bird moves).
```http
POST /api/entries/weighing
{ "farmId": "…telita", "date": "2026-02-24", "sectionId": "…H1", "sex": "F", "avgWeightG": 2553, "cvPct": 8.95, "uniformityPct": 74.1, "sampleSize": null }
→ 201 { "comparison": { "sapt": 21, "guideWeek": 20, "guideG": 2370, "diffPct": 7.72, "status": "abatere" },
        "warnings": [ { "code": "WEIGHT_GUIDE", "message": "H1 ♀: 2 553 g, cu 7,7% peste ghidul de 2 370 g de la sfârșitul SAPT 20 (prag ±5%). Verifică proba; poți salva." } ],
        "toast": "Cântărire salvată · H1 ♀ 2 553 g" }
```
```http
POST /api/entries/transfer
{ "date": "2026-02-28", "fromSectionId": "…telita-H2", "toSectionId": "…hirbovat-H7.2", "F": 4383, "M": 0, "dryRun": true }
→ 200 { "effects": [ { "farm": "Telița", "line": "Ciclu închis la Telița, sapt. 21", "sub": "ferma ajunge la 0 păsări", "cycle": "close" },
                     { "farm": "Hîrbovăț", "line": "Ciclul la Hîrbovăț continuă, sapt. 21", "cycle": "continue" } ],
        "sections": [ { "code": "H2", "farm": "Telița", "before": { "F": 4383, "M": 0 }, "after": { "F": 0, "M": 0 } } ], "warnings": [], "refusals": [] }
```
(The 28.02.2026 replay is the board example D83; with the real history Telița closes through the migration's register adjustment, §10.3.)
```http
POST /api/entries/sale
{ "farmId": "…", "date": "2026-11-18", "buyer": null, "note": null,
  "rows": [ { "sectionId": "…H6.1", "F": 676, "M": 201 }, { "sectionId": "…H6.2", "F": 1155, "M": 88 } ] }
→ 201 { "effects": [ { "line": "Ciclul la Hîrbovăț continuă, sapt. 59", "sub": "rămân ♀ 12 561 · ♂ 794" } ],
        "toast": "Vânzare înregistrată · ♀ 1 831 · ♂ 289 · Hîrbovăț · ciclul continuă" }
```
A sale that empties the farm without `"confirmEmptiesFarm": true` → `409 CONFIRM_REQUIRED` with the Dialog title/body (§6.6).
```http
POST /api/entries/delivery
{ "farmId": "…", "date": "2026-11-12", "feedTypeId": "…breeder2", "qtyKg": 9000, "note": null }
→ 201 { "toast": "Livrare adăugată · 9 000 kg Breeder 2 · stoc Hîrbovăț: 25 140 kg · fără preț", "stockAfter": 25140 }
```
*(proposed, M4 D5)* Delivery save: rules in §6.7. The 201 is `{ "entry": { "id", "kind": "delivery", "version" }, "toast", "stockAfter", "warnings": [], "asOf" }` (`stockAfter` full precision, §6.7 Q13). A dry run answers 200 `{ "effects": [], "warnings": [], "refusals": [] }` (refusals as in a save); the same `clientRequestId` again answers the first response byte for byte. The save runs on the shared runner in one transaction: 11 statements besides begin and commit (replay check, farm lock, key check, save context, entry, `feed_delivery` row, stock of the day, audit row, two live events, replay row). It writes one audit row (§6.7) and the live events `entry.created` and `delivery.created` (§9).

**Introdus azi** — `GET /api/entries/today` → the caller's entries created today, grouped by record type (D98): Mortalitate per section ♀ · ♂ (culls and sexing errors inside), Ouă per hall (with lay vs guide lamp), Hrană zilnică one row for the whole form (kg per type in the group head: "salvat la 08:44 · Breeder 2: 2 303,2 kg · Cocoși: 154,7 kg"), Cântărire per section × sex, Transfer, Vânzare, Livrare; each row `{ entryId, sectionId?, canEdit, canDelete, until: "23:59", modifiedAt? }`; head "Dr. Ceban · poți modifica până la 23:59". After 23:59 the keys come back disabled with the reason.

**Read, edit, correct, delete, undo, restore**
*(proposed, M5 Q1)* M5 serves these routes for `daily`, `feed_daily` and `delivery` entries; *(proposed, M9)* M9 adds `weighing`; placement entries and the per-farm migration entry still answer 404 (M10). *(proposed, M9)* **Weighing** (`POST /api/entries/weighing`, 201): body `WeighingValues` = `{ farmId, date, sectionId, sex, avgWeightG, cvPct?, uniformityPct?, sampleSize? }` plus the create's `clientRequestId`, `source`, `voiceTranscript`, `voiceToken`, `dryRun`. `cvPct`, `uniformityPct` and `sampleSize` may be `null` or absent (D95); `sampleSize` is a whole number 1–100 000. Response `{ entry: {id, kind: "weighing", …}, comparison: {sapt, guideWeek, guideG \| null, diffPct \| null, status \| null} \| null, warnings: [W4 warning], toast, asOf }`; `comparison` is `null` when no cycle contains the date, and `guideG`, `diffPct` (2 decimals) and `status` are `null` without a guide figure. Level-1 errors are 400 with the path of the field (`avgWeightG`, `cvPct`, `uniformityPct`, `sampleSize`, `sectionId`, `sex`); W1 and W5 are level 2 (W5 409 `ALREADY_ENTERED` with the held entry's id). **PUT** `/api/entries/{id}` of a weighing takes `{ ifVersion, values: WeighingValues, reason }` (the §7.8 update shape): `avgWeightG`, `cvPct`, `uniformityPct` and `sampleSize` are editable (an optional one is cleared with `null`); `farmId`, `date`, `sectionId` and `sex` are the entry's key and must equal the stored ones, else 400 on `values.<field>`; paths are `values.…`. A weighing moves no birds (no count check, no counts event). Vet: same day only (`PAST_DAY_VET`). **Introdus azi** (`GET /api/entries/today`, S15; any role that writes; no lei for any role): `{ sub: "Dr. Ceban · 3 salvări, 7 înregistrări" \| null, note: "Poți modifica sau șterge până la 23:59.", until: "23:59", groups: [ {type, farm: {id, name}, title, saves: [ {entryId, kind, head, rows: [ {entryId, sectionId \| null, label, meta \| null, lamp: "abatere" \| null, canEdit, canDelete, until, modifiedAt \| null} ]} ]} ], empty: string \| null, asOf }`. Only the caller's own saves of today; `type` ∈ `mortalitate`, `oua`, `hrana`, `cantarire`, `transfer`, `vanzare`, `livrare` (groups in that order per farm, saves newest first); `title` is prefixed with the farm name when the caller has several farms (D99); `sectionId` is the target of a per-row delete (a Mortalitate row's compartment, an Ouă row's hall), null when the whole save is deleted; `canEdit`/`canDelete` = the entry's Editable action. With no saves `groups` is `[]`, `sub` is `null` and `empty` is "Ce salvezi azi apare aici, pe tipuri; poți modifica sau șterge până la 23:59.". Acasă's `today` carries the same groups. *(proposed, M7 Q1, Q7)* M7 serves the `transfer` and `sale` entries. A transfer whose live rows are not one Din section and one În section with matching sexes (a migrated multi-pair or sex-changing move; on the seed 6 of the 22 live transfers) answers 404 on every entry route and has no Jurnal actions (§7.5); M9 keeps this behaviour. *(proposed, M5 ARC-1)* Each served kind is one entry of the `entries` kinds table (its adapter: rows, `values`, PUT, undo of an update, delete/undo/restore texts, the holder of a restored key); a kind without one is never handled as another kind.
| Route | Who / rule | Body |
|---|---|---|
| `GET /api/entries/:id` | anyone who can see the farm | the whole save as its form (D172): every section × sex value, eggs, rows; `version`; author/time; `corrected`; `actions` for the caller. *(proposed, M5 Q6, Q10)* `{ entry: {id, kind, version, farm: {id, name}, date, sapt, ageDays, author: {name} \| null, createdAt, source, corrected: {by, at} \| null}, values: <exactly the create body of the kind, without WriteMeta>, sections: [ {id, code, hallCode, retired} ], feedTypes: [ {id, name, forSex, active} ] (feed_daily and delivery only), actions: {edit, correct, delete, undo, restore}, asOf }`; `values` can be sent back as PUT `values` unchanged; *(proposed, M5 COR-1)* `corrected` = the entry's latest correction (the latest audit `update` with `same_day_author` false that no `undo` followed), not whoever changed the entry last; the delete Dialog's "… și corectată de …" names the same; *(proposed, M5 criterion 11)* `actions.undo` / `actions.restore` are true exactly when `POST …/undo` / `…/restore` would act (the rule below on the latest audit row, its `old_values` snapshot present, so not for the imported correction, and not for a create the kind can no longer undo, as a delivery priced since); a delivery's price is not in `values` (Prețuri sets it). Any role that sees every farm of the entry, the viewer included (read-only: `actions` all false); another farm 403 `FARM_FORBIDDEN`; an unknown, deleted or not-served entry 404; a malformed id or any query parameter 400. One read snapshot |
| `PUT /api/entries/:id` | **edit** (author in the creation-day window, no reason, D70 A) or **correction** (manager/owner, `reason` required, D70 B, E1) — the server decides from caller + window; a vet outside the window → 403 | `{ ifVersion, values: <same shape as create>, reason?, dryRun?, source?, voiceTranscript?, voiceToken? }` (the transcript is kept only with a valid `voiceToken`, as on creates) |
| `DELETE /api/entries/:id` | author in the window (no reason) or manager/owner with `reason` | `{ reason?, sectionId?, dryRun? }` (`sectionId`: S15 per-section delete of Zilnic values, D98) |
| `POST /api/entries/:id/undo` | author in the window: undo the create (= delete, logged `undo`). *(proposed, M5 Q8)* More generally the caller's **own latest action** on the entry, made today (local day of its audit `at`) and still the entry's latest: a create → soft delete; an edit or a correction → the child rows back to that row's `old_values` and `corrected` back (§4.10) | `{}` → `EntryWriteResponse` |
| `POST /api/entries/:id/restore` | the deleter in the same day (Toast Anulează after Șterge); *(proposed, M5 Q8)* the delete must still be the entry's latest action | `{}` → §6.1 re-checked ("Restaurarea ar lăsa …"); `EntryWriteResponse` |
*(proposed, M5 D5, Q8–Q10)* Access and refusals: a viewer → 403 `FORBIDDEN` on every write; a manager without one of the entry's farms → 403 `FARM_FORBIDDEN`; a vet on his own entry after its creation day → 403 `FORBIDDEN` with the S16 sentence (§6.15), on someone else's entry → 403 "Nu ai acces la această pagină."; a correction or a non-author delete without a Motiv → 400 on `reason` (§6.15); a wrong `ifVersion` → 409 `STALE` (malformed → 400 `bad_type`); `values.farmId` / `values.date` other than the stored ones → 400 (D101); an empty diff → 422 "Nu ai schimbat nicio cifră." (a dry run gets it in `refusals`); a closed series → 409 `SERIES_CLOSED`; an added value or a restored row whose key another entry holds → 409 `ALREADY_ENTERED`. Undo and restore: someone else's action → 403 `FORBIDDEN`; a later action by anyone, or none of that kind → 409 `STALE`; an action of an earlier day → 409 `STALE` "Nu se mai poate anula: ziua salvării s-a încheiat.". *(proposed, M5 SEC-2, COR-2, COR-3)* The caller's current rights must still allow the action undone or restored (an author's action, `same_day_author`, needs the author's window; a correction or a delete with a Motiv the manager's or owner's right on the entry's farms), else 403 `FORBIDDEN` (a same-day demotion); the undo of a delivery's create once it is priced in Prețuri → 409 `STALE` (the price's audit rows don't name the entry; the undo would drop the price); a change that waited on the farm locks while the entry was deleted → 409 `STALE` (a DELETE carries no version, so it applies on top of a PUT that got the locks first). These bodies carry no `clientRequestId`: a retry meets the moved version, the deleted entry or the undone action (409 `STALE`), so nothing applies twice. A PUT's level-2 rules (Z3–Z5, Z7, Z8, H2, H3, the delivery type rules) apply to changed and added values only (a stored value never blocks an unrelated correction); warnings (Z6, H4, H5) to every value of the new save (D173); `CheckCounts` runs for every section × sex whose bird rows changed, from the entry date. `DELETE` with `sectionId` (daily only): a compartment → its mortality, cull and sexing-error rows; a hall → its eggs; the last live row gone deletes the entry too; a delete dry run answers `CorrectionPreview` with the Dialog sentence as `effects[0]` (§6.15). A priced delivery may be deleted (its lei leave Cost; the price stays in `old_values`).
*(proposed, M5 Q11, T8)* Hrană zilnică and Livrare corrections: the feed rows are matched by (section, sex): a g or type changed in place, a row gone soft-deleted, a new row inserted (H2 and H3 on changed and new rows only, `ALREADY_ENTERED` on a held key; H4 on every row; H5 over [date, today] per type of the new save, saved anyway); a corrected g clears an imported row's `kg_recorded` (its kg is then g × birds, §5.7); a row left as it is, or whose type alone changes, keeps it. A delivery: `qtyKg`, `feedTypeId`, `note` editable (date and farm not; §6.7 rules, a retired type → 422); `values.pricePerKg` / `values.totalLei` → a manager 403 `PRICE_FORBIDDEN`, the owner 400 `unknown_field`; a priced delivery keeps its typed input (`price_input`) and the other value is derived for the new kg (`calc.DerivePrice`, §6.8), `priced_by/at` unchanged, the derived pair in `changes`; a register price (no typed input) keeps its total lei, the invoice's, and derives lei/kg; a stock that dips below 0 on a day up to today → `STOCK_NEGATIVE` warning (saved, D40). The undo of a delivery correction puts type, kg and note back and keeps the price typed since in Prețuri (the pair exactly when it is unchanged, else re-derived for the kg put back).
Correction dry-run response:
```json
{ "changes": [ { "key": "H5.2 · găini moarte", "old": 1, "new": 3 } ],
  "effects": [ "H5.2 · găini în viață de pe 17.11.2026 se schimbă cu −2.", "Mortalitate · morți ♀ −5 → −7", "Hîrbovăț · ♀ azi 12 563 → 12 561" ],
  "refusals": [], "warnings": [ { "code": "MORTALITY_SPIKE", "message": "H6.1: 4 găini moarte, de peste 3 ori media pe 7 zile (0,9). Verifică numărătoarea; poți salva." } ] }
```
*(proposed, M5 Q7)* The preview also carries `"alive": [ { "section": "H5.2", "sex": "F", "date": "2026-11-17", "before": 4285, "after": 4283 }, { "section": "H5.2", "sex": "F", "date": "2026-11-18", "before": 4283, "after": 4281 } ]` (per changed section × sex, the end of the entry date and of today) and `"checkedDays": 2` (days from the entry date to today, 0 when no bird moves; the client shows "Verificat pe 2 zile, până azi: nicio zi sub 0."). `changes[]` carry `section`, `sex`, `field` too (§4.10). The effect lines: per changed section × sex "H5.2 · găini în viață de pe 17.11.2026 se schimbă cu −2.", per changed sex the save's figures under the summary's first word "Mortalitate · morți ♀ −5 → −7", per sex that changes the farm today "Hîrbovăț · ♀ azi 12 563 → 12 561". A delete or an undo preview has the same type (`changes` `[]`, `effects[0]` = the Dialog sentence).
Saved correction Toast: "Corecție salvată · H5.2 ♀ 1 → 3 · în viață ♀ 4 281"; the record then reads "corectat · modificat de Ion Rusu · 18.11.2026, 10:12". Delete Toast: "Mortalitate ștearsă · 17.11.2026 · 4 secțiuni · în viață azi ♀ 12 568".
Go types for edit / Corectează (package `entries`):
```go
type EntryUpdateRequest struct {
	IfVersion       string          `json:"ifVersion"`
	Values          json.RawMessage `json:"values"` // decoded by the stored entry's kind into DailyCreateRequest, FeedDailyCreateRequest, …
	Reason          *string         `json:"reason"` // Motiv: required for a correction, ignored for a same-day author edit
	DryRun          bool            `json:"dryRun"`
	Source          string          `json:"source"`
	VoiceTranscript *string         `json:"voiceTranscript"`
	VoiceToken      *string         `json:"voiceToken"`
}
type CorrectionPreview struct { // dryRun response (200)
	Changes  []Change        `json:"changes"`
	Effects  []string        `json:"effects"`
	Refusals []httpx.Refusal `json:"refusals"`
	Warnings []httpx.Warning `json:"warnings"`
}
type Change struct { // also the element type of audit_log.changes (jsonb)
	Key     string   `json:"key"` // "H5.2 · găini moarte"
	Section string   `json:"section,omitzero"`
	Sex     string   `json:"sex,omitzero"`
	Field   string   `json:"field,omitzero"` // mortality, cull, cullReason, sexingError, cat1, g, …
	Old     *num.Num `json:"old"`            // null = was empty
	New     *num.Num `json:"new"`            // null = cleared
}
```
*(M5 D9, as built)* `EntryUpdateRequest` is generic over the create shape of the kind, `EntryUpdateRequest[V]` with `Values V` (`DailyUpdateRequest = EntryUpdateRequest[DailyValues]`, feed and delivery alike): the handler reads the stored entry's kind first, then decodes the body for that kind, so an unknown member is named by its path inside `values` ("values.sections[0].F.deaths"). `CorrectionPreview` adds `Alive []PreviewAlive` and `CheckedDays int` (Q7). `Change` is `audit.Change` (package `audit`, shared with migratehistory's seeded audit rows) with `Old, New audit.Value`: a JSON number, a string or null (Q12). Every change runs on one runner, `entries.Runner.Change` (`internal/entries/change.go`): read the entry's farms (no lock; they never change) → `ledger.LockFarms` (ascending) → the clock → `select … for update` of the entry, re-checked → access and window (§3.2) → `closed_series_on` → the kind's plan (level 2, child rows, `UpdateEntryHeader`, §12.5) → `Tx.CheckCounts` → audit row → live events → response encoded once → commit; a dry run runs the same and rolls back; a unique violation is mapped after the transaction (`ALREADY_ENTERED` with the holder). The services are `UpdateDaily`, `UpdateFeedDaily`, `UpdateDelivery`, `DeleteEntry`, `UndoEntry`, `RestoreEntry`.
The handler loads the entry, decodes `Values` with `DisallowUnknownFields` into the create type of its kind (the date and farm in `values` must equal the stored ones: the date is not editable, D101), runs the same level-1 `Validate()`, then `entries.Service.Update(ctx, principal, id, req)` decides edit vs correction (§3.2), checks `IfVersion` (`409 STALE`), requires a trimmed `Reason` of 1–200 for a correction (§6.15 messages), computes the diff (`[]Change`, "Nu ai schimbat nicio cifră." when empty), and runs the same transaction as a create (§12.5) with `action = update`, `entry.corrected = true` for a correction. A saved edit/correction returns `EntryWriteResponse`.

*(proposed, M7 D7)* Form states. `GET /api/forms/transfer?date` answers `{date, farms: [{farm {id, name, type}, cycle {id, series, startDate, sapt} | null, empty {since?, label, hint} | null, lockedReason | null, alive {F, M}, sections: [{sectionId, code, hallCode, alive {F, M}}]}], asOf}`, the caller's farms in bootstrap order, and the sections every active leaf in tree order. `GET /api/forms/sale?farmId&date` answers `{farm, date, sapt, cycle | null, empty | null, lockedReason, summary, alive {F, M}, sections: [...], emptyHalls: [{hall, emptySince, label}], asOf}`, the sections with birds at the end of the date. Both are manager and owner only (vet and viewer 403 `FORBIDDEN`); a future `date` is 400 on `date`; an unknown or repeated parameter is 400.

*(proposed, M7 D8)* PUT. A transfer changes only `values.F` / `values.M`; `date`, `fromSectionId` and `toSectionId` must equal the stored values (400 on the path). A sale changes the counts per (section, sex) in place (a 0 or a dropped row soft-deletes, a new one inserts) and `buyer` / `note`; `farmId` and `date` are fixed (400). Both keep the M5 Motiv and version rules and §6.1.

### 7.9 Cycles (B4)
| Route | Body | Result |
|---|---|---|
| `POST /api/farms/:id/cycles` (manager, owner) | `{ date, guideId, seriesId?, reason, dryRun? }` — `seriesId` (D201): an active series, default the open cycle's; a closed series → 409 `SERIES_CLOSED`; a series that already has an open cycle at this farm → 422 *(proposed)* "Seria 2027 are deja un ciclu deschis la Telița." | closes the open cycle at `date − 1`, opens a manual one (§6.4 C3–C4); the dry-run names the series: "Ciclu nou la Telița · Seria 2027 · sapt. {n} de la {date}"; preview note "Ciclul curent (sapt. 59) se închide pe 18.11.2026. Săptămâna rămâne cea de vârstă a păsărilor." + "SAPT 59 · ciclu nou din 18.11.2026" |
| `PATCH /api/cycles/:id/guide` (manager, owner) | `{ guideId \| null }` | recomparison from the cycle start; audit `cycle_guide_change` |

*(proposed, M7 D9, D10)* `POST /api/farms/:id/cycles` answers 201 `{cycle {id, series {id, name}, startDate, sapt, guide {id, name} | null}, closed {id, endDate} | null, effects, toast, asOf}`; a dry run answers 200 `{effects, warnings, refusals}`; a start before the earliest date answers 422 with that date in the message. `PATCH /api/cycles/:id/guide` answers 200 `{cycle {id, guide {id, name} | null}, toast, asOf}`. Its refusals: a closed series 409; a closed cycle 422 "Ghidul se schimbă doar pentru ciclul deschis."; a guide of the other type 422 (C5); an unknown guide 400 on `guideId`.

### 7.10 Istoric modificări (E2, S17; D104–D106, D178)
`GET /api/audit?period=weeks:4|weeks:13|all|interval:a,b&userId=&farmId=&types=&entryId=&cursor=` (manager: only rows whose `farm_ids` overlap his farms; others 403 "Nu ai acces la Istoric modificări.").
- Period default "4 săpt." = the 28 days ending today (calendar, not age weeks: the list spans farms and series): 22.10–18.11.2026.
- Rows, newest first, one per save action (D178): `{ id, at, user: { name: "Ion Rusu", role: "manager" }, action, summary: "Mortalitate · 4 secțiuni", recordDate: "2026-11-17", sapt: 59, farm: "Hîrbovăț", changes: [ { key: "H5.2 · găini moarte", old: 1, new: 3 } ], reason: "Numărătoare refăcută: 2 găini găsite moarte sub hrănitoare.", source: "manual", voiceTranscript: null, link: "/ferme/hirbovat?zi=2026-11-17" }`.
- `chips` = record types with records (not only changes) in the period (D104, D178): a move between sections counts as Transfer, a priced delivery as Preț hrană.
- `users` = the Utilizator filter list ("Proprietar (tu)", "Manager (tu)" for the caller).
- `entryId` = the one-record view opened from "modificat de" (Banner "Vezi doar modificările înregistrării Mortalitate · 4 secțiuni · ziua 17.11.2026 · Hîrbovăț, din tot istoricul.").
- *(proposed, M9)* Response `{ period: {kind: "weeks"\|"interval"\|"all", weeks?, from, to, label}, sub, banner \| null, chips: [{type, label}], users: [{id, label}], farms: [{id, name}], rows: [...], total, next \| null, asOf }`; every list is `[]`, never `null`. Row = `{ id, at, user: {name, role} \| null, action, actionLabel, entryId \| null, summary \| null, recordDate \| null, sapt \| null, farm, changes: [{key, old, new}], reason \| null, source, voiceTranscript \| null, link \| null }`; the stored old/new snapshots are never returned. `action` is the audit action; `actionLabel` is its Romanian word: update "modificat" (author's creation day) or "corectat" (later correction), delete "șters", undo "anulat", restore "restaurat", create "adăugat cu vocea", price_set "preț adăugat", price_change "preț schimbat", cycle_start "ciclu nou", cycle_guide_change "ghid schimbat", cycle_auto_open "ciclu deschis automat", cycle_auto_close "ciclu închis automat", cycle_reopen "ciclu redeschis". `chips` are the record types found in the window, in S17 order (`mortalitate`, `sacrificare`, `eroare_sexare`, `transfer`, `populare`, `vanzare`, `hrana`, `livrare`, `pret`, `cantarire`, `oua`, `ciclu`, `setari`); `types=` takes those ids. `users` = the other users as "name · role" then the caller last, "Proprietar (tu)" / "Manager (tu)". Paging: `limit` 1–100 (default 50), `cursor` = the opaque `next` of the previous page, `total` = rows in the filter; an unknown parameter, a repeated one, a bad id, cursor or limit → 400 `VALIDATION`, an unknown type or period → 400 `out_of_range`. With `entryId` the period is `all`, `banner` is the one-record sentence and `rows` are that entry's changes only; otherwise `banner` is `null`. *(proposed, M9, Q9)* A manager's scope is the rows whose farms overlap his farms, minus the setup, user and series actions (`setup_change`, `series_create`, `series_age_change`, `series_close`, `user_change`, `password_reset`, `user_deactivate`, `user_reactivate`); the owner sees all. Served by `internal/history` (owner and manager; vet and viewer 403 `FORBIDDEN`); the package imports neither `entries`, `farms`, `reports`, `home` nor `export`. Price audit rows are never returned to a role that cannot see prices. A farm outside a manager's farms 403 `FARM_FORBIDDEN`; an unknown farm 404 for the owner. The p95 on the seed is under 2 ms (4 audit rows only).
- Interval end in the future → "Până la 20.11.2026 e în viitor. Alege o dată până la 18.11.2026."

### 7.11 Rapoarte · Producție (D3, S14; D92–D94, D176, D183–D188)
`GET /api/reports/production?farmId&cycleId&period` → `{ filters (laying farms of the caller; none → state "fără fermă de ouat" with a link to Rapoarte › Hrană), table: <§7.4 with view=report-production>, readout: { "% ouat" weekly series vs guide }, stats: [ Vârf de ouat (SAPT 30, 90,3%), Masă medie ou în ciclu (egg-weighted), Ouă în ciclu, % incubabile în ciclu, Mortalitate cumulată ♀, Hrană g/găină ] }`. Seria 2025 (past cycle) keeps the same shape from its imported eggs (no hens, no lay %, no feed: those columns are omitted, D92; "· 4 din 43" weeks).
- *(proposed, M9)* Envelope: `{ filters: {farms: [{id, name, laying, note}], farmId \| null, cycleId \| null, period: {kind}}, title, table, readout, stats, empty \| null, asOf }`. `farms` = all the caller's farms in bootstrap order, a growth farm with `laying: false` and `note` "creștere, fără ouă". `farmId` absent = the caller's first laying farm; `cycleId` absent = its open cycle, else the latest; `period` absent = `cycle`. No price anywhere. **Empty state** (no laying farm among the caller's): `{ filters, empty: {title, text, link: {label, to: "/rapoarte/hrana"}}, asOf }` with `title`, `table`, `readout` and `stats` absent. **A growth farm named in `farmId` is 400 `VALIDATION` on `farmId`** "Telița e fermă de creștere, fără ouă." (`out_of_range`). Table leaf ids (`view=report-production`): `hens`, `egg.total`, `egg.layPct`, `egg.guide`, `egg.diffPts`, `egg.state`, `egg.cat1Pct`, `egg.cat2Pct`, `egg.cat3Pct`, `egg.inc`, `egg.incPct`, `egg.jos`, `egg.josPct`, `egg.weightG`. `stats` are six objects `{id, label, value, valueM?, unit: "eggs"\|"pct"\|"g", guide \| null, diff \| null, status?, lines: [string]}` in this order: `eggsCycle` (Ouă în ciclu), `peakLay` (Vârf de ouat), `incubableCycle` (% incubabile în ciclu), `eggWeightCycle` (Masă medie ou în ciclu), `cumMortality` (♀ in `value`, ♂ in `valueM`), `feedCycle` (Hrană g/găină); a past cycle without a flock count omits the ones it cannot compute. A cycle without a flock count has `readout.kind` "eggs" (eggs per week, no lay %).

### 7.12 Rapoarte · Hrană (D4, S11; D49, D64, D163)
`GET /api/reports/feed?farmId=all|…&period` →
```json
{ "stock": [ { "farm": "Hîrbovăț", "type": "Breeder 2", "forSex": "F", "kg": 31664.9, "daysLeft": 13.2, "avgDaily": 2392.2, "window": ["2026-11-16", "2026-11-18"], "runOut": "2026-12-01", "lamp": "in_norma" },
             { "farm": "Hîrbovăț", "type": "Cocoși", "forSex": "M", "kg": 1781.0, "daysLeft": 10.4, "avgDaily": 170.9, "runOut": "2026-11-28", "lamp": "in_norma" },
             { "farm": "Telița", "lamp": "oprit", "reason": "fără ciclu deschis", "sub": "ultimul ciclu: Seria 2026, închis pe 28.02.2026" } ],
  "deliveries": { "total": 82, "byFarm": [ { "farm": "Hîrbovăț", "count": 69 }, { "farm": "Telița", "count": 13 } ],
                  "unpriced": { "count": 4, "kg": 18160, "dates": ["2026-02-17", "2026-03-14", "2026-11-12"] },
                  "rows": [ { "id": "…", "date": "2026-11-13", "farm": "Hîrbovăț", "type": "Breeder 2", "forSex": "F", "kg": 25640, "pricePerKg": 7.7613, "totalLei": 199000, "pricedBy": "din registru", "pricedAt": null, "actions": { "setPrice": false, "changePrice": true } },
                            { "id": "…", "date": "2026-11-12", "farm": "Hîrbovăț", "type": "Breeder 2", "forSex": "F", "kg": 9000, "pricePerKg": null, "totalLei": null, "pricedBy": null, "pricedAt": null, "tag": "fără preț", "actions": { "setPrice": true, "changePrice": false } } ],
                  "nextCursor": "…", "lastBefore": null },
  "cost": { "asOf": "2026-11-18", "cycles": [
      { "label": "Telița · Seria 2026", "span": "07.10.2025–28.02.2026", "pricedCount": 13, "kg": 263740, "lei": 2031768, "birds": { "F": 28080, "M": 3510 }, "eggs": null, "leiPerBird": 64.32, "leiPerEgg": null, "eggReason": "creștere, fără ouă", "unpriced": null },
      { "label": "Hîrbovăț · Seria 2026", "span": "din 22.02.2026 · SAPT 59", "pricedCount": 65, "kg": 1174480, "lei": 9562437, "birds": { "F": 26883, "M": 3024 }, "eggs": 5073155, "leiPerBird": 319.74, "leiPerEgg": 1.88,
        "unpriced": { "count": 4, "kg": 18160, "span": "17.02–12.11.2026" } } ],
    "total": { "label": "Total Seria 2026", "kg": 1438220, "lei": 11594205, "birds": { "F": 28080, "M": 3510 }, "eggs": 5073155, "leiPerBird": 367.02, "leiPerEgg": 2.29, "excludedKg": 18160 } } }
```
- Viewer: `pricePerKg`, `totalLei`, `cost` omitted entirely (not nulls) — never sent (D64, D200). Vet: 403.
- *(proposed, M4 D2, D6, Q6–Q8)* Livrări and Cost:
  - Range per farm: its shown cycle (open, else latest). `period=cycle` → the §5.9 window (end of the farm's previous cycle, the cycle's end or today], pre-stocking included (no previous cycle: no lower bound); `weeks:n` → that cycle's resolved weeks; `interval` → the typed days, not clipped to the cycle. A farm without any cycle takes every delivery up to today (the interval as typed). `period` absent = `cycle`.
  - `deliveries`: `total` and `byFarm` (farms with at least one delivery, by name) over the ranges; `unpriced` = `{ count, kg, dates }` (distinct days, oldest first) for manager and owner, `{ count }` only for the viewer (D64: the count is not a price). `rows` = the 12 newest, ordered date desc, farm name, type name, id; `nextCursor` (opaque keyset cursor, null on the last page). `lastBefore` = `{ date, farm, type, kg }` of the newest delivery before the ranges when `total` is 0 (S11 "Ultima livrare: 10.02.2026 · 21 640 kg Pre-ouat"), else `null`.
  - A row for manager and owner adds `pricePerKg`, `totalLei` (null without a price), `pricedBy` ("din registru" for a migrated price, else the user's name; null without a price), `pricedAt` (null without a price and for a migrated one), `tag` "fără preț" on an unpriced row (omitted otherwise) and `actions`: the owner's `setPrice` on an unpriced row and `changePrice` on a priced one, both false for a delivery inside a cycle of a closed series; a manager's are both false.
  - Pages: `GET /api/reports/feed?farmId&period&cursor=…[&limit=1–100]` (same farm and period) returns only `{ "deliveries": { "rows": […], "nextCursor": … }, "asOf": … }`; `limit` (default 12) applies to the first page too. A malformed cursor → 400 `bad_type` on `cursor`; `limit` outside 1–100 → 400 `out_of_range`.
  - `cost` (manager, owner): one row per farm whose shown cycle has priced deliveries in its range, ordered by cycle start, then farm name; `cycles: []` when none. `birds` = the birds at the cycle start (§5.5 farm base over the cycle up to today), `eggs` = the farm's eggs in the range (`null` for a growth cycle); `leiPerBird` = `lei ÷ (birds F + M)`, `leiPerEgg` = `lei ÷ eggs`, `null` with `eggReason` "creștere, fără ouă" (growth) or "fără ouă în perioadă" (a laying cycle without eggs in the range, *(proposed)*); `span` is the cycle's ("07.10.2025–28.02.2026" closed, "din 22.02.2026 · SAPT 59" open) whatever the period. `total` only when every row is of one series and the rows cover every farm with a cycle of that series (a manager of Hîrbovăț alone gets no total: Telița is the series' other farm); `birds` = the series placement, `eggs` = Σ of the rows', `excludedKg` = Σ unpriced kg; omitted otherwise. Numbers are full precision (the client rounds).
- *(proposed, M3 Q6, D9)* In M3 the route returned the Stoc part only; M4 adds `deliveries` and `cost` (never `cost` for the viewer). `farmId` defaults to `all` = the caller's farms, by farm name then type name; a `farmId` outside them → 403 `FARM_FORBIDDEN` (an owner's unknown farm 404). `period` is parsed and checked as `/api/table`'s but the stock is "now" (§5.8, end of today). Each type row carries `window` (the farm's consumption window, both ends included); `daysLeft`/`runOut` are null without consumption, `forSex` null = ambele sexe.
- Consum = `GET /api/table?view=report-feed&farmId&period` (§7.4). Its foot note: "g/pasăre: zi = g din registru; săptămână, secțiune și perioadă = kg ÷ zile-pasăre (♀ după găini, ♂ după cocoși). Toleranță ±10%." *(proposed format, M3 Q8)* When the loaded days hold migrated allocations whose `kg_recorded` differs from g × birds ÷ 1000 by more than `tolerance.feed_pct` (D163), `notes` adds one line per sex, grouped by week (newest first), hall and day range: "♀ 460 kg/compartiment în registru (g × păsări ≈ 690 kg): SAPT 57: H5, H6 03.11–04.11 · H7 03.11–06.11; SAPT 56: H6 02.11."

- *(proposed, M9)* `GET /api/reports/production` is served by `internal/reports`; the bench on the seed is p95 69 ms. Access as §7.4: vet 403 `FORBIDDEN`, a farm outside the caller's farms 403 `FARM_FORBIDDEN`. Table cells with no value are `null`, never an empty list.

### 7.13 Prețuri hrană (C6, S12)
| Route | Body | Result |
|---|---|---|
| `GET /api/deliveries?priced=false` (owner) | – | unpriced deliveries oldest first: date, farm, type, kg |
| `POST /api/deliveries/prices` (owner) | `{ items: [ { id, pricePerKg } \| { id, totalLei } ] }` | sets prices (partial batch ok); audit `price_set`; Toast "Prețuri salvate · 4 livrări · 18 160 kg intră în cost" + `undoToken` (same day) |
| `POST /api/deliveries/prices/undo` | `{ undoToken }` | back to "fără preț" (D122) |
| `PATCH /api/deliveries/:id/price` (owner) | `{ pricePerKg \| totalLei, reason }` | change with Motiv (D69); audit `price_change` |

Prețuri rules *(proposed, M4 D3, D4, Q10–Q12)*:
- Roles: every route is the owner's, checked before the body is read. On the writes a manager gets `403 PRICE_FORBIDDEN` "Prețul îl adaugă proprietarul în Prețuri hrană." (§3.3 "○ sees, cannot set"), the vet and viewer `403 FORBIDDEN`; on the list every other role gets `403 FORBIDDEN`. The writes have no `dryRun` and no `clientRequestId` (both are unknown fields, 400): a retried batch meets "already priced" → `409 STALE`, so nothing saves twice.
- List: `GET /api/deliveries?priced=false` (`priced` absent, another value or any other parameter → 400) → `{ "items": [{ "id", "date": "2026-02-17", "farm": "Hîrbovăț", "type": "Breeder 2", "forSex": "F", "kg": 2000 }, …], "count": 4, "kg": 18160, "farms": ["Hîrbovăț"], "asOf" }`: the live unpriced deliveries oldest first (then farm, type), without those dated inside a cycle of a closed series (they still count in Cost `unpriced`).
- Set, level 1 (400, the path `items[i].…`): `items` ≥ 1; each `id` once and known; exactly one of `pricePerKg` / `totalLei` (`null` = absent); a value ≤ 0 → "Cocoși 17.02.2026: scrie un preț mai mare de 0 lei/kg" / *(proposed)* "Cocoși 17.02.2026: scrie un total mai mare de 0 lei"; both → *(proposed)* "Cocoși 17.02.2026: scrie prețul pe kg sau totalul, nu amândouă."; neither, more than 4 / 2 decimals, a value (typed or derived) outside `numeric(12,4)` / `numeric(14,2)`, an unknown or repeated id → "Datele trimise nu sunt valide.". Level 2, inside the transaction after the farm locks and `select … for update` of the rows: a deleted or already priced delivery → `409 STALE`, one inside a cycle of a closed series → `409 SERIES_CLOSED`, for the whole batch (nothing saved).
- Set, response 200 `{ "deliveries": [{ "id", "pricePerKg": 7.7613, "totalLei": 199000 }], "count": 4, "kg": 18160, "toast": "Prețuri salvate · 4 livrări · 18 160 kg intră în cost", "undoToken": "…", "asOf" }`. The rows get `priced_by` = the caller, `priced_at` = the audit row's `at` (one instant), `price_input` = the typed one. One audit row per batch (§4.10) and one live `price.set` `{ deliveryIds, count, kg }` (no lei, §9).
- Undo `{ undoToken }`: a malformed, tampered or non-price token → `400` on `undoToken`; after 23:59 of the save day → `409 STALE` *(proposed)* "Nu se mai poate anula: ziua salvării s-a încheiat."; another user's token → `403 FORBIDDEN`; any delivery of the batch no longer holding that save's prices (`priced_at` = the batch's audit `at`, `priced_by` = the caller; changed, priced again, deleted, already undone) → `409 STALE`, inside a closed series' cycle → `409 SERIES_CLOSED`, nothing changes. Success clears the five price columns, writes an audit `undo` (`same_day_author`, `old_values` = the prices) and a live `price.changed`, and answers `{ "deliveries": [ids], "toast": "Prețuri anulate · 4 livrări înapoi fără preț", "asOf" }` *(proposed Toast)*.
- Change `PATCH /api/deliveries/:id/price { pricePerKg | totalLei, reason }`: the price as in a batch (paths `pricePerKg` / `totalLei`); Motiv trimmed 1–200: missing → "Breeder 2 13.11.2026: scrie motivul ca să schimbi prețul din 7,76 în 7,74 lei/kg" (lei/kg, the new one derived when a total was typed), too long → §6.15. Unknown or deleted delivery → `404`; unpriced → `409 STALE`; inside a closed series' cycle → `409 SERIES_CLOSED`; the same price per kg and total as stored → `422 REFUSED` "Nu ai schimbat nicio cifră.". The row gets the caller, the instant and `price_from_register = false`; audit `price_change` with the Motiv, `changes` (lei/kg and total pairs) and `old_values` (the replaced price, who set it, whether it was "din registru"); live `price.changed`. Response 200 `{ "delivery": { "id", "pricePerKg": 7.74, "totalLei": 198453.6, "pricedBy": "Ion Rusu", "pricedAt" }, "toast": "Preț schimbat · Breeder 2 · 13.11.2026 · 7,74 lei/kg · 198 454 lei", "asOf" }` *(proposed Toast)*; no undo token (a change already carries a Motiv).

### 7.14 Export .xlsx (D5, D191; §10.1)
`GET /api/export?<same params as /api/table without before/count>&format=xlsx` → `200 application/vnd.openxmlformats-officedocument.spreadsheetml.sheet`, `Content-Disposition: attachment; filename="Hirbovat-Pasari-SAPT20-59.xlsx"`. Also `GET /api/export/production` and `/api/export/feed` for the report pages (one sheet per table/part). Viewer exports never contain lei.
*(proposed, M9)* `GET /api/export` takes `view` (`farm`, …), `farmId`, `period` and `grain` as `/api/table`; one sheet per tab (a whole cycle: five sheets), streamed with excelize. `Content-Type` is the OOXML spreadsheet type, `Content-Disposition: attachment` with an ASCII `filename` (no `filename*`), `Cache-Control: no-store`; the body starts with the ZIP magic `PK`. Errors before the first byte use the JSON error shape (400 `VALIDATION` with `issues[0].path`). `internal/export` is the only package that imports excelize; `periodtable` and `reports` do not import `export`. On the seed an export of a whole cycle takes p95 456 ms (budget 3 s), peak heap 17.7 MiB. *(proposed, M9)* **Sheets per route.** `/api/export`: one sheet per tab of the page, named "Rezumat", "Păsări", "Hrană", "Greutate", "Producție" (a whole cycle: all five; a tab: its own). `/api/export/production?farmId&cycleId&period`: "Producție" (the report table, every week of the period), "Ouat pe săptămâni" (the readout, when there is one) and "Indicatori" (the stats, when there are any); the viewer gets the same file (no price in the report). `/api/export/feed?farmId&period`: "Stoc", "Livrări", one "Consum" per farm (named "Consum {farm}" when several, cut to Excel's 31 characters and made unique with a numeric suffix " 2", " 3", … so the total stays ≤ 31), and "Cost" for the owner and the manager only (a viewer's file has no lei columns and no Cost sheet). Status leaves are written as words, "abatere" or "în normă". **File name**: `{Farm}-{Tab}-SAPT{from}-{to}.xlsx` (farm and tab folded to ASCII, case kept, every other run of characters one "-", first letter upper-cased; the production file's tab word is "Productie"); the feed export without a consumption table is `{Farm|Toate-fermele}-Hrana.xlsx`, with several farms `Toate-fermele-Hrana-{dd.mm.yyyy}-{dd.mm.yyyy}.xlsx`. **Errors**: `/api/export/production` with no laying farm 404 `NOT_FOUND` (nothing to export), and a growth farm in `farmId` is 400 `VALIDATION` on `farmId`, **not 422** (Q21 ruling: it is the same refusal as the report's, §7.11, and the request, not the data, is wrong).

### 7.15 Serii (B3, S18; D107–D109, D179)
| Route | Body / result |
|---|---|
| `GET /api/series` (owner) | series rows `{ name, year, status, ageAtPlacementDays, saptSpan: [1, 59], ageToday: 407, cycles: [ { farm, span: "07.10.2025–28.02.2026", saptSpan: [1, 21], open: false }, { farm: "Hîrbovăț", span: "din 22.02.2026", saptSpan: [20, 59], open: true } ], canClose, closeReason }` + the track |
| `POST /api/series` | `{ name, year, farmId, date, ageAtPlacementDays, rows: [ { sectionId, F, M } ], manualCycle?: { reason }, dryRun? }` → creates series + placement entry + auto cycle; dry-run returns the live line "La populare: vârstă 0 zile · SAPT 1." and "Ciclu nou la Telița, sapt. 1" / "ghid Ross 308 creștere" |
| `PATCH /api/series/:id/age` | `{ ageAtPlacementDays, reason, dryRun? }` → preview "Toate săptămânile Seriei 2026 se renumerotează (0 → 7 zile: azi SAPT 59 → SAPT 60) și se recompară cu ghidurile." |
| `POST /api/series/:id/close` | `{}` → only when no open cycle (§6.14 S8); afterwards read-only |

### 7.16 Ferme și secțiuni (B1, S19; D75, D110–D112)
| Route | Body |
|---|---|
| `GET /api/farms` (owner) | farms with type, guide, sections tree (active first, retired last), cycle lamp, `typeLocked` + reason |
| `POST /api/farms` | `{ name, type, guideId? }` |
| `PATCH /api/farms/:id` | `{ name?, type?, guideId? }` (guide → next cycle; Toast "Telița salvată · ghid Ross 308 creștere de la următorul ciclu al fermei") |
| `POST /api/farms/:id/sections` | `{ code, parentId? }` (each tree edit saves alone, D75) |
| `PATCH /api/sections/:id` | `{ code? }` rename (allowed with birds) or `{ moveBefore: sectionId \| null }` reorder among siblings |
| `POST /api/sections/:id/retire` | `{}` → §6.11 F8/F9; Dialog text "H5-2 nu mai apare în formulare și pe pagina fermei. Înregistrările ei din Seria 2026 rămân în rapoarte. O secțiune retrasă nu se mai poate reactiva." |

### 7.17 Ghiduri (B2, S20; D76, D113–D115, D180)
| Route | Body / result |
|---|---|
| `GET /api/guides` | `{ name, type, saptSpan: [19, 65], columns: [...], missing: ["greutatea", "masa oului"], usedBy: [ { farm, series, span, open } ] }` |
| `GET /api/guides/:id` | detail: used-by, per-indicator summary (SAPT range + gaps, first/max/last), weekly rows (♀/♂ pairs) |
| `POST /api/guides/preview` | multipart `file` (.xlsx/.csv) or `{ text }` (pasted TSV) + `type` + `replaceGuideId?` → `{ source: { name, format, type }, counts: { read: 51, valid: 48, refused: 3 }, rows: [ { line: 7, sapt: 4, sex: "F", values: {…}, status: "refused", errors: [ { cell: "body_weight_g", message: "Greutatea „#REF!” nu e număr. Scrie greutatea în grame." } ] } ], fileErrors: [], warnings: [ week-1 banner ], info: "Lipsurile nu blochează salvarea. …", canSave: false }` |
| `POST /api/guides` | `{ name, type, rows: [ { sapt, sex, feedG, bodyWeightG, mortalityCumPct, layPct, hatchingPct, eggWeightG } ], sourceFilename }` → re-validated server-side |
| `PUT /api/guides/:id/rows` | `{ rows, sourceFilename }` → replace in place (type fixed while used); Toast lists the cycles that compare against it |
| `DELETE /api/guides/:id` | unused only (§6.12 G15); Dialog "Ghidul și cele 94 de rânduri ale lui se șterg. Niciun ciclu nu îl folosește, deci nicio comparație nu se schimbă. …" |

### 7.18 Tipuri de hrană (S21; D116, D117)
Package `feedtypes` (§12.3). `GET /api/feed-types` (owner: all with `usedAt` farms, stock per farm; others: active only through bootstrap) · `POST /api/feed-types { name, forSex }` · `PATCH /api/feed-types/:id { name?, forSex?, active? }` (§6.13) · `DELETE /api/feed-types/:id` (unused only).

### 7.19 Utilizatori (A2, S22; D78, D118–D120)
| Route | Body / result |
|---|---|
| `GET /api/users` (owner) | `{ name, login, role, farms ("toate fermele" for owners), lastLoginAt, active, isSelf }`, active first; counts "4 utilizatori · 3 activi · 1 dezactivat" |
| `POST /api/users` | `{ name, login, role, farmIds }` → `201 { user, oneTimePassword: "mnpq6789rstu" }` (shown once, D78) |
| `PATCH /api/users/:id` | `{ name?, role?, farmIds? }` (login immutable; §6.10 U6) |
| `POST /api/users/:id/reset-password` | → `{ oneTimePassword }`; sessions revoked |
| `POST /api/users/:id/deactivate` · `/reactivate` | sessions revoked on deactivate; reactivate keeps the old password |
`Cache-Control: no-store` on every response that carries `oneTimePassword`; the value is never logged.

### 7.19b Same-day Anulează for setup saves (D108, D111, D116, D118, D122)
Every Toast of a setup save returns `undoToken` (HMAC-signed: audit row id + user id, valid until 23:59 of the save day). `POST /api/undo { undoToken }` (same user; owner or the manager who saved) reverts that one action and writes an audit row `undo`:
| Save | Undo does | Refused when *(proposed copy "Nu se mai poate anula: {obiect} are deja înregistrări.")* |
|---|---|---|
| farm create / edit | delete the new farm / restore name, type, guide | the farm has sections with records |
| section add / rename / reorder / retire | delete / old code / old order / un-retire (the one same-day exception to D75) | the new section has records |
| feed type add / edit / retire / reactivate | delete / old values / reactivate / retire again | the new type has deliveries or allocations; retiring again with stock > 0 |
| user add / edit / deactivate / reactivate | add → hard delete if the user never signed in and has no records, else deactivate; edit → old role/farms (sessions revoked again); deactivate ↔ reactivate | – |
| series create (D108) | delete series, its placement entry and auto cycle | any other record is dated in that cycle |
| manual new cycle | delete the manual cycle and reopen the previous one (`end_date = null`) | – (records follow by date) |
| prices (S12, D122) | §7.13 `prices/undo` | – |
| entries | §7.8 `undo` / `restore` | – |

### 7.20 Voice and live
- Voice: `POST /api/voice/stt` (audio), `GET /api/voice/stream` (WebSocket, optional live partials), `POST /api/voice/command` (transcript → action) — §8.
- Live: `GET /api/live` (SSE) — §9.

---

## 8. Voice commands (F1, D199 + notes 1–4; spec §8)

### 8.1 Architecture
```
browser (VoicePanel)                         Go API (internal/voice)                          providers
 mic → MediaRecorder (opus/webm; iOS mp4)  ──► POST /api/voice/stt  (or WS /api/voice/stream) ──► STT (ro-RO, streaming, EU)
                                           ◄── { transcript }  (partials over WS)
 transcript (editable) + screen context    ──► POST /api/voice/command ──► prompt + 81 intent tools ──► LLM (tool call, temp 0)
                                               validate: refs → role → farm → time window → never-list → existing saves
                                           ◄── action { navigate | answer | prefill | clarify | refuse | confirm | export | not_understood | client }
 client performs it through the same screen logic; data changes only through the normal endpoints (§7) when the USER presses Salvează
```
- **Server STT only.** The browser Web Speech API is not used: in Chrome it sends audio to a third party with no contract, which breaks the privacy rule ("not by the provider", open question 13), and it is missing on Firefox and unreliable in iOS home-screen apps. A typed command ("Scrie comanda") skips STT entirely.
- **The LLM never writes and never invents figures.** It only picks one intent and its parameters. Answers (Q-intents) are composed by the server from the same services the screens use (§8.7). Writes from voice don't exist: P-intents return a prefill; the user saves with the normal endpoint, which re-validates everything.

### 8.2 Endpoints
| Route | Request | Response |
|---|---|---|
| `POST /api/voice/stt` | `Content-Type: audio/webm;codecs=opus` (or `audio/mp4`, `audio/ogg`, `audio/wav`), body ≤ 1 MB, ≤ 20 s; header `X-Voice-Run: <uuid>` | `{ "transcript": "pune 3 găini moarte la H5.1", "durationSec": 3.8 }`; `503 VOICE_UNAVAILABLE` on provider failure |
| `GET /api/voice/stream` (WebSocket, optional; the upgrade is refused with 403 unless `Origin` equals the app origin and the session cookie is valid; one stream per user) | binary audio chunks (250 ms), then `{"type":"end"}` | `{"type":"partial","text":"pune trei găini"}` … `{"type":"final","text":"…"}` (the live transcript of the "Ascult…" state) |
| `POST /api/voice/command` | `{ runId, transcript, edited: bool, context }` or `{ runId, pending, choice }` (a clarification chip) | `{ runId, transcript, normalized, action }` (§8.5) |
Audio lives only in request memory (never on disk, never in logs) and is discarded after the STT call; the client keeps it in memory only to retry a failed transcription (spec §8 "Reîncearcă").

**Go realisation of the voice endpoints** (package `voice`):
- `POST /api/voice/stt`: `http.MaxBytesReader(w, r.Body, 1<<20)` and `io.ReadAll` into a `[]byte` that is passed to `STTProvider.Transcribe` and then dropped (no temp file, no logging of the body); `Content-Type` must be one of the four audio types; `X-Voice-Run` must parse as a UUID; the provider call runs under `context.WithTimeout(r.Context(), 6*time.Second)`; duration over 20 s → 400 (the provider's reported duration or the container header, verify per provider).
- `GET /api/voice/stream` (WebSocket, library `github.com/coder/websocket`): the auth middleware runs **before** the upgrade (no session → 401, no upgrade); then `websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{appHost}})` — the library refuses a cross-origin `Origin` unless it matches the patterns, which is the CSWSH check (§11.4); verify option names at implementation. One stream per user: a `sync.Map` of user id → active stream; a second upgrade while one is open → `409` before `Accept`. Limits: `conn.SetReadLimit(64 << 10)` per message (a 250 ms opus chunk is a few KiB), ≤ 1 MiB of audio in total and ≤ 20 s wall time per stream (`context.WithTimeout`), 25 s idle (each `Read` gets its own deadline context), then `conn.Close(websocket.StatusPolicyViolation, "limit")`. The handler clears the server's write deadline for this connection (`http.NewResponseController(w).SetWriteDeadline(time.Time{})` before `Accept`; §9 explains why). Messages out: `wsjson.Write(ctx, conn, partial)`; binary frames in go straight to `STTStream.Write`.
- `POST /api/voice/command`: `VoiceCommandRequest` → pipeline (§8.6) → `VoiceCommandResponse`; whole run under a 10 s context (LLM 8 s inside it).
```go
type VoiceCommandRequest struct {
	RunID      uuid.UUID     `json:"runId"`
	Transcript string        `json:"transcript"` // ≤ 500 characters (runes), else 400
	Edited     bool          `json:"edited"`
	Context    *VoiceContext `json:"context"` // required unless Pending is set
	Pending    *string       `json:"pending"` // signed clarify token (60 s)
	Choice     *string       `json:"choice"`  // the chip label chosen
}
type VoiceContext struct {
	Screen  string       `json:"screen"` // "S6"
	Tab     *string      `json:"tab"`
	Panel   *string      `json:"panel"`
	Sheet   *string      `json:"sheet"`
	Scope   VoiceScope   `json:"scope"`   // seriesId, farmId, cycleId, sectionId (all *uuid.UUID)
	Filters VoiceFilters `json:"filters"` // period, grain, types, detail, loadedSaptFrom
	Form    *VoiceForm   `json:"form"`    // name, date, mode, values map[string]json.RawMessage
	Client  VoiceClient  `json:"client"`  // device, now (informational only: the server uses its own clock)
}
type VoiceCommandResponse struct {
	RunID      uuid.UUID `json:"runId"`
	Transcript string    `json:"transcript"`
	Normalized string    `json:"normalized"`
	Action     Action    `json:"action"`
}

// Action is one of the concrete action structs of §8.5; each writes its own "type".
type Action interface{ actionType() string }
type NavigateAction struct {
	Type  string            `json:"type"` // "navigate"
	Route string            `json:"route"`
	Query map[string]string `json:"query,omitzero"`
	Toast string            `json:"toast"`
	Undo  bool              `json:"undo"`
}
type PrefillAction struct {
	Type         string            `json:"type"` // "prefill"
	Form         string            `json:"form"`
	Route        string            `json:"route"`
	Query        map[string]string `json:"query"`
	Mode         string            `json:"mode"`    // new | edit | correct
	EntryID      *uuid.UUID        `json:"entryId"` // null for mode new
	Fields       []PrefillField    `json:"fields"`
	Banner       Banner            `json:"banner"`
	Normalized   string            `json:"normalized"`
	Focus        string            `json:"focus"`
	ContinueWith *ContinueWith     `json:"continueWith,omitzero"`
	VoiceToken   string            `json:"voiceToken"`
}
type PrefillField struct {
	Path     string          `json:"path"`     // "sections.H5.1.F.mortality"
	Value    json.RawMessage `json:"value"`    // number, string or bool as the form field takes it
	Previous json.RawMessage `json:"previous"` // null when the field was empty
	Label    string          `json:"label"`
}

// AnswerAction, ClarifyAction, RefuseAction, ConfirmAction, ExportAction, NotUnderstoodAction, ClientAction follow the
// JSON of §8.5 field for field in the same way.
```

### 8.3 Context sent with every command (client → server)
```json
{ "screen": "S6", "tab": null, "panel": null, "sheet": null,
  "scope": { "seriesId": "…", "farmId": "…hirbovat", "cycleId": "…", "sectionId": null },
  "filters": { "period": "cycle", "grain": "day", "types": ["mortalitate"], "detail": "farm", "loadedSaptFrom": 56 },
  "form": { "name": "zilnic", "date": "2026-11-18", "mode": "new", "values": { "H5.1.F.mortality": 2 } },
  "client": { "device": "phone", "now": "2026-11-18T08:20:00+02:00" } }
```
The server adds (never trusting the client for these): user name and role, the user's farms with section codes (halls with compartments), today `2026-11-18`, today's SAPT per open cycle (59), the last 14 days with weekdays (for "ieri", "pe 13 noiembrie"), active feed types with for-sex, guides (owner), series names, user names (owner only), the role's allowed intents.

### 8.4 Prompt and tools
- **System prompt** (static part cached with prompt caching): what Impex Line is; "pick exactly one tool"; "never invent or compute a figure; copy spoken numbers as digits"; Romanian number words (§8.8); section normalisation ("ha cinci punct unu", "hala cinci compartimentul unu", "H cinci unu" → `H5.1`; "ha cinci liniuță unu" → `H5-1`; "hala cinci" / "H5" → the hall `H5`); farms ("Hirbovat" → Hîrbovăț, "Telita" → Telița); sex words (găini/găină/femele → F, cocoși/cocoș/masculi → M, păsări → both); dates relative to today; weeks ("săptămâna asta" = current SAPT, "săptămâna trecută" = SAPT − 1); record words (moarte/mortalitate/au murit; sacrificate; eroare de sexare; transfer/mută; vânzare/am vândut; hrană/grame/porție; livrare/am primit; cântărire/greutate/CV/uniformitate/probă; ouă/categoria unu/incubabile/jos/masa medie; preț/lei pe kilogram); "a phrase naming two forms: fill the first, put the second in `alsoAsked`"; "if a needed value is ambiguous call `clarify`; if nothing fits call `neinteles`". Dynamic part: the context above.
- **Tools**: one tool per intent (81, named by id, e.g. `P01_mortalitate`) plus `clarify` and `neinteles`; `tool_choice` = any (must call one); `temperature = 0`; strict JSON schemas (no extra properties). Enum values that depend on the user (farm names, section codes, feed types, guides, series, user names) are injected per request as `enum` lists so the model can't invent an entity.
- **Typing rule**: schemas carry types, not business ranges (grams 1–300, counts ≤ alive, age 0–140 are checked by the form after prefill), so a misheard number reaches the form and shows the form's own refusal instead of being silently "fixed" by the model.

**Shared definitions** (JSON Schema `$defs`; `?` = optional property, everything else required; `additionalProperties: false` everywhere):
```json
{ "Farm":     { "type": "string", "enum": ["Hîrbovăț", "Telița"] },
  "Section":  { "type": "string", "enum": ["H5", "H5.1", "H5.2", "H6", "H6.1", "H6.2", "H7", "H7.1", "H7.2", "H1", "H2", "H3", "H5-1", "H5-2"] },
  "Sex":      { "type": "string", "enum": ["F", "M", "both"] },
  "Date":     { "type": "string", "format": "date" },
  "Tab":      { "type": "string", "enum": ["rezumat", "pasari", "hrana", "greutate", "productie"] },
  "Period":   { "type": "object", "properties": { "kind": { "enum": ["cycle", "weeks", "interval", "all"] }, "weeks": { "type": "integer" }, "from": { "$ref": "#/$defs/Date" }, "to": { "$ref": "#/$defs/Date" } }, "required": ["kind"] },
  "Week":     { "type": "object", "properties": { "sapt": { "type": "integer" }, "relative": { "enum": ["current", "previous"] } } },
  "Cycle":    { "type": "object", "properties": { "kind": { "enum": ["current", "previous", "by_series"] }, "series": { "type": "string" } }, "required": ["kind"] },
  "Record":   { "type": "string", "enum": ["mortalitate", "sacrificare", "eroare_sexare", "transfer", "populare", "vanzare", "hrana", "livrare", "cantarire", "oua", "pret"] },
  "Form":     { "type": "string", "enum": ["zilnic", "hrana_zilnica", "cantarire", "transfer", "vanzare", "livrare"] },
  "Count":    { "type": "integer" },
  "Num":      { "type": "number" },
  "Reason":   { "type": "string", "enum": ["boala", "schiopatare", "altul"] },
  "Motiv":    { "type": "string" },
  "FeedType": { "type": "string", "enum": ["Breeder 2", "Cocoși"] },
  "Delivery": { "type": "object", "properties": { "date": { "$ref": "#/$defs/Date" }, "farm": { "$ref": "#/$defs/Farm" }, "feedType": { "$ref": "#/$defs/FeedType" }, "kg": { "$ref": "#/$defs/Num" } }, "required": ["date"] } }
```
Section codes are unique only **within** a farm (Telița H6 is a section, Hîrbovăț H6 a hall): the enum is the union of the caller's codes and the server resolves a code with the farm (named, or from context; a code that exists in two of the caller's farms and no farm given → `clarify` "La ce fermă?").

Full expansion of one intent (the rest follow the same mapping):
```json
{ "name": "P01_mortalitate", "description": "Pune mortalitatea în Zilnic (nu salvează).", "input_schema": { "type": "object", "additionalProperties": false,
  "properties": { "farm": { "$ref": "#/$defs/Farm" }, "date": { "$ref": "#/$defs/Date" },
    "items": { "type": "array", "minItems": 1, "items": { "type": "object", "additionalProperties": false,
               "properties": { "section": { "$ref": "#/$defs/Section" }, "sex": { "$ref": "#/$defs/Sex" }, "count": { "$ref": "#/$defs/Count" } }, "required": ["section", "sex", "count"] } },
    "alsoAsked": { "$ref": "#/$defs/Form" } },
  "required": ["items"] } }
```

### 8.5 The 81 intents: parameters, server action, roles
Mode: **I** imediat (navigate/filter + Toast with Anulează; export without) · **R** răspuns · **P** precompletează · **C** confirmă. Roles as spec §8 (vet · viewer · manager · owner; "viewer+" = viewer, manager, owner). Every parameter falls back to the context defaults (§8.6). `alsoAsked: Form?` is accepted on every P-intent.

| Id · tool | Parameters | Server builds | Mode · roles |
|---|---|---|---|
| N01 acasa | – | navigate `/acasa` | I · all |
| N02 inregistreaza | – | client `open_register_menu` | I · vet, manager, owner |
| N03 deschide_formular | form: Form, farm?, date? | navigate to the blank form | I · per form (§3) |
| N04 seria | series?: string, tab?: Tab | navigate S3 | I · viewer+ |
| N05 ferma | farm?, cycle?: Cycle, tab?: Tab | navigate S4 | I · viewer+ |
| N06 sectiune | section, farm?, tab? | navigate S5 (hall → hall page) | I · viewer+ |
| N07 tab | tab | navigate current scope + tab | I · viewer+ |
| N08 rapoarte_productie | farm?, period?: Period | navigate S14 | I · viewer+ |
| N09 rapoarte_hrana | part?: stoc\|livrari\|consum\|cost, farm? | navigate S11#part (cost: manager, owner) | I · viewer+ |
| N10 preturi | – | navigate S12 | I · owner |
| N11 introdus_azi | – | navigate S15 | I · vet, manager, owner |
| N12 lipsesc_date | farm?, date? | navigate S2 focus Lipsesc date (owner/viewer: De verificat) | I · all |
| N13 istoric | – | navigate S17 | I · manager, owner |
| N14 setari_pagina | page: utilizatori\|ghiduri\|tipuri_hrana\|ferme\|serii | navigate S18–S22 | I · owner |
| N15 setari_element | page, item: string | navigate to the item panel/detail | I · owner |
| N16 inapoi | what: back\|close_panel | client command | I · all |
| N17 cont | – | client `open_account` | I · all |
| F01 perioada | period: Period | navigate with `period` ("8 săpt." = weeks:8; on S3 → clarify Telița · Hîrbovăț) | I · viewer+ |
| F02 pas | grain: zi\|sapt | navigate with grain | I · viewer+ |
| F03 detaliu | detail: ferma\|hale\|compartimente, section? | navigate with detail | I · viewer+ |
| F04 tipuri | types: Record[], mode: only\|add\|remove | navigate with chips (phone: single) | I · viewer+ |
| F05 ciclu | cycle: Cycle, farm? | navigate S4 cycleId | I · viewer+ |
| F06 serie | series: string | navigate series selector | I · viewer+ |
| F07 ferma_rapoarte | farm | navigate S14/S11 farm filter | I · viewer+ |
| F08 incarca_saptamani | times?: integer, untilStart?: boolean | client `load_more` × n | I · viewer+ |
| F09 saptamana | sapt: integer, open: boolean | client `toggle_week` | I · viewer+ |
| F10 zi | date, section?, tab? | navigate with the day loaded, open, focused | I · viewer+ |
| F11 inregistrare | record: Record, date?, section? | navigate to the row (Jurnal / S11 Livrări) | I · viewer+ |
| F12 filtre_istoric | user?: string, farm?, types?: Record[], period? | navigate S17 filtered | I · manager, owner |
| F13 fara_pret | – | navigate S11 Livrări fără preț (owner: S12) | I · manager, owner |
| F14 reset_filtre | – | navigate Ciclul curent · Zi · Fermă · all chips | I · viewer+ |
| F15 mai_vechi | – | client `journal_older` | I · viewer+ |
| Q01 pasari_in_viata | farm?, section?, sex?, date? | answer + open S4/S5 Rezumat (vet: own sections today, opens Zilnic) | R · all |
| Q02 ouat_ghid | farm?, hall?: Section, week?: Week, date? | answer + open S14 | R · viewer+ |
| Q03 mortalitate | farm?, section?, period?, sex?, cumulative?: boolean | answer + S4 Păsări chip Mortalitate | R · viewer+ |
| Q04 hrana_data | farm?, section?, date?, sex?, measure?: grame\|kg | answer + S4 Hrană (vet: S7) | R · all |
| Q05 stoc | farm?, feedType?, measure?: kg\|zile | answer + S11 Stoc | R · viewer+ |
| Q06 greutate | section, farm?, sex? | answer + S5 Greutate | R · viewer+ |
| Q07 oua_categorii | farm?, hall?, date?, week?, category?: total\|incubabile\|jos\|cat1\|cat2\|cat3 | answer + S4 Producție, Detaliu Hale | R · viewer+ |
| Q08 cost | farm?, cycle?, measure?: total\|pe_pasare\|pe_ou | answer + S11 Cost | R · manager, owner |
| Q09 saptamana_varsta | farm? | answer, no navigation | R · all |
| Q10 ce_lipseste | farm?, date? | answer + S2 Lipsesc date / De verificat | R · all |
| Q11 de_verificat | farm? | answer + S2 / S4 De verificat | R · viewer+ |
| Q12 livrari_fara_pret | – | answer + S12 (manager: S11 Livrări) | R · manager, owner |
| Q13 ce_am_salvat | form?, date? | answer + S15 | R · vet, manager, owner |
| Q14 cine_a_modificat | record?: Record, date?, section?, farm? | answer + S17 filtered | R · manager, owner |
| Q15 ciclu_ghid | farm?, ask?: ghid\|inceput\|ambele | answer + S4 header | R · viewer+ |
| Q16 sacrificari_vanzari_transferuri | type: sacrificare\|vanzare\|transfer, farm?, section?, period?, sex? | answer + S4/S5 Păsări with that chip | R · viewer+ |
| Q17 livrari_perioada | farm?, feedType?, period? | answer + S11 Livrări (lei: manager, owner) | R · viewer+ |
| P01 mortalitate | farm?, date?, items: [{section, sex, count}] | prefill S6 | P · vet (today), manager, owner |
| P02 sacrificare | farm?, date?, items: [{section, sex, count, reason?: Reason}] | prefill S6 (+ clarify "Ce motiv are sacrificarea?" → Boală · Șchiopătare · Altul) | P · same |
| P03 eroare_sexare | farm?, date?, items: [{section, sex, signedCount: integer}] | prefill S6, Mai mult open | P · same |
| P04 oua | farm?, date?, hall: Section, floor?, cat1?, cat2?, cat3?, hatching?: Count, avgWeightG?: Num | prefill the hall's Ouă group | P · same |
| P05 fara_pierderi | farm?, date?, sections?: Section[], all?: boolean | prefill "Fără pierderi azi" | P · same |
| P06 grame | farm?, date?, rows: [{section?: Section, sex, g: Num}] (no section = every row of that sex) | prefill S7 rows (count as confirmed) | P · same |
| P07 copiaza_ieri | farm?, date? | prefill S7 with yesterday | P · same |
| P08 tip_hrana | farm?, date?, rows: [{section?, sex?, feedType}] | prefill S7 Select | P · same |
| P09 cantarire | section, farm?, date?, sex?, weightG?, cvPct?, uniformityPct?, sampleSize? | prefill S8 | P · same |
| P10 transfer | from: Section, to: Section, fromFarm?, toFarm?, date?, F?: Count, M?: Count, all?: boolean | prefill S9 + dry-run preview | P · manager, owner |
| P11 vanzare | farm?, date?, rows?: [{section, F?, M?, all?}], allSections?: boolean, totalF?, totalM?, buyer?, note? | prefill S10 (an unsplit total goes to the Banner: "Ai spus ♀ 1 831 · ♂ 289 în total; scrie-le pe secțiuni.") | P · manager, owner |
| P12 livrare | farm?, date?, feedType?, sex?, kg?: Num, note? | prefill S13 (never a price) | P · manager, owner |
| P13 pret_livrare | delivery: Delivery, pricePerKg?: Num, totalLei?: Num | prefill the S12 row | P · owner |
| P14 modifica_pret | delivery: Delivery, pricePerKg?, totalLei?, motiv?: Motiv | prefill the S11 Modifică row | P · owner |
| P15 corecteaza | record: {type: Record, date, section?, farm?}, changes: [{section?, sex?, field: CorrField, value: Num, previous?: Num}], motiv?; `CorrField` enum: `mortalitate`, `sacrificare`, `motiv_sacrificare`, `eroare_sexare`, `jos`, `cat1`, `cat2`, `cat3`, `incubabile`, `masa_medie_ou`, `g_pasare`, `tip_hrana`, `masa_medie`, `cv`, `uniformitate`, `proba`, `transfer_gaini`, `transfer_cocosi`, `vanzare_gaini`, `vanzare_cocosi`, `livrare_kg` (the server refuses a field that the record's kind doesn't have) | prefill S16 for the whole save (marked "modificat" + VoiceMark) | P · manager, owner |
| P16 editeaza_azi | form: Form, + the matching P01–P09 parameters | prefill the form in Editează (own save from today only; else → P15) | P · vet (own, until 23:59), manager (own), owner (own) |
| P17 ciclu_nou | farm?, date?, guide?: string, motiv? | open the B4 form Dialog prefilled | P · manager, owner |
| P18 schimba_ghid | farm?, guide? | open its form Dialog prefilled | P · manager, owner |
| P19 serie_noua | name?, year?: integer, farm?, date?, ageDays?: integer, rows?: [{section, F?, M?}] | prefill S18 form | P · owner |
| P20 varsta_populare | days: integer, series?, motiv? | open the age Dialog prefilled | P · owner |
| P21 utilizator_nou | name?, login?, role?: vet\|viewer\|manager\|owner, farms?: Farm[] | prefill the S22 add panel (never a password) | P · owner |
| P22 rol_ferme | user: string, role?, addFarms?: Farm[], removeFarms?: Farm[] | prefill the user panel | P · owner |
| P23 ferma_sectiuni | action: ferma_noua\|adauga_sectiune\|redenumeste, farm?, type?, guide?, code?, parent?: Section, name? | prefill S19 | P · owner |
| P24 ghid_nou | name?, type? | open Importă ghid prefilled (file/paste by hand) | P · owner |
| P25 tip_hrana_nou | name?, forSex?: Sex | prefill S21 panel | P · owner |
| P26 inchide_seria | series: string | open S18 with Închide seria focused (no Dialog) | P · owner |
| P27 editeaza_tip_hrana | feedType, name?, forSex? | prefill S21 panel (never retire) | P · owner |
| P28 inlocuieste_ghid | guide: string | open the guide's Înlocuiește page | P · owner |
| X01 exporta | – | export of the current screen's filters (whole period) | I (no Anulează) · viewer+ where Exportă exists |
| X02 iesi | – | confirm "Ieși din cont?" Ieși · Rămâi | C · all |
| X03 anuleaza | – | client `undo_last_voice` | I · all |
| X04 ajutor | – | answer with 4 examples for this screen and role | R · all |
| clarify | question: string, options: string[] (≤ 3) | clarify | – |
| neinteles | heard: string | not_understood with 2 examples for screen + role | – |

**Action shapes** returned by `/api/voice/command`:
```json
{ "type": "navigate", "route": "/ferme/hirbovat/sectiuni/h5", "query": { "tab": "pasari", "types": "mortalitate", "period": "weeks:8" },
  "toast": "Am deschis Hîrbovăț › H5 · Păsări: Mortalitate, 8 săpt.", "undo": true }
{ "type": "answer", "text": "Sapt. 59 (2 din 7 zile): ouat 40,4%, ghid 57,6%, sub ghid cu 17,2 puncte.", "lamp": { "status": "warn", "word": "abatere" },
  "navigate": { "route": "/rapoarte/productie", "query": { "farmId": "…" } }, "opened": "Am deschis Rapoarte · Producție" }
{ "type": "prefill", "form": "zilnic", "route": "/inregistreaza/zilnic", "query": { "farmId": "…", "date": "2026-11-18" }, "mode": "new", "entryId": null,
  "fields": [ { "path": "sections.H5.1.F.mortality", "value": 3, "previous": null, "label": "H5.1 · ♀ Mortalitate 3" },
              { "path": "sections.H5.1.M.mortality", "value": 1, "previous": null, "label": "♂ Mortalitate 1" } ],
  "banner": { "title": "Am completat din ce ai spus. Verifică și salvează.", "summary": "2 câmpuri: H5.1 · ♀ Mortalitate 3 · ♂ Mortalitate 1" },
  "normalized": "Zilnic · Hîrbovăț · 18.11.2026 · H5.1 · ♀ Mortalitate 3", "focus": "sections.H5.1.F.mortality",
  "continueWith": { "form": "hrana_zilnica", "label": "Continuă cu Hrană zilnică" } }
{ "type": "clarify", "question": "La care secțiune din H5?", "options": [ { "label": "H5.1" }, { "label": "H5.2" } ], "other": null, "pending": "<signed token>" }
{ "type": "refuse", "message": "Pentru zilele trecute cere managerului.", "banner": "info", "chip": { "label": "Deschide Introdus azi", "route": "/inregistreaza/introdus-azi" } }
{ "type": "confirm", "question": "Ieși din cont?", "options": [ { "label": "Ieși", "client": "logout" }, { "label": "Rămâi" } ] }
{ "type": "export", "url": "/api/export?…", "toast": "Export .xlsx descărcat · Hîrbovăț · Păsări · sapt. 20–59" }
{ "type": "not_understood", "message": "Nu am înțeles „pune trei la hala”.", "examples": [ "pune 3 găini moarte la H5.1", "ce lipsește azi?" ] }
{ "type": "client", "command": "load_more", "times": 1, "toast": "Am încărcat sapt. 52–55" }
```
`prefill` also carries `voiceToken` = HMAC-SHA256(server secret, runId ‖ userId ‖ form ‖ sha256(transcript) ‖ exp), `exp` = now + 10 min. `prefill.mode`: `new`; `edit` (the caller's own save from today, D07); `correct` (a past save or someone else's today, manager/owner, D70 B; Motiv filled only if spoken); a vet on someone else's save → `refuse` (D71). A field that already held a typed value different from the spoken one is replaced and carries `previous` ("din voce · înainte 2"). `pending` is an HMAC-signed token (60 s) with the resolved intent so a chip choice resumes without another LLM call; "Alta…" (`other.selector`: `section`, `farm`, `feedType`) opens the screen's own selector.

**Signed tokens in Go** (package `platform/tokens`, standard library only: `crypto/hmac`, `crypto/sha256`, `crypto/hkdf`, `encoding/base64`). One helper signs every short-lived token of the API — `voiceToken` (10 min), clarify `pending` (60 s), setup `undoToken` (until 23:59, §7.19b), price `undoToken` (§7.13) — each with its own key derived from `APP_SECRET` (§11.10) by HKDF-SHA256 with a purpose label (`"il voice-token v1"`, `"il voice-pending v1"`, `"il undo v1"`), so a token of one kind never verifies as another. *(proposed, M4 D4)* The price `undoToken` carries the fields `"price" | auditId | userId` (the batch's `price_set` audit row) and expires at 00:00 Europe/Chisinau after the save day (`time.Date` in the zone, so a 23- or 25-hour day is right); the setup undo (M10) shares the `"il undo v1"` key, and the first field keeps one kind from verifying as the other.
```go
// voiceToken = base64url(payload) + "." + base64url(HMAC-SHA256(key, payload))
// payload    = runId "|" userId "|" form "|" hex(sha256(transcript)) "|" exp (unix seconds)
func SignVoice(key []byte, runID, userID uuid.UUID, form, transcript string, exp time.Time) string {
	sum := sha256.Sum256([]byte(transcript))
	payload := strings.Join([]string{runID.String(), userID.String(), form, hex.EncodeToString(sum[:]),
		strconv.FormatInt(exp.Unix(), 10)}, "|")
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return b64.EncodeToString([]byte(payload)) + "." + b64.EncodeToString(mac.Sum(nil)) // b64 = base64.RawURLEncoding
}

// VerifyVoice recomputes the MAC over the decoded payload and compares with hmac.Equal (constant time), then checks
// exp > now, userId = the caller, form = the endpoint's form, and the hash = sha256 of the voiceTranscript sent with the
// save. Any failure → the transcript is dropped and the save is recorded as manual (§8.9); never an error to the client.
```
The token carries a hash, not the transcript, so it reveals nothing; `transcript` is the text as finally sent (an edited transcript gets a new run and a new token).

### 8.6 Server validation pipeline (in this order)
1. **Defaults** from context: no farm → the scope's farm, else the user's only farm, else `clarify` "La ce fermă?" (Telița · Hîrbovăț); no date → today; "săptămâna asta" → the scope's current SAPT.
2. **Resolve references**: farm/section/feed type/guide/series/user against the caller's visible entities (diacritics-insensitive). A hall where a compartment is needed → `clarify` "La care secțiune din H5?" with its compartments (> 3 → the 3 with birds first + "Alta…"). A record (P15, F11, Q14) → the save that holds that value (type, date, section).
3. **Role** of the intent (table above) → `refuse` with the screen's sentence ("Nu ai acces la Istoric modificări.").
4. **Farm scope** → `refuse` "Nu ai acces la această fermă."
5. **Time window** (§3.2): vet + date ≠ today on a P-intent → `refuse` "Pentru zilele trecute cere managerului." + chip "Deschide Introdus azi"; vet own entry after 23:59 → the S15 reason.
6. **Never list** (§3.4) → `refuse` "Vocea nu salvează. Verifică formularul și apasă Salvează." / "Vocea nu șterge. Deschide înregistrarea și apasă Șterge." / "Parolele nu se spun cu voce." / prices for vet/viewer → the role refusal; a price with a manager's delivery → "Prețul îl adaugă proprietarul în Prețuri hrană."
7. **Existing data** (P01–P09): the day already saved → `edit` / `correct` / `refuse` as above.
8. **Required fields not given** (Motiv of a cull, a correction's Motiv) stay empty for the form's own refusal; a cull reason is asked first as `clarify` (3 choices).
9. Build the action. Figures for Q-intents come from the services of §5 with the caller's visibility (no lei for vet/viewer).

### 8.7 Answer templates (Q-intents)
Server-side Romanian templates; figures formatted per §11.3; status as Lamp + word.
| Intent | Template (examples on 18.11.2026) |
|---|---|
| Q01 | "La Hîrbovăț sunt azi ♀ 12 561 găini și ♂ 794 cocoși (18.11.2026, sapt. 59)." |
| Q02 | "Sapt. 59 (2 din 7 zile): ouat 40,4%, ghid 57,6%, sub ghid cu 17,2 puncte." + abatere; day: "Ieri, 17.11.2026: ouat 39,7%, ghid 57,6%." *(proposed)* |
| Q03 | "Sapt. 59: au murit ♀ 10 găini și ♂ 0 cocoși. Mortalitate cumulată ♀ 5,7% (ghid 7,25%), ♂ 34,7%." *(proposed)* |
| Q04 | "Azi: ♀ 160 g (ghid 157 g) · ♂ 141–144 g (ghid 156 g); ♀ 2 303,2 kg · ♂ 154,7 kg." *(proposed)* |
| Q05 | "Stoc Hîrbovăț: Breeder 2 31 665 kg, 13,2 zile (până pe 01.12.2026) · Cocoși 1 781 kg, 10,4 zile." *(proposed)* |
| Q09 | "SAPT 59 · vârstă 407 zile · 18.11.2026" |
| Q16 | "Sapt. 58: vândute ♀ 10 546 · ♂ 749." |
| Q17 | "13.11.2026: 25 640 kg." |
| others | one sentence of the same shape *(proposed)*: subject · period · figures · guide · status |
Answers are written only (no speech synthesis); they use only figures the user may see on the screen that opens.

### 8.8 Romanian numbers and codes
The model converts; the server re-checks with a deterministic `voice.ParseRoNumber()` on the transcript span the model cites (`sourceText` optional property on numeric params) and, on disagreement, prefers the deterministic value and marks the field. Test table:
| Spoken | Value |
|---|---|
| "trei" / "trei găini" | 3 |
| "două sute cincizeci" | 250 |
| "o mie opt sute treizeci și unu" | 1 831 |
| "douăzeci și cinci de mii șase sute patruzeci de kilograme" | 25 640 kg |
| "doi virgulă patruzeci și unu" | 2,41 |
| "o sută șaizeci de grame" | 160 g |
| "nouă lei douăzeci și doi" | 9,22 lei |
| "zero" / "niciuna" / "nimic" | 0 (never empty) |
| "ha cinci punct unu", "hala cinci compartimentul unu", "H cinci unu" | H5.1 |
| "ha cinci liniuță unu" | H5-1 (Telița) |
| "hala cinci", "H5" | H5 (hall → clarify where a compartment is needed) |
| "săptămâna cincizeci și opt" / "SAPT 58" | SAPT 58 |
| "alaltăieri", "pe 13 noiembrie", "de pe 1 până pe 15 noiembrie" | 16.11.2026; 13.11.2026; interval 01.11–15.11.2026 |

### 8.9 Privacy, limits, cost
- Audio: memory only, discarded after STT; provider contract must guarantee no retention and no training (open question 13). Transcripts: not stored for navigate/filter/answer; for a save, the client sends `source: "voice"` + `voiceTranscript` + `voiceToken` only when ≥ 1 "din voce" mark is still on the form; the server verifies the token (signature, not expired, same user, same form, transcript hash) and only then stores the transcript in `audit_log` (`source = voice`) and nowhere else; an invalid or missing token → the transcript is dropped and the save is `manual` (no error). Server logs carry `runId`, intent id, timings — never transcript or audio. First-use notice (client): "Ce spui nu se păstrează. Dacă salvezi un formular completat din voce, textul comenzii rămâne în Istoric modificări."
- Limits (`app_setting`): ≤ 20 s audio, ≤ 1 MB, ≤ 500 characters per transcript, ≤ 10 commands per minute and ≤ 200 per day per user → `429` *(proposed)* "Ai folosit comenzile vocale de azi. Poți scrie sau apăsa în continuare." (open question 14).
- Cost: `voice_usage` per user/day (commands, audio seconds, tokens). Estimate at implementation from current provider prices: per command ≈ (STT price × ~5 s) + (LLM input ≈ 8–15 k cached tool tokens + 1 k context, output ≈ 150 tokens); prompt caching of the static tool list is required to keep it low.
- Timeouts: STT 6 s, LLM 8 s, whole run 10 s → the client shows the error state (spec §8 step 6).

### 8.10 Fallbacks
- STT failure → `503 VOICE_UNAVAILABLE`; the panel shows "Comanda nu s-a trimis: „…”." / "Verifică conexiunea la internet, apoi apasă Reîncearcă. Ce ai spus rămâne scris mai jos." The typed path still works.
- LLM failure/timeout → a deterministic **fast path** handles the common navigation intents without the model (N01, N05–N09, N11–N14, F01, F02, F08, F14, X01–X04 via a keyword grammar: "deschide|arată|du-mă" + page words + farm/section codes + period words); anything else → `503`.
- The fast path also runs **before** the LLM for exact matches ("deschide Acasă"), saving cost and latency.

### 8.11 Provider-agnostic interfaces (Go), the generated tool list, and recommendation
```go
package voice

type STTOptions struct {
	Language string   // "ro-RO"
	Hints    []string // the caller's farm names, section codes, feed types (phrase boosting where supported)
}
type Transcript struct {
	Text        string
	DurationSec float64 // reporting only (voice_usage.audio_seconds), never money
}
type STTProvider interface {
	Name() string
	Transcribe(ctx context.Context, audio []byte, mime string, opts STTOptions) (Transcript, error)
}

// Optional: a provider that streams implements this too (checked with a type assertion).
type STTStreamer interface {
	Stream(ctx context.Context, mime string, opts STTOptions) (STTStream, error)
}
type STTStream interface {
	Write(chunk []byte) error // binary audio chunk from the WebSocket
	CloseSend() error         // client sent {"type":"end"}
	Events() <-chan STTEvent  // closed after the final event or on error
	Err() error
}
type STTEvent struct {
	Final bool // false = partial
	Text  string
}

type ToolDef struct {
	Name        string // "P01_mortalitate", "clarify", "neinteles"
	Description string
	InputSchema json.RawMessage // JSON Schema, additionalProperties false everywhere
}
type IntentInput struct {
	System     string // static part (cacheable) + the dynamic context of §8.3, as the provider needs it
	Context    json.RawMessage
	Tools      []ToolDef
	Transcript string
}
type IntentResult struct {
	Tool  string
	Args  json.RawMessage // validated against the tool's schema by the pipeline before use
	Usage Usage           // input/output/cached tokens → voice_usage
}
type IntentProvider interface {
	Name() string
	Parse(ctx context.Context, in IntentInput) (IntentResult, error)
}
```
Implementations live in `internal/voice/providers/<name>` and are chosen by `STT_PROVIDER` / `INTENT_PROVIDER` (§11.10); `providers/fake` returns scripted results for tests and CI. Errors and timeouts from either interface map to `503 VOICE_UNAVAILABLE` (STT) or to the fast path / 503 (intent, §8.10).

**The action catalogue and the per-user tool schemas.** The 81 intents of §8.5 plus `clarify` and `neinteles` are static Go data in `internal/voice/catalogue.go`: one `Intent{ID, Tool, Description, Mode, Roles, Params}` per row, where `Params` is built with a few schema helpers (`obj(req("items", arr(obj(req("section", ref("Section")), req("sex", ref("Sex")), req("count", ref("Count")))))), opt("farm", ref("Farm")), …)`) and `ref` points into the shared definitions of §8.4. Per command, `voice.BuildTools(principal, visible)`:
1. keeps only the intents allowed for the caller's role (§8.5 roles column), plus `clarify` and `neinteles`;
2. fills the user-dependent enums from the caller's visible entities: `Farm` (farm names), `Section` (union of section codes), `FeedType` (active types), guides, series names, user names (owner only); an enum that would be empty is replaced by a plain `string` so the model can still say what it heard and the server answers with `clarify` / `refuse`;
3. inlines the `$defs` into each tool's `input_schema` (no `$ref` left; verify whether the chosen provider accepts `$ref` before relying on it) and marshals each schema with sorted enum values and a fixed property order, so the same user gets byte-identical tools on every command (the provider's prompt cache keys on the exact prefix; static system prompt first, then the tools).
A golden test writes the generated tool list per role on the dev seed to `internal/voice/testdata/tools_<role>.json` and fails on any unreviewed change; another test checks every catalogue intent has a role list, a mode and an action builder.
**Recommendation** (verify model ids, regions and data terms at implementation; open question 13):
- **Intent**: Anthropic Claude, a small fast tier, through the Anthropic API or an EU-region deployment on AWS Bedrock / Google Vertex if EU processing is required; tool use with strict schemas, `tool_choice: any`, temperature 0, prompt caching for the tool list. One call per command. In Go: the official Anthropic Go SDK (`github.com/anthropics/anthropic-sdk-go`; verify its tool-use and cache-control API at implementation) behind `IntentProvider`.
- **STT**: a streaming ro-RO recogniser with an EU region and a no-retention option (e.g. Azure AI Speech or Google Cloud Speech-to-Text), chosen after a test in a hall with fans (open question 16); keep the adapter so it can be swapped. In Go: the vendor's Go SDK if it has one for streaming recognition, else its REST/WebSocket API with `net/http` / `coder/websocket` (verify at implementation).

---

## 9. Live updates (D197; MO03)

- **Transport**: Server-Sent Events, `GET /api/live` (`text/event-stream`), one connection per tab, cookie-authenticated. Heartbeat comment every 25 s. Proxy-safe headers (`Cache-Control: no-cache`, `X-Accel-Buffering: no`).
- **Source**: every write inserts `live_event` rows in its transaction and calls `pg_notify('live_event', id::text)` in the same transaction (delivered at commit, dropped on rollback); each Go API instance `LISTEN`s on one dedicated connection and fans out to its connections (§9.1). Replay: the browser's `Last-Event-ID` → events with `id > last` from `live_event` (24 h); older → `event: resync` (the client refetches the page).
- **Authorization filter** per connection: deliver an event only if its `farm_ids` intersect the user's farms (owner: all; empty `farm_ids` = global setup events, delivered to the owner, plus `user.changed` to the user concerned). Price payloads (`price.*`, lei fields) go only to owner and manager.
- **Event types and payloads** (ids only + the minimum to place the change; the client refetches the affected queries — never trust event figures for display beyond the Toast/"noi" bar):
| `event:` | `data` |
|---|---|
| `entry.created` / `entry.updated` / `entry.deleted` / `entry.restored` | `{ entryId, kind, farmIds, dates: ["2026-11-18"], sections: ["H6.1","H6.2"], recordTypes: ["vanzare"], author: "Ion Rusu", at, summary: "Vânzare · H6.1, H6.2 · ♀ 1 831 · ♂ 289", corrected: bool }` |
| `counts.changed` | `{ farmId, fromDate: "2026-11-18", sections: [...], alive: { F: 12561, M: 794 } }` (header counts swap, D197) |
| `cycle.opened` / `cycle.closed` / `cycle.reopened` / `cycle.guide_changed` | `{ cycleId, farmId, seriesId, date, sapt }` |
| `transfer.created` | `{ entryId, date, from: { farmId, section }, to: { farmId, section }, F, M }` (CycleTrack landing at the today line) |
| `delivery.created` | `{ entryId, farmId, feedType, kg, date }` |
| `price.set` / `price.changed` | `{ deliveryIds: [...], count, kg }` (owner, manager) |
| `setup.changed` | `{ entity: farm\|section\|guide\|feed_type\|series, id }` |
| `user.changed` | to that user only: `{ role, farms, active }` → the client re-reads `/api/auth/me` (deactivated → signed out) |
- *(proposed, M4 D2, D5, Q16)* A Livrare hrană save emits `entry.created` (`kind: "delivery"`, `recordTypes: ["livrare"]`, summary "Livrare · 9 000 kg Breeder 2") and `delivery.created`; a Prețuri batch emits `price.set`; a price change and a price undo emit `price.changed`. The price payloads carry ids, `count` and `kg` only, never lei, so nothing leaks before the role filter exists (M11).
- *(proposed, M5 T1, D13, Q8)* Entry changes: a Zilnic save emits `entry.created` and, when it has bird values, one `counts.changed` per farm (`fromDate` = the entry date, `sections` = the codes whose birds moved, `alive` = the farm at the end of today after the save); an egg-only save emits no `counts.changed`. An edit or a correction emits `entry.updated` (`corrected` = the flag after it), a delete and the undo of a create `entry.deleted`, a restore `entry.restored`, the undo of an update `entry.updated`; each with `counts.changed` when bird rows changed. The payload's `author` is the caller, `at` the change's instant, `summary` the save's (§6.2); lists are never null.
- *(proposed, M7 D3, D5, D6, D9, D10)* From M7 on: a transfer emits `entry.created`, `transfer.created` and one `counts.changed` per farm; a Vânzare emits `entry.created` and `counts.changed`; a manual cycle emits `cycle.closed` (the old cycle, when it closes) and `cycle.opened`; a guide change emits `cycle.guide_changed`; a reconcile inside any write emits `cycle.opened`, `cycle.closed` or `cycle.reopened`, with the payload of the table above.
- **Batching**: the server coalesces per connection for 1 s (a Zilnic save of 4 sections + its counts change → one batch); the client inserts rows, tints, and announces one polite sentence per batch (D197); if the reader is scrolled away or typing, the client shows "N înregistrări noi · Arată".
- **"Actualizat hh:mm"** in the page head = the local time of the newest applied event (or the page fetch `asOf`). On reconnect the client shows the last value until replay finishes.
- **Reconnection**: `retry: 3000`; exponential back-off up to 30 s on the client; after 5 failures the page shows its normal offline/error Banner (online only, D08).

### 9.1 SSE in Go (package `live`)
**Handler** `GET /api/live` (cookie auth like every route; no request body):
```go
func (h *Handler) Stream(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{}) // lift http.Server.WriteTimeout for this response only (see caveat)
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sub := h.hub.Subscribe(p)    // subscribe BEFORE replay so nothing falls between the two
	defer h.hub.Unsubscribe(sub) // remove under the write lock; closes sub.done exactly once
	fmt.Fprint(w, "retry: 3000\n\n")
	last := parseLastEventID(r) // header Last-Event-ID (int64), 0 when absent
	if last > 0 {
		evs, tooOld := h.store.Since(r.Context(), last, 24*time.Hour) // id > last, at > now() − 24 h, ordered by id
		if tooOld {
			writeEvent(w, Event{Type: "resync"})
		} else {
			last = writeAll(w, p, evs)
		}
	}
	_ = rc.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	var batch []Event
	flushTimer := time.NewTimer(time.Hour)
	flushTimer.Stop()
	for {
		select {
		case <-r.Context().Done(): // client gone
			return
		case <-sub.Done(): // removed by the hub (shutdown); closed once via sync.Once
			return
		case <-sub.Kick(): // lagging: return, the deferred Unsubscribe removes and closes it
			return
		case ev := <-sub.C: // never closed
			if ev.ID <= last || !visible(p, ev) {
				continue
			} // dedupe against the replay; farm + price filter
			if len(batch) == 0 {
				flushTimer.Reset(time.Second)
			} // coalesce per connection for 1 s
			batch = append(batch, ev)
		case <-flushTimer.C:
			last = writeAll(w, p, batch)
			batch = batch[:0]
			if rc.Flush() != nil {
				return
			}
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			if rc.Flush() != nil {
				return
			}
		}
	}
}
```
Each event is written as `id: <live_event.id>\nevent: <type>\ndata: <one-line JSON>\n\n`; the payload is filtered per caller before writing (price fields only for owner/manager, D200).

**Hub (per-farm fan-out)**: `live.Hub` holds `map[uuid.UUID]map[*Sub]struct{}` (farm id → subscribers), one set for owners (they get every farm), and `map[uuid.UUID]map[*Sub]struct{}` by user id for `user.changed`, all behind one `sync.RWMutex`. These maps change **only under the write lock** (`Subscribe`, `remove`). `Publish(ev)` takes the read lock, looks up the subscribers of `ev.farm_ids` (empty = global: owners, plus the user concerned for `user.changed`) and does a **non-blocking** send on each `Sub.C` (buffer 64); when the buffer is full it only marks the subscriber lagging (`sub.lagging.Store(true)`) and signals it (`sub.kick()`, a non-blocking send on a 1-slot channel) — it never closes anything under the read lock. Closing happens in one place: `remove(sub)` takes the write lock, deletes the subscriber from every map, and closes `sub.done` through `sub.closeOnce.Do(…)`, so a subscriber is closed exactly once whatever path gets there first (handler return, lagging kick, shutdown). The handler selects on `sub.C`, `sub.kick` and `sub.done`: on a kick it returns, its deferred `Unsubscribe` calls `remove`, the browser reconnects with `Last-Event-ID` and replays from the table — a slow client never blocks the hub or the listener. `Sub.C` itself is never closed (receivers stop on `done`), so a racing `Publish` can't send on a closed channel. When a user's role or farms change, their sessions are revoked (§4.3) and the open stream ends at its next auth check (the handler re-reads the session every 5 min and on `user.changed`).

**Postgres LISTEN/NOTIFY with pgx (multi-instance)**: each instance runs one goroutine `live.Listener` holding a dedicated `*pgx.Conn` (acquired outside the pool, or `pool.Acquire` + `Hijack`; verify at implementation) that runs `LISTEN live_event` and loops on `conn.WaitForNotification(ctx)`. A notification's payload is the event id; the listener reads that row (`select … from live_event where id = $1`) and publishes it. On a connection error it reconnects with back-off, re-runs `LISTEN`, and catches up with `where id > $lastSeen and at > now() − interval '24 hours' order by id`; ids already published are skipped. With one instance the same path runs (no in-process shortcut), so single- and multi-instance behave the same. Ids come from a sequence, so two transactions on different farms can commit out of id order: live delivery is unaffected (the listener fetches each notified id), while a replay after a disconnect (`id > Last-Event-ID`) can miss an event that committed during the disconnect with a lower id; the client therefore refetches the visible page queries after every reconnect (cheap, and it already shows the last values meanwhile).

**Purge**: every instance runs an hourly ticker on the maintenance pool (`MAINT_DATABASE_URL`, role `il_maint`, §11.9–§11.10); the app role has no DELETE (§11.4). The advisory lock is session-level, so lock, work and unlock must run on the **same** connection, acquired explicitly (not `pool.Exec`, which may pick a different connection each call); the unlock is deferred so an error path still releases it before the connection goes back to the pool:
```go
func (p *Purger) Tick(ctx context.Context) error {
	conn, err := p.maint.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release() // runs last
	var got bool
	if err := conn.QueryRow(ctx, "select pg_try_advisory_lock($1)", purgeLockKey).Scan(&got); err != nil || !got {
		return err // another instance is purging (got = false) or the query failed
	}
	defer func() { // runs before Release, on the same conn, also on the error paths below
		_, _ = conn.Exec(context.WithoutCancel(ctx), "select pg_advisory_unlock($1)", purgeLockKey)
	}()
	for _, q := range []string{
		"delete from live_event where at < now() - interval '24 hours'",
		"delete from login_attempt where at < now() - interval '30 days'",
		"delete from request_replay where created_at < now() - interval '7 days'",
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
```
(`context.WithoutCancel` keeps the unlock running when the tick's context was cancelled; if the unlock itself fails, the lock ends with the session — verify pgxpool's handling of a connection released mid-error at implementation, and `conn.Hijack()` + close instead of `Release` if needed.)

**`http.Server` timeouts caveat**: `WriteTimeout` is a deadline for the whole response, so a server-wide `WriteTimeout: 60s` would cut every SSE stream (and the voice WebSocket) after 60 s. Keep `ReadHeaderTimeout` (10 s), `ReadTimeout` (30 s), `WriteTimeout` (60 s) and `IdleTimeout` (120 s) for ordinary requests, and in the two long-lived handlers clear the deadline per response with `http.NewResponseController(w).SetWriteDeadline(time.Time{})` (and the read deadline for the WebSocket). Also: no compression middleware and no request-timeout middleware on `/api/live` (both buffer or cancel the stream); the reverse proxy needs buffering off and a read timeout above the 25 s heartbeat (nginx: `proxy_buffering off; proxy_read_timeout 1h;`). On shutdown, `srv.RegisterOnShutdown(hub.Close)` ends every stream so `srv.Shutdown` doesn't wait for them; clients reconnect to another instance and replay.

---

## 10. Exports and imports

### 10.1 Export .xlsx (D5, D191; spec D1 › Export)
- Library: **excelize** (`github.com/xuri/excelize/v2`), package `export`. Each sheet is written with its `StreamWriter` (`f.NewStreamWriter(sheet)`; rows via `SetRow(cell, []any{excelize.Cell{StyleID: …, Value: …}})`, header group cells via `MergeCell`, then `Flush`), so a whole cycle of day rows stays small in memory; the file goes to the response with `f.Write(w)` after the headers are set, then `f.Close()`. Styles are created once per file (`f.NewStyle` with custom number formats `#,##0`, `#,##0.0`, `0.0`, `#,##0.00`, `dd.mm.yyyy`; bold for week rows). Data comes from the same `periodtable` builder as `/api/table` with "all weeks" (no paging) and the caller's role, so lei columns are absent for vet/viewer by construction. Verify the streaming API names at implementation.
- **What**: the whole chosen period (every week, not only the loaded ones): open weeks with their days, closed weeks as week rows (grain Săpt.), the column groups, chips, Detaliu level and order shown on screen; **one sheet per tab** of the page (S4: Rezumat · Păsări · Hrană · Greutate · Producție; report pages: one sheet per table/part).
- **Layout**: head lines (farm, cycle "Seria 2026 · Hîrbovăț · 22.02.2026–azi · SAPT 20–59", period, chips, Detaliu, "Exportat de {name} · 18.11.2026, 13:20"), then the two header rows (group, leaf), then rows: week rows bold with the "SAPT 58 · 10.11–16.11" label, day rows with Data (Excel date, `dd.mm.yyyy`) · Vârstă (zile) · SAPT; a foot "Total SAPT 20–59".
- **Values**: numbers as numbers (counts `#,##0`, kg `#,##0.0`, % as the number 41.1 with format `0.0` and "%" in the header, lei `#,##0.00`); a `–` cell exports empty and its reason goes to the sheet's note line under the table ("Celule goale: H7 goală din 14.11.2026; H7.1, H7.2 ♀ 13–14.11.2026 fără hrană în registru."). Viewer exports have no lei columns and no Cost sheet.
- File name: `{Farm}-{Tab}-SAPT{a}-{b}.xlsx` without diacritics (`textkey.ASCII`: NFD via `golang.org/x/text/unicode/norm`, drop combining marks, so "Hîrbovăț" → "Hirbovat"). Response within 3 s for a whole cycle (§11.6). Day cells are written as `time.Time` values at UTC midnight with the date style (Excel stores no zone), never as text.

### 10.2 Guide import
`.xlsx` / `.csv` / pasted table → preview → save (§6.12, §7.17). Parsing is server-side (same code for preview and save; the save re-parses the rows sent by the client, never trusts client validation). Go, package `guides`:
- Upload: `r.ParseMultipartForm(2 << 20)` behind `http.MaxBytesReader(w, r.Body, 2<<20+4096)`; the file is read into memory and never stored. The format is decided by content, not by the name only: an `.xlsx` must open with `excelize.OpenReader(bytes.NewReader(b))` (first sheet, `GetRows`), anything else is tried as text; neither → G1.
- CSV: `encoding/csv` with `Comma` = `;` when the header line has more `;` than `,`, else `,`; `LazyQuotes = true`; `FieldsPerRecord = -1`; a UTF-8 BOM is stripped. A pasted table (`{ text }`) uses `Comma = '\t'`.
- Header matching and name keys: `textkey.Key(s)` = NFD, drop combining marks (both ș/ş and ț/ţ fold to s/t), lower-case, drop spaces and unit words (`g`, `%`); the same function fills `name_key` for farms, guides, feed types and series (D111, D114, D116).
- Numbers: `guides.ParseNumber` implements §6.12 (decimal comma or point, thousands separators, trailing `%`/`g`) and returns `num.Num`; the G1–G15 fixtures of §11.8 are its table test.

### 10.3 One-time history migration (D09)
A developer command in Go, **`cmd/migrate-history`** (`cd backend && go run ./cmd/migrate-history --db "$DATABASE_URL" --extracts ../design/data/extracts [--replace] [--seed-dev]`), idempotent (it refuses to run on a database that already holds a `migration` entry unless `--replace`). `--replace` is dev only *(user answer Q4, 27.11.2026)*: it runs only when `APP_ENV` is `dev` (refused for `staging`, `production` and unset); it empties every table except `goose_db_version` and `app_setting` in the import transaction, so it needs the owner role (`--db` defaults to `MIGRATE_DATABASE_URL` with `--replace`, to `DATABASE_URL` without). It reads the **extracts** (already cleaned and checked by `data03_build.py` / `data03_check.py`; the workbook mapping, the sale split and the Cat. pairing are documented there), not the workbooks. One `entry(kind='migration', source='migration')` per farm; every row created points to it, except the transfer pairs (Telița → Hîrbovăț links, Telița internal moves, the 22.10.2026 move) and the 7 sales, which get their own `transfer` / `sale` entries (`source = 'migration'`, no author; a transfer entry's `farm_id` = the source farm, `peer_farm_id` = the destination) *(user answer Q3, 27.11.2026)*; `audit_log` gets one `create` row per farm with counts. The whole import is **one transaction** (bulk rows with pgx `CopyFrom` / sqlc `:copyfrom`), so a failed verification leaves the database untouched.

**Go or Python — decision: Go.** The two-stage pipeline stays: *workbooks → extracts* is the existing Python (`design/data/scripts/data01…data03_build.py`, openpyxl, already run; its JSON output is committed and is the migration's only input), and *extracts → database* is the Go command, which mirrors the mapping rules that `data03_build.py` documents and this section restates (transfer pairs by arrival date, link differences as `adjustment`, sales from 12.11, Telița feed types by date, eggs with Cat. 1–3, unpriced deliveries). Why Go for the second stage: (1) the loader is a library (`internal/migratehistory`, exposed by the command) that the Go test harness calls in-process to build the golden fixture (§11.8), so CI needs no Python and the fixture is always loaded by the same code as production; (2) its verification step calls the real services (`calc`, `periodtable`, `ledger.CheckCounts`) to reproduce every golden value of §11.7, which only Go can do; (3) it writes through the sqlc queries and the same enum/decimal/day types, so a schema change breaks it at compile time instead of at go-live; (4) one toolchain in the Docker image and CI. Re-implementing the openpyxl workbook parsing in Go is **not** planned: if the workbooks change, rerun the Python scripts, then this command.

| Target | From | Rule |
|---|---|---|
| `guide`, `guide_week` | `guide-growth.json` (SAPT 1–25: feed_g, body_weight_g), `guide-laying.json` (SAPT 19–65: feed_g ♀/♂, lay_pct ♀ = Productivitate col I, mortality_cum_pct ♀) | names illustrative (D22); the other guide-laying fields (eggs/hen, hatchability) are not imported (D184) |
| `farm`, `section` | `farms-sections.json` | Telița growth, guide creștere; Hîrbovăț laying, guide ouat; halls H5–H7 + compartments |
| `feed_type` | `feed-types.json` | Starter, Grower, Pre-ouat (for both sexes), Breeder 2 ♀, Cocoși ♂ (names illustrative, D30) |
| `series` | `cycles.json` | Seria 2026 (07.10.2025, age 0, active); Seria 2025 (01.11.2024 inferred, closed) |
| `cycle` | `cycles.json` | Telița 07.10.2025–28.02.2026 (auto, emptied); Hîrbovăț Seria 2026 from 22.02.2026 (open); Hîrbovăț Seria 2025 07.03.2025–28.01.2026 (`start_inferred`, migration) |
| Transfer pairs (definition) | `transfers-seria2026.json` `links_inferred_by_date` | One **pair per destination compartment and sex**: out row at the source section (−q), in row at the destination (+q), one `transfer` entry per link. The pair takes the **arrival date** (both rows dated the day the birds arrive); the departure date is kept on the entry (`note` = `"plecare {out_date}"`, e.g. Telița H2 out 27.02.2026 → in H7.1/H7.2 on 28.02.2026). A source that feeds 2–6 compartments (♂ H5-1 + H5-2 → H5.1…H7.2; ♀ H1 → H6.1, H6.2, H7.1) is split into one pair per destination with the destination's arrived quantity; the source's out total is the sum of its pairs. With two sources for one link (♂ H5-1 + H5-2 → six compartments) the destinations are filled from the sources in code order until each source's out quantity is used. Each pair carries the destination's arrived quantity, so the last source's pairs exceed its out quantity by the link difference (arrived − out: ♀ +2 at H2's link, ♂ +30 at H5-2 → H7.2); that difference is an `adjustment` at the **source** on the arrival day, note "diferență registru", so Telița's counts stay the register's and the Hîrbovăț base (§5.5) is the arrivals ♀ 26 883 · ♂ 3 024 *(user answer Q1 (a), 27.11.2026)*. On the source day before arrival (27.02 out, 28.02 in) the source keeps the birds one more day: accepted (D25/D63 reconciliation) |
| Telița birds | `placement-seria2026.json`, `mortality-telita-daily.json` (mortality, sexing_error signed, correction), `transfers-seria2026.json` (`internal_moves_telita`, `transfers_out`, `links_inferred_by_date`, `other_corrections_telita`) | placement rows; mortality per section-day (0 rows kept: "entered"); internal moves as transfer pairs (the 23.02.2026 H6 ♀ → H5-1 ♂ 277 move is one pair with the sexes as recorded, −277 ♀ at H6 and +277 ♂ at H5-1, *user answer Q2, 27.11.2026*); outs paired with Hîrbovăț arrivals by `links_inferred_by_date` as transfer pairs (the +2 ♀ H2 and +30 ♂ H5-2 link differences = `adjustment` at the source on the arrival day, note "diferență registru"); `other_corrections_telita` = adjustments; Telița's residual counts on 28.02.2026 (23/16/−9/0/454/244) = adjustments to 0, placed on the day a section would otherwise go below 0 and on 28.02.2026 for the rest (D25/D63, shown as "Diferență registru", never as Corecție), so the cycle closes on 28.02.2026 |
| Hîrbovăț birds | `hirbovat-daily.json` `section_day` | `mort` → mortality (incl. 0), `sold` → sale entries grouped per day × hall (DATA04: 7 sale records), `mv` → the 22.10.2026 H7.2 → H7.1 ♂ 19 transfer pair; arrivals come from the Telița links above |
| Feed | `feed-daily-telita.json` (section kg, g where present), `hirbovat-daily.json` (`g`, `kg`) | `feed_allocation` with `g_per_bird` (null allowed early at Telița) and `kg_recorded` = the typed kg; rows with g but no kg or 0 kg are **not** imported: H7.1, H7.2 ♀ 13.11.2026 and the Hîrbovăț arrival days 22–28.02.2026 (14 rows; *user answer Q6, 27.11.2026*), and Telița H5-2 ♂ 22–23.02.2026 (2 rows; *user answer 27.11.2026 (skip, like Q6)*); they stay "– fără hrană în registru" / lipsă; Telița feed type by date: Starter to 13.11.2025, Grower 14.11.2025–19.01.2026, Pre-ouat from 20.01.2026 *(assumption from the delivery notes)*; Hîrbovăț ♀ → Breeder 2, ♂ → Cocoși |
| Deliveries | `feed-deliveries.json` rows | `feed_delivery` with `price_from_register = true` where priced (Who/when "din registru", D163); the 4 unpriced stay "fără preț"; `meta.hirbovat_adjustments` → `feed_stock_adjustment`, note *(proposed)* "diferență registru" for the −300 kg of 21.02.2026 and *(proposed)* "mutare ♀ → ♂" on both rows of the 3 000 kg moved from the ♀ to the ♂ stock on 26.02.2026 (a same-day ♀ −q / ♂ +q pair) |
| Eggs | `hirbovat-daily.json` `hall_day` (eggs, inc, jos, cat1–3, egg_g) | one `egg_production` per hall-day with eggs (first eggs 10.03.2026; every such hall-day has Cat. 1–3 from the form, so `total_eggs` = the register's eggs on all 757 hall-days, D18 check); hall-days without eggs → no row |
| Weighings | `weighings-weekly.json` | one `weighing` per row (sex from the section; redated rows as given) |
| Seria 2025 | `eggs-hirbovat-prev-daily.json` (old hall codes → H5–H7, D158c) | `egg_production` per hall-day; `legacy_mortality` per compartment-day and sex (`emptying = true` on depopulation days); the 3 negative ♂ cells (H1.2 = H5.2 10.09.2025 −75 and 09.11.2025 −6, H4.2 = H7.2 09.11.2025 −10) are birds moved in, not deaths, which `deaths >= 0` refuses: they are skipped *(user answer Q-T4-1, 27.11.2026)* |
| Not migrated | `illustrative-events-hirbovat.json`, `sample-hirbovat-2026.json`, users Dr. Ceban / Ion Rusu | illustrative design data (D27, D152); production users are created by the owner (S22); the first owner by `go run ./cmd/create-owner` |
**Verification after migration** (inside the transaction, before commit; roll back and exit non-zero if any differs, listing each failed check as id, name, got, want): every golden value of §11.7 that is implemented so far (the `internal/golden` registry, M1-D4/D5); `alive_end ≥ 0` everywhere; Hîrbovăț arrivals ♀ 26 883 · ♂ 3 024; deliveries Hîrbovăț 69 · 9 562 437 lei; stock end 18.11.2026 Breeder 2 31 664,9 · Cocoși 1 781; eggs Σ 5 073 155 to 18.11.2026.

---

## 11. Non-functional requirements

### 11.1 Time zone and day boundary
- Business time zone **Europe/Chisinau** (EET/EEST). All `date` columns are local days; timestamps are stored UTC (`timestamptz`). The DB runs in UTC; `app_today()` converts.
- A day starts at 00:00 local. "Until 23:59" = while `app_today()` equals the local date of `created_at`. "Missing from 12:00" = local noon. "Azi/Ieri" in forms are local.
- DST days have 23/25 hours; nothing is computed per hour, so no special case.
- **Go**: `timex.Chisinau, err = time.LoadLocation("Europe/Chisinau")` once at start-up (fail fast); `cmd/api` and the other commands `import _ "time/tzdata"` so the zone database is embedded in the binary (the distroless image has no `/usr/share/zoneinfo` guarantee). All "now" comes from an injected `timex.Clock` (`Now() time.Time`); `timex.Today(clock)` = the civil `Day` of `clock.Now().In(Chisinau)`. Handlers never call `time.Now()` directly (a lint rule or review check), so tests freeze time at 2026-11-18T12:00 local.
- **Go ↔ SQL day**: Go computes `today` and passes it as a query parameter wherever a query needs it; the only SQL that reads `app_today()` are the views (`v_section_sex_day` dense range, `v_cycle`). Production leaves `app.today` unset (both clocks are the real one); tests set it on every pooled connection (`pgxpool.Config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error { _, err := conn.Exec(ctx, "select set_config('app.today', $1, false)", "2026-11-18"); return err }`) together with the frozen `Clock`, so Go and SQL agree. The pool sets `timezone = 'UTC'` in `ConnConfig.RuntimeParams`.

### 11.2 Types
| Quantity | SQL type | API |
|---|---|---|
| bird counts, eggs | `integer` | integer |
| g/pasăre | `numeric(6,1)` | number |
| kg (deliveries, recorded) | `numeric(12,1)` / `numeric(10,1)` | number |
| derived kg | `numeric` exact (`g × birds / 1000`) | number (≤ 4 decimals) |
| lei total | `numeric(14,2)` | number |
| lei/kg | `numeric(12,4)` | number |
| % (guide) | `numeric(5,2)` | number |
| weights | `numeric(7,1)`, egg weight `numeric(5,2)` | number |
Never use `float64` for kg, lei, grams or percentages on the server. **Recommendation: `github.com/shopspring/decimal`** in Go code, registered with pgx through `github.com/jackc/pgx-shopspring-decimal` (`pgxdecimal.Register(conn.TypeMap())` in `AfterConnect`), and sqlc overrides mapping `numeric` → `decimal.Decimal` / nullable → `decimal.NullDecimal` (§12.4). Why not `pgtype.Numeric`: it is a transport type (no arithmetic, no rounding), so every formula of §5 would convert anyway. Sums stay in SQL `numeric` where the query can do them; Go does the ratios and the single final rounding (`Decimal.Round(n)`, half away from zero; verify the rounding mode with the D82 test cases of §5.15 at implementation). JSON goes through `num.Num` (§7.0a).

### 11.3 Formats (client-side; the server uses the same rules for Toasts, voice answers and xlsx head lines)
- Thousands: U+202F narrow no-break space ("14 080", "1 098"); decimal comma ("2,41 kg"); true minus U+2212 ("−82"); `+` on positive differences ("+7,7%").
- Percent without a space: "41,1%", "−1,4%" (D46); points: "−16,5 pct".
- Dates `dd.mm.yyyy`; date + time `dd.mm.yyyy, hh:mm` (D129); ranges with an en dash and no spaces, the start drops only a year shared with the end ("10.11–16.11.2026", "07.10.2025–28.02.2026"); in-context windows may drop both years ("16.11–18.11").
- Weeks: `SAPT 59` in labels, column heads, Mono context lines; `sapt. 59` in running text, Toasts, notes (D31, D115, D128). Day rows: "Mi 18.11 · 407 · 59".
- Unknown values `–` with a reason ("– lipsă", "– fără date în ghid", "goală din 14.11").
- Sex: ♀ găini / ♂ cocoși (icons with hidden words in the UI).

### 11.4 Auth and security
- Passwords: argon2id via `golang.org/x/crypto/argon2` — `argon2.IDKey(password, salt, 2 /*t*/, 19*1024 /*m KiB = 19 MiB*/, 1 /*p*/, 32)`, 16-byte salt from `crypto/rand`; stored as the PHC string `$argon2id$v=19$m=19456,t=2,p=1$<salt b64>$<hash b64>` (raw std base64), parameters read back from the string on verify so they can be raised later (re-hash on the next successful login when they differ); compare with `crypto/subtle.ConstantTimeCompare`. An unknown login still runs one `IDKey` against a fixed dummy hash, so timing doesn't reveal which logins exist. Hashing is bounded by a semaphore (4 at a time; 19 MiB each). Generated passwords: 12 chars from `abcdefghjkmnpqrstuvwxyz23456789` via `crypto/rand` (`rand.Int` per character, no modulo bias); never logged; responses carrying one are `Cache-Control: no-store`.
- Session: cookie `il_session` = 32 bytes from `crypto/rand`, `base64.RawURLEncoding`; set with `http.Cookie{Name: "il_session", Path: "/", MaxAge: 2592000, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}`; the DB stores `sha256(token)` (`user_session.token_hash`); the auth middleware looks it up joined to an **active** `app_user` with `revoked_at is null and expires_at > $now`, puts an `auth.Principal{UserID, Name, Role, FarmIDs (nil = owner, all farms)}` in the request context, and slides `expires_at` (+30 days) at most once per hour (`last_seen_at` older than 1 h); when it slides, the response re-sends the same cookie with a fresh `Max-Age` (user answer Q2, 27.11.2026). Every time in the auth SQL (`expires_at`, sliding, the throttle windows, `login_attempt.at`, `last_login_at`) is a parameter from the injected `timex.Clock`, never SQL `now()`, so frozen-clock tests keep working (plan D5; production behaviour is the same). Revoked on logout, reset, deactivation, and any change of the user's role or farms (§4.3). Logout clears the cookie (`MaxAge: -1`).
- CSRF: `SameSite=Lax` plus, on every method other than GET/HEAD/OPTIONS: the `Origin` header must equal `APP_ORIGIN` (when `Origin` is absent, `Sec-Fetch-Site` must be `same-origin`; when both are absent → `403 FORBIDDEN`), and `Content-Type` must be `application/json` (or `multipart/form-data` for `/api/guides/preview`, an audio type for `/api/voice/stt`). Both rules live in our own middleware: the Origin rule in `httpx.CSRF`, global, and the Content-Type rule in `httpx.ContentType(allowed…)`, per route (the `public` and `authed` chains of `cmd/api/routes.go` allow `application/json`; the guide preview and voice STT routes build their own chain); both refuse with `403 FORBIDDEN`. `httpx.CSRF` wants exactly one `Origin` header, byte-equal to `APP_ORIGIN` (config lower-cases it and drops a default port); `Sec-Fetch-Site: none` and two `Origin` headers are refused too. `http.CrossOriginProtection` (Go 1.25+) is not used: it lets requests with neither header through, accepts `Sec-Fetch-Site: none` and compares `Origin` with the `Host` header, not `APP_ORIGIN` (checked and recorded in NOTES-verify.md). No CSRF token is needed with these two checks.
- Login throttling (A1): counted in PostgreSQL (`login_attempt`), so it holds across instances and restarts: before checking the password, `count(*) where login = $1 and not success and at > $now − 15 min` ≥ 5 and the latest of them < 5 min ago → `429 RATE_LIMITED` with the A1 sentence and `retryAfterSeconds` = the seconds until that latest failure + 5 min (+ `Retry-After` header); the same per IP with 20. Details (user answer Q3, 27.11.2026): attempts refused with 429 are not recorded (a retry doesn't extend the lock); empty-field 400s are not recorded; a correct password on a deactivated account is recorded as `success = false`; a success doesn't clear earlier failures. The count and the record are one step: in a short transaction under advisory locks on the login and then the IP, the failures are counted and the attempt is inserted as a failure before the password is checked (argon2 runs after the commit); a correct password of an active user then marks that row a success. So concurrent guesses can't all pass the check before any is recorded. The client IP is `r.RemoteAddr`, or the right-most untrusted address of `X-Forwarded-For` when the request comes from a `TRUSTED_PROXIES` address (§11.10). Same message for unknown login and wrong password. Voice limits (§8.9) use the same pattern on `voice_usage` plus an in-memory per-user `golang.org/x/time/rate` limiter for the per-minute cap.
- Authorization in one place (package `auth`: `RequireRole(roles...)` middleware, `p.CanSeeFarm(id)`, `entries.CanEdit(p, entry, today)`) and tested by the §3.3 matrix. Prices are removed from DTOs for vet/viewer by type (§7.0a), not just hidden.
- WebSocket `/api/voice/stream`: `Origin` must equal the app origin (cross-site WebSocket hijacking; SameSite cookies don't cover it), session checked on upgrade, idle timeout 25 s.
- Headers (user answer Q5, 27.11.2026): the API sets on its own responses `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Permissions-Policy: microphone=(self)`, `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'` (it serves only JSON) and, when the client is on HTTPS (TLS, or `X-Forwarded-Proto: https` from a `TRUSTED_PROXIES` address), `Strict-Transport-Security: max-age=31536000` (no `includeSubDomains`: the API can't speak for other hosts of the domain). The pages' CSP (self + the STT WebSocket origin) is set by the proxy or the front end.
- SQL only through sqlc-generated queries or pgx calls with `$n` parameters; never `fmt.Sprintf` of request values into SQL (the dynamic PeriodTable SQL of §12.4 assembles only whitelisted fragments). `audit_log` and `live_event`: no UPDATE/DELETE grant for the app role (a purge job runs as a separate role).
- Uploads: guide files ≤ 2 MB, parsed in memory, never stored; audio ≤ 1 MB, never stored.
- Backups: daily base backup + WAL (PITR 14 days); EU hosting.

### 11.5 Availability
Online only (D08). Forms keep drafts client-side; the API is idempotent on `clientRequestId`, so retries are safe. Target 99,5 % in working hours (06:00–20:00 local).

### 11.6 Performance targets (p95, production data ≤ 5 years, ≤ 20 users)
| Operation | Target |
|---|---|
| `GET /api/table` one page (4 weeks, Detaliu Compartimente) | ≤ 300 ms |
| load-more page | ≤ 200 ms |
| summary / home | ≤ 400 ms |
| any save incl. §6.1 check + reconcile + audit + live event | ≤ 300 ms |
| export whole cycle, all tabs | ≤ 3 s |
| SSE delivery after commit | ≤ 2 s |
| voice: STT ≤ 2 s after stop; command ≤ 3 s typical, 10 s hard cap | |

### 11.7 Golden values (tests must reproduce them)
Fixture: the dev seed (§11.9) loaded from the extracts, clock frozen at **2026-11-18T12:00 Europe/Chisinau**: the test DB session sets `set app.today = '2026-11-18'` (read by `app_today()`, schema.sql) and the app clock is injected with the same instant. Each value was verified by running Python against `design/data/extracts` (and rows 1–12, 19, 26–27 also by SQL against `schema.sql` views on the loaded Hîrbovăț data).
| # | Value | Query / service that must produce it |
|---|---|---|
| 1 | age 407, SAPT 59 on 18.11.2026 | `age_days(seria2026,'2026-11-18')`, `sapt(...)` |
| 2 | 24.02.2026 → age 140, SAPT 21; 22.02.2026 → 138, SAPT 20 | same |
| 3 | 20.10.2025 (13 days) SAPT 2; 21.10.2025 (14 days) SAPT 3 | same |
| 4 | SAPT 59 = 17.11–23.11.2026 (Tue–Mon) | `week_first_day/last_day(59)` |
| 5 | alive end 18.11 ♀ 12 561 · ♂ 794 | `v_farm_sex_day` alive_end, Hîrbovăț, 2026-11-18 |
| 6 | alive start 18.11 ♀ 14 395 · ♂ 1 083 | `v_farm_sex_day` alive_start |
| 7 | H5.1 4 263 · 342; H5.2 4 281 · 323; H6.1 3 542 · 124; H6.2 475 · 5; H7.1, H7.2 0 · 0 | `v_section_sex_day` alive_end |
| 8 | deaths 18.11 ♀ 3 · ♂ 0; sold 18.11 ♀ 1 831 · ♂ 289 (H6.1 676 · 201, H6.2 1 155 · 88) | `v_farm_sex_day` deaths, sold |
| 9 | arrivals ♀ 26 883 · ♂ 3 024 | base of §5.5 at the farm |
| 10 | cycle deaths ♀ 1 521 · ♂ 1 048 → cum. mortality 5,66 % · 34,66 % | §5.5 |
| 11 | sold 12–18.11 ♀ 12 801 · ♂ 1 182 | Σ sold in the cycle |
| 12 | lay 18.11 = 5 914 ÷ 14 395 = 41,1 % | `v_egg_day` Σ total_eggs ÷ Σ hens_start |
| 13 | guide lay SAPT 59 57,6 → −16,5 pct, abatere; guide SAPT 53 64,5; SAPT 56 61,1 | `guide_week` laying ♀ |
| 14 | H5 45,3 % (−12,3), H6 34,9 % (−22,7); H5 below guide since 01.11.2026 | §5.6 per hall; alert `lay.since` *(M8: passes, `lay.since` checked for H5 and H6)* |
| 15 | eggs 18.11: 5 914 · incubabile 5 308 (89,8 %) · jos 158 (2,7 %) | §5.6 |
| 16 | Cat 18.11: H5 13 · 417 · 27 + 3 415 = 3 872; H6 8 · 110 · 31 + 1 893 = 2 042 | `egg_production.total_eggs` |
| 17 | egg weight 18.11 farm 66,4 g; SAPT 58 H7 66,3 g, farm 66,6 g | §5.6 egg-weighted |
| 18 | SAPT 59: eggs 11 806, hen-days 29 221, lay 40,4 %, guide 57,6 (−17,2), inc 92,5 %, jos 2,6 %, Cat 0,3 · 6,2 · 1,1 %, "2 din 7 zile" | table week row |
| 19 | SAPT 59 deaths ♀ 10 · ♂ 0, sold ♀ 2 255 · ♂ 433, kg ♀ 4 675,3 · ♂ 329,7 | table week row |
| 20 | SAPT 58: eggs 47 512, hen-days 156 418, lay 30,4 % (end-of-day basis 32,6 rejected), guide 58,8; inc 96,3 %; Cat 0,3 · 2,6 · 0,8 %; deaths 36 · 8; sold 10 546 · 749; alive end 14 826 · 1 227 | table week row |
| 21 | SAPT 58 kg ♀ 22 230,9 · ♂ 1 682,7; g ♀ 155,9 · ♂ 142,2 (kg ÷ bird-days) | Hrană week row |
| 22 | SAPT 57 eggs 49 225, lay 27,6 %, guide 59,9; SAPT 56 eggs 117 929, lay 65,2 %, guide 61,1, inc 98,3 % | table week rows |
| 23 | peak lay SAPT 30: 168 122 ÷ 186 088 = 90,3 % (not 90,4) | readout/stat "Vârf de ouat" |
| 24 | foot "Total SAPT 56–59": eggs 226 472, lay 41,6 %, guide 59,9 (hen-day weighted), deaths ♀ 534 · ♂ 77, sold ♀ 12 801 · ♂ 1 182, inc 97,7 %, kg ♀ 78 898,6 · ♂ 5 996,6 | table `totals` |
| 25 | load-more label "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 40" (cycle SAPT 20–59) | table `more` |
| 26 | feed 18.11 ♀ 2 303,2 kg (14 395 × 160 g) · ♂ 154,7 kg; total 2 457,9 kg | the Consum day row 18.11 (`periodtable` `view=report-feed`), checked against `calc.FeedKg` (M3 D12) |
| 27 | stock end 18.11 Breeder 2 31 664,9 kg · Cocoși 1 781 kg | `calc.StockAt` (running sums with an explicit day, no dense view; M3 D7) |
| 28 | days left Breeder 2 13,2 (avg 16–18.11 2 392 kg/zi), run-out 01.12.2026; Cocoși 10,4 (171 kg/zi), 28.11.2026 | §5.8, `calc.ReadStockDays` (window + `calc.DaysLeft`); `reports/feed` and the summary's `feedDaysLeft` give the same figures |
| 29 | Hîrbovăț deliveries 69 · ♀ 1 114 110 kg · ♂ 78 530 kg · 9 562 437 lei · 4 unpriced 18 160 kg (17.02 2 000 + 1 000, 14.03 6 160, 12.11 9 000) | `feed_delivery` |
| 30 | 13.11.2026 delivery 25 640 kg · 199 000 lei → 7,76 lei/kg | price derivation |
| 31 | cost Hîrbovăț 319,74 lei/pasăre (÷ 29 907), 1,88 lei/ou (÷ 5 073 155); Telița 2 031 768 lei, 64,32 lei/pasăre (÷ 31 590); total 11 594 205 lei, 367,02, 2,29 | §5.9 |
| 32 | weighing Telița H1 ♀ 24.02.2026 2 553 g vs guide wk 20 2 370 g = +7,7 % abatere | §5.10; the Greutate section table of Telița H1, SAPT 21 row (M6, Q14; was M9) |
| 33 | 3× warning: H6.1 ♀ 17.11.2026 4 deaths vs 7-day mean 0,9 | §6.2 Z6 |
| 34 | missing: H7.1, H7.2 ♀ Hrană zilnică 13.11.2026 | §5.11 (as of 18.11) *(M8: passes)* |
| 35 | placement Seria 2026 ♀ 28 080 · ♂ 3 510; Telița cycle SAPT 1–21 | Telița migration |
| 36 | guide spans: ouat SAPT 19–65 (94 rows), creștere SAPT 1–25 (50 rows) | `guide_week` |
| 37 | correction 17.11 H5.2 ♀ 1 → 3 (illustrative) leaves H5.2 ♀ end 17.11 4 283, 18.11 4 281 | §6.1 check passes; audit diff "H5.2 · găini moarte 1 → 3" |
| 38 | H7 empty since 14.11.2026 ("goală din 14.11") | `empty_since` |

- *(proposed, M9)* Golden 32 (Cântărire Telița H1 ♀, +7,7 %) is checked by the weighing form and save tests; the Introdus azi figures of S15 (Dr. Ceban "3 salvări, 7 înregistrări", H5 "3 872 ouă", Hrană "8 din 8 rânduri · 2 457,9 kg", Ion Rusu Vânzare "♀ −1 831 · ♂ −289") are asserted in `internal/entries/today_seeded_test.go`; the Jurnal action changes of §7.5 are in the M6 and M8 JSON goldens.

### 11.8 Testing (Go)
- **Tooling**: the standard `testing` package, table-driven tests (`for _, tc := range []struct{ name string; … }{…} { t.Run(tc.name, …) }`), `github.com/google/go-cmp/cmp` for diffs, golden files under `testdata/` with an `-update` flag. `go test -race ./...` in CI. No assertion framework is required.
- **Unit** (no database): §5 formulas in `calc` (age/week edges 13 → SAPT 2, 14 → 3; partial weeks; rounding half away from zero from full precision: 168 122 ÷ 186 088 → 90,3; guide weighting by hen-/bird-days), §6 message functions (exact strings, agreement găini/cocoși, U+202F and U+2212 in numbers), `voice.ParseRoNumber` (the §8.8 table), `guides.ParseNumber` and the guide parser (G1–G15 fixtures incl. the "645" paste and the week-1 laying file), `num.Num` JSON round trips, `timex.Day` parsing, token sign/verify (expired, wrong user, wrong form, wrong transcript, wrong purpose key).
- **Database for integration tests**: one PostgreSQL 16 per test run. Default: **testcontainers-go** (`github.com/testcontainers/testcontainers-go/modules/postgres`) started in `TestMain` of a shared `internal/testdb` package; when `TEST_DATABASE_URL` is set (CI service container or a local `docker compose up db`), that server is used instead and no container is started. `testdb` applies the goose migrations, runs `migratehistory.Load` on `design/data/extracts` (+ the dev users and `illustrative-events-hirbovat.json` as `--seed-dev` loads them, §11.9, so without the sexing error), and keeps the result as a **template database** (`il_seed`); each test that writes gets its own `create database t_<n> template il_seed` (fast file copy), read-only tests share one copy. Every pool used by tests sets `app.today = '2026-11-18'` in `AfterConnect` and the services get `timex.FixedClock(2026-11-18T12:00 Europe/Chisinau)` (§11.1, §11.7). A package that needs real data (the imported history plus the dev seed) must be an external `_test` package with `func TestMain(m *testing.M) { seed.Main(m) }` (package `internal/testdb/seed`) and `testdb.NewSeeded(t)` per test; every other package keeps `testdb.Main(m)` and `testdb.New(t)` (the empty migrated template).
- **Golden values**: `TestGolden` is one table with the 38 rows of §11.7 (`{id: 12, name: "lay 18.11", got: func(t) any {…}, want: …}`), each calling the real service (`periodtable.Build`, `calc.Stock`, `reports.Cost`, …) — never a hand-written SQL copy of the formula. PeriodTable responses are additionally compared as JSON golden files (`testdata/periodtable/table_farm_rezumat_cycle.json`, …; the farm page, summary and bootstrap under `testdata/farms/`), which also guards §7.0a (no `null` arrays, camelCase, no lei for the viewer). They live in `internal/golden/testdata/{periodtable,farms}` and are checked by `internal/golden`'s external tests (`go test ./internal/golden -run TestJSONGolden`, `-update` rewrites them), not beside `periodtable` and `farms`: they need the seeded data, so their test binary's `TestMain` must be `seed.Main`, and `seed` imports `migratehistory` → `golden` → `farms` → `periodtable`, so no in-package test of those packages can import it, only an external `_test` package; `internal/golden`'s tests already are one, with that `TestMain` and the id-token normaliser (M2 D9) every file shares.
- **Rules**: never-below-0 with retroactive edits (raise a death count on 17.11 H5.2 until refused: bound 4 284; the inflow bound 4 383), cycle reconcile (a transfer that empties Telița closes it; a correction that raises it reopens it; a manual cycle; the C2 other-series refusal and its D201 pass), idempotent retries (same `clientRequestId` twice → one entry, second answer 200), soft delete + restore, `STALE` on a wrong `ifVersion`, audit rows per action (`changes` keys as §4.10).
- **Concurrency (transaction + advisory lock)**: (1) two goroutines each save a Vânzare of ♂ 4 from Hîrbovăț H6.2 on 18.11, where 5 cocoși are alive after the day's saved movements — they start together (a barrier channel) on separate pool connections; exactly one gets 201, the other 422 with the §6.1 Vânzare message ("cel mult 1"), and `alive_end ≥ 0` holds everywhere; (2) after a first transfer puts birds into Telița, two transfers in opposite directions (Hîrbovăț → Telița and Telița → Hîrbovăț) start at the same instant and both finish (ascending farm-id lock order: no deadlock; a 5 s `context.WithTimeout` fails the test on a hang); (3) the same two saves with the lock call removed (a test-only `ledger.LockFarms` stub) must be able to break the invariant, proving the test detects a missing lock — run under `-race`, repeated `-count=20` in CI's nightly job. *(proposed, M5 Q13, M7)* Since M7 the literal Vânzare (1), the opposite-direction transfers (2) and the stubbed-lock (3) are in `concurrency_move_test.go`; the Zilnic versions stay.
- **Permissions**: the §3.3 matrix as one table-driven test over every route registered in `cmd/api` (method, path, role → expected status), against an `httptest.Server` running the real handler chain; a route missing from the table fails the test.
- **HTTP contract**: decoder tests (unknown field → 400 with `issues[0].path`, a string where a number is expected, body over the limit → `413 PAYLOAD_TOO_LARGE`), CSRF/Origin middleware, cookie flags on login, CORS headers only for `APP_ORIGIN` when cross-origin mode is configured.
- **Voice**: an eval set of ≥ 150 transcripts (every catalogue example + misheard/ambiguous variants) → expected `action`; run against the chosen providers before release (open question 16) with `go test ./internal/voice -run TestEval -tags eval`; CI runs the server pipeline with `providers/fake`. WebSocket tests use `httptest.Server` + `coder/websocket.Dial`: wrong `Origin` refused, size and time limits close the stream.
- **Live**: SSE replay after disconnect (`Last-Event-ID`), farm filter, price events not delivered to viewers, a lagging subscriber dropped without blocking others, and two API instances in one test process sharing one database (event saved through instance A arrives on a stream of instance B via LISTEN/NOTIFY).

*(proposed, M7)* The M7 tests: the reconcile rules and the seeded no-op on both farms (T3, T14); the two-farm lock order under concurrency (`LockFarms` in UUID order, run with `-race`, concurrency 2, 20 times; the nightly `-run Concurrent` covers it); the §3.3 matrix rows of every new route (transfer and sale creates and forms, manual cycle, guide change, and the entry routes of a transfer and of a sale); the contract tests (unknown and repeated parameters, `null` lists, camelCase, the sale's 409 dialog); the benches of §11.6 (`BenchmarkM7Moves`, `BenchmarkM7Cycles`); the S9 and S10 board figures and the D13 JSON goldens (T16).

### 11.9 Migrations and seeding
- Migrations: **goose** (`github.com/pressly/goose/v3`), SQL files in `backend/db/migrations/`, embedded with `//go:embed` and applied by `api migrate up` (a subcommand of the `cmd/api` binary, connecting with `MIGRATE_DATABASE_URL`, the owner role; §11.10) as a release step **before** the new version starts — not on every instance start. `0001_baseline.sql` = `backend/schema.sql`, byte for byte (the file already carries the goose annotations; at M0 move it with `git mv backend/schema.sql backend/db/migrations/0001_baseline.sql` and from then on that file is what this spec calls `schema.sql`). Later changes are new numbered files (`0002_roles.sql`, …); views change with `create or replace view` (or `drop view … ; create view …` when columns change) in a new migration, never by editing `0001`. Verify at implementation how the goose version in use serialises concurrent runs.
- Roles: the database owner role runs migrations; the API connects as `il_app`, which gets `select, insert, update, delete` on the tables except `audit_log` and `live_event` (`select, insert` only, §4.10) and `usage` on sequences; `request_replay` gets `select, insert`; a maintenance role `il_maint` (`select, delete` on `live_event`, `login_attempt`, `request_replay`) runs the purge of §9.1 through `MAINT_DATABASE_URL`. Three DSNs, three roles: `MIGRATE_DATABASE_URL` (owner: `api migrate`), `DATABASE_URL` (`il_app`: `api serve`), `MAINT_DATABASE_URL` (`il_maint`: the purge loop inside `api serve`). Roles are created by infrastructure; their grants are migration `0002_roles.sql`.
- `go run ./cmd/migrate-history --seed-dev …`: runs the history migration (§10.3) on the extracts + creates illustrative users (Proprietar, Ion Rusu manager on both farms, Dr. Ceban vet on Hîrbovăț, an Observator) with dev passwords, and loads `illustrative-events-hirbovat.json` (culls, two weighings, the shared correction) for UI states — dev only: the command runs `--seed-dev` only when `APP_ENV` is `dev` (refused for `staging`, `production` and unset). Details (M1-D7): logins `proprietar`, `ion.rusu` (both farms), `dr.ceban` (Hîrbovăț), `observator` (both farms), each with a generated password printed once on stdout, never logged; each cull is carved out of its compartment-day's mortality row as its own `daily` entry by Dr. Ceban; the two weighings are `weighing` entries; the event-log records (the 22.10 transfer, the 12.11 and 13.11 deliveries, the 7 sale forms, Zilnic mortality, Zilnic eggs and Hrană zilnică of 16–18.11) become entries with their author and time; the 17.11 Zilnic is `corrected` with its `create` and `update` audit rows. Every count and golden stays the same. The seed has no sexing-error example: the file's one (H6.2 ♀ 19.05.2026, −1) would be carved out of that day's deaths, and a sexing error is not a death (§5.5), so golden 10 would drop to ♀ 1 520 · 5,65 % *(user answer Q-T7-1, 27.11.2026)*.
- `go run ./cmd/create-owner --name "…" --login …`: creates the first owner and prints a generated password once (§6.10 rules; refuses when an active owner exists unless `--force`). It connects with `DATABASE_URL` (`il_app`) and needs no other variable, and writes one `audit_log` row `user_change` with `user_id` null (system) in the same transaction (user answer Q6, 27.11.2026).

### 11.10 Configuration (environment variables)
Read once at start-up by `internal/platform/config` with `os.LookupEnv`; a missing required variable stops the process with one log line listing all of them. Secrets are never logged (the config type's `LogValue()` redacts them).
| Variable | Example | Notes |
|---|---|---|
| `APP_ENV` | `production` · `staging` · `dev` | dev enables the seed command and text logs |
| `DATABASE_URL` | `postgres://il_app:…@db:5432/impex?sslmode=require` | required for `serve`; the app pool (role `il_app`) |
| `MAINT_DATABASE_URL` | `postgres://il_maint:…@db:5432/impex?sslmode=require` | required for `serve`; a 1-connection pool for the purge (§9.1) |
| `MIGRATE_DATABASE_URL` | `postgres://il_owner:…@db:5432/impex?sslmode=require` | required for `migrate` only; never given to `serve` |
| `DB_MAX_CONNS` | `10` | pool size per instance (+ 1 dedicated LISTEN connection) |
| `LISTEN_ADDR` | `:8080` | |
| `APP_ORIGIN` | `https://app.example` | required; Origin/CSRF/WebSocket checks and CORS (§1, §11.4) |
| `CORS_ENABLED` | `false` | `true` only in the cross-origin deployment of §1 |
| `TRUSTED_PROXIES` | `10.0.0.0/8,127.0.0.1/32` | CIDRs whose `X-Forwarded-For` / `X-Forwarded-Proto` are believed |
| `APP_SECRET` | 32+ random bytes, base64 | required; HKDF root for every signed token (§8.5) |
| `STT_PROVIDER`, `INTENT_PROVIDER` | `azure` · `google` · `anthropic` · `fake` | voice adapters (§8.11); `fake` refused in production |
| `ANTHROPIC_API_KEY`, `INTENT_MODEL`, `STT_*` | – | provider credentials, model id, region (EU) |
| `LOG_LEVEL`, `LOG_FORMAT` | `info`, `json` | §11.11 |
Thresholds and limits stay in `app_setting` (§4.11), not in the environment.

### 11.11 Logging (log/slog)
- `log/slog` with `slog.NewJSONHandler(os.Stdout, …)` in production (text handler in dev); one logger built in `main` and passed down (no package-level globals beyond `slog.SetDefault`).
- An access-log middleware writes one line per request: `request_id` (from `X-Request-ID` set by the proxy, else generated and returned in the response header), `method`, the matched route pattern (`r.Pattern`, e.g. `PUT /api/entries/{id}`), `status`, `duration_ms`, `user_id`, `bytes`. Errors (5xx) add the error chain; a `context.Canceled` after the request's own context ended (the client went away) is not an error: nothing is written, and the line has `status` 499 at info level with `error` "context canceled" (a cancellation with the request context still live stays a 500); panics are recovered by a middleware, logged with the stack and answered with the 500 envelope.
- Never logged: request or response bodies, cookies, `Authorization`, passwords and one-time passwords, tokens, voice transcripts and audio (§8.9: voice lines carry `run_id`, intent id, provider, timings, token counts only), Motiv texts.

### 11.12 Health checks and shutdown
- `GET /healthz` (liveness): 200 `ok` while the process serves; no database call.
- `GET /readyz` (readiness): 200 when `pool.Ping` answers within 1 s, the goose version in the database equals the newest embedded migration, and the LISTEN connection is up; else 503 with the failing check names. Both paths are outside `/api`, unauthenticated, not logged at info level, and need not be exposed by the public proxy.
- Shutdown: `signal.NotifyContext(ctx, SIGINT, SIGTERM)`; readiness turns 503 first, then `srv.Shutdown` with a 20 s budget (SSE streams and the voice WebSocket are closed by `RegisterOnShutdown` hooks, §9.1), then the listener and the pool close.

### 11.13 Dockerfile
```dockerfile
# build: Go current stable (pin the exact version that go.mod's toolchain line names)
FROM golang:<go-version> AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate-history ./cmd/migrate-history \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/create-owner ./cmd/create-owner

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /usr/local/bin/
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
CMD ["serve"]
```
The binaries embed the migrations and tzdata, so the image needs nothing else (CA certificates for the provider APIs come with the distroless base). Release: run `api migrate up` once (a one-off container with the same image), then roll the `serve` containers. The extracts are not in the image: `migrate-history` runs once from a developer machine or a one-off job with the repo mounted. Verify the base image tag at implementation.

---

## 12. Recommended implementation (Go + PostgreSQL, D202)

### 12.1 Shape
- **Domain services** own every rule of §5–§6: `ledger` (running counts, the §6.1 bounds, `ReconcileCycles` §6.4, farm locks), `calc` (§5 formulas: age/week, lay, feed, stock, cost, weighing, missing, alerts), `entries` (create/edit/correct/delete/undo/restore with audit), `reports` (feed: consumption, stock, deliveries, cost; production), `guides` (parse, validate), `periodtable` (PeriodTable builder), `voice`. **Handlers are thin**: decode (`httpx.Decode`) → `Validate()` (§7.0b) → authorize (`auth`) → call a service → map to the DTO → `httpx.JSON`. Services take `context.Context`, an `auth.Principal` and a typed request; they never see `*http.Request`.
- **One transaction per save** (READ COMMITTED): `pg_advisory_xact_lock` on every touched farm in ascending id order (§6.1 step 0) → write rows → §6.1 check → `ReconcileCycles` → `audit_log` → `live_event` + `pg_notify` → commit (the notification is delivered at commit). Setup writes (farm, section, feed type, series, cycle) take the same farm lock when they touch a farm. The worked example is §12.5.
- *(M3 D13)* **Reads that take several statements** (a page, a summary, a form state, a report) run in one `REPEATABLE READ, READ ONLY` transaction (`db.Store.InReadTx`), so every statement sees one snapshot and a save that commits between two of them can't skew one response; a single-statement read may use the pool directly. Writes never use it: they run in `InTx` (READ COMMITTED), whose per-statement snapshots after the farm lock are what §6.1 and the idempotency re-check rely on.
- **Heavy reads in SQL** (views §4.12 + window functions, one pass per page); presentation shaping (groups, labels, reasons, Romanian strings) in Go.
- No ORM, no web framework, no dependency-injection container: `cmd/api/main.go` builds the pool, the services and the handlers by hand and registers the routes.

### 12.2 Concrete stack
- **Go**: the current stable release at implementation time (verify; ≥ 1.24 is required for the `omitzero` tag option and `crypto/hkdf`, ≥ 1.22 for method/wildcard routing; 1.25 adds `http.CrossOriginProtection`). Pin it with the `go` and `toolchain` lines of `go.mod` and the same version in the Dockerfile and CI.
- **Router: the standard library `net/http.ServeMux`** with Go 1.22+ patterns (`mux.Handle("PUT /api/entries/{id}", …)`, `r.PathValue("id")`). Chosen over chi: the API is ~90 plain REST routes; method + wildcard patterns, precedence rules and conflict detection at registration (the mux panics on ambiguous patterns) cover it; middleware is ordinary `func(http.Handler) http.Handler` composition; `r.Pattern` gives the route template for logs. One dependency less, nothing to learn beyond the standard library.
- **PostgreSQL 16** (EU-hosted, managed, PITR), extension `btree_gist`.
- **pgx/v5** (`github.com/jackc/pgx/v5`, `pgxpool`) as driver and **sqlc** (`sqlc-dev/sqlc`, `sql_package: pgx/v5`) for every static query; hand-written pgx SQL only for the dynamic reads listed in §12.4. Why not GORM: the schema is SQL-first — views, partial unique indexes, an exclusion constraint, a generated column, window functions, advisory locks, LISTEN/NOTIFY, `numeric` money — which GORM can't model and would hide behind reflection; GORM's auto-migration would compete with goose and `schema.sql`; its query builder produces SQL you only see at run time. sqlc keeps the SQL readable in `db/queries/*.sql`, checks it against the schema at generate time, and emits plain typed Go with no runtime reflection; pgx adds what the app needs beyond that (`CopyFrom` for the migration, `WaitForNotification` for live updates, batches, native `pgtype`).
- **goose** (`github.com/pressly/goose/v3`) for migrations (§11.9); sqlc reads the same directory (it ignores `-- +goose Down` sections).
- **shopspring/decimal** + `jackc/pgx-shopspring-decimal` (§11.2); **google/uuid**; **golang.org/x/crypto/argon2** (§11.4); `crypto/hmac`, `crypto/sha256`, `crypto/hkdf`, `crypto/rand` from the standard library; **golang.org/x/text** (normalisation for name keys and file names); **golang.org/x/time/rate** (voice per-minute cap).
- **excelize** (`github.com/xuri/excelize/v2`) for `.xlsx` export and guide import; `encoding/csv` for CSV/TSV.
- **coder/websocket** (`github.com/coder/websocket`) for `/api/voice/stream`.
- **log/slog** (§11.11).
- Voice providers: the Anthropic Go SDK for the recommended intent provider; the STT vendor's SDK or HTTP API (§8.11).
- Tests: `testing`, testcontainers-go (postgres module), go-cmp (§11.8). Playwright end-to-end flows belong to the front-end repo and run against a real API.
- Lint: `go vet`, `staticcheck`, `gofmt` in CI (and `sqlc vet` / `sqlc diff` so generated code never drifts from `db/queries`).
Library names only: take the current release of each when the module is created, and verify any API marked "verify at implementation".

### 12.3 Module layout
The Go module lives in `backend/` (module path chosen at M0, e.g. `<git host>/<org>/impex-line/backend`).
```
backend/
  go.mod  go.sum  sqlc.yaml  Dockerfile  Makefile        (make generate | test | lint | run)
  SPEC.md                                                (this file)
  cmd/
    api/                main.go (serve | migrate up|status), routes.go (every §7 route → handler), wiring.go
    migrate-history/    main.go: flags, calls internal/migratehistory (§10.3; --replace, --seed-dev)
    create-owner/       main.go (§11.9)
  db/
    migrations/         0001_baseline.sql (= schema.sql, goose), 0002_roles.sql, …
    queries/            sqlc input, one file per module: auth.sql users.sql farms.sql sections.sql series.sql cycles.sql
                        entries.sql ledger.sql calc.sql reports.sql prices.sql feedtypes.sql guides.sql audit.sql live.sql replay.sql voice.sql settings.sql
    embed.go            //go:embed migrations/*.sql  → var Migrations embed.FS
  internal/
    db/                 pool.go (app pool + 1-conn maintenance pool; AfterConnect: decimal codec, timezone UTC, app.today in tests), tx.go (InTx, Tx),
                        pgerr/ (pgconn codes → typed errors; imports only pgconn, so httpx can use it); dbq/ = sqlc output (generated, never edited)
    platform/
      config/           env → Config (§11.10)
      httpx/            Decode, JSON, WriteError, APIError/Refusal/Warning/Issue, Optional[T], WriteMeta, middleware
                        (request id, access log, recover, auth, CSRF/Origin, CORS, security headers, body limits)
      timex/            Day, LocalTime, Clock, Chisinau, Today, week helpers
      num/              Num (decimal JSON), rounding helpers
      fmtx/             §11.3 formatters (U+202F, U+2212, "41,1%", dd.mm.yyyy, SAPT labels)
      messages/         ro.go: every Romanian string of §6–§8 as a typed function
      textkey/          Key (name_key), ASCII (file names)
      tokens/           HMAC sign/verify with HKDF purpose keys (§8.5)
    auth/               login/logout/me, sessions, argon2id, throttling, Principal, RequireRole, CanSeeFarm
    users/              §7.19 + one-time passwords
    farms/              §7.16 farms and sections, §7.2 bootstrap, §7.3 farm/section pages, §7.6 summary, §7.5 journal, §7.9 cycles routes
    series/             §7.15 series, placement entry, age change, close, series page + cycle track
    entries/            §7.8 form state, creates (daily, feed-daily, weighing, transfer, sale, delivery), edit/correct/delete/
                        undo/restore, Introdus azi; dto.go, validate.go, service.go, handler.go
    ledger/             LockFarms, CheckCounts (§6.1), ReconcileCycles (§6.4), alive/inflow lookups shared by entries, series, farms
    calc/               §5 formulas as pure functions over rows (no SQL), + the SQL readers they need; alerts (§5.12), missing (§5.11)
    periodtable/        §7.4 /api/table and §7.4b /api/charts builder (dynamic SQL, §12.4), groups, rows, totals, load-more
    reports/            §7.11 production, §7.12 feed (stock, deliveries, cost), §7.7 home (Acasă blocks per role)
    prices/             §7.13 Prețuri, price undo
    feedtypes/          §7.18 /api/feed-types (list with usedAt and stock per farm, create, edit, retire/reactivate, delete; §6.13 FT1–FT5)
    guides/             §7.17 + parser/validator (§6.12, §10.2)
    audit/              audit row builder (changes, record types, summary), §7.10 Istoric, §7.19b setup undo
    live/               Hub, Listener (LISTEN/NOTIFY), SSE handler, Emit (insert live_event + pg_notify), purge (§9)
    voice/              catalogue.go (§8.5), tools.go (BuildTools §8.11), prompt.go, pipeline.go (§8.6), answers.go (§8.7),
                        ronumbers.go (§8.8), fastpath.go (§8.10), stt.go / stream.go / command.go handlers, providers/{anthropic,<stt>,fake}
    export/             §7.14 / §10.1 xlsx writers per page (uses periodtable and reports)
    migratehistory/     §10.3 loader + verification (used by cmd/migrate-history and internal/testdb)
    testdb/             test-only: container or TEST_DATABASE_URL, template DB with the golden fixture (§11.8)
```
Rules: a module exposes `NewService(…)`, `NewHandler(…)` and `(*Handler).Routes(mux httpx.Router, mw httpx.Chain)` (`httpx.Router` is `Handle(pattern, handler)`: `*http.ServeMux`, or `cmd/api`'s wrapper that records the patterns for the §3.3 matrix test); `cmd/api/routes.go` builds the chains once, `public = httpx.NewChain(httpx.ContentType(JSON))` and `authed = public.Append(authService.RequireSession)`, and every module receives `authed` as `mw` (it adds `RequireRole` itself); only `auth` takes both, `Routes(mux, public, authed)`, because login has no session; modules call each other only through services (or the shared `ledger`/`calc`), never through handlers; `dbq` types stay inside services (DTOs are built in each module's `dto.go`). Import direction: `cmd` → modules → `ledger`/`calc`/`audit`/`live` → `db`/`platform`; no cycles (the compiler enforces it).

### 12.4 Data access: sqlc + pgx
`sqlc.yaml` (verify keys against the sqlc version in use):
```yaml
version: "2"
sql:
  - engine: postgresql
    schema: db/migrations
    queries: db/queries
    gen:
      go:
        package: dbq
        out: internal/db/dbq
        sql_package: pgx/v5
        emit_interface: true
        emit_empty_slices: true
        emit_pointers_for_null_types: true
        overrides:
          - db_type: uuid
            go_type: github.com/google/uuid.UUID
          - db_type: uuid
            nullable: true
            go_type: { import: github.com/google/uuid, type: UUID, pointer: true }
          - db_type: pg_catalog.numeric
            go_type: github.com/shopspring/decimal.Decimal
          - db_type: pg_catalog.numeric
            nullable: true
            go_type: github.com/shopspring/decimal.NullDecimal
          - db_type: date
            go_type: <module>/internal/platform/timex.Day
          - db_type: date
            nullable: true
            go_type: { import: <module>/internal/platform/timex, type: Day, pointer: true }
          - db_type: timestamptz          # instants are time.Time in Go (§7.0a); the name must be written
            go_type: time.Time            # `timestamptz` (`pg_catalog.timestamptz` is ignored; NOTES-verify.md)
          - db_type: timestamptz
            nullable: true
            go_type: { type: time.Time, pointer: true }
```
`schema.sql` was checked in PostgreSQL 16 (it loads, the views return the golden values) but `sqlc generate` has not been run against it yet (no module download was possible when this was written): run it at M0 and fix any query-side typing per the table below. If sqlc's own type inference falls short on a query, enable its database-backed analysis against the migrated dev/CI database (`database:` block in `sqlc.yaml`; verify at implementation) rather than casting around it.

**What `schema.sql` does for sqlc**: no psql meta-commands and no `BEGIN/COMMIT`; function bodies dollar-quoted inside `-- +goose StatementBegin/End`; every view lists its columns (no `t.*`) and casts every computed column (`::integer`, `::numeric`, `::boolean`, `::date`), so `v_section_sex_day.alive_end` is `int32`, `v_feed_stock.stock_end` is `decimal.Decimal`, `v_egg_day.lay_pct` a nullable decimal, instead of `interface{}`. View columns are generated as nullable by default: wrap with `coalesce` in the query or read pointers.

**Constructs sqlc can't type or generate, and how to query them**
| Construct | Where | How |
|---|---|---|
| Dynamic column sets and filters | PeriodTable, charts, export (`tab` × `detail` × `types` × grain) | hand-written in `periodtable/sql.go`: a fixed per-tab SQL with every column of that tab, filters as parameters, the only variable fragments chosen from a whitelist (never request text); executed with `tx.Query(ctx, sql, args…)` and scanned with `pgx.CollectRows(rows, pgx.RowToStructByName[deltaRow])` into structs with `db:"…"` tags |
| `set app.today` | tests | `SET` takes no parameters: use `conn.Exec(ctx, "select set_config('app.today', $1, false)", day)` inside `AfterConnect(ctx, conn *pgx.Conn)` |
| `generate_series` over parameter dates | dense day lists for a page | cast the output: `select g::date as date from generate_series(sqlc.arg(from_date)::date, sqlc.arg(to_date)::date, interval '1 day') g` (sqlc then sees `date`) |
| Arrays of ids, overlap filters | farm scope, audit filter | `farm_id = any(sqlc.arg(farm_ids)::uuid[])`, `farm_ids && sqlc.arg(farm_ids)::uuid[]` (explicit casts so sqlc picks `[]uuid.UUID`) |
| Optional filters | journal, audit | `(sqlc.narg(section_id)::uuid is null or section_id = sqlc.narg(section_id))` |
| `jsonb` (`audit_log.changes`, `old_values`, `new_values`, `live_event.payload`, `app_setting.value`) | audit, live, settings | sqlc gives `[]byte`; marshal/unmarshal typed Go structs (`[]entries.Change`, live payload structs) in the service |
| Enum arrays / enum filters | record types, actions | cast in SQL (`sqlc.arg(kinds)::entry_kind[]`); sqlc's generated enum types have `Valid()` |
| Generated column `egg_production.total_eggs` | eggs insert | never in an INSERT/UPDATE column list; read it like any column |
| Advisory lock | every write | `-- name: LockFarm :exec` / `select pg_advisory_xact_lock(hashtextextended(sqlc.arg(farm_id)::uuid::text, 0));` |
| Notification | every write | `-- name: NotifyLive :exec` / `select pg_notify('live_event', sqlc.arg(id)::bigint::text);` |
| LISTEN / `WaitForNotification` | `live.Listener` | pgx connection API directly, not sqlc |
| Bulk inserts | `migratehistory` | sqlc `:copyfrom` or `pgx.CopyFrom` (COPY bypasses nothing: constraints and partial unique indexes still apply) |
| Constraint errors | every write | `var pgErr *pgconn.PgError; errors.As(err, &pgErr)` → `pgErr.Code` (`23505`, `23P01`, `23514`, `23503`) + `pgErr.ConstraintName` → the typed error of §7.0a (`bird_event_daily_uq`/`egg_production_uq`/`feed_allocation_uq`/`weighing_uq` → `ALREADY_ENTERED` with the owning entry id looked up by key) |

### 12.5 Worked example: the Zilnic save, end to end
`POST /api/entries/daily` (§7.8, rules §6.1–§6.2). Decode → validate → transaction → lock → key re-check → insert → §6.1 check → `ReconcileCycles` → audit → `live_event` + NOTIFY → replay row → response; unique violations are mapped after the transaction. A dry run runs the same writes and checks and then rolls back (§7.0). Code is a sketch for structure; helper names are this spec's, signatures may differ. *(M3)* The code realises this skeleton once, as `entries.Runner.Create` (`internal/entries/save.go`): a form supplies its `Create` (route, kind, farms, meta, `OnConflict`) and its `Plan` (load state, plan, inserts, post-insert checks); the runner does the replay lookup, the lock, the key re-check, the dry-run rollback, audit, live, encoding, the replay row and the mapping after the transaction. Its first user is `POST /api/entries/feed-daily` (§7.8).

```go
// internal/entries/handler.go
func (h *Handler) CreateDaily(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())                       // set by the auth middleware (401 before this)
	req, err := httpx.Decode[DailyCreateRequest](w, r, 64<<10) // 1. decode: 413 over the limit, unknown field → 400
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	// 2. role and farm (no code of another farm leaks), then the farm's section codes, then level 1 (§7.0b, M3 D5)
	refs, err := h.svc.DailyRefs(r.Context(), p, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var v httpx.Validator
	if req.Validate(&v, refs); v.Err() != nil {
		httpx.WriteError(w, v.Err())
		return
	}
	res, err := h.svc.CreateDaily(r.Context(), p, req) // 3–12
	if err != nil {
		httpx.WriteError(w, err) // 403/409/422 envelope, or 500
		return
	}
	httpx.WriteRaw(w, res.Status, res.Body) // the exact bytes request_replay stores
}
```
```go
// internal/entries/daily.go

// Result is an encoded response: 201 for a save, 200 for a dry run or a replay.
type Result struct {
	Status int
	Body   []byte
}

func (s *Service) CreateDaily(ctx context.Context, p auth.Principal, req DailyCreateRequest) (Result, error) {
	now := s.clock.Now() // entry.created_at, audit_log.at, asOf (M3 D3)
	today := timex.DayOf(now)
	// 3. authorization and the checks that need no farm state
	switch {
	case !p.Role.In(auth.Vet, auth.Manager, auth.Owner):
		return Result{}, httpx.Forbidden()
	case !p.CanSeeFarm(req.FarmID):
		return Result{}, httpx.FarmForbidden() // "Nu ai acces la această fermă."
	case req.Date.After(today):
		return Result{}, httpx.Refused(messages.FutureDate(req.Date, today))
	case p.Role == auth.Vet && req.Date != today:
		return Result{}, httpx.PastDayVet() // Z1 "Pentru zilele trecute cere managerului."
	}
	if req.ClientRequestID != nil && !req.DryRun { // idempotent retry: the stored bytes, unchanged
		prev, err := s.replay(ctx, p, *req.ClientRequestID, routeDaily)
		if !errors.Is(err, errReplayNotFound) {
			return prev, err // a stored reply, or 409 STALE / a database error
		}
	}
	src, transcript := s.tokens.VoiceSource(p, "zilnic", req.WriteMeta) // §8.9: manual unless the voiceToken verifies

	var out Result
	err := s.db.InTx(ctx, func(tx db.Tx) error { // 4. one READ COMMITTED transaction
		q := tx.Q                                                    // *dbq.Queries bound to tx
		if err := ledger.LockFarms(ctx, q, req.FarmID); err != nil { // 5. pg_advisory_xact_lock, ascending ids
			return err
		}
		now = s.clock.Now() // M3 COR-3: read again after the lock wait (created_at, audit at, asOf, today);
		today = timex.DayOf(now) // the date checks of step 3 run on it (the code runs them only here, in the plan)
		if crid := req.ClientRequestID; crid != nil && !req.DryRun { // under the lock: an identical request may have
			_, err := q.EntryIDByClientRequest(ctx, *crid) // committed while this one waited (M3 D2): answer with its
			if err == nil {                                // bytes, not with 409 ALREADY_ENTERED on its rows
				return errReplay
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		st, err := s.loadDailyState(ctx, q, req.FarmID, req.Date) // under the lock: alive_start + inflows saved that day,
		if err != nil {                                           // egg units, live value keys, mean7, cycle + series status
			return err
		}
		if st.SeriesClosed {
			return httpx.SeriesClosed(st.SeriesName) // 409 SERIES_CLOSED
		}
		plan := planDaily(st, req)  // 6. level-2 rules: Z3 Z4 Z5 Z7 Z9 refusals, Z6 warnings, rows, toast, summary
		preview := plan.Preview()   // DryRunResponse{Effects, Warnings, Refusals}, slices never nil
		if len(plan.Refusals) > 0 { // refused rows are never inserted
			if req.DryRun {
				return answerDryRun(&out, preview) // 200 with the refusals in the body
			}
			return plan.RefusedError() // 422 REFUSED (409 ALREADY_ENTERED for Z9)
		}
		crid := req.ClientRequestID
		if req.DryRun {
			crid = nil // a preview never takes the key: no collision with, and no wait on, the real save
		}
		ins, err := q.InsertEntry(ctx, dbq.InsertEntryParams{ // 7. the save and its child rows
			Kind: dbq.EntryKindDaily, FarmID: req.FarmID, Date: req.Date,
			Source: src, ClientRequestID: crid, CreatedBy: &p.UserID,
			CreatedAt: now, // the injected clock (M3 D3): "today = local date of created_at" holds under a frozen clock
		})
		if err != nil {
			return err // a 23505 aborts the transaction: mapped after InTx returns (M3 D2)
		}
		for _, ev := range plan.BirdEvents { // mortality, cull + reason, sexing_error per section × sex
			if err := q.InsertBirdEvent(ctx, ev.Params(ins.ID)); err != nil {
				return err // 23505 bird_event_daily_uq: mapped after InTx
			}
		}
		for _, eg := range plan.Eggs { // one egg_production per hall (total_eggs is generated)
			if err := q.InsertEggProduction(ctx, eg.Params(ins.ID)); err != nil {
				return err
			}
		}
		bad, err := ledger.CheckCounts(ctx, q, plan.Affected, req.Date) // 8. §6.1 over every later day, after the change
		if err != nil {
			return err
		}
		if len(bad) > 0 {
			refusals := refusalsFromBounds(bad, plan) // field + banner messages with max/min bounds
			if req.DryRun {
				preview.Refusals = append(preview.Refusals, refusals...)
				return answerDryRun(&out, preview)
			}
			return httpx.RefusedWith(refusals, plan.Warnings)
		}
		cyc, err := ledger.ReconcileCycles(ctx, q, req.FarmID, req.Date, today) // 9. §6.4 (a save can empty a farm)
		if err != nil {
			return err
		}
		if req.DryRun { // every write above is undone by the rollback
			preview.Effects = append(preview.Effects, cycleEffects(cyc)...)
			return answerDryRun(&out, preview)
		}
		if err := audit.Write(ctx, q, audit.Row{ // 10. one audit row per save action (§4.10), query InsertAuditLog
			At: now, UserID: &p.UserID, Action: dbq.AuditActionCreate, Entity: "entry", EntityID: ins.ID,
			EntryID: &ins.ID, EntryKind: dbq.EntryKindDaily, RecordTypes: plan.RecordTypes,
			FarmIDs: []uuid.UUID{req.FarmID}, RecordDate: &req.Date, Summary: plan.Summary,
			NewValues: plan.Snapshot(), Source: src, VoiceTranscript: transcript,
		}); err != nil {
			return err
		}
		if err := audit.WriteCycleChanges(ctx, q, cyc); err != nil { // cycle_auto_close / cycle_reopen, user_id null
			return err
		}
		alive, err := q.FarmAliveEnd(ctx, dbq.FarmAliveEndParams{FarmID: req.FarmID, Date: today})
		if err != nil {
			return err
		}
		evs := append([]live.Event{ // 11. live_event rows + pg_notify (delivered at commit)
			live.EntryCreated(ins.ID, dbq.EntryKindDaily, plan.Live(), p),
			live.CountsChanged(req.FarmID, req.Date, plan.SectionCodes, alive.F, alive.M),
		}, live.CycleEvents(cyc)...)
		if err := live.Emit(ctx, q, evs...); err != nil {
			return err
		}
		body, err := httpx.Marshal(EntryWriteResponse{ // 12. encode once; the same bytes go to the client and the replay row
			Entry:    httpx.EntryRef{ID: ins.ID, Kind: "daily", Version: version(ins.VersionAt)},
			Warnings: plan.Warnings, // Z6 MORTALITY_SPIKE etc., never nil
			Toast:    plan.Toast(),  // "Zilnic salvat · 4 secțiuni · ♀ −3 · ♂ 0"
			Alive:    &httpx.SexPair[int]{F: int(alive.F), M: int(alive.M)},
			AsOf:     timex.At(now),
		})
		if err != nil {
			return err
		}
		if req.ClientRequestID != nil {
			if err := q.InsertReplay(ctx, dbq.InsertReplayParams{
				ClientRequestID: *req.ClientRequestID, UserID: p.UserID,
				Route: routeDaily, Status: http.StatusCreated, Body: body,
			}); err != nil {
				return err // 23505 request_replay_pkey: mapped after InTx
			}
		}
		out = Result{Status: http.StatusCreated, Body: body}
		return nil
	})
	// 13. after the transaction, on the pool (M3 D2): PostgreSQL refuses every statement of a transaction after a
	// unique violation, so the lookups that name the conflict run here. The key re-check under the lock normally
	// answers first; the constraints are the safety net for a race it can't see.
	if ce, ok := pgerr.AsConstraint(err, pgerr.Unique); ok {
		switch ce.Constraint {
		case "entry_client_request_uq", "request_replay_pkey":
			err = errReplay
		case "bird_event_daily_uq", "egg_production_uq":
			return Result{}, s.valueHolder(ctx, ce, req) // 409 ALREADY_ENTERED + the entryId owning the key (Z9)
		}
	}
	if errors.Is(err, errReplay) { // the key is already used: a concurrent duplicate, or an older save
		prev, rerr := s.replay(ctx, p, *req.ClientRequestID, routeDaily)
		if errors.Is(rerr, errReplayNotFound) { // its stored reply was purged (7 days) while entry keeps the key
			return Result{}, s.alreadyEntered(ctx, p, *req.ClientRequestID) // 409 ALREADY_ENTERED + that entryId, or STALE
		}
		return prev, rerr
	}
	return out, err
}

// answerDryRun encodes the preview as a 200 and asks InTx to roll back.
func answerDryRun(out *Result, preview DryRunResponse) error {
	body, err := httpx.Marshal(preview)
	if err != nil {
		return err
	}
	*out = Result{Status: http.StatusOK, Body: body}
	return db.ErrRollback
}

const routeDaily = "POST /api/entries/daily"

// errReplayNotFound: no stored reply for the key (never used, or purged after 7 days).
var errReplayNotFound = errors.New("entries: no stored reply")

// replay returns the stored response of an earlier save with the same key (200, same bytes). It never returns a
// zero Result with a nil error: no row → errReplayNotFound; another user or another route → 409 STALE.
func (s *Service) replay(ctx context.Context, p auth.Principal, key uuid.UUID, route string) (Result, error) {
	row, err := s.q.GetReplay(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, errReplayNotFound
	}
	if err != nil {
		return Result{}, err
	}
	if row.UserID != p.UserID || row.Route != route {
		return Result{}, httpx.Stale() // a key is never shared between users or routes
	}
	return Result{Status: http.StatusOK, Body: row.Body}, nil
}

// alreadyEntered answers a reused key whose reply is gone with the entry that holds it, if p created it on
// this route's kind; else 409 STALE (M3 review SEC-1: a key never names another user's entry).
func (s *Service) alreadyEntered(ctx context.Context, p auth.Principal, key uuid.UUID) error {
	e, err := s.q.EntryIDByClientRequest(ctx, key) // id, created_by, kind
	if err != nil {
		return err
	}
	if e.CreatedBy == nil || *e.CreatedBy != p.UserID || e.Kind != dbq.EntryKindDaily {
		return httpx.Stale()
	}
	return httpx.AlreadyEntered(e.ID, messages.EntryAlreadySaved()) // 409 ALREADY_ENTERED, "entryId": e.ID
}
```
```go
// internal/db/tx.go
var ErrRollback = errors.New("rollback")

func (s *Store) InTx(ctx context.Context, fn func(Tx) error) error {
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(t pgx.Tx) error {
		return fn(Tx{Tx: t, Q: dbq.New(t)})
	})
	if errors.Is(err, ErrRollback) { // fn's error rolled the transaction back; for a dry run that is success
		return nil
	}
	return err
}

// internal/platform/httpx/raw.go
// WriteRaw sends pre-encoded JSON. A zero status or nil body is a programming error: answer 500, never a bare 200.
func WriteRaw(w http.ResponseWriter, status int, body []byte) {
	if status == 0 || body == nil {
		WriteError(w, errors.New("httpx: WriteRaw without status or body"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// internal/ledger/lock.go
func LockFarms(ctx context.Context, q *dbq.Queries, ids ...uuid.UUID) error {
	ids = slices.Clone(ids)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) // = ascending text order
	for _, id := range slices.Compact(ids) {
		if err := q.LockFarm(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// internal/entries/save.go
// version formats an entry's coalesce(updated_at, created_at) as RFC 3339 with microseconds (PostgreSQL's precision),
// fixed width so equal instants give equal strings; ifVersion is parsed back and compared in SQL.
func version(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000Z07:00") }
```
```sql
-- db/queries/ledger.sql (sqlc)
-- name: LockFarm :exec
select pg_advisory_xact_lock(hashtextextended(sqlc.arg(farm_id)::uuid::text, 0));

-- name: NegativeCounts :many
-- §6.1 step 2: the (section, sex) pairs that would go below 0 on or after the earliest changed day.
select section_id, sex,
       min(date)::date         as first_negative_date,
       max(date)::date         as last_negative_date,
       min(alive_end)::integer as min_alive_end
from v_section_sex_day
where section_id = any(sqlc.arg(section_ids)::uuid[])
  and date >= sqlc.arg(from_date)::date
  and alive_end < 0
group by section_id, sex;

-- name: FarmAliveEnd :one
select coalesce(sum(alive_end) filter (where sex = 'F'), 0)::integer as f,
       coalesce(sum(alive_end) filter (where sex = 'M'), 0)::integer as m
from v_farm_sex_day
where farm_id = sqlc.arg(farm_id) and date = sqlc.arg(date)::date;

-- db/queries/entries.sql
-- name: InsertEntry :one
insert into entry (kind, farm_id, peer_farm_id, date, series_id, buyer, note, source, client_request_id, created_by,
                   created_at)
values (sqlc.arg(kind), sqlc.arg(farm_id), sqlc.narg(peer_farm_id), sqlc.arg(date), sqlc.narg(series_id),
        sqlc.narg(buyer), sqlc.narg(note), sqlc.arg(source), sqlc.narg(client_request_id), sqlc.narg(created_by),
        sqlc.arg(created_at))   -- the injected clock (M3 D3)
returning id, coalesce(updated_at, created_at)::timestamptz as version_at;

-- name: UpdateEntry :one
-- Edit / correction header; zero rows = the version changed since the client read it → 409 STALE.
update entry
set updated_by = sqlc.arg(updated_by), updated_at = now(), corrected = corrected or sqlc.arg(is_correction)::boolean
where id = sqlc.arg(id) and deleted_at is null
  and coalesce(updated_at, created_at) = sqlc.arg(if_version)::timestamptz
returning id, updated_at::timestamptz as version_at;
-- (M5 D3, as built: db/queries/entrychange.sql UpdateEntryHeader) every change of an entry (edit, correction,
-- delete, undo, restore) moves its version from the injected clock, at least 1 µs past the current one, so two
-- changes at the same frozen instant still give two versions; the runner holds the entry row (select … for update)
-- under the farm locks, so deleted_at is checked there:
--   set updated_at = greatest(sqlc.arg(now)::timestamptz, coalesce(updated_at, created_at) + interval '1 microsecond'),
--       updated_by = sqlc.arg(updated_by)::uuid, corrected = sqlc.arg(corrected)::boolean
--   where id = sqlc.arg(id)::uuid and coalesce(updated_at, created_at) = sqlc.arg(if_version)::timestamptz
--   returning updated_at::timestamptz as version_at;

-- name: InsertBirdEvent :exec
insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, cull_reason, peer_section_id, note)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- db/queries/replay.sql
-- name: InsertReplay :exec
insert into request_replay (client_request_id, user_id, route, status, body) values ($1, $2, $3, $4, $5);

-- name: GetReplay :one
select user_id, route, status, body from request_replay where client_request_id = $1;

-- name: EntryIDByClientRequest :one
select id, created_by, kind from entry where client_request_id = sqlc.arg(client_request_id)::uuid;

-- db/queries/audit.sql
-- name: InsertAuditLog :exec
-- every §4.10 column; `at` from the injected clock (M3 D3); changes '[]' for a create
insert into audit_log (at, user_id, action, entity, entity_id, entry_id, entry_kind, record_types, farm_ids,
                       record_date, reason, same_day_author, summary, changes, old_values, new_values, source,
                       voice_transcript)
values (…);

-- db/queries/live.sql
-- name: EmitLiveEvent :one
-- the live_event row and its pg_notify in one statement (M3 T3; delivered at commit, dropped on rollback)
with ins as (
  insert into live_event (farm_ids, type, payload)
  values (sqlc.arg(farm_ids)::uuid[], sqlc.arg(type), sqlc.arg(payload)::jsonb)
  returning id
)
select ins.id from ins cross join lateral pg_notify('live_event', ins.id::text);
```
Notes on the example:
- **Order matters**: the lock is taken before any count is read, so `loadDailyState`, the per-day bound (Z5), `CheckCounts` and `ReconcileCycles` all see a stable farm; a second save of the same farm waits at `LockFarm` until this one commits, then sees its rows (READ COMMITTED reads the newest committed data per statement).
- **Dry run** (§7.0): `InsertEntry` gets a nil `ClientRequestID`, so the preview never touches `entry_client_request_uq`; the same path up to `ReconcileCycles`, so the preview includes the §6.1 bounds over later days and the cycle effects; `answerDryRun` encodes `{effects, warnings, refusals}` as 200 and returns `db.ErrRollback`, which `InTx` turns into a rollback without an error. No audit, live event or replay row is written; a pending `pg_notify` would be dropped by the rollback anyway.
- **Idempotency** (§7.0): the response is encoded once (`httpx.Marshal`, the same encoder settings as `httpx.JSON`) and those bytes are both sent and stored in `request_replay` inside the save's transaction; a repeat with the same key gets them back unchanged with status 200. Two identical concurrent requests are settled under the farm lock: the one that waited looks the key up again after taking the lock (`EntryIDByClientRequest`), finds the winner's entry and answers from its replay row (`errReplay`), so it gets the winner's bytes with 200 rather than `409 ALREADY_ENTERED` on the winner's rows (M3 D2). `entry_client_request_uq` and the `request_replay` primary key remain the safety net: a 23505 aborts the transaction (PostgreSQL refuses every later statement, NOTES-verify M3), so it is mapped **after** `InTx` returns, on the pool: the key constraints → `errReplay`, a form's value constraint (`bird_event_daily_uq`, `feed_allocation_uq`, …) → `409 ALREADY_ENTERED` with the entry that owns the key. `replay` never returns an empty result with a nil error: no row → `errReplayNotFound` (before the transaction: go on and save; after `errReplay`: the reply was purged, so `409 ALREADY_ENTERED` with the entry that holds the key when the caller created it and it is of the route's kind, else `409 STALE`, *M3 review SEC-1*); another user or route → `409 STALE`. *(M3 review COR-3)* The clock is read inside the transaction once the farm locks are held, so a save that waited on them is dated, checked ("today") and audited at the instant it runs. `WriteRaw` answers 500 rather than send a zero status or an empty body.
- **Version** (§7.0 optimistic concurrency): `InsertEntry`/`UpdateEntry` return `version_at` from the database, never formatted from the Go clock (`entries.version`); *(M3 D3)* `created_at` itself is a parameter from the injected `timex.Clock` (as auth SQL takes `now`), so "today = local date of `created_at`" (§3.2) holds under the frozen test clock, while `live_event.at` and `request_replay.created_at` keep the database `now()` (only the purge, on the real clock, reads them); `ifVersion` is compared in the `UPDATE … where coalesce(updated_at, created_at) = $if_version`, under the farm lock.
- **Errors inside `InTx`** roll the transaction back; nothing is half-saved, and no notification is sent (it would only be delivered at commit).
- **Edits and corrections** (`PUT /api/entries/{id}`) use the same steps with the stored entry's farm (both farms for a transfer, ascending ids), `UpdateEntry` for the header, soft-delete/update/insert of child rows by key, `action = update`, the diff as `changes`. *(M5)* They, and delete, undo and restore, run on `entries.Runner.Change` (§7.8); `deleted_at`, `audit_log.at` and `asOf` are the same injected instant as the version.
- The same skeleton serves every write: only `loadXState`, `planX` and the child inserts change per kind.

### 12.6 Build order (milestones follow the screens' build order, screens.md)
| M | Deliver | Done when |
|---|---|---|
| M0 | Go module in `backend/`, `go.mod` toolchain pin, `sqlc.yaml`, `git mv` of `schema.sql` to `db/migrations/0001_baseline.sql` + `0002_roles.sql`, `cmd/api` (`serve`, `migrate`), `platform` (config, slog, httpx decode/JSON/errors/middleware, timex, num, fmtx, tokens), `db` (pool, InTx, error mapping), auth (login/logout/me, argon2id, sessions, throttling, CSRF/Origin), `/healthz` `/readyz`, Dockerfile, CI (`gofmt`, `go vet`, `staticcheck`, `sqlc diff`, `go test -race` with testcontainers), `cmd/create-owner` | login works end to end through the reverse proxy; auth rows of the §3.3 matrix test pass; image builds and starts |
| M1 | `internal/migratehistory` + `cmd/migrate-history` (+ `--seed-dev`), `internal/testdb` template fixture, `calc` age/week/counts, golden test harness | §10.3 verification passes; goldens 1–12, 26–27 |
| M2 | `periodtable` (`/api/table`) for farm Rezumat + load-more + totals; farm page + summary (S4); JSON golden files | goldens 13–25 |
| M3 | Hrană zilnică form state + save (S7) on the §12.5 skeleton, stock/days left (S11 Stoc), feed report + Consum | goldens 26–28 |
| M4 | series page + track (S3); S11 Livrări, Cost; Prețuri (S12) + price undo tokens; Livrare (S13) | goldens 29–31; viewer JSON has no price keys |
| M5 | Zilnic (S6) incl. eggs/Cat. (§12.5), entries edit/correct/delete/undo/restore with audit, `ledger.CheckCounts` | goldens 33, 37; correction refusals; the concurrency tests of §11.8 (*M5 Q13*: (1) and (3) as two Zilnic saves; (2), opposite-direction transfers, with M7) |
| M6 | remaining tabs (Păsări + Jurnal, Greutate, Producție), section/hall pages (S5), `/api/charts` | golden 32 (moved from M9, Q14); the M6 JSON golden files (tabs, detail, section and series views, charts, section pages and summary, Jurnal); the new routes in the §3.3 matrix test; viewer JSON (Hrană tables, charts and Stats, series page, Jurnal) has no price keys; §11.6 on the seed *(proposed)* |
| M7 | Transfer (S9), Vânzare (S10), `ledger.ReconcileCycles`, manual cycle (D201), guide change | cycle tests; opposite-direction transfer test; *(proposed, M7)* the S9 and S10 board figures, the M7 JSON goldens, the §3.3 and contract rows of every new route, the bench p95 ≤ 300 ms (§11.6) |
| M8 | Acasă per role (S2), alerts, Lipsesc date | goldens 14, 34; *(proposed, M8)* the S2 and S4 board figures, the M8 JSON goldens (home per role and the empty states; the farm and section summary `alerts`), `GET /api/home` in the §3.3 and contract tests, viewer and vet JSON without price keys, the bench p95 ≤ 400 ms (§11.6) |
| M9 | Producție report (S14), Cântărire (S8), Introdus azi (S15), Corectează (S16), Istoric (S17), `export` (.xlsx with excelize) | Cântărire save tests (golden 32 moved to M6, Q14); export of a whole cycle ≤ 3 s; *(proposed, M9)* the §3.3 and contract rows of every M9 route (no null lists, camelCase, `asOf`, 400 `VALIDATION` with `issues[0].path`, viewer without price keys, export headers and ZIP magic), the other M9 reads p95 ≤ 400 ms (§11.6) |
| M10 | Setări: Serii (S18), Ferme (S19), Ghiduri + import (S20), Tipuri de hrană (S21, `internal/feedtypes`), Utilizatori (S22), setup undo tokens | G1–G15, FT1–FT5, U1–U9; full §3.3 matrix |
| M11 | `live`: Hub, Listener (LISTEN/NOTIFY), SSE handler, purge | replay, filter, lagging-subscriber and two-instance tests |
| M12 | `voice`: providers (STT, Anthropic intent, fake), `/stt`, WebSocket `/stream`, catalogue + `BuildTools`, pipeline, answers, fast path, tokens, eval set | eval ≥ 95 % intent accuracy on the set *(target, to agree)*; WebSocket limit tests |

---

## 13. Open questions and assumptions

**From `design/kit/open-questions.md`** (status for the backend):
1. One series per farm — decided (D201): a manual new cycle may pick another active series; birds of that series may then arrive although the farm still holds the old ones (§6.4 C2, C4; §6.14 S7). Remaining old birds are counted in the new cycle from its start.
2. History import — done by the CLI from the extracts (§10.3); from which date the app is the source of truth is the owner's call (go-live date).
3. Real guides — the extracts' guides are imported with illustrative names; replace them through Ghiduri when the real files arrive.
4. Egg total excludes Jos — implemented (D18).
5. Thresholds — in `app_setting` (D19 values).
6. Feed types and their sex — illustrative (D30); editable in S21.
7. Tone "tu" — all messages use "tu".
8. Incubation — out (D182). 9. Cat. 1–3 — counts per hall per day (D183). 10. Lay guide — Productivitate col I (D184).
11. Hîrbovăț feed products — names illustrative (Breeder 2 / Cocoși).
12. Workbook total-row errors — the backend recomputes from sections; the typed 460 kg rows stay as `kg_recorded`.
13. **Speech and AI provider, EU processing, no retention** — open; adapters ready (§8.11).
14. **Voice cost and daily cap** — default 200/day/user (`app_setting`), message proposed.
15. Wake word — not built.
16. Number accuracy in the hall — always prefill; test in a hall; the eval set (§11.8).
17. Russian words / no diacritics — the prompt accepts unaccented Romanian; Russian words → `neinteles` until decided.
18. Transcript in the audit and the notice — implemented as designed; legal consent unanswered.
19. Spoken answers — not built (written only).
20. Shortcut on ChromeOS / Windows layout switch — client only.
21. iPhone microphone permission per session — client only; server unaffected.

**Assumptions made in this spec (to review with the user)**
- A1. (decided, D200) Observator sees no prices anywhere: no lei, no Cost, no price endpoints (`403` on `/api/deliveries*` price routes).
- A2. Managers (and the owner) may create records for past days without a Motiv (filling missing days, D65); only changes to existing records need one.
- A3. Cumulative mortality counts deaths + culls (the register counts culls as deaths, D165); the base is the birds that entered the scope during the cycle.
- A4. A manual new cycle on date X ends the old one on X − 1 (records of X belong to the new cycle); the dialog copy "se închide pe {X}" means "from X".
- A5. A correction that would reopen an emptied cycle is refused when the farm has a later cycle (§6.4 step 4).
- A6. Feed cost of a cycle includes deliveries after the previous cycle's end and before the first birds (pre-stocking, e.g. Hîrbovăț 17.02.2026).
- A7. Days-left window = the last 3 complete days (today included once today's Hrană zilnică is complete).
- A8. Farm-level weight in a week with several section weighings = bird-weighted mean.
- A9. Producție foot "Găini" = hens at the start of the oldest loaded week.
- A10. Istoric lists every action except plain creates, plus creates that carry a voice transcript.
- A11. Migration: Telița feed type by date windows; Telița residuals, link differences and any day the register would take a section below 0 (H3 −9) become `adjustment` rows "diferență registru" on that day.
- A12. Proposed copy (marked *(proposed)* in §6–§8) has no board yet.
- A13. Weighing weight range 1–10 000 g, egg weight 20–120 g, sample size ≥ 1.
- A14. Sessions slide (30 days after last use); a password reset, deactivation, or any role/farm change signs the user out everywhere.
- A15. One feed type per section × sex × day.
- (decided, D201) A manual new cycle may pick the series; Serie nouă into a farm with birds can open that manual cycle in the same request (`manualCycle`).

**Illustrative data** (never treat as real): guide names, feed type names, "Seria 2025" name and its placement date, users (Dr. Ceban, Ion Rusu, Petrea, Observator exemplu) and every author/time, the culls, the sexing error, the Hîrbovăț weighings (10.11.2026) and the shared correction in `illustrative-events-hirbovat.json`, D39 state examples on the boards.


*(proposed, M9)* No M9 design question is open; the weighing comparison with the Greutate table row (golden 32) is verified by `TestM9FiguresMatchGoldens` (NOTES-verify.md). SEC-3 (price data in Istoric) is settled by §3.3 (M9-D13): Istoric is owner and manager only, the manager sees prices (○), so `changes` keep lei and the sale buyer and note for both, the vet and viewer get 403 before any read, and the farm Jurnal returns no audit row (§7.5). Open follow-ups, not M9 work:
- The delivery form's Toast stock at a farm without an open cycle (the form returns `stock: []`, §7.8).
- COR-3: the sale "empties the farm" check works on the farm total.
- COR-4: a transfer into a farm with no source cycle.
- The M8 viewer sub-line "Hîrbovăț" against "fermele tale".
- Q21: whether a growth farm on the export route should be 422 (as first proposed) rather than the 400 now served (§7.14).