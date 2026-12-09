package main

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The read benchmarks' harness (SPEC §11.6, plan M6-D13): BenchmarkFarmReads
// (contract_test.go) on the seed, and BenchmarkScaledReads below on a scaled
// copy of it (M6 Q17).

// benchCase is one timed request of a read benchmark.
type benchCase struct {
	name, method, path, body string
	mkBody                   func() string // the body, when built by before
	before                   func()        // untimed, before each request
	status                   int           // 0 = 200
}

// runBenchCases times each case through the whole server (socket,
// middleware, session check, service, SQL, JSON) as the session token and
// reports its p50 and p95 per request.
func runBenchCases(b *testing.B, s *stack, token string, cases []benchCase) {
	for _, bc := range cases {
		b.Run(bc.name, func(b *testing.B) {
			method, status := cmp.Or(bc.method, http.MethodGet), cmp.Or(bc.status, http.StatusOK)
			client := s.srv.Client()
			var took []time.Duration
			for b.Loop() {
				if bc.before != nil {
					bc.before()
				}
				var body io.Reader
				if bc.body != "" {
					body = strings.NewReader(bc.body)
				}
				if bc.mkBody != nil {
					body = strings.NewReader(bc.mkBody())
				}
				req, err := http.NewRequest(method, s.srv.URL+bc.path, body)
				if err != nil {
					b.Fatal(err)
				}
				req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
				if method != http.MethodGet {
					req.Header.Set("Origin", testOrigin)
					req.Header.Set("Content-Type", "application/json")
				}
				start := time.Now()
				res, err := client.Do(req)
				if err != nil {
					b.Fatal(err)
				}
				var got bytes.Buffer
				_, err = io.Copy(&got, res.Body)
				_ = res.Body.Close()
				took = append(took, time.Since(start))
				if err != nil || res.StatusCode != status {
					b.Fatalf("%s %s: %d %v, want %d: %s", method, bc.path, res.StatusCode, err, status, got.String())
				}
			}
			slices.Sort(took)
			ms := func(q float64) float64 {
				return float64(took[int(q*float64(len(took)-1))]) / float64(time.Millisecond)
			}
			b.ReportMetric(ms(0.50), "p50-ms")
			b.ReportMetric(ms(0.95), "p95-ms")
		})
	}
}

// scopeBenchCases are the M6 reads of plan M6-D13 on the seeded farms, as
// the owner: every tab of the farm table with detail=sections, page 1 and
// load-more (before=56, SAPT 52–55); the section table of H5 and the series
// table of Seria 2026; the charts of every tab (farm, and the Păsări charts
// of H5 and of the series); the Jurnal page 1 and page 2; the section page
// and summary of H5 and H5.1. The farm summary (with latest) and the series
// page are BenchmarkFarmReads' "summary" and "series-page".
func scopeBenchCases(b *testing.B, s *stack, owner seededReader) []benchCase {
	b.Helper()
	hirbID := seededFarm(b, s, "hirbovat")
	hirb := hirbID.String()
	seria2026 := seededSeries(b, s)[1].String()
	section := func(code string) string {
		var id uuid.UUID
		if err := s.d.App.QueryRow(context.Background(), `select id from section where farm_id = $1 and code = $2`,
			hirbID, code).Scan(&id); err != nil {
			b.Fatalf("section %s: %v", code, err)
		}
		return id.String()
	}
	h5, h51 := section("H5"), section("H5.1")
	journal := "/api/farms/" + hirb + "/journal"
	first := decodeBody[struct {
		NextCursor *string `json:"nextCursor"`
	}](b, s.do(b, call{method: http.MethodGet, path: journal, cookie: owner.token}))
	if first.NextCursor == nil {
		b.Fatal("journal: no second page")
	}

	var cases []benchCase
	for _, tab := range []string{"pasari", "hrana", "greutate", "productie"} {
		farmTable := "/api/table?view=farm&farmId=" + hirb + "&tab=" + tab + "&detail=sections"
		cases = append(cases,
			benchCase{name: "table-" + tab + "-sections", path: farmTable},
			benchCase{name: "table-" + tab + "-sections-load-more", path: farmTable + "&before=56"},
			benchCase{name: "table-" + tab + "-section-h5", path: "/api/table?view=section&sectionId=" + h5 + "&tab=" + tab},
			benchCase{name: "table-" + tab + "-series", path: "/api/table?view=series&seriesId=" + seria2026 + "&tab=" + tab},
			benchCase{name: "charts-" + tab, path: "/api/charts?view=farm&farmId=" + hirb + "&tab=" + tab},
		)
	}
	return append(cases,
		benchCase{name: "charts-pasari-section-h5", path: "/api/charts?view=section&sectionId=" + h5 + "&tab=pasari"},
		benchCase{name: "charts-pasari-series", path: "/api/charts?view=series&seriesId=" + seria2026 + "&tab=pasari"},
		benchCase{name: "journal", path: journal},
		benchCase{name: "journal-page-2", path: journal + "?cursor=" + url.QueryEscape(*first.NextCursor)},
		benchCase{name: "section-page-h5", path: "/api/sections/" + h5 + "/page"},
		benchCase{name: "section-summary-h5", path: "/api/sections/" + h5 + "/summary"},
		benchCase{name: "section-summary-h5.1", path: "/api/sections/" + h51 + "/summary"},
	)
}

