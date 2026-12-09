package periodtable

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Input is what Build needs besides the database: the parsed query, the
// business day and the instant of the response (asOf), and what the caller
// may see.
type Input struct {
	Query TableQuery
	Today timex.Day
	Now   time.Time
	// Farms are the caller's farms. The section view refuses a section of
	// another farm (ErrFarmForbidden) and the series view counts only these
	// (Q7). The zero value is no farm: a builder outside a request passes
	// calc.AllFarms. The farm view and report-feed don't read it (their
	// service checks the farm first).
	Farms calc.FarmFilter
	// Prices is true for the owner and the manager (§3.1, D200, plan M6-D5):
	// without it no lei leaf, cell, note or stat exists anywhere in the
	// response. The service sets it.
	Prices bool
}

var (
	// ErrUnsupported is returned for a view, tab, detail or grain that is not
	// served (Validate refuses those first), and for a tab not built yet.
	ErrUnsupported = errors.New("periodtable: view, tab, detail or grain not served")
)

const (
	grainDay  = "day"
	grainWeek = "week"
)

// variant is the shape of a cycle's tables (§7.4).
type variant int

const (
	variantLaying variant = iota
	variantGrowth         // g/pasăre and Greutate ♀ instead of ouat (growth.go)
	variantLegacy         // a past cycle without a flock count (legacy.go)
)

// Build returns the PeriodTable of in.Query (§7.4) as of in.Today: the farm,
// section and series views with their tabs (tab.go), and report-feed (the
// Consum table, reportfeed.go). The page reads are:
//   - farm view: the cycle read, the leaf day query (ReadLeafDays) and, when
//     the cycle has a guide, the guide weeks and the thresholds; a past cycle
//     without a flock count adds the read of its first register day;
//   - section view: the section read, then as the farm view;
//   - series view: the series read (the caller's cycles of the series), the
//     first register day of each cycle without a flock count, and the leaf
//     day query over every farm;
//   - plus calc.EmptySince when a shown hall or section has no birds at the
//     start of the loaded days though birds entered it earlier (plan M6-D6).
//
// Errors: a cycleId of another farm is calc.ErrNoCycle; a period or paging
// parameter out of range is the calc error (calc.ErrPeriod,
// calc.ErrIntervalFuture, *calc.PageError); ErrSectionNotFound,
// ErrFarmForbidden, ErrSeriesNotFound, ErrTabNotForCycle and ErrUnsupported
// as documented on them.
func Build(ctx context.Context, db dbq.DBTX, in Input) (TableResponse, error) {
	q := in.Query
	switch q.View {
	case viewReportFeed:
		return buildReportFeed(ctx, db, in)
	case viewReportProduction:
		return buildReportProduction(ctx, db, in)
	}
	name, err := tabOf(q)
	if err != nil {
		return TableResponse{}, err
	}
	p, err := resolvePage(ctx, db, in)
	if err != nil {
		return TableResponse{}, err
	}
	if p.empty {
		return empty(p.resp), nil
	}
	return p.build(ctx, db, in, name)
}

// resolvePage resolves the farm, section or series view of in.Query (view.go)
// and sets the view, the types and the price right of its group set.
func resolvePage(ctx context.Context, db dbq.DBTX, in Input) (pageSpec, error) {
	var (
		p   pageSpec
		err error
	)
	switch in.Query.View {
	case viewFarm:
		p, err = farmPage(ctx, db, in)
	case viewSection:
		p, err = sectionPage(ctx, db, in)
	default:
		p, err = seriesPage(ctx, db, in)
	}
	if err != nil {
		return pageSpec{}, err
	}
	p.ctx.view, p.ctx.types, p.ctx.prices = in.Query.View, in.Query.Types, in.Prices
	return p, nil
}

