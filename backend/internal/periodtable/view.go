package periodtable

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The views of GET /api/table that Build lays out with a tab (§7.4): the
// farm (S4), a section (S5: a hall, a compartment or a section without
// parent and children) and a series (S3). Each resolves to a pageSpec: the
// response header, the scope, the resolved period and the farm windows of
// the leaf query.

// Views served by Build (report-feed is reportfeed.go's).
const (
	viewFarm    = "farm"
	viewSection = "section"
	viewSeries  = "series"
)

var (
	// ErrSectionNotFound is returned for a sectionId that doesn't exist.
	ErrSectionNotFound = errors.New("periodtable: section not found")
	// ErrFarmForbidden is returned for a section of a farm outside
	// Input.Farms.
	ErrFarmForbidden = errors.New("periodtable: farm outside the caller's farms")
	// ErrSeriesNotFound is returned for a seriesId that doesn't exist or has
	// no cycle on Input.Farms (no existence leak, as the series page).
	ErrSeriesNotFound = errors.New("periodtable: series not found")
	// ErrTabNotForCycle is returned for tab=productie on a growth cycle (or a
	// series without a laying cycle on the caller's farms).
	ErrTabNotForCycle = errors.New("periodtable: tab not served for the cycle")
)

// pageSpec is a resolved table request: what every view hands to build.
type pageSpec struct {
	resp TableResponse // the header: scope, period and the empty lists
	// empty is true when the response is the no-data state as it stands (a
	// farm without a cycle, a period with no day in the cycle).
	empty bool
	ctx   tabCtx // view, scope kind, hall, types, prices; variant once known
	rp    calc.ResolvedPeriod
	scope LeafScope
	// chipSections are the sections whose records make the chips (Q19); nil
	// = the whole farms.
	chipSections []uuid.UUID

	// Farm and section views.
	farmID   uuid.UUID
	farmType string // "" until the leaf query (farm view)
	cycle    calc.CycleInfo
	legacy   bool
	detail   string

	// Series view: the caller's farms with a cycle of the series, in track
	// order, and whether the variant is fixed before the leaf query.
	farms         []seriesFarm
	variantPreset bool
}

// windows are the leaf query's farm windows for the loaded days [from, to].
func (p *pageSpec) windows(from, to timex.Day) []FarmWindow {
	if p.ctx.view != viewSeries {
		return []FarmWindow{{
			FarmID: p.farmID, From: from, To: to, Origin: p.cycle.StartDate,
			ChipFrom: p.rp.From, ChipTo: p.rp.To,
		}}
	}
	out := make([]FarmWindow, 0, len(p.farms))
	for _, f := range p.farms {
		// A farm whose cycle ended before the page has an empty window (From
		// after To): its cycle still counts in the cumulants.
		out = append(out, FarmWindow{
			FarmID: f.id, From: laterDay(f.from, from), To: earlierDay(f.to, to), Origin: f.origin,
			ChipFrom: f.from, ChipTo: f.to,
		})
	}
	return out
}

// newResponse is the response header every view starts from.
func newResponse(scope Scope, in Input) TableResponse {
	return TableResponse{
		Scope:  scope,
		Chips:  []string{},
		Groups: []Group{},
		Weeks:  []WeekRow{},
		Notes:  []string{},
		AsOf:   timex.At(in.Now),
	}
}

// farmPage resolves the farm view (S4).
func farmPage(ctx context.Context, db dbq.DBTX, in Input) (pageSpec, error) {
	farmID := *in.Query.FarmID
	p := pageSpec{
		resp:   newResponse(Scope{View: viewFarm, FarmID: &farmID, Label: messages.ScopeFarmTotal()}, in),
		farmID: farmID,
		scope:  LeafScope{Kind: KindFarm, ID: farmID},
		detail: in.Query.Detail,
	}
	p.ctx.scope = KindFarm
	return p, p.resolveCycle(ctx, db, in)
}

// sectionRow is a row of sectionSQL.
type sectionRow struct {
	FarmID   uuid.UUID   `db:"farm_id"`
	FarmType string      `db:"farm_type"`
	Code     string      `db:"code"`
	ParentID *uuid.UUID  `db:"parent_id"`
	HallCode string      `db:"hall_code"`
	Children []uuid.UUID `db:"children"`
}

// sectionSQL is a section (retired or not) with its farm, its hall and its
// compartments: what the section view resolves first.
const sectionSQL = `-- name: PeriodTableSection
select s.farm_id, f.type::text as farm_type, s.code, s.parent_id, coalesce(p.code, '')::text as hall_code,
       array(select c.id from section c where c.parent_id = s.id order by c.sort_order, c.code)::uuid[] as children
from section s
join farm f on f.id = s.farm_id
left join section p on p.id = s.parent_id
where s.id = $1`

