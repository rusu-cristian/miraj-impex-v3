package periodtable

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The tab charts and Stats of GET /api/charts (§7.4b, plan M6-D8, Q8, Q9).
// BuildCharts resolves the view as the table does (view.go), reads the leaf
// query once over the whole period (not paged), rolls it up to the view's
// scope (detail is ignored: every chart draws the scope total) and hands the
// days to the tab's chart strategy. Each tab's charts live in their own file
// (charts_pasari.go, charts_greutate.go, …) and register with
// registerChartTab from an init function, so a new tab never edits this file.

// chartTab is one tab's charts and Stats over the view's scope and period.
type chartTab interface {
	charts(c chartCtx) []Chart
	stats(c chartCtx) []ChartStat
}

// chartReader is a chart tab that needs more than the leaf query (the
// Păsări culls by reason; the Hrană deliveries and stock). BuildCharts calls
// forCharts once, after the leaf query, the guide reads and the rollup, and
// draws with the tab it returns. A tab that doesn't implement it costs no
// statement.
type chartReader interface {
	forCharts(ctx context.Context, db dbq.DBTX, c chartCtx) (chartTab, error)
}

// chartTabs are the registered chart tabs by tab name.
var chartTabs = map[string]chartTab{}

// registerChartTab makes t the charts of tab name. It is meant for init
// functions; a name registered twice is a programming error.
func registerChartTab(name string, t chartTab) {
	if _, ok := chartTabs[name]; ok {
		panic("periodtable: chart tab " + name + " registered twice")
	}
	chartTabs[name] = t
}

// chartCtx is what a chart tab knows of the request.
type chartCtx struct {
	tabCtx // the view's group set: view, variant, scope kind, prices, guide, tolerances
	// noGuideTag is the response's noGuide (the page's "fără ghid" tag): a
	// chart with a guide line reports it as its own noGuide.
	noGuideTag bool
	rp         calc.ResolvedPeriod
	farmID     uuid.UUID // the farm of the farm and section views; uuid.Nil on the series view
	scope      LeafScope
	windows    []FarmWindow // the leaf query's farm windows (the period's days per farm)
	leaves     LeafDays     // the leaf query
	days       []ScopeDay   // the scope's days of the period, guide filled, oldest first
	page       *pageSpec    // the series view's farm column (farmLabel)
}

// guideLine reports whether the charts draw a guide line: the cycle has a
// guide and the view compares with it (never the series view, Q7, nor a past
// cycle without a flock count).
func (c chartCtx) guideLine() bool { return c.guide.weeks != nil }

// band is the tolerance band of a chart with a guide line, nil without one.
func (c chartCtx) band(kind string, value decimal.Decimal) *Band {
	if !c.guideLine() {
		return nil
	}
	return &Band{Kind: kind, Value: num.Of(value)}
}

// farm is the series view's farm column of the days [from, to] (Q7), "" on
// the other views.
func (c chartCtx) farm(from, to timex.Day) string {
	if c.view != viewSeries || c.page == nil {
		return ""
	}
	return c.page.farmLabel(from, to)
}

// leafSections are the scope's leaf sections in the leaf query, once each.
func (c chartCtx) leafSections() []uuid.UUID {
	out := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, r := range c.leaves.Leaves {
		if c.scope.leafIn(r) && !seen[r.SectionID] {
			seen[r.SectionID] = true
			out = append(out, r.SectionID)
		}
	}
	return out
}

// total adds up every day of the period.
func (c chartCtx) total() acc {
	var a acc
	for _, d := range c.days {
		a.add(d)
	}
	return a
}

// chartWeek is one SAPT of the period (clipped to it) with its days' sums.
type chartWeek struct {
	calc.WeekSpan
	a acc
}

// weeks are the period's weeks, oldest first, each with the sums of its days.
func (c chartCtx) weeks() []chartWeek {
	out := []chartWeek{}
	index := map[int]int{}
	for k := c.rp.SaptFrom; k <= c.rp.SaptTo; k++ {
		if w, ok := c.rp.Week(k); ok {
			index[k] = len(out)
			out = append(out, chartWeek{WeekSpan: w})
		}
	}
	for _, d := range c.days {
		if i, ok := index[calc.SAPT(c.rp.Age, d.Date)]; ok && out[i].Contains(d.Date) {
			out[i].a.add(d)
		}
	}
	return out
}

// sexSeries are the ♀ and ♂ series of a chart.
func sexSeries(f, m []Point) []ChartSeries {
	return []ChartSeries{{ID: SeriesF, Points: f}, {ID: SeriesM, Points: m}}
}

// BuildCharts returns the charts and Stats of in.Query's tab (§7.4b) over
// its whole period as of in.Today. in.Query takes the table's scope
// parameters (view, farmId, sectionId, seriesId, cycleId, tab, period);
// detail, types, grain and paging are ignored. The reads are the table
// page's over the whole period (plan M6-D6): the view's reads (cycle,
// section or series), the leaf day query, the guide and thresholds when the
// cycle has a guide, calc.EmptySince for a section emptied before the
// period, plus the tab's own (chartReader).
//
// Errors are Build's (calc.ErrNoCycle, calc.ErrPeriod, calc.ErrIntervalFuture,
// ErrSectionNotFound, ErrFarmForbidden, ErrSeriesNotFound, ErrTabNotForCycle),
// and ErrUnsupported for a tab without charts (Rezumat: its chart is the
// summary's readout, Q8).
func BuildCharts(ctx context.Context, db dbq.DBTX, in Input) (ChartsResponse, error) {
	in.Query.Detail = ""
	name, err := tabOf(in.Query)
	if err != nil {
		return ChartsResponse{}, err
	}
	t, ok := chartTabs[name]
	if !ok {
		return ChartsResponse{}, ErrUnsupported
	}
	p, err := resolvePage(ctx, db, in)
	if err != nil {
		return ChartsResponse{}, err
	}
	resp := ChartsResponse{
		Scope: p.resp.Scope, Period: p.resp.Period, AsOf: p.resp.AsOf,
		Charts: []Chart{}, Stats: []ChartStat{},
	}
	if p.empty {
		return resp, nil
	}
	windows := p.windows(p.rp.From, p.rp.To)
	ld, err := ReadLeafDays(ctx, db, LeafQuery{Windows: windows})
	if err != nil {
		return ChartsResponse{}, err
	}
	c, noGuide, err := p.tabContext(ctx, db, ld, name, p.rp.SaptFrom, p.rp.SaptTo)
	if err != nil {
		return ChartsResponse{}, err
	}
	scopes, err := p.scopes(ctx, db, ld, c, p.rp.From)
	if err != nil {
		return ChartsResponse{}, err
	}
	cc := chartCtx{
		tabCtx: c, noGuideTag: noGuide, rp: p.rp, farmID: p.farmID, scope: scopes[0].scope,
		windows: windows, leaves: ld, days: scopes[0].days, page: &p,
	}
	if r, ok := t.(chartReader); ok {
		if t, err = r.forCharts(ctx, db, cc); err != nil {
			return ChartsResponse{}, err
		}
	}
	resp.NoGuide = noGuide
	resp.Charts, resp.Stats = t.charts(cc), t.stats(cc)
	return resp, nil
}