// tabOf is the tab the query asks for (the view's default when absent), or
// ErrUnsupported for a view, tab, detail or grain that is not served:
//   - farm view (farmId): every tab; detail halls or sections only on a tab
//     other than Rezumat;
//   - section view (sectionId): every tab, no detail;
//   - series view (seriesId): every tab but Rezumat (default Păsări), no
//     detail.
func tabOf(q TableQuery) (string, error) {
	name := q.Tab
	detailOK := q.Detail == "" || q.Detail == detailFarm
	switch {
	case q.Grain != "" && q.Grain != grainDay && q.Grain != grainWeek:
		return "", ErrUnsupported
	case q.View == viewFarm && q.FarmID != nil:
		if name == "" {
			name = tabRezumat
		}
		detailOK = detailOK || (name != tabRezumat && (q.Detail == detailHalls || q.Detail == detailSections))
	case q.View == viewSection && q.SectionID != nil:
		if name == "" {
			name = tabRezumat
		}
	case q.View == viewSeries && q.SeriesID != nil:
		if name == "" {
			name = tabPasari
		}
		if name == tabRezumat {
			return "", ErrUnsupported
		}
	default:
		return "", ErrUnsupported
	}
	if _, ok := tabs[name]; !ok || !detailOK {
		return "", ErrUnsupported
	}
	return name, nil
}

// shownScope is one group set of a page: the view's own scope, or a detail
// group's, with its days and the context its tab writes it in.
type shownScope struct {
	scope  LeafScope
	ctx    tabCtx
	suffix string // "" for the view's scope, "@H5" for a detail group set
	groups []Group
	days   []ScopeDay // Rollup's, with the guide filled
	// hallEggs is true for a compartment whose groups show egg figures: they
	// are its hall's (Q5), so its rows say so.
	hallEggs bool
}

// build reads the page's days and lays out its rows with tab name.
func (p *pageSpec) build(ctx context.Context, db dbq.DBTX, in Input, name string) (TableResponse, error) {
	q, resp, t := in.Query, p.resp, tabs[name]
	page, err := calc.Paginate(p.rp, calc.PageRequest{Before: q.Before, Count: q.Count, Sapt: q.Sapt, FromSapt: q.FromSapt})
	if err != nil {
		return TableResponse{}, err
	}
	ld, err := ReadLeafDays(ctx, db, LeafQuery{
		Windows: p.windows(page.Loaded.From, page.Loaded.To), WithChips: true, ChipSections: p.chipSections,
	})
	if err != nil {
		return TableResponse{}, err
	}
	if len(ld.Chips) == 0 { // no record in the period
		return empty(resp), nil
	}

	c, noGuide, err := p.tabContext(ctx, db, ld, name, page.Loaded.SaptFrom, page.Loaded.SaptTo)
	if err != nil {
		return TableResponse{}, err
	}
	resp.NoGuide = noGuide
	resp.Chips = ld.Chips
	if r, ok := t.(pageReader); ok { // a tab with reads of its own (tabpage.go)
		pg := tabPage{c: c, farmID: p.farmID, scope: p.scope, period: p.rp, loaded: *page.Loaded, leaves: ld}
		if t, err = r.forPage(ctx, db, pg); err != nil {
			return TableResponse{}, err
		}
	}

	scopes, err := p.scopes(ctx, db, ld, c, page.Loaded.From)
	if err != nil {
		return TableResponse{}, err
	}
	for i := range scopes {
		s := &scopes[i]
		s.groups = t.groups(s.ctx)
		s.hallEggs = s.scope.Kind == KindCompartment && eggGroups(s.groups)
		if s.suffix == "" {
			resp.Groups = append(resp.Groups, s.groups...)
			continue
		}
		var since *timex.Day
		if n := len(s.days); n > 0 {
			since = s.days[n-1].EmptySince
		}
		for _, g := range s.groups {
			g.ID += s.suffix
			g.Scope, g.Label, g.EmptySince = s.scope.ID.String(), s.scope.Code, since
			leaves := make([]Leaf, len(g.Leaves))
			for j, l := range g.Leaves {
				l.ID += s.suffix
				leaves[j] = l
			}
			g.Leaves = leaves
			resp.Groups = append(resp.Groups, g)
		}
	}
	rows := rowWriter{t: t, leaves: leafSet(resp.Groups), scopes: scopes, age: p.rp.Age}
	for _, w := range page.Weeks {
		row := rows.week(w, q.Grain != grainWeek)
		if p.ctx.view == viewSeries {
			row.Farm = p.farmLabel(w.From, w.To)
			for i := range row.Days {
				row.Days[i].Farm = p.farmLabel(row.Days[i].Date, row.Days[i].Date)
			}
		}
		resp.Weeks = append(resp.Weeks, row)
	}
	resp.Loaded = &Loaded{SaptFrom: page.Loaded.SaptFrom, SaptTo: page.Loaded.SaptTo, Weeks: page.Loaded.Weeks}
	if page.More != nil {
		resp.More = &More{Before: page.More.Before, Remaining: page.More.Remaining, Label: page.More.Label}
	}
	if page.Start != "" {
		resp.Start = &StartNote{Label: page.Start}
	}
	cells, status, reasons := rows.totals(page.Loaded.From, page.Loaded.To)
	resp.Totals = &Totals{Label: page.TotalsLabel, Cells: cells, Status: status, Reasons: reasons}
	if p.ctx.view == viewSeries {
		resp.Totals.Farm = p.farmLabel(page.Loaded.From, page.Loaded.To)
	}
	resp.Notes = append(resp.Notes, t.notes(c)...)
	if scopes[0].hallEggs {
		resp.Notes = append(resp.Notes, messages.NoteHallEggs(c.hall))
	}
	return resp, nil
}

