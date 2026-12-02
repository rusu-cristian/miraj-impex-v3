package periodtable

import (
	"context"
	"slices"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
)

// leafStatTabs are the tab Stats that the leaf query alone gives (no tab
// read: chartReader), by id, with their tab: what the series page panels
// show (Q15, ARC-4).
var leafStatTabs = map[string]string{
	StatDeaths:      tabPasari,
	StatConsumption: tabHrana,
	StatEggs:        tabProductie,
	StatIncPct:      tabProductie,
	StatEggWeight:   tabProductie,
	StatWeighings:   tabGreutate,
}

// BuildLeafStats returns the tab Stats ids of in.Query's view over its whole
// period, in ids order, each equal to the one BuildCharts gives in its tab's
// Stats. Unlike one BuildCharts per tab it reads the leaf query, the guide
// and the thresholds once for every tab, skips the tabs' own reads and draws
// no chart (the series page panels, Q15, ARC-4): its reads are the view's,
// the leaf day query, the guide and the thresholds when the cycle has a
// guide, and calc.EmptySince for a section emptied before the period.
// in.Query's tab, detail, types, grain and paging are ignored.
//
// ids are among deaths, consumption, eggs, incPct, eggWeight and weighings
// (the Stats that need no read of their tab); another id is ErrUnsupported.
// An empty period gives no Stat. The other errors are BuildCharts' (a
// Producție Stat on a growth cycle is ErrTabNotForCycle).
func BuildLeafStats(ctx context.Context, db dbq.DBTX, in Input, ids []string) ([]ChartStat, error) {
	tabs := []string{}
	for _, id := range ids {
		name, ok := leafStatTabs[id]
		if !ok {
			return nil, ErrUnsupported
		}
		if !slices.Contains(tabs, name) {
			tabs = append(tabs, name)
		}
	}
	out := []ChartStat{}
	if len(tabs) == 0 {
		return out, nil
	}
	in.Query.Tab, in.Query.Detail = tabs[0], ""
	if _, err := tabOf(in.Query); err != nil {
		return nil, err
	}
	p, err := resolvePage(ctx, db, in)
	if err != nil {
		return nil, err
	}
	if p.empty {
		return out, nil
	}
	windows := p.windows(p.rp.From, p.rp.To)
	ld, err := ReadLeafDays(ctx, db, LeafQuery{Windows: windows})
	if err != nil {
		return nil, err
	}
	// The guide and the variant are the same for every tab: one tabContext,
	// then the laying-tab rule for the others.
	c, noGuide, err := p.tabContext(ctx, db, ld, tabs[0], p.rp.SaptFrom, p.rp.SaptTo)
	if err != nil {
		return nil, err
	}
	for _, name := range tabs[1:] {
		if slices.Contains(layingTabs, name) && c.variant == variantGrowth {
			return nil, ErrTabNotForCycle
		}
	}
	scopes, err := p.scopes(ctx, db, ld, c, p.rp.From)
	if err != nil {
		return nil, err
	}
	cc := chartCtx{
		tabCtx: c, noGuideTag: noGuide, rp: p.rp, farmID: p.farmID, scope: scopes[0].scope,
		windows: windows, leaves: ld, days: scopes[0].days, page: &p,
	}
	byTab := map[string][]ChartStat{}
	for _, name := range tabs {
		// The registered tab value, without its chartReader reads: the
		// Stats of leafStatTabs don't use them.
		byTab[name] = chartTabs[name].stats(cc)
	}
	for _, id := range ids {
		if st, ok := leafStatByID(byTab[leafStatTabs[id]], id); ok {
			out = append(out, st)
		}
	}
	return out, nil
}

// leafStatByID is the Stat with id in stats.
func leafStatByID(stats []ChartStat, id string) (ChartStat, bool) {
	for _, st := range stats {
		if leafStatID(st) == id {
			return st, true
		}
	}
	return nil, false
}

// leafStatID is the id of a Stat of leafStatTabs' tabs ("" for another type).
func leafStatID(st ChartStat) string {
	switch st := st.(type) {
	case CountStat:
		return st.ID
	case ConsumptionStat:
		return st.ID
	case EggsStat:
		return st.ID
	case IncPctStat:
		return st.ID
	case EggWeightStat:
		return st.ID
	case WeighingsStat:
		return st.ID
	}
	return ""
}
