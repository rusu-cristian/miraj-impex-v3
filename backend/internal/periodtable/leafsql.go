package periodtable

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The leaf-first day query (plan M6-D2, carry-forward ARC-1). Every figure is
// read once per leaf section (a section without children: it holds the
// birds) and per egg unit (a hall with its compartments, or a section
// without parent and children: it holds the eggs), and scope.go adds them up
// to any scope: the farm, a hall, a compartment, a section, a series. The
// M2 statement summed per egg unit first, so a scope could only be the farm
// or a whole unit.

// FarmWindow is one farm of a LeafQuery and its days.
type FarmWindow struct {
	FarmID uuid.UUID
	// From and To are the days of the rows, both included. From after To is
	// an empty window: no leaf or unit rows, only the cumulants (a farm of
	// a series whose cycle ended before the page).
	From, To timex.Day
	// Origin starts the cycle cumulants (the seed rows): the leaves' sums over
	// [Origin, From − 1], cut at To, and the opening balance (birds alive
	// before Origin, M7-D11). Zero = no origin (NULL in the statement): no
	// cumulants and no opening balance (all zero).
	Origin timex.Day
	// ChipFrom and ChipTo bound the record types of LeafDays.Chips (D45: the
	// whole period, not only the returned days). Zero = From and To. Unused
	// without LeafQuery.WithChips.
	ChipFrom, ChipTo timex.Day
}

// LeafQuery asks for the leaf-first day rows of one or more farms.
type LeafQuery struct {
	Windows []FarmWindow // one per farm, a farm at most once
	// WithChips asks for LeafDays.Chips, the record types with a live record
	// in the farms' chip windows. Off by default: only a table page shows
	// chips, so only it pays for their CTE.
	WithChips bool
	// ChipSections limits Chips to the records of these sections (a section
	// scope's leaves and egg unit, Q19); nil = every section of the farms.
	// Unused without WithChips.
	ChipSections []uuid.UUID
}

// LeafDays is the result of ReadLeafDays.
type LeafDays struct {
	Farms []LeafFarm // the farms that exist, in Windows order
	Chips []string   // with WithChips, in §7.4 order; else []
	// Seeds are one row per leaf: its sums over [Origin, From − 1] (cut at
	// To) in the count fields (mortality, culls, sexing, placed, sold and the
	// transfers). The other fields are zero, Date is zero.
	Seeds []LeafRow
	// Leaves are one row per leaf section and day of its farm's window, every
	// day present (zeros when nothing happened).
	Leaves []LeafRow
	// Units are one row per egg unit and day of its farm's window, every day
	// present, ordered by unit code (the database collation, as the M2 hall
	// scope was).
	Units []UnitRow
}

// LeafFarm is a farm of LeafDays with its window.
type LeafFarm struct {
	FarmID   uuid.UUID
	FarmType string // growth | laying
	FarmWindow
}

// LeafRow is one leaf section on one day (or its seed), both sexes.
type LeafRow struct {
	FarmID    uuid.UUID
	SectionID uuid.UUID
	UnitID    uuid.UUID // its hall, or itself for a section without parent
	Code      string
	TreeOrder int // the farm's tree order (hall, then its compartments)
	Date      timex.Day

	AliveStart, AliveEnd calc.PerSex[int]
	Opening              calc.PerSex[int] // seed only (M7-D11): alive at the end of the day before Origin; else 0
	Mortality, Culls     calc.PerSex[int] // Σ −qty of mortality, of cull
	Sexing               calc.PerSex[int] // Σ qty of sexing_error, signed
	Placed, Sold         calc.PerSex[int] // Σ qty of placement, Σ −qty of sale
	// MortalityEntered is 1 when the sex has a live mortality row that day (a
	// 0 row counts: "entered 0").
	MortalityEntered calc.PerSex[int]
	// Transfers in and out (both ≥ 0): with any peer; with a peer outside
	// the leaf's egg unit (XHall); with a peer farm outside the query's farms
	// (XSet). A transfer row without a peer section takes the other farm of
	// its transfer entry (the source for an arrival, as CalcFarmBase; the
	// destination for a departure) and is outside the hall.
	TransferIn, TransferOut           calc.PerSex[int]
	TransferInXHall, TransferOutXHall calc.PerSex[int]
	TransferInXSet, TransferOutXSet   calc.PerSex[int]

	// Feed (§5.7): kg of the live allocations, birds at the start of the
	// fed rows (kg > 0), and RegisterBirds, the birds a fed row's kg was
	// rationed for (1000 × kg ÷ g for a migrated row with both, birds at the
	// start otherwise; §5.7 M3 T7). FeedRows counts the allocations.
	FeedKg        calc.PerSex[decimal.Decimal]
	FedBirds      calc.PerSex[int]
	RegisterBirds calc.PerSex[decimal.Decimal]
	FeedRows      int

	// Weighings (§5.10), weighted by the birds at the end of the day:
	// WeighGrams = Σ avg × birds over WeighBirds; CV, uniformity and sample
	// over the rows that have one (their own bird sums).
	WeighRows                     calc.PerSex[int]
	WeighGrams                    calc.PerSex[decimal.Decimal]
	WeighBirds                    calc.PerSex[int]
	WeighCV, WeighUnif            calc.PerSex[decimal.Decimal]
	WeighCVBirds, WeighUnifBirds  calc.PerSex[int]
	WeighSample, WeighSampleBirds calc.PerSex[int]

	// Legacy mortality of a cycle without a flock count (D52, D54).
	LegacyDeaths, LegacyRows, EmptyingRows calc.PerSex[int]
}

