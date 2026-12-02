package periodtable

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// The Producție charts and Stats (§7.4b, §5.6, D176, Q8, Q9, proposed), one
// point per SAPT of the period, each the egg units' figures of the scope (a
// compartment's are its hall's, Q5), with series id "F" (the hens):
//   - lay: % ouat (Σ eggs ÷ Σ hen-days, M2 Q1) against the guide's lay_pct
//     weighted by hen-days, band ± tolerance.lay_pts, as WeekSeries (the
//     Rezumat readout series, golden 23);
//   - eggWeight: the egg-weighted mean egg weight (D176) against the guide's
//     egg_weight_g of the SAPT;
//   - incPct: % incubabile of the eggs, without a guide line.
//
// A week without an egg entry has null values. A past cycle without a flock
// count (Seria 2025) has no hen-days: no lay chart, and its lay Stats are
// null with "no_flock_count".

// Chart ids of the Producție tab (Q8).
const (
	ChartLay       = "lay"
	ChartEggWeight = "eggWeight"
	ChartIncPct    = "incPct"
)

// Stat ids of the Producție tab (Q9).
const (
	StatEggs      = "eggs"
	StatLay       = "lay"
	StatPeak      = "peak"
	StatEggWeight = "eggWeight"
	StatIncPct    = "incPct"
	StatCatPct    = "catPct"
)

func (EggsStat) chartStat()      {}
func (LayStat) chartStat()       {}
func (PeakStat) chartStat()      {}
func (EggWeightStat) chartStat() {}
func (IncPctStat) chartStat()    {}
func (CatPctStat) chartStat()    {}

// EggsStat is "Ouă în perioadă": Σ eggs (Cat. 1–3 + incubabile, D18) and
// the days with an egg entry.
type EggsStat struct {
	ID    string `json:"id"`
	Total int    `json:"total"`
	Days  int    `json:"days"`
}

// LayStat is the period's lay % by hen-days (§5.6, M2 Q1) against the guide
// weighted by hen-days, the difference in points and its status against
// tolerance.lay_pts. Pct is null without an egg entry; Reason is
// "no_flock_count" for a past cycle without a flock count, "no_guide" when
// the guide lacks a figure. The series view has no guide (Q7).
type LayStat struct {
	ID      string       `json:"id"`
	Pct     *num.Num     `json:"pct"`
	Guide   *num.Num     `json:"guide"`
	DiffPts *num.Num     `json:"diffPts"`
	Status  *calc.Status `json:"status,omitzero"`
	Reason  string       `json:"reason,omitzero"`
}

// PeakStat is the week with the highest lay % of the period (the first on a
// tie); both null without one.
type PeakStat struct {
	ID   string   `json:"id"`
	Sapt *int     `json:"sapt"`
	Pct  *num.Num `json:"pct"`
}

// EggWeightStat is the latest week of the period with an egg weight, its
// egg-weighted mean (D176); both null without one.
type EggWeightStat struct {
	ID   string   `json:"id"`
	G    *num.Num `json:"g"`
	Sapt *int     `json:"sapt"`
}

// IncPctStat is the period's incubabile: their % of the eggs (null without
// an egg) and their count.
type IncPctStat struct {
	ID   string   `json:"id"`
	Pct  *num.Num `json:"pct"`
	Eggs int      `json:"eggs"`
}

// CatPctStat is the period's Cat. 1, 2 and 3 as % of the eggs (§5.6), null
// without an egg.
type CatPctStat struct {
	ID   string   `json:"id"`
	Cat1 *num.Num `json:"cat1"`
	Cat2 *num.Num `json:"cat2"`
	Cat3 *num.Num `json:"cat3"`
}

// productieCharts is the Producție chart tab.
type productieCharts struct{}

func init() { registerChartTab(tabProductie, productieCharts{}) }

// layWeek is one week's lay % and guide (WeekSeries' figures).
type layWeek struct {
	w          chartWeek
	lay, guide *decimal.Decimal
}

// layWeeks are the period's weeks with their lay % and guide, as
// WeekSeries computes them (layFigures of a week row).
func layWeeks(c chartCtx, weeks []chartWeek) []layWeek {
	out := make([]layWeek, 0, len(weeks))
	for _, w := range weeks {
		lay, guide, _ := c.guide.layFigures(w.a, w.Sapt, rowWeek)
		out = append(out, layWeek{w: w, lay: lay, guide: guide})
	}
	return out
}

func (productieCharts) charts(c chartCtx) []Chart {
	weeks := c.weeks()
	out := []Chart{}
	if c.variant != variantLegacy {
		out = append(out, layChart(c, layWeeks(c, weeks)))
	}
	return append(out,
		eggWeightChart(c, weeks),
		weekFigureChart(c, weeks, ChartIncPct, UnitPct, func(a acc) *decimal.Decimal { return a.r.HatchingPct() }))
}

// layChart is % ouat per week against the guide: a missing guide figure is
// a null guide point with "F.guide": "no_guide" (partialGuide).
func layChart(c chartCtx, weeks []layWeek) Chart {
	ch := Chart{ID: ChartLay, Axis: AxisSapt, Unit: UnitPct, Band: c.band(BandPts, c.tolLay), NoGuide: c.noGuideTag}
	points := make([]Point, 0, len(weeks))
	ch.Table = make([]ChartRow, 0, len(weeks))
	for _, lw := range weeks {
		p := Point{Sapt: lw.w.Sapt, Value: numDec(lw.lay)}
		row := ChartRow{Sapt: lw.w.Sapt, Farm: c.farm(lw.w.From, lw.w.To), Cells: Cells{SeriesF: numDec(lw.lay)}}
		if c.guideLine() {
			p.Guide = guideOf(lw.guide)
			row.Cells[SeriesF+guideSuffix] = numDec(lw.guide)
			if lw.guide == nil {
				ch.PartialGuide = true
				row.Reasons = map[string]string{SeriesF + guideSuffix: ReasonNoGuide}
			}
		}
		points = append(points, p)
		ch.Table = append(ch.Table, row)
	}
	ch.Series = []ChartSeries{{ID: SeriesF, Points: points}}
	return ch
}