// tabContext is the view's group set for tab name on the leaf rows ld of the
// weeks [saptFrom, saptTo]: the cycle's variant, the guide (from SAPT
// saptFrom − 1: growth compares weights with SAPT − 1, §5.10) and, with a
// guide, the D19 tolerances. noGuide is the response's "fără ghid" tag: never
// on the series view (Q7), the cycle's own guide on a past cycle without a
// flock count, else no guide read. A laying tab on a growth cycle is
// ErrTabNotForCycle. The table page and the charts (charts.go) share it.
func (p *pageSpec) tabContext(ctx context.Context, db dbq.DBTX, ld LeafDays, name string, saptFrom, saptTo int) (c tabCtx, noGuide bool, err error) {
	c = p.ctx
	c.chips = ld.Chips
	if !p.variantPreset {
		c.variant = variantLaying
		if p.farmType == "" && len(ld.Farms) > 0 {
			p.farmType = ld.Farms[0].FarmType
		}
		switch {
		case p.legacy:
			c.variant = variantLegacy
		case p.cycle.Type(dbq.FarmType(p.farmType)) == dbq.FarmTypeGrowth:
			c.variant = variantGrowth
		}
	}
	if slices.Contains(layingTabs, name) && c.variant == variantGrowth {
		return tabCtx{}, false, ErrTabNotForCycle
	}
	if p.ctx.view != viewSeries && c.variant != variantLegacy {
		if c.guide, err = readGuide(ctx, db, p.cycle, saptFrom-1, saptTo); err != nil {
			return tabCtx{}, false, err
		}
	}
	if c.guide.weeks != nil {
		settings, err := calc.ReadAppSettings(ctx, db)
		if err != nil {
			return tabCtx{}, false, err
		}
		c.tolLay, c.tolFeed, c.tolWeight = settings.ToleranceLayPts, settings.ToleranceFeedPct, settings.ToleranceWeightPct
	}
	c.noGuide = c.guide.weeks == nil
	switch {
	case p.ctx.view == viewSeries: // no guide on the series view (Q7), and no "fără ghid" tag
	case c.variant == variantLegacy:
		noGuide = p.cycle.Guide == nil
	default:
		noGuide = c.noGuide
	}
	return c, noGuide, nil
}