// UnitRow is one egg unit on one day.
type UnitRow struct {
	FarmID    uuid.UUID
	UnitID    uuid.UUID
	Code      string
	TreeOrder int
	Date      timex.Day
	// Egg figures over the unit's live egg rows (D18, D176): EggRows counts
	// the rows with a filled total; the parts count only those rows.
	Eggs, EggRows, Hatching, Floor, Cat1, Cat2, Cat3 int
	EggGrams                                         decimal.Decimal
	WeighedEggs                                      int
	// HensStart is Σ ♀ at the start of the day over the unit's leaves;
	// HenDays is HensStart when the day counts for lay % (§5.6 as amended by
	// M2 Q1: a filled egg total, or no hens left at the end of the day).
	HensStart, HenDays int
}

// leafFigures and unitFigures are the figure columns of the statement, in
// output order: every branch of the final union lists them in this order
// (the leaf columns with _f and _m, ♀ first). leafsql_test.go checks that
// leafSQLRow maps each of them.
var (
	leafFigures = []string{
		"alive_start", "alive_end", "opening", "mortality", "culls", "sexing", "placed", "sold", "mortality_entered",
		"tin", "tout", "tin_xhall", "tout_xhall", "tin_xset", "tout_xset",
		"kg", "fed_birds", "register_birds",
		"w_rows", "w_grams", "w_birds", "w_cv", "w_cv_birds", "w_unif", "w_unif_birds", "w_sample", "w_sample_birds",
		"legacy_deaths", "legacy_rows", "emptying_rows",
	}
	unitFigures = []string{
		"eggs", "egg_rows", "hatching", "floor_eggs", "cat1", "cat2", "cat3", "egg_grams", "weighed_eggs",
		"hens_start", "hen_days",
	}
)

// leafColumns is the leaf figure column names: each of leafFigures with _f
// and _m, then feed_rows.
func leafColumns() []string {
	out := make([]string, 0, 2*len(leafFigures)+1)
	for _, f := range leafFigures {
		out = append(out, f+"_f", f+"_m")
	}
	return append(out, "feed_rows")
}

// selectList is "p.a, p.b, …" (from = "p") or "0 as a, 0 as b, …" (from = "").
// A 0 takes the type of the other branches (integer or numeric).
func selectList(from string, cols []string) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		if from == "" {
			parts[i] = "0 as " + c
		} else {
			parts[i] = from + "." + c
		}
	}
	return strings.Join(parts, ", ")
}

// leafChipsSQL is the record types (chips, D45) with a live record in each
// farm's chip window ($5–$6, aligned with $1), in §7.4 order, on the sections
// of $7 (null = every section of the farms: Q19 section scopes);
// leafNoChipsSQL stands for it when they aren't asked for.
const (
	leafChipsSQL = `chip_win as (
  select c.farm_id, c.date_from, c.date_to
  from unnest($1::uuid[], $5::date[], $6::date[]) as c(farm_id, date_from, date_to)
), chips as (
  select array(
    select t.chip from (
      select c.ord, c.chip
      from (values (1, 'mortalitate', 'mortality'::bird_event_type), (2, 'sacrificare', 'cull'),
                   (3, 'eroare_sexare', 'sexing_error'), (4, 'transfer', 'transfer'),
                   (5, 'populare', 'placement'), (6, 'vanzare', 'sale')) c(ord, chip, typ)
      where exists (select 1 from chip_win cw
                    join bird_event e on e.farm_id = cw.farm_id and e.date between cw.date_from and cw.date_to
                    join entry n on n.id = e.entry_id and n.deleted_at is null
                    where e.deleted_at is null and e.type = c.typ
                      and ($7::uuid[] is null or e.section_id = any($7::uuid[])))
         or (c.typ = 'mortality' and exists (
               select 1 from chip_win cw
               join legacy_mortality lm on lm.farm_id = cw.farm_id and lm.date between cw.date_from and cw.date_to
               join entry n on n.id = lm.entry_id and n.deleted_at is null
               where $7::uuid[] is null or lm.section_id = any($7::uuid[])))
      union all
      select 7, 'hrana' where exists (
        select 1 from chip_win cw
        join feed_allocation fa on fa.farm_id = cw.farm_id and fa.date between cw.date_from and cw.date_to
        join entry n on n.id = fa.entry_id and n.deleted_at is null
        where fa.deleted_at is null and ($7::uuid[] is null or fa.section_id = any($7::uuid[])))
      union all
      select 8, 'cantarire' where exists (
        select 1 from chip_win cw
        join weighing w on w.farm_id = cw.farm_id and w.date between cw.date_from and cw.date_to
        join entry n on n.id = w.entry_id and n.deleted_at is null
        where w.deleted_at is null and ($7::uuid[] is null or w.section_id = any($7::uuid[])))
      union all
      select 9, 'oua' where exists (
        select 1 from chip_win cw
        join egg_production ep on ep.farm_id = cw.farm_id and ep.date between cw.date_from and cw.date_to
        join entry n on n.id = ep.entry_id and n.deleted_at is null
        where ep.deleted_at is null and ($7::uuid[] is null or ep.section_id = any($7::uuid[])))
    ) t order by t.ord)::text[] as chips
)`
	leafNoChipsSQL = `chips as (
  select '{}'::text[] as chips
)`
)