// sectionPage resolves the section view (S5): a hall is its compartments
// summed, a compartment shows its hall's eggs (Q5), a section without parent
// and children is its own egg unit. The chips are the scope's own (Q19).
func sectionPage(ctx context.Context, db dbq.DBTX, in Input) (pageSpec, error) {
	sectionID := *in.Query.SectionID
	rows, err := db.Query(ctx, sectionSQL, sectionID)
	if err != nil {
		return pageSpec{}, fmt.Errorf("periodtable: section: %w", err)
	}
	sec, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[sectionRow])
	if errors.Is(err, pgx.ErrNoRows) {
		return pageSpec{}, ErrSectionNotFound
	}
	if err != nil {
		return pageSpec{}, fmt.Errorf("periodtable: section: %w", err)
	}
	if !farmAllowed(in.Farms, sec.FarmID) {
		return pageSpec{}, ErrFarmForbidden
	}
	p := pageSpec{
		resp: newResponse(Scope{
			View: viewSection, FarmID: &sec.FarmID, SectionID: &sectionID, Label: sec.Code,
		}, in),
		farmID:   sec.FarmID,
		farmType: sec.FarmType,
	}
	switch {
	case len(sec.Children) > 0:
		p.scope = LeafScope{Kind: KindHall, ID: sectionID, Code: sec.Code}
		p.chipSections = append([]uuid.UUID{sectionID}, sec.Children...)
	case sec.ParentID != nil:
		p.scope = LeafScope{Kind: KindCompartment, ID: sectionID, Code: sec.Code}
		p.chipSections = []uuid.UUID{sectionID, *sec.ParentID}
		p.ctx.hall = sec.HallCode
	default:
		p.scope = LeafScope{Kind: KindSection, ID: sectionID, Code: sec.Code}
		p.chipSections = []uuid.UUID{sectionID}
	}
	p.ctx.scope = p.scope.Kind
	return p, p.resolveCycle(ctx, db, in)
}

// resolveCycle picks the farm's cycle (cycleId, else the open one, else the
// latest) and resolves the period on it, as M2 did for the farm view. A farm
// without a cycle, or a period without a day in the cycle, leaves p.empty.
func (p *pageSpec) resolveCycle(ctx context.Context, db dbq.DBTX, in Input) error {
	q := in.Query
	period := calc.Period(q.Period)
	if period.Kind == "" {
		period.Kind = calc.PeriodCycle
	}
	cyc, ok, err := pickCycle(ctx, db, p.farmID, q.CycleID)
	if err != nil {
		return err
	}
	if !ok { // a farm that never had a cycle
		p.resp.Period = PeriodInfo{Kind: period.Kind, Label: noCycleLabel(period), From: in.Today, To: in.Today}
		p.empty = true
		return nil
	}
	p.cycle = cyc
	p.resp.Scope.CycleID, p.resp.Scope.SeriesID = &cyc.ID, &cyc.SeriesID
	cycle, legacy, err := TableCycle(ctx, db, cyc)
	if err != nil {
		return err
	}
	p.legacy = legacy
	if p.rp, err = calc.ResolvePeriod(cycle, period, in.Today); err != nil {
		return err
	}
	p.resp.Period = periodInfo(p.rp)
	p.empty = p.rp.Empty
	return nil
}

func periodInfo(rp calc.ResolvedPeriod) PeriodInfo {
	return PeriodInfo{
		Kind: rp.Kind, Label: rp.Label, SaptFrom: rp.SaptFrom, SaptTo: rp.SaptTo,
		From: rp.From, To: rp.To, WeeksTotal: rp.WeeksTotal(),
	}
}

// seriesFarm is one of the caller's farms in a series, with its cycles of
// the series as one span.
type seriesFarm struct {
	id   uuid.UUID
	name string
	// from is the first day its table counts (TableCycle: a past cycle
	// without a flock count starts at its first register day), to its last
	// (the cycle's end, or the series' last day when it is open), origin the
	// cycle's own start (the cumulants of § 5.5 run from it).
	from, to, origin timex.Day
}

// seriesRow is a row of seriesSQL.
type seriesRow struct {
	SeriesName         string     `db:"series_name"`
	PlacementDate      timex.Day  `db:"placement_date"`
	AgeAtPlacementDays int        `db:"age_at_placement_days"`
	CycleID            uuid.UUID  `db:"cycle_id"`
	FarmID             uuid.UUID  `db:"farm_id"`
	FarmName           string     `db:"farm_name"`
	FarmType           string     `db:"farm_type"`
	StartDate          timex.Day  `db:"start_date"`
	EndDate            *timex.Day `db:"end_date"`
	GuideType          *string    `db:"guide_type"`
	HasBirdEvents      bool       `db:"has_bird_events"`
}

