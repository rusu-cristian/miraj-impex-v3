package periodtable

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// The Greutate charts and Stats (§7.4b, §5.10, Q8, Q9, proposed), one point
// per weighing day of the period (axis date), each a sex's figures over the
// scope's weighings of that day, bird-weighted (Σ value × birds at the end
// of the day ÷ Σ those birds, as the Greutate tab's rows):
//   - weight: ♀ · ♂ mean g against the guide's weight at the end of SAPT − 1
//     (D157), band ± tolerance.weight_pct;
//   - cv and uniformity: ♀ · ♂ %, without a guide line.
//
// A sex's series has a point on the days that sex was weighed; the table
// has one row per weighing day, a sex not weighed that day null with
// "no_weighing".

// greutateCharts is the Greutate chart tab.
type greutateCharts struct{}

func init() { registerChartTab(tabGreutate, greutateCharts{}) }

// weighDay is one weighing day of the scope with each sex's figures.
type weighDay struct {
	d    ScopeDay
	sapt int
	f, m weighing
}

// weighDays are the scope's days of the period with a weighing, oldest
// first.
func weighDays(c chartCtx) []weighDay {
	out := []weighDay{}
	for _, d := range c.days {
		if d.Weighings.F+d.Weighings.M == 0 {
			continue
		}
		out = append(out, weighDay{d: d, sapt: calc.SAPT(c.rp.Age, d.Date), f: weighFigures(d, dbq.SexF), m: weighFigures(d, dbq.SexM)})
	}
	return out
}

// of is the day's figures of sex.
func (w weighDay) of(sex dbq.Sex) weighing {
	if sex == dbq.SexF {
		return w.f
	}
	return w.m
}

// guideWeight is the guide's weight of sex at the end of SAPT − 1 (D157).
func (c chartCtx) guideWeight(sapt int, sex dbq.Sex) *decimal.Decimal {
	return c.guide.weeks.BodyWeightG(sapt-1, sex)
}

var bothSexes = []struct {
	sex dbq.Sex
	key string
}{{dbq.SexF, SeriesF}, {dbq.SexM, SeriesM}}

func (greutateCharts) charts(c chartCtx) []Chart {
	days := weighDays(c)
	return []Chart{
		weightChart(c, days),
		weighFigureChart(c, days, ChartCV, func(w weighing) *decimal.Decimal { return w.cv }),
		weighFigureChart(c, days, ChartUniformity, func(w weighing) *decimal.Decimal { return w.unif }),
	}
}

// weightChart is the mean weight per weighing day against the guide of SAPT
// − 1 (a null guide point and "F.guide": "no_guide" where the guide lacks
// that week: partialGuide).
func weightChart(c chartCtx, days []weighDay) Chart {
	ch := Chart{ID: ChartWeight, Axis: AxisDate, Unit: UnitG, Band: c.band(BandPct, c.tolWeight), NoGuide: c.noGuideTag}
	points := map[string][]Point{SeriesF: {}, SeriesM: {}}
	ch.Table = make([]ChartRow, 0, len(days))
	for _, w := range days {
		date := w.d.Date
		row := ChartRow{Date: &date, Farm: c.farm(date, date), Cells: Cells{}}
		rs := map[string]string{}
		for _, s := range bothSexes {
			fig := w.of(s.sex)
			row.Cells[s.key] = numDec(fig.mean)
			if fig.rows == 0 {
				rs[s.key] = ReasonNoWeighing
			}
			var guide *decimal.Decimal
			if c.guideLine() {
				guide = c.guideWeight(w.sapt, s.sex)
				row.Cells[s.key+guideSuffix] = numDec(guide)
				if guide == nil {
					rs[s.key+guideSuffix] = ReasonNoGuide
				}
			}
			if fig.rows == 0 || fig.mean == nil {
				continue
			}
			p := Point{Date: &date, Value: numDec(fig.mean)}
			if c.guideLine() {
				p.Guide = guideOf(guide)
				ch.PartialGuide = ch.PartialGuide || guide == nil
			}
			points[s.key] = append(points[s.key], p)
		}
		row.Reasons = nilIfEmpty(rs)
		ch.Table = append(ch.Table, row)
	}
	ch.Series = sexSeries(points[SeriesF], points[SeriesM])
	return ch
}

// weighFigureChart is a weighing figure without a guide (CV, uniformity) per
// weighing day: a sex's point where it has the figure.
func weighFigureChart(c chartCtx, days []weighDay, id string, figure func(weighing) *decimal.Decimal) Chart {
	points := map[string][]Point{SeriesF: {}, SeriesM: {}}
	table := make([]ChartRow, 0, len(days))
	for _, w := range days {
		date := w.d.Date
		row := ChartRow{Date: &date, Farm: c.farm(date, date), Cells: Cells{}}
		rs := map[string]string{}
		for _, s := range bothSexes {
			fig := w.of(s.sex)
			v := figure(fig)
			row.Cells[s.key] = numDec(v)
			if fig.rows == 0 {
				rs[s.key] = ReasonNoWeighing
			}
			if v != nil {
				points[s.key] = append(points[s.key], Point{Date: &date, Value: numDec(v)})
			}
		}
		row.Reasons = nilIfEmpty(rs)
		table = append(table, row)
	}
	return Chart{ID: id, Axis: AxisDate, Unit: UnitPct, Series: sexSeries(points[SeriesF], points[SeriesM]), Table: table}
}

// stats is "Cântăriri · ciclu" (Q9): the weighing days of the period and
// the latest one.
func (greutateCharts) stats(c chartCtx) []ChartStat {
	days := weighDays(c)
	st := WeighingsStat{ID: StatWeighings, Days: len(days)}
	if len(days) == 0 {
		st.Reason = ReasonNoWeighing
		return []ChartStat{st}
	}
	w := days[len(days)-1]
	l := &LatestWeighing{Date: w.d.Date, Sapt: w.sapt, F: numDec(w.f.mean), M: numDec(w.m.mean)}
	var cmp []calc.Comparison
	for _, s := range bothSexes {
		fig := w.of(s.sex)
		var guide, diff *decimal.Decimal
		if c.guideLine() {
			guide = c.guideWeight(w.sapt, s.sex)
			diff = calc.DeviationPct(fig.mean, guide)
			cmp = append(cmp, calc.Compared(calc.StatusOf(diff, c.tolWeight)))
		}
		if fig.mean != nil && guide == nil && c.view != viewSeries {
			l.Reason = ReasonNoGuide
		}
		if s.sex == dbq.SexF {
			l.GuideF, l.DiffPctF = numDec(guide), numDec(diff)
		} else {
			l.GuideM, l.DiffPctM = numDec(guide), numDec(diff)
		}
	}
	if s, ok := calc.Worst(cmp...); ok {
		l.Status = &s
	}
	st.Latest = l
	st.CV = httpx.SexPair[*num.Num]{F: numDec(w.f.cv), M: numDec(w.m.cv)}
	st.Unif = httpx.SexPair[*num.Num]{F: numDec(w.f.unif), M: numDec(w.m.unif)}
	sample := func(sample, birds int) (*int, *num.Num) {
		if sample == 0 && birds == 0 {
			return nil, nil
		}
		return intPtr(sample), numDec(calc.Pct(decimal.NewFromInt(int64(sample)), decimal.NewFromInt(int64(birds))))
	}
	st.Sample.F, st.SampleShare.F = sample(w.d.WeighSample.F, w.d.WeighSampleBirds.F)
	st.Sample.M, st.SampleShare.M = sample(w.d.WeighSample.M, w.d.WeighSampleBirds.M)
	return []ChartStat{st}
}
