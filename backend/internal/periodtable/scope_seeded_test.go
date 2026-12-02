package periodtable_test

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The seeded tests of the leaf-first day query and its scopes (plan T2
// criteria 4–6). TestMain (seed.Main) is in seeded_test.go.

// farmByKey is the seeded farm with the name key ("hirbovat", "telita").
func farmByKey(t *testing.T, db dbq.DBTX, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.QueryRow(t.Context(), `select id from farm where name_key = $1`, key).Scan(&id); err != nil {
		t.Fatalf("farm %s: %v", key, err)
	}
	return id
}

func d26(m, d int) timex.Day { return timex.MustDay(2026, time.Month(m), d) }

// TestReadDaysMatchesM2 (criterion 4): ReadDays, now a rollup over the leaf
// query, gives the M2 statement's rows (kept below as the oracle) for both
// scopes, with and without chips, over the whole Hîrbovăț Seria 2026 cycle
// to 18.11.2026, a late page, the Seria 2025 cycle (legacy mortality) and
// the Telița cycle.
func TestReadDaysMatchesM2(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	hirbovat, telita := farmByKey(t, d.App, "hirbovat"), farmByKey(t, d.App, "telita")
	for _, c := range []struct {
		name     string
		farm     uuid.UUID
		from, to timex.Day
	}{
		{"Hîrbovăț Seria 2026", hirbovat, d26(2, 22), testdb.Today},
		{"Hîrbovăț SAPT 56–59", hirbovat, d26(10, 27), testdb.Today},
		{"Hîrbovăț Seria 2025", hirbovat, timex.MustDay(2025, 3, 7), timex.MustDay(2026, 1, 28)},
		{"Telița Seria 2026", telita, timex.MustDay(2025, 10, 7), d26(2, 28)},
	} {
		for _, scope := range []string{periodtable.ScopeFarm, periodtable.ScopeHall} {
			for _, chips := range []bool{false, true} {
				name := fmt.Sprintf("%s %s chips=%v", c.name, scope, chips)
				q := periodtable.DaysQuery{FarmID: c.farm, Scope: scope, From: c.from, To: c.to, WithChips: chips,
					PeriodFrom: c.from.AddDays(-30), PeriodTo: c.to}
				want, wantType, wantChips := m2Days(t, ctx, d.App, q)
				got, err := periodtable.ReadDays(ctx, d.App, q)
				if err != nil {
					t.Fatal(err)
				}
				if got.FarmType != wantType || strings.Join(got.Chips, ",") != strings.Join(wantChips, ",") {
					t.Errorf("%s: type %q chips %v, M2 %q %v", name, got.FarmType, got.Chips, wantType, wantChips)
				}
				if len(got.Rows) != len(want) {
					t.Fatalf("%s: %d rows, M2 %d", name, len(got.Rows), len(want))
				}
				bad := 0
				for i, r := range got.Rows {
					if g := line(r); g != want[i] {
						bad++
						t.Errorf("%s row %d:\n got %s\n M2  %s", name, i, g, want[i])
					}
					if bad > 3 {
						t.FailNow()
					}
				}
			}
		}
	}
}

// line is every M2 field of a ScopeDay as text.
func line(r periodtable.ScopeDay) string {
	return fmt.Sprintf("%s %q %s alive %v→%v mort %v culls %v sold %v mrows %d eggs %d/%d inc %d jos %d cat %d·%d·%d g %s/%d hen %d kg %s·%s fed %v frows %d w %s·%s/%v n %v legacy %v %v %v",
		r.ScopeID, r.Code, r.Date, r.AliveStart, r.AliveEnd, r.Mortality, r.Culls, r.Sold, r.MortalityRows,
		r.Eggs, r.EggRows, r.Hatching, r.Floor, r.Cat1, r.Cat2, r.Cat3, r.EggGrams.String(), r.WeighedEggs, r.HenDays,
		r.FeedKg.F.String(), r.FeedKg.M.String(), r.FedBirdDays, r.FeedRows,
		r.WeightGrams.F.String(), r.WeightGrams.M.String(), r.WeighedBirds, r.Weighings,
		r.LegacyDeaths, r.LegacyRows, r.EmptyingRows)
}

// m2Days runs the M2 statement and returns its rows as lines.
func m2Days(t *testing.T, ctx context.Context, db dbq.DBTX, q periodtable.DaysQuery) ([]string, string, []string) {
	t.Helper()
	chips, args := m2NoChipsSQL, []any{q.FarmID, q.From, q.To}
	if q.WithChips {
		chips, args = m2ChipsSQL, append(args, q.PeriodFrom, q.PeriodTo)
	}
	sql := strings.NewReplacer("{{chips}}", chips, "{{scope}}", m2ScopeSQL[q.Scope]).Replace(m2DaysSQL)
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := pgx.CollectRows(rows, pgx.RowToStructByName[m2DayRow])
	if err != nil {
		t.Fatal(err)
	}
	out, farmType, chipList := make([]string, 0, len(raw)), "", []string{}
	ps := func(f, m int) calc.PerSex[int] { return calc.PerSex[int]{F: f, M: m} }
	pd := func(f, m decimal.Decimal) calc.PerSex[decimal.Decimal] {
		return calc.PerSex[decimal.Decimal]{F: f, M: m}
	}
	for _, r := range raw {
		farmType, chipList = r.FarmType, r.Chips
		out = append(out, line(periodtable.ScopeDay{
			ScopeID: r.ScopeID, Code: r.ScopeCode,
			DayFigures: calc.DayFigures{
				Date: r.Date, AliveStart: ps(r.AliveStartF, r.AliveStartM), AliveEnd: ps(r.AliveEndF, r.AliveEndM),
				Mortality: ps(r.MortalityF, r.MortalityM), Culls: ps(r.CullsF, r.CullsM), Sold: ps(r.SoldF, r.SoldM),
				Eggs: r.Eggs, Hatching: r.Hatching, Floor: r.FloorEggs, Cat1: r.Cat1, Cat2: r.Cat2, Cat3: r.Cat3,
				EggGrams: r.EggGrams, WeighedEggs: r.WeighedEggs, HenDays: r.HenDays,
				FeedKg: pd(r.KgF, r.KgM), FedBirdDays: ps(r.FedF, r.FedM),
			},
			MortalityRows: r.MortalityRows, EggRows: r.EggRows, FeedRows: r.FeedRows,
			WeightGrams: pd(r.WeightGramsF, r.WeightGramsM), WeighedBirds: ps(r.WeighedBirdsF, r.WeighedBirdsM),
			Weighings:    ps(r.WeighingsF, r.WeighingsM),
			LegacyDeaths: ps(r.LegacyDeathsF, r.LegacyDeathsM), LegacyRows: ps(r.LegacyRowsF, r.LegacyRowsM),
			EmptyingRows: ps(r.EmptyingRowsF, r.EmptyingRowsM),
		}))
	}
	return out, farmType, chipList
}

//go:embed testdata/dense_alive.sql
var denseAliveSQL string

// TestLeafAliveMatchesDenseView (criterion 5): for every Hîrbovăț leaf × sex
// × day from 22.02.2026 to 18.11.2026, the compartment scope's alive at the
// end of the day is the dense view's (app.today = 18.11.2026); a day the view
// has no row for (before a section's first event) has no birds.
func TestLeafAliveMatchesDenseView(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	farm := farmByKey(t, d.App, "hirbovat")
	from, to := d26(2, 22), testdb.Today
	ld, err := periodtable.ReadLeafDays(ctx, d.App, periodtable.LeafQuery{Windows: []periodtable.FarmWindow{{FarmID: farm, From: from, To: to}}})
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		section uuid.UUID
		sex     string
		date    timex.Day
	}
	dense := map[key]int{}
	rows, err := d.App.Query(ctx, denseAliveSQL, farm, from, to)
	if err != nil {
		t.Fatal(err)
	}
	var k key
	var alive int
	if _, err := pgx.ForEachRow(rows, []any{&k.section, &k.sex, &k.date, &alive}, func() error {
		dense[k] = alive
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	leaves := map[uuid.UUID]bool{}
	for _, r := range ld.Leaves {
		leaves[r.SectionID] = true
	}
	compared, bad := 0, 0
	for leaf := range leaves {
		for _, r := range periodtable.Rollup(ld, periodtable.LeafScope{Kind: periodtable.KindCompartment, ID: leaf}) {
			for sex, got := range map[string]int{"F": r.AliveEnd.F, "M": r.AliveEnd.M} {
				want, ok := dense[key{leaf, sex, r.Date}]
				if !ok && got != 0 {
					t.Errorf("%s %s %s: alive %d, the view has no row", leaf, sex, r.Date, got)
					bad++
				}
				if ok && got != want {
					t.Errorf("%s %s %s: alive %d, view %d", leaf, sex, r.Date, got, want)
					bad++
				}
				compared++
				if bad > 5 {
					t.FailNow()
				}
			}
		}
	}
	if want := len(leaves) * 2 * (to.DaysSince(from) + 1); len(leaves) != 6 || compared != want || len(dense) == 0 {
		t.Errorf("compared %d leaf × sex × days over %d leaves (view rows %d), want %d over 6", compared, len(leaves), len(dense), want)
	}
}

// pct is 100 × n ÷ base at the given decimals, as text.
func pct(n, base, places int) string {
	return decimal.NewFromInt(int64(n)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(int64(base))).StringFixed(int32(places))
}

// TestScopeFiguresSeeded (criterion 6): scope figures at the end of
// 18.11.2026 on the seed.
func TestScopeFiguresSeeded(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	hirbovat := farmByKey(t, d.App, "hirbovat")
	section := func(code string) uuid.UUID {
		var id uuid.UUID
		if err := d.App.QueryRow(ctx, `select id from section where farm_id = $1 and code = $2`, hirbovat, code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	read := func(ws ...periodtable.FarmWindow) periodtable.LeafDays {
		ld, err := periodtable.ReadLeafDays(ctx, d.App, periodtable.LeafQuery{Windows: ws})
		if err != nil {
			t.Fatal(err)
		}
		return ld
	}
	last := func(rows []periodtable.ScopeDay) periodtable.ScopeDay {
		if len(rows) == 0 || rows[len(rows)-1].Date != testdb.Today {
			t.Fatalf("rows end %v, want 18.11.2026", rows)
		}
		return rows[len(rows)-1]
	}
	type figures struct {
		Alive, Base, Deaths calc.PerSex[int]
		Pct                 string
	}
	of := func(r periodtable.ScopeDay, places int) figures {
		return figures{r.AliveEnd, r.Base, r.CumDeaths,
			pct(r.CumDeaths.F, r.Base.F, places) + " · " + pct(r.CumDeaths.M, r.Base.M, places)}
	}
	ps := func(f, m int) calc.PerSex[int] { return calc.PerSex[int]{F: f, M: m} }

	// The Hîrbovăț cycle 22.02.2026–, read whole and as its last page.
	for _, w := range []periodtable.FarmWindow{
		{FarmID: hirbovat, From: d26(2, 22), To: testdb.Today},
		{FarmID: hirbovat, Origin: d26(2, 22), From: d26(11, 12), To: testdb.Today},
	} {
		ld := read(w)
		farm := last(periodtable.Rollup(ld, periodtable.LeafScope{Kind: periodtable.KindFarm, ID: hirbovat}))
		// Golden 9 base; §5.5 5,66 % · 34,66 %.
		if got, want := of(farm, 2), (figures{ps(12561, 794), ps(26883, 3024), ps(1521, 1048), "5.66 · 34.66"}); got != want {
			t.Errorf("farm from %s: %+v, want %+v", w.From, got, want)
		}
		h5 := last(periodtable.Rollup(ld, periodtable.LeafScope{Kind: periodtable.KindHall, ID: section("H5"), Code: "H5"}))
		// Pe hale board: H5 % cum. 5,1 · 33,2 (456 ÷ 9 000 = 5,07; 331 ÷ 996 = 33,23).
		if got, want := of(h5, 1), (figures{ps(8544, 665), ps(9000, 996), ps(456, 331), "5.1 · 33.2"}); got != want {
			t.Errorf("H5 from %s: %+v, want %+v", w.From, got, want)
		}
		h6 := last(periodtable.Rollup(ld, periodtable.LeafScope{Kind: periodtable.KindHall, ID: section("H6"), Code: "H6"}))
		// Pe hale board: H6 % cum. 6,0 · 32,5 (539 ÷ 9 000 = 5,99; 324 ÷ 996 = 32,53).
		if got, want := of(h6, 1), (figures{ps(4017, 129), ps(9000, 996), ps(539, 324), "6.0 · 32.5"}); got != want {
			t.Errorf("H6 from %s: %+v, want %+v", w.From, got, want)
		}
	}

	// Seria 2026: Telița then Hîrbovăț, each inside its cycle; whole and as
	// the last page (Telița's window empty, its cycle in the cumulants).
	telita := farmByKey(t, d.App, "telita")
	tFrom, tTo := timex.MustDay(2025, 10, 7), d26(2, 28)
	var series uuid.UUID
	if err := d.App.QueryRow(ctx, `select id from series where name = 'Seria 2026'`).Scan(&series); err != nil {
		t.Fatal(err)
	}
	for _, ws := range [][]periodtable.FarmWindow{
		{{FarmID: telita, From: tFrom, To: tTo}, {FarmID: hirbovat, From: d26(2, 22), To: testdb.Today}},
		{{FarmID: telita, Origin: tFrom, From: d26(11, 12), To: tTo}, {FarmID: hirbovat, Origin: d26(2, 22), From: d26(11, 12), To: testdb.Today}},
	} {
		rows := periodtable.Rollup(read(ws...), periodtable.LeafScope{Kind: periodtable.KindSeries, ID: series})
		// S3: 7,92 % · 36,67 % over placed 28 080 · 3 510. Deaths ♀ 2 225 =
		// Telița 704 (mortality-telita-daily.json meta totals) + Hîrbovăț
		// 1 521 (§5.5); ♂ 1 287 = 239 + 1 048. (The plan's 2 224 is one short.)
		if got, want := of(last(rows), 2), (figures{ps(12561, 794), ps(28080, 3510), ps(2225, 1287), "7.92 · 36.67"}); got != want {
			t.Errorf("Seria 2026 from %s: %+v, want %+v", ws[1].From, got, want)
		}
		for i := 1; i < len(rows); i++ {
			if rows[i].AliveStart != rows[i-1].AliveEnd {
				t.Fatalf("Seria 2026 alive breaks on %s: %+v after %+v", rows[i].Date, rows[i].AliveStart, rows[i-1].AliveEnd)
			}
		}
	}
}

// The M2 day statement (bc6d80f), kept as the oracle of TestReadDaysMatchesM2
// until the M6 goldens pass (plan Risks).

var m2ScopeSQL = map[string]string{
	periodtable.ScopeFarm: `unit_scope as (
  select distinct l.unit_id, $1::uuid as scope_id from leaf l
), scopes as (
  select $1::uuid as scope_id, ''::text as scope_code
)`,
	periodtable.ScopeHall: `unit_scope as (
  select distinct l.unit_id, l.unit_id as scope_id from leaf l
), scopes as (
  select us.scope_id, s.code as scope_code from unit_scope us join section s on s.id = us.scope_id
)`,
}

const (
	m2ChipsSQL = `array(
           select t.chip from (
             select c.ord, c.chip
             from (values (1, 'mortalitate', 'mortality'::bird_event_type), (2, 'sacrificare', 'cull'),
                          (3, 'eroare_sexare', 'sexing_error'), (4, 'transfer', 'transfer'),
                          (5, 'populare', 'placement'), (6, 'vanzare', 'sale')) c(ord, chip, typ)
             where exists (select 1 from bird_event e join entry n on n.id = e.entry_id and n.deleted_at is null
                           where e.farm_id = $1 and e.deleted_at is null and e.type = c.typ
                             and e.date between $4::date and $5::date)
                or (c.typ = 'mortality' and exists (
                      select 1 from legacy_mortality lm join entry n on n.id = lm.entry_id and n.deleted_at is null
                      where lm.farm_id = $1 and lm.date between $4::date and $5::date))
             union all
             select 7, 'hrana' where exists (
               select 1 from feed_allocation fa join entry n on n.id = fa.entry_id and n.deleted_at is null
               where fa.farm_id = $1 and fa.deleted_at is null and fa.date between $4::date and $5::date)
             union all
             select 8, 'cantarire' where exists (
               select 1 from weighing w join entry n on n.id = w.entry_id and n.deleted_at is null
               where w.farm_id = $1 and w.deleted_at is null and w.date between $4::date and $5::date)
             union all
             select 9, 'oua' where exists (
               select 1 from egg_production ep join entry n on n.id = ep.entry_id and n.deleted_at is null
               where ep.farm_id = $1 and ep.deleted_at is null and ep.date between $4::date and $5::date)
           ) t order by t.ord)::text[]`
	m2NoChipsSQL = `'{}'::text[]`
)

// m2DaysSQL is the PeriodTable day query (§7.4 Performance: one pass over the
// days' deltas plus one running-count seed at the first day). Parameters: $1
// farm, $2–$3 the days, and with chips $4–$5 the period of the chips. The
// placeholders {{chips}} and {{scope}} take m2ChipsSQL (or m2NoChipsSQL) and a
// m2ScopeSQL entry, constants only. The "-- name:" line lets a query tracer
// name it like the sqlc queries.
//
// Rules applied here, once:
//   - alive = the running sum of live bird events (§5.3); alive_start = the end
//     of the day before;
//   - hen-days (§5.6 as amended by M2 Q1): an egg unit's hens at the start of
//     the day count when the unit has a filled egg total that day, or when its
//     hens are gone at the end of the day (the sale or emptying day, H7 on
//     14.11.2026). Egg parts and egg weight count only unit-days with a total;
//   - feed kg = the migrated kg, else g × birds at the start of the day / 1000
//     (DATA03); fed bird-days count the allocations whose kg is above 0, so a
//     register row of 0 kg on a sell-out day (H7 14.11.2026) is not a fed day

const m2DaysSQL = `-- name: PeriodTableDays
with meta as (
  select f.type::text as farm_type,
         {{chips}} as chips
  from farm f
  where f.id = $1
), leaf as (
  select s.id as section_id, coalesce(s.parent_id, s.id) as unit_id
  from section s
  where s.farm_id = $1 and not exists (select 1 from section c where c.parent_id = s.id)
), days as (
  select g::date as date from generate_series($2::date, $3::date, interval '1 day') g
), delta as (
  select x.section_id, x.sex, x.date, x.delta, x.deaths, x.culls, x.sold, x.mortality_entered
  from v_section_sex_delta x
  where x.farm_id = $1 and x.date between $2::date and $3::date
), seed as (
  select x.section_id, x.sex, sum(x.delta) as alive
  from v_section_sex_delta x
  where x.farm_id = $1 and x.date < $2::date
  group by x.section_id, x.sex
), leaf_day as (
  select l.section_id, l.unit_id, sx.sex, d.date,
         coalesce(x.delta, 0) as delta, coalesce(x.deaths, 0) as mortality, coalesce(x.culls, 0) as culls,
         coalesce(x.sold, 0) as sold, coalesce(x.mortality_entered, false) as mortality_entered,
         coalesce(sd.alive, 0)
           + sum(coalesce(x.delta, 0)) over (partition by l.section_id, sx.sex order by d.date) as alive_end
  from leaf l
  cross join (values ('F'::sex), ('M'::sex)) sx(sex)
  cross join days d
  left join seed sd on sd.section_id = l.section_id and sd.sex = sx.sex
  left join delta x on x.section_id = l.section_id and x.sex = sx.sex and x.date = d.date
), feed as (
  select ld.unit_id, ld.date, ld.sex, ld.alive_end - ld.delta as birds_start,
         coalesce(fa.kg_recorded, fa.g_per_bird * (ld.alive_end - ld.delta) / 1000.0) as kg
  from feed_allocation fa
  join entry n on n.id = fa.entry_id and n.deleted_at is null
  join leaf_day ld on ld.section_id = fa.section_id and ld.sex = fa.sex and ld.date = fa.date
  where fa.farm_id = $1 and fa.deleted_at is null and fa.date between $2::date and $3::date
), unit_bird as (
  select unit_id, date,
         sum(alive_end - delta) filter (where sex = 'F') as alive_start_f,
         sum(alive_end - delta) filter (where sex = 'M') as alive_start_m,
         sum(alive_end) filter (where sex = 'F') as alive_end_f,
         sum(alive_end) filter (where sex = 'M') as alive_end_m,
         sum(mortality) filter (where sex = 'F') as mortality_f,
         sum(mortality) filter (where sex = 'M') as mortality_m,
         sum(culls) filter (where sex = 'F') as culls_f,
         sum(culls) filter (where sex = 'M') as culls_m,
         sum(sold) filter (where sex = 'F') as sold_f,
         sum(sold) filter (where sex = 'M') as sold_m,
         count(*) filter (where mortality_entered) as mortality_rows
  from leaf_day
  group by unit_id, date
), unit_feed as (
  select unit_id, date,
         sum(kg) filter (where sex = 'F') as kg_f,
         sum(kg) filter (where sex = 'M') as kg_m,
         sum(birds_start) filter (where sex = 'F' and kg > 0) as fed_f,
         sum(birds_start) filter (where sex = 'M' and kg > 0) as fed_m,
         count(*) as feed_rows
  from feed
  group by unit_id, date
), unit_egg as (
  select ep.section_id as unit_id, ep.date,
         sum(ep.total_eggs) as eggs,
         count(ep.total_eggs) as egg_rows,
         sum(ep.hatching_eggs) filter (where ep.total_eggs is not null) as hatching,
         sum(ep.floor_eggs) filter (where ep.total_eggs is not null) as floor_eggs,
         sum(ep.cat1) filter (where ep.total_eggs is not null) as cat1,
         sum(ep.cat2) filter (where ep.total_eggs is not null) as cat2,
         sum(ep.cat3) filter (where ep.total_eggs is not null) as cat3,
         sum(ep.total_eggs * ep.avg_egg_weight_g) as egg_grams,
         sum(ep.total_eggs) filter (where ep.avg_egg_weight_g is not null) as weighed_eggs
  from egg_production ep
  join entry n on n.id = ep.entry_id and n.deleted_at is null
  where ep.farm_id = $1 and ep.deleted_at is null and ep.date between $2::date and $3::date
  group by ep.section_id, ep.date
), unit_weigh as (
  select ld.unit_id, ld.date,
         sum(w.avg_weight_g * ld.alive_end) filter (where w.sex = 'F') as weight_grams_f,
         sum(w.avg_weight_g * ld.alive_end) filter (where w.sex = 'M') as weight_grams_m,
         sum(ld.alive_end) filter (where w.sex = 'F') as weighed_birds_f,
         sum(ld.alive_end) filter (where w.sex = 'M') as weighed_birds_m,
         count(*) filter (where w.sex = 'F') as weighings_f,
         count(*) filter (where w.sex = 'M') as weighings_m
  from weighing w
  join entry n on n.id = w.entry_id and n.deleted_at is null
  join leaf_day ld on ld.section_id = w.section_id and ld.sex = w.sex and ld.date = w.date
  where w.farm_id = $1 and w.deleted_at is null and w.date between $2::date and $3::date
  group by ld.unit_id, ld.date
), unit_legacy as (
  select l.unit_id, lm.date,
         sum(lm.deaths) filter (where lm.sex = 'F' and not lm.emptying) as legacy_deaths_f,
         sum(lm.deaths) filter (where lm.sex = 'M' and not lm.emptying) as legacy_deaths_m,
         count(*) filter (where lm.sex = 'F' and not lm.emptying) as legacy_rows_f,
         count(*) filter (where lm.sex = 'M' and not lm.emptying) as legacy_rows_m,
         count(*) filter (where lm.sex = 'F' and lm.emptying) as emptying_rows_f,
         count(*) filter (where lm.sex = 'M' and lm.emptying) as emptying_rows_m
  from legacy_mortality lm
  join entry n on n.id = lm.entry_id and n.deleted_at is null
  join leaf l on l.section_id = lm.section_id
  where lm.farm_id = $1 and lm.date between $2::date and $3::date
  group by l.unit_id, lm.date
), unit_day as (
  select b.unit_id, b.date, b.alive_start_f, b.alive_start_m, b.alive_end_f, b.alive_end_m,
         b.mortality_f, b.mortality_m, b.culls_f, b.culls_m, b.sold_f, b.sold_m, b.mortality_rows,
         e.eggs, e.egg_rows, e.hatching, e.floor_eggs, e.cat1, e.cat2, e.cat3, e.egg_grams, e.weighed_eggs,
         f.kg_f, f.kg_m, f.fed_f, f.fed_m, f.feed_rows,
         wg.weight_grams_f, wg.weight_grams_m, wg.weighed_birds_f, wg.weighed_birds_m, wg.weighings_f, wg.weighings_m,
         lg.legacy_deaths_f, lg.legacy_deaths_m, lg.legacy_rows_f, lg.legacy_rows_m, lg.emptying_rows_f, lg.emptying_rows_m,
         case when coalesce(e.egg_rows, 0) > 0 or b.alive_end_f = 0 then b.alive_start_f else 0 end as hen_days
  from unit_bird b
  left join unit_egg e on e.unit_id = b.unit_id and e.date = b.date
  left join unit_feed f on f.unit_id = b.unit_id and f.date = b.date
  left join unit_weigh wg on wg.unit_id = b.unit_id and wg.date = b.date
  left join unit_legacy lg on lg.unit_id = b.unit_id and lg.date = b.date
), {{scope}}
select sc.scope_id, sc.scope_code, d.date,
       coalesce(sum(u.alive_start_f), 0)::integer as alive_start_f,
       coalesce(sum(u.alive_start_m), 0)::integer as alive_start_m,
       coalesce(sum(u.alive_end_f), 0)::integer as alive_end_f,
       coalesce(sum(u.alive_end_m), 0)::integer as alive_end_m,
       coalesce(sum(u.mortality_f), 0)::integer as mortality_f,
       coalesce(sum(u.mortality_m), 0)::integer as mortality_m,
       coalesce(sum(u.culls_f), 0)::integer as culls_f,
       coalesce(sum(u.culls_m), 0)::integer as culls_m,
       coalesce(sum(u.sold_f), 0)::integer as sold_f,
       coalesce(sum(u.sold_m), 0)::integer as sold_m,
       coalesce(sum(u.mortality_rows), 0)::integer as mortality_rows,
       coalesce(sum(u.eggs), 0)::integer as eggs,
       coalesce(sum(u.egg_rows), 0)::integer as egg_rows,
       coalesce(sum(u.hatching), 0)::integer as hatching,
       coalesce(sum(u.floor_eggs), 0)::integer as floor_eggs,
       coalesce(sum(u.cat1), 0)::integer as cat1,
       coalesce(sum(u.cat2), 0)::integer as cat2,
       coalesce(sum(u.cat3), 0)::integer as cat3,
       coalesce(sum(u.egg_grams), 0)::numeric as egg_grams,
       coalesce(sum(u.weighed_eggs), 0)::integer as weighed_eggs,
       coalesce(sum(u.hen_days), 0)::integer as hen_days,
       coalesce(sum(u.kg_f), 0)::numeric as kg_f,
       coalesce(sum(u.kg_m), 0)::numeric as kg_m,
       coalesce(sum(u.fed_f), 0)::integer as fed_f,
       coalesce(sum(u.fed_m), 0)::integer as fed_m,
       coalesce(sum(u.feed_rows), 0)::integer as feed_rows,
       coalesce(sum(u.weight_grams_f), 0)::numeric as weight_grams_f,
       coalesce(sum(u.weight_grams_m), 0)::numeric as weight_grams_m,
       coalesce(sum(u.weighed_birds_f), 0)::integer as weighed_birds_f,
       coalesce(sum(u.weighed_birds_m), 0)::integer as weighed_birds_m,
       coalesce(sum(u.weighings_f), 0)::integer as weighings_f,
       coalesce(sum(u.weighings_m), 0)::integer as weighings_m,
       coalesce(sum(u.legacy_deaths_f), 0)::integer as legacy_deaths_f,
       coalesce(sum(u.legacy_deaths_m), 0)::integer as legacy_deaths_m,
       coalesce(sum(u.legacy_rows_f), 0)::integer as legacy_rows_f,
       coalesce(sum(u.legacy_rows_m), 0)::integer as legacy_rows_m,
       coalesce(sum(u.emptying_rows_f), 0)::integer as emptying_rows_f,
       coalesce(sum(u.emptying_rows_m), 0)::integer as emptying_rows_m,
       meta.farm_type, meta.chips
from meta
cross join scopes sc
cross join days d
left join unit_scope us on us.scope_id = sc.scope_id
left join unit_day u on u.unit_id = us.unit_id and u.date = d.date
group by sc.scope_id, sc.scope_code, d.date, meta.farm_type, meta.chips
order by sc.scope_code, d.date`

type m2DayRow struct {
	ScopeID       uuid.UUID       `db:"scope_id"`
	ScopeCode     string          `db:"scope_code"`
	Date          timex.Day       `db:"date"`
	AliveStartF   int             `db:"alive_start_f"`
	AliveStartM   int             `db:"alive_start_m"`
	AliveEndF     int             `db:"alive_end_f"`
	AliveEndM     int             `db:"alive_end_m"`
	MortalityF    int             `db:"mortality_f"`
	MortalityM    int             `db:"mortality_m"`
	CullsF        int             `db:"culls_f"`
	CullsM        int             `db:"culls_m"`
	SoldF         int             `db:"sold_f"`
	SoldM         int             `db:"sold_m"`
	MortalityRows int             `db:"mortality_rows"`
	Eggs          int             `db:"eggs"`
	EggRows       int             `db:"egg_rows"`
	Hatching      int             `db:"hatching"`
	FloorEggs     int             `db:"floor_eggs"`
	Cat1          int             `db:"cat1"`
	Cat2          int             `db:"cat2"`
	Cat3          int             `db:"cat3"`
	EggGrams      decimal.Decimal `db:"egg_grams"`
	WeighedEggs   int             `db:"weighed_eggs"`
	HenDays       int             `db:"hen_days"`
	KgF           decimal.Decimal `db:"kg_f"`
	KgM           decimal.Decimal `db:"kg_m"`
	FedF          int             `db:"fed_f"`
	FedM          int             `db:"fed_m"`
	FeedRows      int             `db:"feed_rows"`
	WeightGramsF  decimal.Decimal `db:"weight_grams_f"`
	WeightGramsM  decimal.Decimal `db:"weight_grams_m"`
	WeighedBirdsF int             `db:"weighed_birds_f"`
	WeighedBirdsM int             `db:"weighed_birds_m"`
	WeighingsF    int             `db:"weighings_f"`
	WeighingsM    int             `db:"weighings_m"`
	LegacyDeathsF int             `db:"legacy_deaths_f"`
	LegacyDeathsM int             `db:"legacy_deaths_m"`
	LegacyRowsF   int             `db:"legacy_rows_f"`
	LegacyRowsM   int             `db:"legacy_rows_m"`
	EmptyingRowsF int             `db:"emptying_rows_f"`
	EmptyingRowsM int             `db:"emptying_rows_m"`
	FarmType      string          `db:"farm_type"`
	Chips         []string        `db:"chips"`
}