// eggWeightChart is the egg-weighted mean egg weight per week against the
// guide's egg_weight_g of the SAPT (a null guide point with "no_guide"
// where the guide has none: partialGuide). No band: §7.4b names none.
func eggWeightChart(c chartCtx, weeks []chartWeek) Chart {
	ch := weekFigureChart(c, weeks, ChartEggWeight, UnitG, func(a acc) *decimal.Decimal { return a.r.EggWeight() })
	if !c.guideLine() {
		return ch
	}
	ch.NoGuide = c.noGuideTag
	for i, w := range weeks {
		g := c.guide.eggWeightG(w.Sapt)
		ch.Series[0].Points[i].Guide = guideOf(g)
		ch.Table[i].Cells[SeriesF+guideSuffix] = numDec(g)
		if g == nil {
			ch.PartialGuide = true
			ch.Table[i].Reasons = map[string]string{SeriesF + guideSuffix: ReasonNoGuide}
		}
	}
	return ch
}

// eggWeightG is the guide's ♀ egg weight of week k, nil when it has none.
func (g guide) eggWeightG(k int) *decimal.Decimal {
	if c := g.weeks[k].F; c != nil {
		return c.EggWeightG
	}
	return nil
}

// weekFigureChart is an egg figure per week without a guide line: null for
// a week without an egg entry.
func weekFigureChart(c chartCtx, weeks []chartWeek, id, unit string, figure func(acc) *decimal.Decimal) Chart {
	points := make([]Point, 0, len(weeks))
	table := make([]ChartRow, 0, len(weeks))
	for _, w := range weeks {
		var v *decimal.Decimal
		if w.a.eggRows > 0 {
			v = figure(w.a)
		}
		points = append(points, Point{Sapt: w.Sapt, Value: numDec(v)})
		table = append(table, ChartRow{Sapt: w.Sapt, Farm: c.farm(w.From, w.To), Cells: Cells{SeriesF: numDec(v)}})
	}
	return Chart{ID: id, Axis: AxisSapt, Unit: unit, Series: []ChartSeries{{ID: SeriesF, Points: points}}, Table: table}
}

// stats are the Producție Stats of the period (Q9): eggs, lay, peak,
// eggWeight, incPct, catPct.
func (productieCharts) stats(c chartCtx) []ChartStat {
	a := c.total()
	eggs := EggsStat{ID: StatEggs, Total: a.r.Eggs}
	for _, d := range c.days {
		if d.EggRows > 0 {
			eggs.Days++
		}
	}
	inc := IncPctStat{ID: StatIncPct, Eggs: a.r.Hatching}
	cat := CatPctStat{ID: StatCatPct}
	if a.eggRows > 0 {
		inc.Pct = numDec(a.r.HatchingPct())
		pct := a.r.CatPct()
		cat.Cat1, cat.Cat2, cat.Cat3 = numDec(pct[0]), numDec(pct[1]), numDec(pct[2])
	}
	return []ChartStat{eggs, layStat(c, a), peakStat(c), eggWeightStat(c), inc, cat}
}

// layStat is the period's lay % against the guide (layFigures of the
// totals).
func layStat(c chartCtx, a acc) LayStat {
	st := LayStat{ID: StatLay}
	if c.variant == variantLegacy {
		st.Reason = ReasonNoFlockCount
		return st
	}
	lay, guide, gap := c.guide.layFigures(a, 0, rowTotals)
	st.Pct = numDec(lay)
	if !c.guideLine() {
		return st
	}
	diff := calc.DiffPts(lay, guide)
	st.Guide, st.DiffPts = numDec(guide), numDec(diff)
	if gap {
		st.Reason = ReasonNoGuide
	}
	if s, ok := calc.StatusOf(diff, c.tolLay); ok {
		st.Status = &s
	}
	return st
}

// peakStat is the period's week with the highest lay % (golden 23: SAPT 30,
// 168 122 ÷ 186 088 = 90,3 %).
func peakStat(c chartCtx) PeakStat {
	st := PeakStat{ID: StatPeak}
	if c.variant == variantLegacy {
		return st
	}
	var best *layWeek
	weeks := layWeeks(c, c.weeks())
	for i := range weeks {
		if weeks[i].lay != nil && (best == nil || weeks[i].lay.GreaterThan(*best.lay)) {
			best = &weeks[i]
		}
	}
	if best != nil {
		st.Sapt, st.Pct = intPtr(best.w.Sapt), numDec(best.lay)
	}
	return st
}

// eggWeightStat is the latest week of the period with an egg weight.
func eggWeightStat(c chartCtx) EggWeightStat {
	st := EggWeightStat{ID: StatEggWeight}
	for _, w := range c.weeks() {
		if g := w.a.r.EggWeight(); w.a.eggRows > 0 && g != nil {
			st.G, st.Sapt = numDec(g), intPtr(w.Sapt)
		}
	}
	return st
}