// leafDaysSQLTemplate is the leaf-first day query (§7.4 Performance: one pass
// over the days' events plus one running-count seed at the first day of each
// window). Parameters: $1 farms, $2 origins, $3 froms, $4 tos (arrays aligned
// with $1), and with chips $5–$6 the chip windows and $7 the chip sections.
// {{chips}} takes leafChipsSQL or leafNoChipsSQL; {{leafCols}}, {{leafZeros}},
// {{unitCols}} and {{unitZeros}} are the figure columns (selectList), so
// every branch of the final union has them in the same order. All are
// constants. The "-- name:" line lets a query tracer name it like the sqlc
// queries; it keeps the M2 day query's name, whose place it takes.
//
// It returns rows of four levels, one row type:
//   - farm: one per farm that exists, with its type and the chips;
//   - seed: one per leaf, the cycle cumulants: its counts over
//     [origin, from − 1], cut at to (§5.5 base and deaths of any scope
//     without re-reading the cycle);
//   - leaf: one per leaf section × day of its farm's window;
//   - unit: one per egg unit × day of its farm's window.
//
// Rules applied here, once:
//   - only live rows: the row and its entry not deleted; no dense view (the
//     dense views stop at the database's own today, ARC-6);
//   - alive = the running sum of live bird events (§5.3), seeded with every
//     event before the window; alive_start = the end of the day before;
//   - a transfer's peer: its peer section's hall and farm; a row without a
//     peer section takes the other farm of its transfer entry (the source
//     for an arrival, as CalcFarmBase, the destination for a departure; its
//     own farm outside a transfer entry) and is outside the leaf's hall;
//   - feed kg = the migrated kg, else g × birds at the start of the day /
//     1000 (DATA03); fed birds count the allocations above 0 kg (golden 21);
//     register birds = 1000 × kg ÷ g for a migrated row with both, else the
//     birds at the start (§5.7, M3 T7);
//   - weighings are weighted by the birds at the end of the day (§5.10);
//   - hen-days (§5.6 as amended by M2 Q1): a unit's hens at the start of the
//     day count when the unit has a filled egg total that day, or when its
//     hens are gone at the end of the day (H7 on 14.11.2026). Egg parts and
//     egg weight count only unit-days with a total.
const leafDaysSQLTemplate = `-- name: PeriodTableDays
with win as (
  select w.farm_id, w.ord, w.origin, w.date_from, w.date_to
  from unnest($1::uuid[], $2::date[], $3::date[], $4::date[]) with ordinality as w(farm_id, origin, date_from, date_to, ord)
), {{chips}}, sec as (
  select s.id as section_id, s.farm_id, s.code, coalesce(s.parent_id, s.id) as unit_id,
         row_number() over (partition by s.farm_id
                            order by coalesce(p.sort_order, s.sort_order), coalesce(p.code, s.code),
                                     p.id is not null, s.sort_order, s.code) as tree_order,
         not exists (select 1 from section c where c.parent_id = s.id) as is_leaf
  from win w
  join section s on s.farm_id = w.farm_id
  left join section p on p.id = s.parent_id
), leaf as (
  select section_id, farm_id, unit_id, code, tree_order from sec where is_leaf
), unit as (
  select u.section_id as unit_id, u.farm_id, u.code, u.tree_order
  from sec u
  where exists (select 1 from leaf l where l.unit_id = u.section_id)
), days as (
  select w.farm_id, g::date as date
  from win w
  cross join lateral generate_series(w.date_from, w.date_to, interval '1 day') g
), ev as (
  select e.section_id, e.sex, e.date, e.type, e.qty, w.origin, w.date_from,
         (e.type = 'transfer' and (ps.id is null or coalesce(ps.parent_id, ps.id) <> l.unit_id)) as x_hall,
         (e.type = 'transfer'
          and coalesce(ps.farm_id,
                       case when n.kind = 'transfer' then case when e.qty > 0 then n.farm_id else n.peer_farm_id end end,
                       e.farm_id) <> all($1::uuid[])) as x_set
  from win w
  join leaf l on l.farm_id = w.farm_id
  join bird_event e on e.section_id = l.section_id and e.farm_id = w.farm_id and e.date <= w.date_to
  join entry n on n.id = e.entry_id and n.deleted_at is null
  left join section ps on ps.id = e.peer_section_id
  where e.deleted_at is null
), ev_day as (
  select section_id, sex, date, origin, date_from,
         sum(qty) as delta,
         coalesce(-sum(qty) filter (where type = 'mortality'), 0) as mortality,
         coalesce(-sum(qty) filter (where type = 'cull'), 0) as culls,
         coalesce(sum(qty) filter (where type = 'sexing_error'), 0) as sexing,
         coalesce(sum(qty) filter (where type = 'placement'), 0) as placed,
         coalesce(-sum(qty) filter (where type = 'sale'), 0) as sold,
         bool_or(type = 'mortality') as mortality_entered,
         coalesce(sum(qty) filter (where type = 'transfer' and qty > 0), 0) as tin,
         coalesce(-sum(qty) filter (where type = 'transfer' and qty < 0), 0) as tout,
         coalesce(sum(qty) filter (where x_hall and qty > 0), 0) as tin_xhall,
         coalesce(-sum(qty) filter (where x_hall and qty < 0), 0) as tout_xhall,
         coalesce(sum(qty) filter (where x_set and qty > 0), 0) as tin_xset,
         coalesce(-sum(qty) filter (where x_set and qty < 0), 0) as tout_xset
  from ev
  group by section_id, sex, date, origin, date_from
), seed as (
  select section_id, sex,
         sum(delta) as alive,
         sum(delta) filter (where date < origin) as opening,
         sum(mortality) filter (where date >= origin) as mortality,
         sum(culls) filter (where date >= origin) as culls,
         sum(sexing) filter (where date >= origin) as sexing,
         sum(placed) filter (where date >= origin) as placed,
         sum(sold) filter (where date >= origin) as sold,
         sum(tin) filter (where date >= origin) as tin,
         sum(tout) filter (where date >= origin) as tout,
         sum(tin_xhall) filter (where date >= origin) as tin_xhall,
         sum(tout_xhall) filter (where date >= origin) as tout_xhall,
         sum(tin_xset) filter (where date >= origin) as tin_xset,
         sum(tout_xset) filter (where date >= origin) as tout_xset
  from ev_day
  where date < date_from
  group by section_id, sex
), lsd_delta as (
  -- Every leaf × sex × day of the window (zeros), plus the days' events,
  -- added up: no join on the day (the row estimates of the CTEs are poor).
  select section_id, sex, date,
         sum(delta) as delta, sum(mortality) as mortality, sum(culls) as culls, sum(sexing) as sexing,
         sum(placed) as placed, sum(sold) as sold, bool_or(mortality_entered) as mortality_entered,
         sum(tin) as tin, sum(tout) as tout, sum(tin_xhall) as tin_xhall, sum(tout_xhall) as tout_xhall,
         sum(tin_xset) as tin_xset, sum(tout_xset) as tout_xset
  from (
    select l.section_id, sx.sex, d.date, 0 as delta, 0 as mortality, 0 as culls, 0 as sexing, 0 as placed,
           0 as sold, false as mortality_entered, 0 as tin, 0 as tout, 0 as tin_xhall, 0 as tout_xhall,
           0 as tin_xset, 0 as tout_xset
    from leaf l
    join days d on d.farm_id = l.farm_id
    cross join (values ('F'::sex), ('M'::sex)) sx(sex)
    union all
    select section_id, sex, date, delta, mortality, culls, sexing, placed, sold, mortality_entered,
           tin, tout, tin_xhall, tout_xhall, tin_xset, tout_xset
    from ev_day
    where date >= date_from
  ) x
  group by section_id, sex, date
), lsd as (
  select l.farm_id, l.section_id, l.unit_id, x.sex, x.date, x.delta, x.mortality, x.culls, x.sexing, x.placed,
         x.sold, x.mortality_entered, x.tin, x.tout, x.tin_xhall, x.tout_xhall, x.tin_xset, x.tout_xset,
         coalesce(sd.alive, 0) + sum(x.delta) over (partition by x.section_id, x.sex order by x.date) as alive_end
  from lsd_delta x
  join leaf l on l.section_id = x.section_id
  left join seed sd on sd.section_id = x.section_id and sd.sex = x.sex
), alloc as (
  select fa.section_id, fa.sex, fa.date, ld.alive_end - ld.delta as birds_start, fa.g_per_bird, fa.kg_recorded,
         coalesce(fa.kg_recorded, fa.g_per_bird * (ld.alive_end - ld.delta) / 1000.0) as kg
  from win w
  join feed_allocation fa on fa.farm_id = w.farm_id and fa.date between w.date_from and w.date_to
  join entry n on n.id = fa.entry_id and n.deleted_at is null
  join lsd ld on ld.section_id = fa.section_id and ld.sex = fa.sex and ld.date = fa.date
  where fa.deleted_at is null
), feed as (
  select section_id, sex, date,
         count(*) as feed_rows,
         sum(kg) as kg,
         sum(birds_start) filter (where kg > 0) as fed_birds,
         sum(case when g_per_bird is not null and kg_recorded is not null then 1000 * kg / g_per_bird
                  else birds_start end) filter (where kg > 0) as register_birds
  from alloc
  group by section_id, sex, date
), weigh as (
  select wg.section_id, wg.sex, wg.date,
         count(*) as w_rows,
         sum(wg.avg_weight_g * ld.alive_end) as w_grams,
         sum(ld.alive_end) as w_birds,
         sum(wg.cv_pct * ld.alive_end) as w_cv,
         sum(ld.alive_end) filter (where wg.cv_pct is not null) as w_cv_birds,
         sum(wg.uniformity_pct * ld.alive_end) as w_unif,
         sum(ld.alive_end) filter (where wg.uniformity_pct is not null) as w_unif_birds,
         sum(wg.sample_size) as w_sample,
         sum(ld.alive_end) filter (where wg.sample_size is not null) as w_sample_birds
  from win w
  join weighing wg on wg.farm_id = w.farm_id and wg.date between w.date_from and w.date_to
  join entry n on n.id = wg.entry_id and n.deleted_at is null
  join lsd ld on ld.section_id = wg.section_id and ld.sex = wg.sex and ld.date = wg.date
  where wg.deleted_at is null
  group by wg.section_id, wg.sex, wg.date
), legacy as (
  select lm.section_id, lm.sex, lm.date,
         sum(lm.deaths) filter (where not lm.emptying) as legacy_deaths,
         count(*) filter (where not lm.emptying) as legacy_rows,
         count(*) filter (where lm.emptying) as emptying_rows
  from win w
  join legacy_mortality lm on lm.farm_id = w.farm_id and lm.date between w.date_from and w.date_to
  join entry n on n.id = lm.entry_id and n.deleted_at is null
  group by lm.section_id, lm.sex, lm.date
), lsd_all as (
  select ld.farm_id, ld.section_id, ld.sex, ld.date, ld.alive_end - ld.delta as alive_start, ld.alive_end, 0 as opening,
         ld.mortality, ld.culls, ld.sexing, ld.placed, ld.sold, ld.mortality_entered::integer as mortality_entered,
         ld.tin, ld.tout, ld.tin_xhall, ld.tout_xhall, ld.tin_xset, ld.tout_xset
  from lsd ld
  union all
  select l.farm_id, l.section_id, sx.sex, null::date, 0, 0, coalesce(sd.opening, 0),
         coalesce(sd.mortality, 0), coalesce(sd.culls, 0), coalesce(sd.sexing, 0), coalesce(sd.placed, 0),
         coalesce(sd.sold, 0), 0,
         coalesce(sd.tin, 0), coalesce(sd.tout, 0), coalesce(sd.tin_xhall, 0), coalesce(sd.tout_xhall, 0),
         coalesce(sd.tin_xset, 0), coalesce(sd.tout_xset, 0)
  from leaf l
  cross join (values ('F'::sex), ('M'::sex)) sx(sex)
  left join seed sd on sd.section_id = l.section_id and sd.sex = sx.sex
), leaf_out as (
  select a.farm_id, a.section_id, a.date,
         sum(a.alive_start) filter (where a.sex = 'F')::integer as alive_start_f,
         sum(a.alive_start) filter (where a.sex = 'M')::integer as alive_start_m,
         sum(a.alive_end) filter (where a.sex = 'F')::integer as alive_end_f,
         sum(a.alive_end) filter (where a.sex = 'M')::integer as alive_end_m,
         sum(a.opening) filter (where a.sex = 'F')::integer as opening_f,
         sum(a.opening) filter (where a.sex = 'M')::integer as opening_m,
         sum(a.mortality) filter (where a.sex = 'F')::integer as mortality_f,
         sum(a.mortality) filter (where a.sex = 'M')::integer as mortality_m,
         sum(a.culls) filter (where a.sex = 'F')::integer as culls_f,
         sum(a.culls) filter (where a.sex = 'M')::integer as culls_m,
         sum(a.sexing) filter (where a.sex = 'F')::integer as sexing_f,
         sum(a.sexing) filter (where a.sex = 'M')::integer as sexing_m,
         sum(a.placed) filter (where a.sex = 'F')::integer as placed_f,
         sum(a.placed) filter (where a.sex = 'M')::integer as placed_m,
         sum(a.sold) filter (where a.sex = 'F')::integer as sold_f,
         sum(a.sold) filter (where a.sex = 'M')::integer as sold_m,
         sum(a.mortality_entered) filter (where a.sex = 'F')::integer as mortality_entered_f,
         sum(a.mortality_entered) filter (where a.sex = 'M')::integer as mortality_entered_m,
         sum(a.tin) filter (where a.sex = 'F')::integer as tin_f,
         sum(a.tin) filter (where a.sex = 'M')::integer as tin_m,
         sum(a.tout) filter (where a.sex = 'F')::integer as tout_f,
         sum(a.tout) filter (where a.sex = 'M')::integer as tout_m,
         sum(a.tin_xhall) filter (where a.sex = 'F')::integer as tin_xhall_f,
         sum(a.tin_xhall) filter (where a.sex = 'M')::integer as tin_xhall_m,
         sum(a.tout_xhall) filter (where a.sex = 'F')::integer as tout_xhall_f,
         sum(a.tout_xhall) filter (where a.sex = 'M')::integer as tout_xhall_m,
         sum(a.tin_xset) filter (where a.sex = 'F')::integer as tin_xset_f,
         sum(a.tin_xset) filter (where a.sex = 'M')::integer as tin_xset_m,
         sum(a.tout_xset) filter (where a.sex = 'F')::integer as tout_xset_f,
         sum(a.tout_xset) filter (where a.sex = 'M')::integer as tout_xset_m,
         coalesce(sum(fd.kg) filter (where a.sex = 'F'), 0)::numeric as kg_f,
         coalesce(sum(fd.kg) filter (where a.sex = 'M'), 0)::numeric as kg_m,
         coalesce(sum(fd.fed_birds) filter (where a.sex = 'F'), 0)::integer as fed_birds_f,
         coalesce(sum(fd.fed_birds) filter (where a.sex = 'M'), 0)::integer as fed_birds_m,
         coalesce(sum(fd.register_birds) filter (where a.sex = 'F'), 0)::numeric as register_birds_f,
         coalesce(sum(fd.register_birds) filter (where a.sex = 'M'), 0)::numeric as register_birds_m,
         coalesce(sum(wg.w_rows) filter (where a.sex = 'F'), 0)::integer as w_rows_f,
         coalesce(sum(wg.w_rows) filter (where a.sex = 'M'), 0)::integer as w_rows_m,
         coalesce(sum(wg.w_grams) filter (where a.sex = 'F'), 0)::numeric as w_grams_f,
         coalesce(sum(wg.w_grams) filter (where a.sex = 'M'), 0)::numeric as w_grams_m,
         coalesce(sum(wg.w_birds) filter (where a.sex = 'F'), 0)::integer as w_birds_f,
         coalesce(sum(wg.w_birds) filter (where a.sex = 'M'), 0)::integer as w_birds_m,
         coalesce(sum(wg.w_cv) filter (where a.sex = 'F'), 0)::numeric as w_cv_f,
         coalesce(sum(wg.w_cv) filter (where a.sex = 'M'), 0)::numeric as w_cv_m,
         coalesce(sum(wg.w_cv_birds) filter (where a.sex = 'F'), 0)::integer as w_cv_birds_f,
         coalesce(sum(wg.w_cv_birds) filter (where a.sex = 'M'), 0)::integer as w_cv_birds_m,
         coalesce(sum(wg.w_unif) filter (where a.sex = 'F'), 0)::numeric as w_unif_f,
         coalesce(sum(wg.w_unif) filter (where a.sex = 'M'), 0)::numeric as w_unif_m,
         coalesce(sum(wg.w_unif_birds) filter (where a.sex = 'F'), 0)::integer as w_unif_birds_f,
         coalesce(sum(wg.w_unif_birds) filter (where a.sex = 'M'), 0)::integer as w_unif_birds_m,
         coalesce(sum(wg.w_sample) filter (where a.sex = 'F'), 0)::integer as w_sample_f,
         coalesce(sum(wg.w_sample) filter (where a.sex = 'M'), 0)::integer as w_sample_m,
         coalesce(sum(wg.w_sample_birds) filter (where a.sex = 'F'), 0)::integer as w_sample_birds_f,
         coalesce(sum(wg.w_sample_birds) filter (where a.sex = 'M'), 0)::integer as w_sample_birds_m,
         coalesce(sum(lg.legacy_deaths) filter (where a.sex = 'F'), 0)::integer as legacy_deaths_f,
         coalesce(sum(lg.legacy_deaths) filter (where a.sex = 'M'), 0)::integer as legacy_deaths_m,
         coalesce(sum(lg.legacy_rows) filter (where a.sex = 'F'), 0)::integer as legacy_rows_f,
         coalesce(sum(lg.legacy_rows) filter (where a.sex = 'M'), 0)::integer as legacy_rows_m,
         coalesce(sum(lg.emptying_rows) filter (where a.sex = 'F'), 0)::integer as emptying_rows_f,
         coalesce(sum(lg.emptying_rows) filter (where a.sex = 'M'), 0)::integer as emptying_rows_m,
         coalesce(sum(fd.feed_rows), 0)::integer as feed_rows
  from lsd_all a
  left join feed fd on fd.section_id = a.section_id and fd.sex = a.sex and fd.date = a.date
  left join weigh wg on wg.section_id = a.section_id and wg.sex = a.sex and wg.date = a.date
  left join legacy lg on lg.section_id = a.section_id and lg.sex = a.sex and lg.date = a.date
  group by a.farm_id, a.section_id, a.date
), unit_day as (
  -- Every unit × day of the window (its hens), plus the unit's live egg
  -- rows, added up: no join on the day, as lsd_delta.
  select x.unit_id, x.date,
         sum(x.hens_start) as hens_start, sum(x.hens_end) as hens_end,
         sum(x.total_eggs) as eggs,
         count(x.total_eggs) as egg_rows,
         sum(x.hatching_eggs) filter (where x.total_eggs is not null) as hatching,
         sum(x.floor_eggs) filter (where x.total_eggs is not null) as floor_eggs,
         sum(x.cat1) filter (where x.total_eggs is not null) as cat1,
         sum(x.cat2) filter (where x.total_eggs is not null) as cat2,
         sum(x.cat3) filter (where x.total_eggs is not null) as cat3,
         sum(x.total_eggs * x.avg_egg_weight_g) as egg_grams,
         sum(x.total_eggs) filter (where x.avg_egg_weight_g is not null) as weighed_eggs
  from (
    select ld.unit_id, ld.date,
           case when ld.sex = 'F' then ld.alive_end - ld.delta else 0 end as hens_start,
           case when ld.sex = 'F' then ld.alive_end else 0 end as hens_end,
           null::integer as total_eggs, null::integer as hatching_eggs, null::integer as floor_eggs,
           null::integer as cat1, null::integer as cat2, null::integer as cat3, null::numeric as avg_egg_weight_g
    from lsd ld
    union all
    select ep.section_id, ep.date, 0, 0, ep.total_eggs, ep.hatching_eggs, ep.floor_eggs,
           ep.cat1, ep.cat2, ep.cat3, ep.avg_egg_weight_g
    from win w
    join egg_production ep on ep.farm_id = w.farm_id and ep.date between w.date_from and w.date_to
    join entry n on n.id = ep.entry_id and n.deleted_at is null
    where ep.deleted_at is null
      and exists (select 1 from leaf l where l.unit_id = ep.section_id)
  ) x
  group by x.unit_id, x.date
), unit_out as (
  select u.farm_id, u.unit_id, u.code, u.tree_order, x.date,
         coalesce(x.eggs, 0)::integer as eggs,
         x.egg_rows::integer as egg_rows,
         coalesce(x.hatching, 0)::integer as hatching,
         coalesce(x.floor_eggs, 0)::integer as floor_eggs,
         coalesce(x.cat1, 0)::integer as cat1,
         coalesce(x.cat2, 0)::integer as cat2,
         coalesce(x.cat3, 0)::integer as cat3,
         coalesce(x.egg_grams, 0)::numeric as egg_grams,
         coalesce(x.weighed_eggs, 0)::integer as weighed_eggs,
         x.hens_start::integer as hens_start,
         (case when x.egg_rows > 0 or x.hens_end = 0 then x.hens_start else 0 end)::integer as hen_days
  from unit u
  join unit_day x on x.unit_id = u.unit_id
)
select case when p.date is null then 'seed' else 'leaf' end as level, w.ord::integer as farm_ord,
       p.farm_id, p.section_id, l.unit_id, l.code, l.tree_order::integer as tree_order, p.date,
       null::text as farm_type, null::text[] as chips,
       {{leafCols}}, {{unitZeros}}
from leaf_out p
join leaf l on l.section_id = p.section_id
join win w on w.farm_id = p.farm_id
union all
select 'unit', w.ord::integer, u.farm_id, u.unit_id, u.unit_id, u.code, u.tree_order::integer, u.date,
       null::text, null::text[],
       {{leafZeros}}, {{unitCols}}
from unit_out u
join win w on w.farm_id = u.farm_id
union all
select 'farm', w.ord::integer, w.farm_id, null::uuid, null::uuid, ''::text, 0, null::date,
       f.type::text, (select c.chips from chips c),
       {{leafZeros}}, {{unitZeros}}
from win w
join farm f on f.id = w.farm_id
order by farm_ord, level, code, section_id, date`