// scaledEnv opts in to BenchmarkScaledReads; copiesEnv sets its number of
// copies (default 4; 0 = the seed itself, analyzed).
const (
	scaledEnv = "IL_BENCH_SCALED"
	copiesEnv = "IL_BENCH_COPIES"
)

// BenchmarkScaledReads times the seed's reads on production-sized data (M6
// Q17, plan M6-D13; recorded in NOTES-verify, not a CI gate). It copies the
// seeded database, then scaleSeed copies Hîrbovăț's and Telița's history
// into four extra farm pairs with their dates shifted back 1–4 years (about
// five years of daily rows in every table), and times the M2–M6 reads of
// Hîrbovăț and of every farm as the owner. It runs only with
// IL_BENCH_SCALED=1 (IL_BENCH_COPIES=n for another number of copies),
// without -race:
//
//	IL_BENCH_SCALED=1 go test -run '^$' -bench ScaledReads -benchtime 100x ./cmd/api
func BenchmarkScaledReads(b *testing.B) {
	if os.Getenv(scaledEnv) != "1" {
		b.Skip("set " + scaledEnv + "=1 to build the scaled database (M6 Q17)")
	}
	s := newSeededStack(b)
	owner := seededSession(b, s, "proprietar")
	hirb, tel := seededFarm(b, s, "hirbovat").String(), seededFarm(b, s, "telita").String()
	seria2026 := seededSeries(b, s)[1].String()
	cases := []benchCase{
		{name: "table-page", path: "/api/table?view=farm&farmId=" + hirb},
		{name: "table-load-more", path: "/api/table?view=farm&farmId=" + hirb + "&before=56"},
		{name: "summary", path: "/api/farms/" + hirb + "/summary"},
		{name: "summary-growth", path: "/api/farms/" + tel + "/summary"},
		{name: "bootstrap", path: "/api/bootstrap"},
		{name: "reports-feed", path: "/api/reports/feed"},
		{name: "consum-page", path: "/api/table?view=report-feed&farmId=" + hirb},
		{name: "series-page", path: "/api/series/" + seria2026 + "/page"},
		{name: "feed-form", path: "/api/forms/feed-daily?farmId=" + hirb + "&date=2026-11-18"},
		{name: "daily-form", path: "/api/forms/daily?farmId=" + hirb + "&date=2026-11-18"},
	}
	cases = append(cases, scopeBenchCases(b, s, owner)...)
	// The ids and the Jurnal cursor are read above, on the seed as it is.
	copies := 4
	if n, err := strconv.Atoi(os.Getenv(copiesEnv)); err == nil && n >= 0 {
		copies = n
	}
	scaleSeed(b, s.d, copies)
	runBenchCases(b, s, owner.token, cases)
}