// scopes rolls the leaf rows up to the view's scope and, on the farm view
// with detail=halls|sections, to each hall or section that held birds in the
// shown cycle (D7). A hall or section without birds at the start of the
// loaded days, though birds entered it before, takes its empty_since from
// calc.EmptySince (one statement, only then).
func (p *pageSpec) scopes(ctx context.Context, db dbq.DBTX, ld LeafDays, c tabCtx, from timex.Day) ([]shownScope, error) {
	out := []shownScope{{scope: p.scope, ctx: c, days: Rollup(ld, p.scope)}}
	if p.ctx.view == viewFarm && (p.detail == detailHalls || p.detail == detailSections) {
		for _, d := range detailScopes(ld, p.detail) {
			days := Rollup(ld, d.scope)
			if !heldBirds(days, d.scope.Kind != KindCompartment) {
				continue
			}
			dc := c
			dc.scope, dc.detail, dc.hall = d.scope.Kind, true, d.hall
			out = append(out, shownScope{scope: d.scope, ctx: dc, suffix: "@" + d.scope.Code, days: days})
		}
	}
	var before map[uuid.UUID]*timex.Day
	for i := range out {
		s := &out[i]
		if s.scope.Kind == KindFarm || s.scope.Kind == KindSeries || !emptiedBefore(s.days) {
			continue
		}
		if before == nil {
			var err error
			if before, err = readEmptiedBefore(ctx, db, p.farmID, from.AddDays(-1)); err != nil {
				return nil, err
			}
		}
		if since := before[s.scope.ID]; since != nil {
			s.scope.EmptiedBefore = since
			s.days = Rollup(ld, s.scope)
		}
	}
	for i := range out {
		for j, d := range out[i].days {
			out[i].days[j] = c.guide.fill(p.rp.Age, d)
		}
	}
	return out, nil
}

// rowWriter writes the rows of a page: every shown scope's cells into each
// row, keyed by its suffix.
type rowWriter struct {
	t      tab
	leaves map[string]bool
	scopes []shownScope
	age    calc.SeriesAge
}

// week builds week w from the scopes' days, with its day rows when withDays.
func (rw rowWriter) week(w calc.WeekSpan, withDays bool) WeekRow {
	cells, status, reasons := rw.row(rowWeek, w.Sapt, w.From, w.To)
	row := WeekRow{
		Sapt: w.Sapt, From: w.From, To: w.To, DaysInRow: w.DaysInRow(), Partial: w.Partial(), Label: w.Label(),
		Cells: cells, Status: status, Reasons: reasons,
	}
	if !withDays {
		return row
	}
	pick, _ := rw.t.(dayPicker) // a tab that lists some days only (tabdays.go)
	for _, d := range rw.scopes[0].days {
		if !w.Contains(d.Date) || (pick != nil && !pick.showDay(d)) {
			continue
		}
		k := calc.SAPT(rw.age, d.Date)
		cells, status, reasons := rw.row(rowDay, k, d.Date, d.Date)
		row.Days = append(row.Days, DayRow{
			Date: d.Date, AgeDays: calc.AgeDays(rw.age, d.Date), Sapt: k, Weekday: messages.Weekday(d.Date.Weekday()),
			Cells: cells, Status: status, Reasons: reasons,
		})
	}
	if pick != nil && len(row.Days) == 0 {
		row.Days = append(row.Days, DayRow{
			Date: w.To, AgeDays: calc.AgeDays(rw.age, w.To), Sapt: w.Sapt, Weekday: messages.Weekday(w.To.Weekday()),
			Cells: Cells{}, Reasons: pick.noDayReasons(),
		})
	}
	return row
}

// totals is the foot row over the loaded days [from, to].
func (rw rowWriter) totals(from, to timex.Day) (Cells, map[string]string, map[string]string) {
	return rw.row(rowTotals, 0, from, to)
}