// seriesSQL is every cycle of series $1 on the caller's farms ($2 every farm,
// else the ids $3), in track order (growth farms first, then laying, each by
// name, as the series page's lanes), with what TableCycle and the cycle type
// need. No row: an unknown series, or none of its cycles on those farms.
const seriesSQL = `-- name: PeriodTableSeries
select s.name as series_name, s.placement_date, s.age_at_placement_days::integer as age_at_placement_days,
       c.id as cycle_id, c.farm_id, f.name as farm_name, f.type::text as farm_type,
       c.start_date, c.end_date, g.type::text as guide_type,
       exists (select 1
               from bird_event e
               join entry n on n.id = e.entry_id and n.deleted_at is null
               where e.farm_id = c.farm_id
                 and e.deleted_at is null
                 and e.date between c.start_date and coalesce(c.end_date, 'infinity'::date))::boolean as has_bird_events
from series s
join cycle c on c.series_id = s.id
join farm f on f.id = c.farm_id
left join guide g on g.id = c.guide_id
where s.id = $1
  and ($2::boolean or c.farm_id = any($3::uuid[]))
order by f.type, f.name_key, c.start_date, c.id`

// seriesPage resolves the series view (S3, Q7): the caller's farms with a
// cycle of the series, each counted only inside its cycle; the period is the
// whole series (calc.ResolveSeriesPeriod); no guide. A series whose every
// cycle has no flock count is the legacy variant (Seria 2025, "4 din 43").
func seriesPage(ctx context.Context, db dbq.DBTX, in Input) (pageSpec, error) {
	seriesID := *in.Query.SeriesID
	ids := in.Farms.IDs
	if ids == nil {
		ids = []uuid.UUID{}
	}
	rows, err := db.Query(ctx, seriesSQL, seriesID, in.Farms.All, ids)
	if err != nil {
		return pageSpec{}, fmt.Errorf("periodtable: series: %w", err)
	}
	cycles, err := pgx.CollectRows(rows, pgx.RowToStructByName[seriesRow])
	if err != nil {
		return pageSpec{}, fmt.Errorf("periodtable: series: %w", err)
	}
	if len(cycles) == 0 {
		return pageSpec{}, ErrSeriesNotFound
	}
	first := cycles[0]
	age := calc.SeriesAge{PlacementDate: first.PlacementDate, AgeAtPlacementDays: first.AgeAtPlacementDays}
	p := pageSpec{
		resp:          newResponse(Scope{View: viewSeries, SeriesID: &seriesID, Label: messages.ScopeSeriesTotal()}, in),
		scope:         LeafScope{Kind: KindSeries, ID: seriesID},
		variantPreset: true,
	}
	p.ctx.scope = KindSeries
	tableCycles := make([]calc.Cycle, 0, len(cycles))
	allLegacy, laying := true, false
	for _, r := range cycles {
		info := calc.CycleInfo{
			Cycle:  calc.Cycle{ID: r.CycleID, SeriesID: seriesID, StartDate: r.StartDate, EndDate: r.EndDate, Age: age},
			FarmID: r.FarmID, HasBirdEvents: r.HasBirdEvents,
		}
		tc, legacy, err := TableCycle(ctx, db, info)
		if err != nil {
			return pageSpec{}, err
		}
		tableCycles = append(tableCycles, tc)
		allLegacy = allLegacy && legacy
		typ := r.FarmType
		if r.GuideType != nil {
			typ = *r.GuideType
		}
		laying = laying || typ == string(dbq.FarmTypeLaying)

		to := in.Today
		if tc.EndDate != nil && tc.EndDate.Before(to) {
			to = *tc.EndDate
		}
		i := slices.IndexFunc(p.farms, func(f seriesFarm) bool { return f.id == r.FarmID })
		if i < 0 {
			p.farms = append(p.farms, seriesFarm{id: r.FarmID, name: r.FarmName, from: tc.StartDate, to: to, origin: r.StartDate})
			continue
		}
		f := &p.farms[i] // a farm with two cycles of the series: one span
		f.from, f.to, f.origin = earlierDay(f.from, tc.StartDate), laterDay(f.to, to), earlierDay(f.origin, r.StartDate)
	}
	switch {
	case allLegacy:
		p.ctx.variant = variantLegacy
	case laying:
		p.ctx.variant = variantLaying
	default:
		p.ctx.variant = variantGrowth
	}
	p.rp = calc.ResolveSeriesPeriod(age, tableCycles, first.SeriesName, in.Today)
	p.resp.Period = periodInfo(p.rp)
	p.empty = p.rp.Empty
	return p, nil
}

// farmLabel is the series view's `farm` text column of a row of the days
// [from, to] (Q7): the farms whose cycle span meets them, in track order,
// joined with " · " ("Telița · Hîrbovăț").
func (p *pageSpec) farmLabel(from, to timex.Day) string {
	var names []string
	for _, f := range p.farms {
		if !f.from.After(to) && !f.to.Before(from) {
			names = append(names, f.name)
		}
	}
	return strings.Join(names, " · ")
}

// farmAllowed reports whether f lets the caller see farm id.
func farmAllowed(f calc.FarmFilter, id uuid.UUID) bool {
	return f.All || slices.Contains(f.IDs, id)
}

func laterDay(a, b timex.Day) timex.Day {
	if a.After(b) {
		return a
	}
	return b
}

func earlierDay(a, b timex.Day) timex.Day {
	if a.Before(b) {
		return a
	}
	return b
}