// scaleSeed copies the history of the seeded farms Hîrbovăț and Telița
// copies times, the k-th copy into a new farm pair ("Hîrbovăț k", "Telița
// k") with every date and instant shifted back k years: the sections, the
// series (one closed copy per series and k), the cycles (a copy of the open
// cycle ends on today − k years), the entries and every row under them
// (bird events with their peer sections, eggs, feed allocations,
// deliveries with their prices, stock adjustments, weighings, legacy
// mortality). Audit, live and session rows are not copied. It runs as the
// owner role, then analyzes the database.
func scaleSeed(b *testing.B, d *testdb.DB, copies int) {
	b.Helper()
	ctx := context.Background()
	conn, err := d.Pool(testdb.RoleOwner).Acquire(ctx)
	if err != nil {
		b.Fatal(err)
	}
	defer conn.Release()
	// One session: the id maps are temp tables. Every statement is plain SQL
	// without input (copies and today are constants of the test).
	script := `
create temp table map_farm as
  select f.id as old_id, gen_random_uuid() as new_id, k
  from farm f cross join generate_series(1, $COPIES) k
  where f.name_key in ('hirbovat', 'telita');
insert into farm (id, name, name_key, type, guide_id)
  select m.new_id, f.name || ' ' || m.k, f.name_key || '-' || m.k, f.type, f.guide_id
  from map_farm m join farm f on f.id = m.old_id;

create temp table map_section as
  select s.id as old_id, gen_random_uuid() as new_id, m.k
  from section s join map_farm m on m.old_id = s.farm_id;
insert into section (id, farm_id, code, parent_id, sort_order, retired_at, retired_by, created_at)
  select ms.new_id, mf.new_id, s.code, mp.new_id, s.sort_order, s.retired_at - make_interval(years => ms.k),
    s.retired_by, s.created_at - make_interval(years => ms.k)
  from section s
  join map_section ms on ms.old_id = s.id
  join map_farm mf on mf.old_id = s.farm_id and mf.k = ms.k
  left join map_section mp on mp.old_id = s.parent_id and mp.k = ms.k;

create temp table map_series as
  select s.id as old_id, gen_random_uuid() as new_id, k
  from series s cross join generate_series(1, $COPIES) k;
insert into series (id, name, name_key, year, status, placement_date, placement_farm_id, placement_inferred,
    age_at_placement_days, closed_at, created_at)
  select ms.new_id, s.name || ' −' || ms.k, s.name_key || '-' || ms.k, 2040 + 10 * ms.k + (s.year - 2025), 'closed',
    (s.placement_date - make_interval(years => ms.k))::date, mf.new_id, s.placement_inferred, s.age_at_placement_days,
    now(), s.created_at - make_interval(years => ms.k)
  from series s
  join map_series ms on ms.old_id = s.id
  left join map_farm mf on mf.old_id = s.placement_farm_id and mf.k = ms.k;

insert into cycle (series_id, farm_id, guide_id, start_date, end_date, started_by, start_inferred, ended_by, start_reason)
  select ms.new_id, mf.new_id, c.guide_id, (c.start_date - make_interval(years => mf.k))::date,
    (coalesce(c.end_date, date '$TODAY') - make_interval(years => mf.k))::date, c.started_by, c.start_inferred,
    coalesce(c.ended_by, 'manual'), c.start_reason
  from cycle c
  join map_farm mf on mf.old_id = c.farm_id
  join map_series ms on ms.old_id = c.series_id and ms.k = mf.k;

create temp table map_entry as
  select e.id as old_id, gen_random_uuid() as new_id, mf.k
  from entry e join map_farm mf on mf.old_id = e.farm_id;
insert into entry (id, kind, farm_id, peer_farm_id, date, series_id, buyer, note, source, created_by, created_at,
    updated_by, updated_at, corrected, deleted_at, deleted_by, delete_reason)
  select me.new_id, e.kind, mf.new_id, mp.new_id, (e.date - make_interval(years => me.k))::date, mse.new_id, e.buyer,
    e.note, e.source, e.created_by, e.created_at - make_interval(years => me.k), e.updated_by,
    e.updated_at - make_interval(years => me.k), e.corrected, e.deleted_at - make_interval(years => me.k),
    e.deleted_by, e.delete_reason
  from entry e
  join map_entry me on me.old_id = e.id
  join map_farm mf on mf.old_id = e.farm_id and mf.k = me.k
  left join map_farm mp on mp.old_id = e.peer_farm_id and mp.k = me.k
  left join map_series mse on mse.old_id = e.series_id and mse.k = me.k;

insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty, cull_reason, peer_section_id, note, deleted_at)
  select me.new_id, mf.new_id, ms.new_id, (x.date - make_interval(years => me.k))::date, x.sex, x.type, x.qty,
    x.cull_reason, mp.new_id, x.note, x.deleted_at - make_interval(years => me.k)
  from bird_event x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k
  join map_section ms on ms.old_id = x.section_id and ms.k = me.k
  left join map_section mp on mp.old_id = x.peer_section_id and mp.k = me.k;

insert into egg_production (entry_id, farm_id, section_id, date, floor_eggs, cat1, cat2, cat3, hatching_eggs,
    avg_egg_weight_g, deleted_at)
  select me.new_id, mf.new_id, ms.new_id, (x.date - make_interval(years => me.k))::date, x.floor_eggs, x.cat1, x.cat2,
    x.cat3, x.hatching_eggs, x.avg_egg_weight_g, x.deleted_at - make_interval(years => me.k)
  from egg_production x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k
  join map_section ms on ms.old_id = x.section_id and ms.k = me.k;

insert into feed_allocation (entry_id, farm_id, section_id, date, sex, feed_type_id, g_per_bird, kg_recorded, deleted_at)
  select me.new_id, mf.new_id, ms.new_id, (x.date - make_interval(years => me.k))::date, x.sex, x.feed_type_id,
    x.g_per_bird, x.kg_recorded, x.deleted_at - make_interval(years => me.k)
  from feed_allocation x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k
  join map_section ms on ms.old_id = x.section_id and ms.k = me.k;

insert into feed_delivery (entry_id, farm_id, feed_type_id, date, qty_kg, note, price_per_kg, total_lei, price_input,
    priced_by, priced_at, price_from_register, deleted_at)
  select me.new_id, mf.new_id, x.feed_type_id, (x.date - make_interval(years => me.k))::date, x.qty_kg, x.note,
    x.price_per_kg, x.total_lei, x.price_input, x.priced_by, x.priced_at - make_interval(years => me.k),
    x.price_from_register, x.deleted_at - make_interval(years => me.k)
  from feed_delivery x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k;

insert into feed_stock_adjustment (entry_id, farm_id, feed_type_id, date, qty_kg, note)
  select me.new_id, mf.new_id, x.feed_type_id, (x.date - make_interval(years => me.k))::date, x.qty_kg, x.note
  from feed_stock_adjustment x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k;

insert into weighing (entry_id, farm_id, section_id, date, sex, avg_weight_g, cv_pct, uniformity_pct, sample_size,
    deleted_at)
  select me.new_id, mf.new_id, ms.new_id, (x.date - make_interval(years => me.k))::date, x.sex, x.avg_weight_g, x.cv_pct,
    x.uniformity_pct, x.sample_size, x.deleted_at - make_interval(years => me.k)
  from weighing x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k
  join map_section ms on ms.old_id = x.section_id and ms.k = me.k;

insert into legacy_mortality (entry_id, farm_id, section_id, date, sex, deaths, emptying)
  select me.new_id, mf.new_id, ms.new_id, (x.date - make_interval(years => me.k))::date, x.sex, x.deaths, x.emptying
  from legacy_mortality x
  join map_entry me on me.old_id = x.entry_id
  join map_farm mf on mf.old_id = x.farm_id and mf.k = me.k
  join map_section ms on ms.old_id = x.section_id and ms.k = me.k;

analyze;
`
	script = strings.NewReplacer("$COPIES", strconv.Itoa(copies), "$TODAY", testdb.Today.String()).Replace(script)
	start := time.Now()
	if _, err := conn.Exec(ctx, script); err != nil {
		b.Fatalf("scaled fixture: %v", err)
	}
	var rows struct{ birds, feed, eggs, entries int64 }
	if err := conn.QueryRow(ctx, `select (select count(*) from bird_event), (select count(*) from feed_allocation),
		(select count(*) from egg_production), (select count(*) from entry)`).
		Scan(&rows.birds, &rows.feed, &rows.eggs, &rows.entries); err != nil {
		b.Fatal(err)
	}
	b.Logf("scaled fixture (%d copies) in %s: %d bird events, %d feed allocations, %d egg rows, %d entries",
		copies, time.Since(start).Round(time.Millisecond), rows.birds, rows.feed, rows.eggs, rows.entries)
}