// row writes one row of the days [from, to] for every shown scope.
//   - A row whose every day comes after its scope emptied (D7) has no cells
//     of that scope, and reasons["*{suffix}"] = "empty_since:…".
//   - A row that ends after the scope emptied has its level cells null with
//     that reason (cellWriter.level); its counts keep their sums.
//   - A compartment showing its hall's eggs has reasons["*{suffix}"] =
//     "hall_eggs" (Q5).
func (rw rowWriter) row(kind rowKind, sapt int, from, to timex.Day) (Cells, map[string]string, map[string]string) {
	w := newCellWriter(rw.leaves)
	for _, s := range rw.scopes {
		var a acc
		for _, d := range s.days {
			if !d.Date.Before(from) && !d.Date.After(to) {
				a.add(d)
			}
		}
		w.suffix, w.emptied = s.suffix, ""
		if a.days > 0 && a.emptyDays == a.days {
			w.reasons[ReasonAllCells+s.suffix] = ReasonEmptySince + a.last.EmptySince.String()
			continue
		}
		if since := a.last.EmptySince; since != nil && a.last.Date.After(*since) {
			w.emptied = ReasonEmptySince + since.String()
		}
		rw.t.cells(w, a, rowCtx{tabCtx: s.ctx, kind: kind, sapt: sapt, lastSapt: calc.SAPT(rw.age, to), from: from, to: to})
		if s.hallEggs {
			w.reasons[ReasonAllCells+s.suffix] = ReasonHallEggs
		}
	}
	return w.done()
}

// empty turns resp into the no-data state (§7.4 States).
func empty(resp TableResponse) TableResponse {
	resp.Empty = &EmptyState{Next: messages.EmptyNext()}
	return resp
}

// noCycleLabel is the period label when the farm has no cycle to resolve it on.
func noCycleLabel(p calc.Period) string {
	switch p.Kind {
	case calc.PeriodWeeks:
		return messages.PeriodWeeks(p.Weeks)
	case calc.PeriodInterval:
		if !p.From.IsZero() && !p.To.IsZero() {
			return messages.PeriodInterval(p.From, p.To)
		}
	}
	return messages.PeriodCurrentCycle()
}

// pickCycle returns the asked cycle of the farm (calc.ErrNoCycle when it is
// another farm's), or the open cycle, else the latest; ok is false when the
// farm has no cycle.
func pickCycle(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, cycleID *uuid.UUID) (calc.CycleInfo, bool, error) {
	if cycleID != nil {
		c, err := calc.CycleByID(ctx, db, farmID, *cycleID)
		if err != nil {
			return calc.CycleInfo{}, false, err
		}
		return c, true, nil
	}
	cycles, err := calc.FarmCycles(ctx, db, farmID)
	if err != nil {
		return calc.CycleInfo{}, false, err
	}
	c, ok := calc.DefaultCycle(cycles)
	return c, ok, nil
}

// guide is the cycle's guide over the weeks read; weeks is nil for a cycle
// without a guide.
type guide struct {
	weeks calc.GuideWeeks
}

func readGuide(ctx context.Context, db dbq.DBTX, c calc.CycleInfo, from, to int) (guide, error) {
	if c.Guide == nil {
		return guide{}, nil
	}
	w, err := calc.ReadGuideWeeks(ctx, db, c.Guide.ID, from, to)
	if err != nil {
		return guide{}, err
	}
	if w == nil {
		w = calc.GuideWeeks{}
	}
	return guide{weeks: w}, nil
}

// fill sets the guide fields of a day from the guide of its SAPT.
func (g guide) fill(age calc.SeriesAge, d ScopeDay) ScopeDay {
	k := calc.SAPT(age, d.Date)
	d.GuideLay = g.weeks.LayPct(k)
	d.GuideFeedG.F = g.weeks.FeedG(k, dbq.SexF)
	d.GuideFeedG.M = g.weeks.FeedG(k, dbq.SexM)
	return d
}