// The statement, built once from the template (constants only).
var (
	leafDaysSQL        = buildLeafDaysSQL(leafChipsSQL)
	leafDaysNoChipsSQL = buildLeafDaysSQL(leafNoChipsSQL)
)

func buildLeafDaysSQL(chips string) string {
	return strings.NewReplacer(
		"{{chips}}", chips,
		"{{leafCols}}", selectList("p", leafColumns()),
		"{{leafZeros}}", selectList("", leafColumns()),
		"{{unitCols}}", selectList("u", unitFigures),
		"{{unitZeros}}", selectList("", unitFigures),
	).Replace(leafDaysSQLTemplate)
}

// Row levels of leafDaysSQL.
const (
	levelFarm = "farm"
	levelSeed = "seed"
	levelLeaf = "leaf"
	levelUnit = "unit"
)

// leafSQLRow is one row of leafDaysSQL, any level.
type leafSQLRow struct {
	Level     string     `db:"level"`
	FarmOrd   int        `db:"farm_ord"`
	FarmID    uuid.UUID  `db:"farm_id"`
	SectionID *uuid.UUID `db:"section_id"` // null at level farm
	UnitID    *uuid.UUID `db:"unit_id"`    // null at level farm
	Code      string     `db:"code"`
	TreeOrder int        `db:"tree_order"`
	Date      *timex.Day `db:"date"`      // null at levels farm and seed
	FarmType  *string    `db:"farm_type"` // level farm only
	Chips     []string   `db:"chips"`     // level farm only

	AliveStartF       int             `db:"alive_start_f"`
	AliveStartM       int             `db:"alive_start_m"`
	AliveEndF         int             `db:"alive_end_f"`
	AliveEndM         int             `db:"alive_end_m"`
	OpeningF          int             `db:"opening_f"`
	OpeningM          int             `db:"opening_m"`
	MortalityF        int             `db:"mortality_f"`
	MortalityM        int             `db:"mortality_m"`
	CullsF            int             `db:"culls_f"`
	CullsM            int             `db:"culls_m"`
	SexingF           int             `db:"sexing_f"`
	SexingM           int             `db:"sexing_m"`
	PlacedF           int             `db:"placed_f"`
	PlacedM           int             `db:"placed_m"`
	SoldF             int             `db:"sold_f"`
	SoldM             int             `db:"sold_m"`
	MortalityEnteredF int             `db:"mortality_entered_f"`
	MortalityEnteredM int             `db:"mortality_entered_m"`
	TinF              int             `db:"tin_f"`
	TinM              int             `db:"tin_m"`
	ToutF             int             `db:"tout_f"`
	ToutM             int             `db:"tout_m"`
	TinXHallF         int             `db:"tin_xhall_f"`
	TinXHallM         int             `db:"tin_xhall_m"`
	ToutXHallF        int             `db:"tout_xhall_f"`
	ToutXHallM        int             `db:"tout_xhall_m"`
	TinXSetF          int             `db:"tin_xset_f"`
	TinXSetM          int             `db:"tin_xset_m"`
	ToutXSetF         int             `db:"tout_xset_f"`
	ToutXSetM         int             `db:"tout_xset_m"`
	KgF               decimal.Decimal `db:"kg_f"`
	KgM               decimal.Decimal `db:"kg_m"`
	FedBirdsF         int             `db:"fed_birds_f"`
	FedBirdsM         int             `db:"fed_birds_m"`
	RegisterBirdsF    decimal.Decimal `db:"register_birds_f"`
	RegisterBirdsM    decimal.Decimal `db:"register_birds_m"`
	WRowsF            int             `db:"w_rows_f"`
	WRowsM            int             `db:"w_rows_m"`
	WGramsF           decimal.Decimal `db:"w_grams_f"`
	WGramsM           decimal.Decimal `db:"w_grams_m"`
	WBirdsF           int             `db:"w_birds_f"`
	WBirdsM           int             `db:"w_birds_m"`
	WCVF              decimal.Decimal `db:"w_cv_f"`
	WCVM              decimal.Decimal `db:"w_cv_m"`
	WCVBirdsF         int             `db:"w_cv_birds_f"`
	WCVBirdsM         int             `db:"w_cv_birds_m"`
	WUnifF            decimal.Decimal `db:"w_unif_f"`
	WUnifM            decimal.Decimal `db:"w_unif_m"`
	WUnifBirdsF       int             `db:"w_unif_birds_f"`
	WUnifBirdsM       int             `db:"w_unif_birds_m"`
	WSampleF          int             `db:"w_sample_f"`
	WSampleM          int             `db:"w_sample_m"`
	WSampleBirdsF     int             `db:"w_sample_birds_f"`
	WSampleBirdsM     int             `db:"w_sample_birds_m"`
	LegacyDeathsF     int             `db:"legacy_deaths_f"`
	LegacyDeathsM     int             `db:"legacy_deaths_m"`
	LegacyRowsF       int             `db:"legacy_rows_f"`
	LegacyRowsM       int             `db:"legacy_rows_m"`
	EmptyingRowsF     int             `db:"emptying_rows_f"`
	EmptyingRowsM     int             `db:"emptying_rows_m"`
	FeedRows          int             `db:"feed_rows"`

	Eggs        int             `db:"eggs"`
	EggRows     int             `db:"egg_rows"`
	Hatching    int             `db:"hatching"`
	FloorEggs   int             `db:"floor_eggs"`
	Cat1        int             `db:"cat1"`
	Cat2        int             `db:"cat2"`
	Cat3        int             `db:"cat3"`
	EggGrams    decimal.Decimal `db:"egg_grams"`
	WeighedEggs int             `db:"weighed_eggs"`
	HensStart   int             `db:"hens_start"`
	HenDays     int             `db:"hen_days"`
}