// m7Bench is the M7 write benches' fixture (SPEC §11.6, plan M7-D14): the
// seeded sections H5.1 (Din) and H5.2 (În) of Hîrbovăț, an active series for
// the manual cycles (Seria 2026) and the farm's guide of its type.
type m7Bench struct {
	hirb, tel        uuid.UUID
	din, in          string
	cycleSeries      string
	openCycle, guide string
}

func newM7Bench(b *testing.B, s *stack) m7Bench {
	b.Helper()
	ctx := context.Background()
	m := m7Bench{hirb: seededFarm(b, s, "hirbovat"), tel: seededFarm(b, s, "telita")}
	sectionOf := func(code string) string {
		var id uuid.UUID
		if err := s.d.App.QueryRow(ctx, `select id from section where farm_id = $1 and code = $2`, m.hirb, code).Scan(&id); err != nil {
			b.Fatalf("section %s: %v", code, err)
		}
		return id.String()
	}
	m.din, m.in = sectionOf("H5.1"), sectionOf("H5.2")
	m.cycleSeries = seededSeries(b, s)[1].String() // Seria 2026, open to new records
	if err := s.d.App.QueryRow(ctx, `select id from cycle where farm_id = $1 and end_date is null`, m.hirb).Scan(&m.openCycle); err != nil {
		b.Fatal(err)
	}
	if err := s.d.App.QueryRow(ctx, `select g.id from guide g join farm f on f.type = g.type where f.id = $1 order by g.id limit 1`,
		m.hirb).Scan(&m.guide); err != nil {
		b.Fatal(err)
	}
	return m
}