// acc adds up the days of one row: the calc rollup plus what decides a null
// cell.
type acc struct {
	r             calc.Rollup
	mortalityRows int
	eggRows       int
	feedRows      int
	birdDays      int                     // days with birds at the start
	weight        calc.PerSex[calc.Ratio] // Σ weight × birds ÷ Σ birds over the weighings (§5.10, A8)
	legacyDeaths  calc.PerSex[int]
	legacyRows    calc.PerSex[int]
	emptyingRows  calc.PerSex[int]

	// The M6 figures (plan M6-D4). days counts the row's days and emptyDays
	// those after the scope emptied (§5.3); first and last are the row's
	// first and last day as Rollup gave them (the level figures: hens at the
	// start of the week, base, cumulated deaths and empty_since at its end);
	// sum adds up every additive figure of ScopeDay that r doesn't keep
	// (Sexing, Placed, TransferIn and Out, RegisterBirds, the weighing sums),
	// its level fields (AliveStart, AliveEnd, HensStart, Base, CumDeaths,
	// EmptySince) and Date staying zero.
	days, emptyDays int
	first, last     ScopeDay
	sum             ScopeDay
}

func (a *acc) add(d ScopeDay) {
	a.r.Add(d.DayFigures)
	a.mortalityRows += d.MortalityRows
	a.eggRows += d.EggRows
	a.feedRows += d.FeedRows
	if d.AliveStart.F+d.AliveStart.M > 0 {
		a.birdDays++
	}
	a.weight.F.Add(d.WeightGrams.F, decimal.NewFromInt(int64(d.WeighedBirds.F)))
	a.weight.M.Add(d.WeightGrams.M, decimal.NewFromInt(int64(d.WeighedBirds.M)))
	a.legacyDeaths = sumSex(a.legacyDeaths, d.LegacyDeaths)
	a.legacyRows = sumSex(a.legacyRows, d.LegacyRows)
	a.emptyingRows = sumSex(a.emptyingRows, d.EmptyingRows)

	if a.days == 0 {
		a.first = d
	}
	a.days++
	if d.EmptySince != nil && d.Date.After(*d.EmptySince) {
		a.emptyDays++
	}
	a.last = d
	s := &a.sum
	s.Sexing = sumSex(s.Sexing, d.Sexing)
	s.Placed = sumSex(s.Placed, d.Placed)
	s.TransferIn = sumSex(s.TransferIn, d.TransferIn)
	s.TransferOut = sumSex(s.TransferOut, d.TransferOut)
	s.RegisterBirds = addPD(s.RegisterBirds, d.RegisterBirds)
	s.Weighings = sumSex(s.Weighings, d.Weighings)
	s.WeightGrams = addPD(s.WeightGrams, d.WeightGrams)
	s.WeighedBirds = sumSex(s.WeighedBirds, d.WeighedBirds)
	s.WeighCV = addPD(s.WeighCV, d.WeighCV)
	s.WeighCVBirds = sumSex(s.WeighCVBirds, d.WeighCVBirds)
	s.WeighUnif = addPD(s.WeighUnif, d.WeighUnif)
	s.WeighUnifBirds = sumSex(s.WeighUnifBirds, d.WeighUnifBirds)
	s.WeighSample = sumSex(s.WeighSample, d.WeighSample)
	s.WeighSampleBirds = sumSex(s.WeighSampleBirds, d.WeighSampleBirds)
}

func sumSex(a, b calc.PerSex[int]) calc.PerSex[int] {
	return calc.PerSex[int]{F: a.F + b.F, M: a.M + b.M}
}

// rowKind tells how a row takes its guide (§5.14): a day the guide of its
// SAPT, a week weighted by hen-days, the totals weighted over every loaded day.
type rowKind int

const (
	rowDay rowKind = iota
	rowWeek
	rowTotals
)

