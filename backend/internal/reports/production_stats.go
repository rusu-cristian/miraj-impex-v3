package reports

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// cycleFigures is what the readout and the six stats are computed from: the
// farm's days of the whole cycle up to today (periodtable.ReadDays, farm
// scope), the lay series of them and the cycle's guide weeks. The stats follow
// the cycle, not the table's period (Q15).
type cycleFigures struct {
	cycle    calc.CycleInfo
	start    timex.Day // the cycle as the table counts it (a legacy cycle: its first register day)
	rp       calc.ResolvedPeriod
	days     []periodtable.ScopeDay
	series   []periodtable.SeriesPoint
	guide    calc.GuideWeeks
	settings calc.AppSettings
	legacy   bool // a past cycle without a flock count: no lay %, no mortality, no feed
}

func numPtr(d *decimal.Decimal) *num.Num {
	if d == nil {
		return nil
	}
	n := num.Of(*d)
	return &n
}

func intNum(n int) *num.Num {
	v := num.Of(decimal.NewFromInt(int64(n)))
	return &v
}

func statusPtr(st calc.Status, ok bool) *calc.Status {
	if !ok {
		return nil
	}
	return &st
}

// readout is the cycle's weekly lay vs the guide, as the farm page's
// (farms.Readout, kind lay): the label of the latest week with a lay %, the
// series one point per week. A cycle without a flock count has no lay %, so
// its readout is the eggs of each week (kind eggs, the label only the week).
// nil without a week to show.
func (f cycleFigures) readout() *farms.Readout {
	if f.legacy {
		return f.eggsReadout()
	}
	points := make([]farms.ReadoutPoint, 0, len(f.series))
	var last *periodtable.SeriesPoint
	for i, p := range f.series {
		points = append(points, farms.ReadoutPoint{Sapt: p.Sapt, Value: numPtr(p.Lay), Guide: numPtr(p.Guide)})
		if p.Lay != nil {
			last = &f.series[i]
		}
	}
	if last == nil {
		return nil
	}
	r := &farms.Readout{Kind: farms.ReadoutKindLay, Value: num.Of(*last.Lay), Guide: numPtr(last.Guide), Series: points}
	diff := calc.DiffPts(last.Lay, last.Guide)
	if diff == nil {
		r.Label = messages.ReadoutLayNoGuide(last.Sapt, *last.Lay, f.cycle.Guide != nil)
		return r
	}
	r.Label = messages.ReadoutLay(last.Sapt, *last.Lay, *last.Guide, *diff)
	r.Status = statusPtr(calc.StatusOf(diff, f.settings.ToleranceLayPts))
	return r
}

func (f cycleFigures) eggsReadout() *farms.Readout {
	points := []farms.ReadoutPoint{}
	last := -1
	for i, p := range f.series {
		if p.Rollup.Eggs == 0 {
			continue
		}
		points = append(points, farms.ReadoutPoint{Sapt: p.Sapt, Value: intNum(p.Rollup.Eggs)})
		last = i
	}
	if last < 0 {
		return nil
	}
	p := f.series[last]
	return &farms.Readout{
		Kind: ReadoutKindEggs, Label: fmtx.WeekLabel(p.Sapt), Value: *intNum(p.Rollup.Eggs), Series: points,
	}
}

// stats are the six figures in order (Q15). A cycle without a flock count
// has no lay, mortality or feed stat; a cycle with no egg has none at all.
func (f cycleFigures) stats() []ProductionStat {
	var total calc.Rollup
	first, firstWeighed := timex.Day{}, timex.Day{}
	hasFirst, hasWeighed, beforeWeighed := false, false, 0
	var hatchGuide calc.Weighted
	for _, d := range f.days {
		k := calc.SAPT(f.cycle.Age, d.Date)
		fig := d.DayFigures
		fig.GuideFeedG = calc.PerSex[*decimal.Decimal]{F: f.guide.FeedG(k, dbq.SexF), M: f.guide.FeedG(k, dbq.SexM)}
		total.Add(fig)
		if d.Eggs > 0 && !hasFirst {
			first, hasFirst = d.Date, true
		}
		if d.WeighedEggs > 0 && !hasWeighed {
			firstWeighed, hasWeighed = d.Date, true
		}
		if !hasWeighed {
			beforeWeighed += d.Eggs
		}
		hatchGuide.Add(hatchingOf(f.guide[k].F), d.Eggs)
	}
	out := []ProductionStat{}
	if !hasFirst {
		return out
	}

	out = append(out, ProductionStat{
		ID: StatEggsCycle, Label: messages.StatEggsCycleLabel(), Value: intNum(total.Eggs), Unit: statUnitEggs,
		Lines: []string{
			messages.StatEggsCycleSpan(first, f.rp.To),
			messages.StatEggsCycleFirst(first, calc.SAPT(f.cycle.Age, first)),
		},
	})
	if !f.legacy {
		if p := f.peak(); p != nil {
			out = append(out, *p)
		}
	}

	inc := ProductionStat{
		ID: StatIncubable, Label: messages.StatIncubableLabel(), Value: numPtr(total.HatchingPct()), Unit: statUnitPct,
		Lines: []string{messages.StatIncubableOf(total.Hatching, total.Eggs)},
	}
	if g := hatchGuide.Value(); g != nil {
		inc.Guide, inc.Diff = numPtr(g), numPtr(calc.DiffPts(total.HatchingPct(), g))
	} else {
		inc.Lines = append(inc.Lines, messages.StatNoGuideLine(f.cycle.Guide != nil))
	}
	out = append(out, inc)

	ew := ProductionStat{
		ID: StatEggWeight, Label: messages.StatEggWeightLabel(), Value: numPtr(total.EggWeight()), Unit: statUnitGrams,
		Lines: []string{},
	}
	if hasWeighed {
		ew.Lines = append(ew.Lines, messages.StatEggWeightLine(firstWeighed, beforeWeighed))
	}
	out = append(out, ew)

	if f.legacy {
		return out
	}
	if m := f.cumMortality(); m != nil {
		out = append(out, *m)
	}
	if fd := f.feed(total); fd != nil {
		out = append(out, *fd)
	}
	return out
}

