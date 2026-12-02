package periodtable

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// The Păsări charts and Stats (§7.4b, Q8, Q9, proposed):
//   - alive: ♀ · ♂ at the end of each day (axis date); its screen-reader
//     table has one row per SAPT, at the week's end;
//   - deaths: mortality + culls per week (§5.5 deaths, axis sapt);
//   - cumMortality: the § 5.5 % at each week's end, ♀ with the guide's
//     mortality_cum_pct of that SAPT, ♂ without (axis sapt).
//
// A past cycle without a flock count (Seria 2025) has no count and no base:
// only the deaths chart, from the register (legacy mortality; a week with
// only emptying rows is null with "emptying").

// pasariCharts is the Păsări chart tab; culls are the period's culls by
// reason (forCharts).
type pasariCharts struct {
	culls []CullReason
}

func init() { registerChartTab(tabPasari, pasariCharts{}) }

// cullReasonsSQL is the culls of the leaf sections $4 per reason and sex, in
// each farm's days ($1 farms, $2 froms, $3 tos, aligned): live rows only (the
// row and its entry not deleted), as the leaf query counts culls (Σ −qty).
// Reasons come in the cull_reason order (boala, schiopatare, altul); a 0
// cull without a reason is left out.
const cullReasonsSQL = `-- name: PeriodTableCullReasons
select e.cull_reason::text as reason,
       coalesce(-sum(e.qty) filter (where e.sex = 'F'), 0)::integer as f,
       coalesce(-sum(e.qty) filter (where e.sex = 'M'), 0)::integer as m
from unnest($1::uuid[], $2::date[], $3::date[]) as w(farm_id, date_from, date_to)
join bird_event e on e.farm_id = w.farm_id and e.date between w.date_from and w.date_to
join entry n on n.id = e.entry_id and n.deleted_at is null
where e.deleted_at is null
  and e.type = 'cull'
  and e.cull_reason is not null
  and e.section_id = any($4::uuid[])
group by e.cull_reason
order by e.cull_reason`

// cullReasonRow is a row of cullReasonsSQL.
type cullReasonRow struct {
	Reason string `db:"reason"`
	F      int    `db:"f"`
	M      int    `db:"m"`
}