// layFigures is a row's lay % and lay guide, and whether the guide is
// missing ("– fără date în ghid"). sapt is the row's week (unused for totals).
//   - lay % is nil for a row without an egg entry (weeks without eggs stay
//     "–", M2 Q1), else Σ eggs ÷ Σ hen-days;
//   - the guide of a day is its SAPT's; of a week, weighted by hen-days, or
//     its SAPT's when it has no hen-days; of the totals, weighted by hen-days.
func (g guide) layFigures(a acc, sapt int, kind rowKind) (lay, guidePct *decimal.Decimal, gap bool) {
	if a.eggRows > 0 {
		lay = a.r.LayPct()
	}
	if g.weeks == nil {
		return lay, nil, false
	}
	switch {
	case kind == rowDay || (kind == rowWeek && a.r.HenDays == 0):
		guidePct = g.weeks.LayPct(sapt)
		return lay, guidePct, guidePct == nil
	default:
		guidePct = a.r.GuideLay()
		return lay, guidePct, guidePct == nil && a.r.HenDays > 0
	}
}

func nilIfEmpty(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func numInt(i int) *num.Num {
	n := num.FromInt(int64(i))
	return &n
}

func numDec(d *decimal.Decimal) *num.Num {
	if d == nil {
		return nil
	}
	return numDecV(*d)
}

func numDecV(d decimal.Decimal) *num.Num {
	n := num.Of(d)
	return &n
}

// SeriesPoint is one week of WeekSeries.
type SeriesPoint struct {
	Sapt  int
	Lay   *decimal.Decimal // lay %; nil for a week without an egg entry
	Guide *decimal.Decimal // the lay guide weighted by hen-days; nil without a guide value
	// Rollup is the week's sums (eggs, hen-days, …) from the same rollup as
	// the table's week rows.
	Rollup calc.Rollup
}

// WeekSeries returns per SAPT of the period, oldest first, the lay % and the
// lay guide of the farm (§7.6 readout series, golden 23), over the whole
// period, from the same day query and rollups as Build's week rows. The
// period is resolved on TableCycle, as Build resolves it.
func WeekSeries(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, cycle calc.CycleInfo, period calc.Period, today timex.Day) ([]SeriesPoint, error) {
	if period.Kind == "" {
		period.Kind = calc.PeriodCycle
	}
	tc, _, err := TableCycle(ctx, db, cycle)
	if err != nil {
		return nil, err
	}
	rp, err := calc.ResolvePeriod(tc, period, today)
	if err != nil {
		return nil, err
	}
	if rp.Empty {
		return []SeriesPoint{}, nil
	}
	days, err := ReadDays(ctx, db, DaysQuery{FarmID: farmID, Scope: ScopeFarm, From: rp.From, To: rp.To})
	if err != nil {
		return nil, err
	}
	g, err := readGuide(ctx, db, cycle, rp.SaptFrom, rp.SaptTo)
	if err != nil {
		return nil, err
	}
	return Series(rp, days.Rows, g.weeks), nil
}

// Series is WeekSeries on rows already read: rows are the farm's days of rp
// (ReadDays with ScopeFarm), weeks the cycle's guide over at least
// rp.SaptFrom–rp.SaptTo (nil for a cycle without a guide). An Empty rp gives
// no point.
func Series(rp calc.ResolvedPeriod, rows []ScopeDay, weeks calc.GuideWeeks) []SeriesPoint {
	out := []SeriesPoint{}
	if rp.Empty {
		return out
	}
	g := guide{weeks: weeks}
	byWeek := map[int]*acc{}
	for _, d := range rows {
		k := calc.SAPT(rp.Age, d.Date)
		if byWeek[k] == nil {
			byWeek[k] = &acc{}
		}
		byWeek[k].add(g.fill(rp.Age, d))
	}
	for k := rp.SaptFrom; k <= rp.SaptTo; k++ {
		a := byWeek[k]
		if a == nil {
			a = &acc{}
		}
		lay, guidePct, _ := g.layFigures(*a, k, rowWeek)
		out = append(out, SeriesPoint{Sapt: k, Lay: lay, Guide: guidePct, Rollup: a.r})
	}
	return out
}