// softDeleteMoves restores the state before a save (untimed): the Transfer or
// Vânzare entries of kind on 18.11 at the farm are soft-deleted with their
// birds, so each save runs on the same seed.
func softDeleteMoves(b *testing.B, s *stack, farm uuid.UUID, kind string) {
	b.Helper()
	s.exec(b, `update bird_event set deleted_at = $3 where entry_id in (
		select id from entry where farm_id = $1 and kind = $2 and date = $4 and deleted_at is null) and deleted_at is null`,
		farm, kind, testdb.Now(), testdb.Today)
	s.exec(b, `update entry set deleted_at = $3, deleted_by = (select id from app_user where login = 'proprietar')
		where farm_id = $1 and kind = $2 and date = $4 and deleted_at is null`, farm, kind, testdb.Now(), testdb.Today)
}

// BenchmarkM7Moves times the Transfer and Vânzare creates on the seed as the
// owner (M7-D14, plan T15 criterion 4), on a fresh copy of the seed: the dry
// runs (nothing written), then the saves. Each save's before soft-deletes the
// previous save's entry, untimed; a save's clientRequestId is new each time.
//
//	go test -run '^$' -bench M7Moves -benchtime 50x ./cmd/api
func BenchmarkM7Moves(b *testing.B) {
	s := newSeededStack(b)
	owner := seededSession(b, s, "proprietar")
	m := newM7Bench(b, s)
	transfer := func(dryRun bool) func() string {
		return func() string {
			body := `{"date":"2026-11-18","fromSectionId":"` + m.din + `","toSectionId":"` + m.in + `","F":1,"M":0`
			if dryRun {
				return body + `,"dryRun":true}`
			}
			return body + `,"clientRequestId":"` + uuid.NewString() + `"}`
		}
	}
	sale := func(dryRun bool) func() string {
		return func() string {
			body := `{"farmId":"` + m.hirb.String() + `","date":"2026-11-18","rows":[{"sectionId":"` + m.din + `","F":1,"M":0}]`
			if dryRun {
				return body + `,"dryRun":true}`
			}
			return body + `,"clientRequestId":"` + uuid.NewString() + `"}`
		}
	}
	runBenchCases(b, s, owner.token, []benchCase{
		{name: "transfer-dry-run", method: http.MethodPost, path: "/api/entries/transfer", mkBody: transfer(true)},
		{name: "sale-dry-run", method: http.MethodPost, path: "/api/entries/sale", mkBody: sale(true)},
		{name: "transfer-save", method: http.MethodPost, path: "/api/entries/transfer", mkBody: transfer(false),
			before: func() { softDeleteMoves(b, s, m.hirb, "transfer") }, status: http.StatusCreated},
		{name: "sale-save", method: http.MethodPost, path: "/api/entries/sale", mkBody: sale(false),
			before: func() { softDeleteMoves(b, s, m.hirb, "sale") }, status: http.StatusCreated},
	})
}