// forCharts reads the culls by reason (one statement); a past cycle without
// a flock count has no cull to read.
func (pasariCharts) forCharts(ctx context.Context, db dbq.DBTX, c chartCtx) (chartTab, error) {
	if c.variant == variantLegacy {
		return pasariCharts{culls: []CullReason{}}, nil
	}
	farms, froms, tos := make([]any, 0, len(c.windows)), make([]any, 0, len(c.windows)), make([]any, 0, len(c.windows))
	for _, w := range c.windows {
		farms, froms, tos = append(farms, w.FarmID), append(froms, w.From), append(tos, w.To)
	}
	rows, err := db.Query(ctx, cullReasonsSQL, farms, froms, tos, c.leafSections())
	if err != nil {
		return nil, fmt.Errorf("periodtable: cull reasons: %w", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByName[cullReasonRow])
	if err != nil {
		return nil, fmt.Errorf("periodtable: cull reasons: %w", err)
	}
	out := pasariCharts{culls: make([]CullReason, 0, len(got))}
	for _, r := range got {
		if r.F != 0 || r.M != 0 {
			out.culls = append(out.culls, CullReason(r))
		}
	}
	return out, nil
}

func (pasariCharts) charts(c chartCtx) []Chart {
	weeks := c.weeks()
	if c.variant == variantLegacy {
		return []Chart{deathsChart(c, weeks)}
	}
	return []Chart{aliveChart(c, weeks), deathsChart(c, weeks), cumMortalityChart(c, weeks)}
}

// aliveChart is ♀ · ♂ alive at the end of each day, with one table row per
// SAPT at the week's end (the S4 board's table).
func aliveChart(c chartCtx, weeks []chartWeek) Chart {
	f, m := make([]Point, 0, len(c.days)), make([]Point, 0, len(c.days))
	for _, d := range c.days {
		date := d.Date
		f = append(f, Point{Date: &date, Value: numInt(d.AliveEnd.F)})
		m = append(m, Point{Date: &date, Value: numInt(d.AliveEnd.M)})
	}
	table := make([]ChartRow, 0, len(weeks))
	for _, w := range weeks {
		cells := Cells{SeriesF: nil, SeriesM: nil}
		if w.a.days > 0 {
			cells[SeriesF], cells[SeriesM] = numInt(w.a.last.AliveEnd.F), numInt(w.a.last.AliveEnd.M)
		}
		table = append(table, ChartRow{Sapt: w.Sapt, Farm: c.farm(w.From, w.To), Cells: cells})
	}
	return Chart{ID: ChartAlive, Axis: AxisDate, Unit: UnitCount, Series: sexSeries(f, m), Table: table}
}

// deathsChart is mortality + culls per week (§5.5 deaths); on a past cycle
// without a flock count, the register's mortality (legacyCount).
func deathsChart(c chartCtx, weeks []chartWeek) Chart {
	f, m := make([]Point, 0, len(weeks)), make([]Point, 0, len(weeks))
	table := make([]ChartRow, 0, len(weeks))
	for _, w := range weeks {
		row := ChartRow{Sapt: w.Sapt, Farm: c.farm(w.From, w.To), Cells: Cells{}}
		var vf, vm *num.Num
		if c.variant == variantLegacy {
			var rf, rm string
			vf, rf = legacyCount(w.a.legacyDeaths.F, w.a.legacyRows.F, w.a.emptyingRows.F)
			vm, rm = legacyCount(w.a.legacyDeaths.M, w.a.legacyRows.M, w.a.emptyingRows.M)
			row.Reasons = reasons(map[string]string{SeriesF: rf, SeriesM: rm})
		} else {
			deaths := w.a.r.Deaths()
			vf, vm = numInt(deaths.F), numInt(deaths.M)
		}
		f = append(f, Point{Sapt: w.Sapt, Value: vf})
		m = append(m, Point{Sapt: w.Sapt, Value: vm})
		row.Cells[SeriesF], row.Cells[SeriesM] = vf, vm
		table = append(table, row)
	}
	return Chart{ID: ChartDeaths, Axis: AxisSapt, Unit: UnitCount, Series: sexSeries(f, m), Table: table}
}

// reasons drops the empty reasons of m, nil when none is left.
func reasons(m map[string]string) map[string]string {
	for k, v := range m {
		if v == "" {
			delete(m, k)
		}
	}
	return nilIfEmpty(m)
}

// cumMortalityChart is the §5.5 cumulative mortality % at each week's end
// (from the cycle's start, the series' on the series view), ♀ against the
// guide's mortality_cum_pct of that SAPT. A week the guide lacks has a null
// guide point and "F.guide": "no_guide" (partialGuide).
func cumMortalityChart(c chartCtx, weeks []chartWeek) Chart {
	ch := Chart{ID: ChartCumMortality, Axis: AxisSapt, Unit: UnitPct, NoGuide: c.noGuideTag}
	f, m := make([]Point, 0, len(weeks)), make([]Point, 0, len(weeks))
	table := make([]ChartRow, 0, len(weeks))
	for _, w := range weeks {
		var pf, pm *decimal.Decimal
		if w.a.days > 0 {
			pf = calc.CumMortalityPct(w.a.last.CumDeaths.F, w.a.last.Base.F)
			pm = calc.CumMortalityPct(w.a.last.CumDeaths.M, w.a.last.Base.M)
		}
		pointF := Point{Sapt: w.Sapt, Value: numDec(pf)}
		row := ChartRow{Sapt: w.Sapt, Farm: c.farm(w.From, w.To), Cells: Cells{SeriesF: numDec(pf), SeriesM: numDec(pm)}}
		if c.guideLine() {
			g := c.guide.mortalityCumPct(w.Sapt)
			pointF.Guide = guideOf(g)
			row.Cells[SeriesF+guideSuffix] = numDec(g)
			if g == nil {
				ch.PartialGuide = true
				row.Reasons = map[string]string{SeriesF + guideSuffix: ReasonNoGuide}
			}
		}
		f = append(f, pointF)
		m = append(m, Point{Sapt: w.Sapt, Value: numDec(pm)})
		table = append(table, row)
	}
	ch.Series, ch.Table = sexSeries(f, m), table
	return ch
}

// mortalityCumPct is the guide's ♀ cumulative mortality % of week k, nil
// when it has none (§5.5).
func (g guide) mortalityCumPct(k int) *decimal.Decimal {
	if c := g.weeks[k].F; c != nil {
		return c.MortalityCumPct
	}
	return nil
}

// stats are the Păsări Stats of the period (Q9): deaths, cumMortality (the
// §7.6 shape at the period's last day), culls by reason, sexing errors,
// sold, and the transfers across the scope's edge. A past cycle without a
// flock count has its deaths from the register and every bird-event figure
// null (no flock count, M3 Q10).
func (t pasariCharts) stats(c chartCtx) []ChartStat {
	a := c.total()
	if c.variant == variantLegacy {
		f, _ := legacyCount(a.legacyDeaths.F, a.legacyRows.F, a.emptyingRows.F)
		m, _ := legacyCount(a.legacyDeaths.M, a.legacyRows.M, a.emptyingRows.M)
		return []ChartStat{
			CountStat{ID: StatDeaths, F: numToInt(f), M: numToInt(m)},
			cumMortalityStat(c, a),
			CullsStat{ID: StatCulls, ByReason: t.culls},
			CountStat{ID: StatSexingErrors},
			CountStat{ID: StatSold},
			TransfersStat{ID: StatTransfers},
		}
	}
	deaths := a.r.Deaths()
	return []ChartStat{
		countStat(StatDeaths, deaths),
		cumMortalityStat(c, a),
		CullsStat{ID: StatCulls, F: intPtr(a.r.Culls.F), M: intPtr(a.r.Culls.M), ByReason: t.culls},
		countStat(StatSexingErrors, a.sum.Sexing),
		countStat(StatSold, a.r.Sold),
		TransfersStat{ID: StatTransfers, In: intPair(a.sum.TransferIn), Out: intPair(a.sum.TransferOut)},
	}
}

// cumMortalityStat is the §7.6 cumMortality at the period's last day a.last:
// % per sex from the base, the deaths since the cycle's (the series') start,
// the ♀ guide of that day's SAPT with its status. A missing guide figure is
// null with "no_guide" (a cycle without a guide too); the series view
// compares with no guide (Q7). Laying adds the guide note.
func cumMortalityStat(c chartCtx, a acc) CumMortalityStat {
	st := CumMortalityStat{ID: StatCumMortality}
	var pctF *decimal.Decimal
	if c.variant != variantLegacy && a.days > 0 {
		pctF = calc.CumMortalityPct(a.last.CumDeaths.F, a.last.Base.F)
		st.F, st.M = numDec(pctF), numDec(calc.CumMortalityPct(a.last.CumDeaths.M, a.last.Base.M))
		st.Deaths = intPair(a.last.CumDeaths)
	}
	if c.view == viewSeries {
		return st
	}
	guidePct := c.guide.mortalityCumPct(calc.SAPT(c.rp.Age, c.rp.To))
	st.GuideF = numDec(guidePct)
	if guidePct == nil {
		st.Reason = ReasonNoGuide
	}
	if s, ok := calc.CumMortalityStatus(pctF, guidePct); ok {
		st.Status = &s
	}
	if c.variant == variantLaying {
		st.Note = messages.CumMortalityGuideNote()
	}
	return st
}

func countStat(id string, p calc.PerSex[int]) CountStat {
	return CountStat{ID: id, F: intPtr(p.F), M: intPtr(p.M)}
}

func intPair(p calc.PerSex[int]) httpx.SexPair[*int] {
	return httpx.SexPair[*int]{F: intPtr(p.F), M: intPtr(p.M)}
}

func intPtr(i int) *int { return &i }

// numToInt is an integral count back as an int, nil for nil.
func numToInt(n *num.Num) *int {
	if n == nil {
		return nil
	}
	return intPtr(int(n.Decimal().IntPart()))
}