// peak is "Vârf de ouat": the week with the highest lay % (full precision, the
// first on a tie) against its guide.
func (f cycleFigures) peak() *ProductionStat {
	var best *periodtable.SeriesPoint
	for i, p := range f.series {
		if p.Lay != nil && (best == nil || p.Lay.GreaterThan(*best.Lay)) {
			best = &f.series[i]
		}
	}
	if best == nil {
		return nil
	}
	s := ProductionStat{
		ID: StatPeakLay, Label: messages.StatPeakLayLabel(), Value: numPtr(best.Lay), Unit: statUnitPct,
		Guide: numPtr(best.Guide), Lines: []string{},
	}
	if diff := calc.DiffPts(best.Lay, best.Guide); diff != nil {
		s.Diff = numPtr(diff)
		s.Status = statusPtr(calc.StatusOf(diff, f.settings.ToleranceLayPts))
		s.Lines = append(s.Lines, messages.StatPeakLayGuide(*best.Guide, *diff))
	}
	s.Lines = append(s.Lines, messages.StatPeakLayWhere(best.Sapt, calc.WeekFirstDay(f.cycle.Age, best.Sapt), calc.WeekLastDay(f.cycle.Age, best.Sapt)))
	return &s
}

// cumMortality is §5.5 over the cycle: (mortality + culls) ÷ the birds that
// entered, per sex, ♀ against the guide of the last week.
func (f cycleFigures) cumMortality() *ProductionStat {
	if len(f.days) == 0 {
		return nil
	}
	last := f.days[len(f.days)-1]
	pf, pm := calc.CumMortalityPct(last.CumDeaths.F, last.Base.F), calc.CumMortalityPct(last.CumDeaths.M, last.Base.M)
	if pf == nil {
		return nil
	}
	s := ProductionStat{
		ID: StatCumMortality, Label: messages.StatCumMortalityLabel(), Value: numPtr(pf), ValueM: numPtr(pm), Unit: statUnitPct,
		Lines: []string{},
	}
	if g := f.guide[calc.SAPT(f.cycle.Age, f.rp.To)].F; g != nil && g.MortalityCumPct != nil {
		st, ok := calc.CumMortalityStatus(pf, g.MortalityCumPct)
		s.Guide, s.Status = numPtr(g.MortalityCumPct), statusPtr(st, ok)
		s.Lines = append(s.Lines, messages.StatCumMortalityGuide(*g.MortalityCumPct, ok && st == calc.Abatere))
	}
	s.Lines = append(s.Lines, messages.StatCumMortalityFrom(f.start, -last.CumDeaths.F, -last.CumDeaths.M))
	return &s
}

// feed is "Hrană ♀ în ciclu": 1000 × kg ÷ fed bird-days, against the
// bird-day weighted guide.
func (f cycleFigures) feed(total calc.Rollup) *ProductionStat {
	g := total.FeedGPerBird().F
	if g == nil {
		return nil
	}
	s := ProductionStat{
		ID: StatFeedCycle, Label: messages.StatFeedLabel(), Value: numPtr(g), Unit: statUnitGrams, Lines: []string{},
	}
	if guide := total.GuideFeedG().F; guide != nil {
		diff := calc.DeviationPct(g, guide)
		st, ok := calc.StatusOf(diff, f.settings.ToleranceFeedPct)
		s.Guide, s.Diff, s.Status = numPtr(guide), numPtr(diff), statusPtr(st, ok)
		if diff != nil {
			s.Lines = append(s.Lines, messages.StatFeedGuide(*guide, *diff, ok && st == calc.Abatere))
		}
	}
	s.Lines = append(s.Lines, messages.StatFeedBasis())
	return &s
}

func hatchingOf(c *calc.GuideCells) *decimal.Decimal {
	if c == nil {
		return nil
	}
	return c.HatchingPct
}