// ErrLeafQuery is returned for a LeafQuery the statement can't take.
var ErrLeafQuery = errors.New("periodtable: invalid leaf query")

// ReadLeafDays runs the leaf-first day query: one statement for every farm
// of q. A farm that doesn't exist gives no rows.
func ReadLeafDays(ctx context.Context, db dbq.DBTX, q LeafQuery) (LeafDays, error) {
	n := len(q.Windows)
	farms, origins, froms, tos := make([]uuid.UUID, n), make([]*timex.Day, n), make([]timex.Day, n), make([]timex.Day, n)
	chipFroms, chipTos := make([]timex.Day, n), make([]timex.Day, n)
	seen := make(map[uuid.UUID]bool, n)
	for i, w := range q.Windows {
		if w.From.IsZero() || w.To.IsZero() {
			return LeafDays{}, fmt.Errorf("%w: farm %s without days", ErrLeafQuery, w.FarmID)
		}
		if seen[w.FarmID] {
			return LeafDays{}, fmt.Errorf("%w: farm %s twice", ErrLeafQuery, w.FarmID)
		}
		seen[w.FarmID] = true
		farms[i], froms[i], tos[i] = w.FarmID, w.From, w.To
		if !w.Origin.IsZero() {
			origin := w.Origin
			origins[i] = &origin // no origin: NULL, no cumulants and no opening balance
		}
		chipFroms[i], chipTos[i] = w.ChipFrom, w.ChipTo
		if chipFroms[i].IsZero() || chipTos[i].IsZero() {
			chipFroms[i], chipTos[i] = w.From, w.To
		}
	}
	out := LeafDays{Farms: []LeafFarm{}, Chips: []string{}, Seeds: []LeafRow{}, Leaves: []LeafRow{}, Units: []UnitRow{}}
	if n == 0 {
		return out, nil
	}
	sql, args := leafDaysNoChipsSQL, []any{farms, origins, froms, tos}
	if q.WithChips {
		sql, args = leafDaysSQL, append(args, chipFroms, chipTos, q.ChipSections)
	}
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return LeafDays{}, fmt.Errorf("periodtable: leaf days: %w", err)
	}
	raw, err := pgx.CollectRows(rows, pgx.RowToStructByName[leafSQLRow])
	if err != nil {
		return LeafDays{}, fmt.Errorf("periodtable: leaf days: %w", err)
	}
	for _, r := range raw {
		switch r.Level {
		case levelFarm:
			out.Farms = append(out.Farms, LeafFarm{FarmID: r.FarmID, FarmType: deref(r.FarmType), FarmWindow: q.Windows[r.FarmOrd-1]})
			if r.Chips != nil {
				out.Chips = r.Chips
			}
		case levelSeed:
			out.Seeds = append(out.Seeds, r.leafRow())
		case levelLeaf:
			out.Leaves = append(out.Leaves, r.leafRow())
		case levelUnit:
			out.Units = append(out.Units, r.unitRow())
		default:
			return LeafDays{}, fmt.Errorf("periodtable: leaf days: unknown level %q", r.Level)
		}
	}
	return out, nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func (r leafSQLRow) leafRow() LeafRow {
	ps := func(f, m int) calc.PerSex[int] { return calc.PerSex[int]{F: f, M: m} }
	pd := func(f, m decimal.Decimal) calc.PerSex[decimal.Decimal] {
		return calc.PerSex[decimal.Decimal]{F: f, M: m}
	}
	return LeafRow{
		FarmID:           r.FarmID,
		SectionID:        deref(r.SectionID),
		UnitID:           deref(r.UnitID),
		Code:             r.Code,
		TreeOrder:        r.TreeOrder,
		Date:             deref(r.Date),
		AliveStart:       ps(r.AliveStartF, r.AliveStartM),
		AliveEnd:         ps(r.AliveEndF, r.AliveEndM),
		Opening:          ps(r.OpeningF, r.OpeningM),
		Mortality:        ps(r.MortalityF, r.MortalityM),
		Culls:            ps(r.CullsF, r.CullsM),
		Sexing:           ps(r.SexingF, r.SexingM),
		Placed:           ps(r.PlacedF, r.PlacedM),
		Sold:             ps(r.SoldF, r.SoldM),
		MortalityEntered: ps(r.MortalityEnteredF, r.MortalityEnteredM),
		TransferIn:       ps(r.TinF, r.TinM),
		TransferOut:      ps(r.ToutF, r.ToutM),
		TransferInXHall:  ps(r.TinXHallF, r.TinXHallM),
		TransferOutXHall: ps(r.ToutXHallF, r.ToutXHallM),
		TransferInXSet:   ps(r.TinXSetF, r.TinXSetM),
		TransferOutXSet:  ps(r.ToutXSetF, r.ToutXSetM),
		FeedKg:           pd(r.KgF, r.KgM),
		FedBirds:         ps(r.FedBirdsF, r.FedBirdsM),
		RegisterBirds:    pd(r.RegisterBirdsF, r.RegisterBirdsM),
		FeedRows:         r.FeedRows,
		WeighRows:        ps(r.WRowsF, r.WRowsM),
		WeighGrams:       pd(r.WGramsF, r.WGramsM),
		WeighBirds:       ps(r.WBirdsF, r.WBirdsM),
		WeighCV:          pd(r.WCVF, r.WCVM),
		WeighCVBirds:     ps(r.WCVBirdsF, r.WCVBirdsM),
		WeighUnif:        pd(r.WUnifF, r.WUnifM),
		WeighUnifBirds:   ps(r.WUnifBirdsF, r.WUnifBirdsM),
		WeighSample:      ps(r.WSampleF, r.WSampleM),
		WeighSampleBirds: ps(r.WSampleBirdsF, r.WSampleBirdsM),
		LegacyDeaths:     ps(r.LegacyDeathsF, r.LegacyDeathsM),
		LegacyRows:       ps(r.LegacyRowsF, r.LegacyRowsM),
		EmptyingRows:     ps(r.EmptyingRowsF, r.EmptyingRowsM),
	}
}

func (r leafSQLRow) unitRow() UnitRow {
	return UnitRow{
		FarmID:      r.FarmID,
		UnitID:      deref(r.UnitID),
		Code:        r.Code,
		TreeOrder:   r.TreeOrder,
		Date:        deref(r.Date),
		Eggs:        r.Eggs,
		EggRows:     r.EggRows,
		Hatching:    r.Hatching,
		Floor:       r.FloorEggs,
		Cat1:        r.Cat1,
		Cat2:        r.Cat2,
		Cat3:        r.Cat3,
		EggGrams:    r.EggGrams,
		WeighedEggs: r.WeighedEggs,
		HensStart:   r.HensStart,
		HenDays:     r.HenDays,
	}
}