// BenchmarkM7Cycles times the manual cycle dry run and save, the guide change
// and the Zilnic save with its reconcile, as the owner (M7-D14), on a fresh
// copy of the seed. The manual cycle save on Telița is undone by its before
// (the cycle row of 18.11 deleted as the owner role); the guide change
// alternates between the farm's guide and "fără ghid", so each is a change.
//
//	go test -run '^$' -bench M7Cycles -benchtime 50x ./cmd/api
func BenchmarkM7Cycles(b *testing.B) {
	s := newSeededStack(b)
	owner := seededSession(b, s, "proprietar")
	m := newM7Bench(b, s)
	ctx := context.Background()
	cycle := func(dryRun bool) string {
		body := `{"date":"2026-11-18","guideId":null,"seriesId":"` + m.cycleSeries + `","reason":"Test"`
		if dryRun {
			return body + `,"dryRun":true}`
		}
		return body + `}`
	}
	undoCycle := func() {
		if _, err := s.d.Pool(testdb.RoleOwner).Exec(ctx, `delete from cycle where farm_id = $1 and started_by = 'manual' and start_date = $2`,
			m.tel, testdb.Today); err != nil {
			b.Fatal(err)
		}
	}
	guideToggle := 0
	guideBody := func() string {
		guideToggle++
		if guideToggle%2 == 0 {
			return `{"guideId":null}`
		}
		return `{"guideId":"` + m.guide + `"}`
	}
	dailySave, clearDaily := seededZilnicDay(b, s, m.hirb)
	runBenchCases(b, s, owner.token, []benchCase{
		{name: "cycle-dry-run", method: http.MethodPost, path: "/api/farms/" + m.hirb.String() + "/cycles", body: cycle(true)},
		{name: "cycle-save", method: http.MethodPost, path: "/api/farms/" + m.tel.String() + "/cycles", body: cycle(false),
			before: undoCycle, status: http.StatusCreated},
		{name: "guide-change", method: http.MethodPatch, path: "/api/cycles/" + m.openCycle + "/guide", mkBody: guideBody},
		{name: "daily-save-reconcile", method: http.MethodPost, path: dailyPath, body: dailySave, before: clearDaily,
			status: http.StatusCreated},
	})
}
