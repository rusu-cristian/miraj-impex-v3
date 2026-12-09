package periodtable

import (
	"context"
	"slices"
	"strings"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Producție report table (S14, §7.4 view=report-production, D92, D176,
// plan M9-D8): per week the farm week row, its farm day rows (grain day) and
// the hall week rows (halls[], tree order, no hall days). The columns are
// the laying farm's găini · Ouat · Incubabile · Jos · Masă ou (Producție tab),
// Mortalitate ♀ ♂ and, for a page with sales, Vândute ♀ ♂ (Păsări tab) and
// Hrană ♀ g/pasăre · ghid (Hrană tab): every cell is written by those tabs'
// own cell writers.
//
// One SQL pass per page: the leaf query is read once and rolled up to the
// farm and to each hall (the same Rollup as detail=halls), so a hall row is
// the hall's week of that pass, not a second read.

const viewReportProduction = "report-production"

// productionTab lays a report row out with the Producție, Păsări and Hrană
// tabs' cell writers; the leaf set of the page's groups keeps what is shown.
type productionTab struct{}

func (productionTab) groups(tabCtx) []Group { return nil } // the page builds its own (productionGroups)

func (productionTab) notes(tabCtx) []string { return nil }

func (productionTab) cells(w *cellWriter, a acc, r rowCtx) {
	productieTab{}.cells(w, a, r)
	pasariTab{}.cells(w, a, r)
	hranaTab{}.cells(w, a, r)
	// The board's and golden 24's Mortalitate is the deaths of the Rezumat
	// (mortality + culls: 534 / 77, not 534 / 76): a cull counts as a death
	// here, as in Morți (§5.3). A legacy row has no culls.
	if r.variant != variantLegacy && a.mortalityRows > 0 {
		w.set(KeyMortalityF, numInt(a.r.Mortality.F+a.r.Culls.F))
		w.set(KeyMortalityM, numInt(a.r.Mortality.M+a.r.Culls.M))
	}
}

// productionGroups are the report's column groups (§7.4): găini and the egg
// groups of the Producție tab, Mortalitate, Vândute when sales is true, and
// Hrană ♀ (g/pasăre). A past cycle without a flock count (legacy) has no
// Găini, % ouat, ghid or Hrană (D92, D54).
func productionGroups(c tabCtx, sales bool) []Group {
	legacy := c.variant == variantLegacy
	groups := []Group{}
	for _, g := range (productieTab{}).groups(c) {
		if legacy && g.ID == GroupHens {
			continue
		}
		if legacy && g.ID == GroupLay {
			g.Leaves = slices.DeleteFunc(slices.Clone(g.Leaves), func(l Leaf) bool {
				return slices.Contains([]string{KeyLayPct, KeyLayGuide, KeyLayDiff, KeyLayState}, l.ID)
			})
		}
		groups = append(groups, g)
	}
	pc := c
	pc.chips = []string{ChipMortality}
	if sales {
		pc.chips = append(pc.chips, ChipSale)
	}
	for _, g := range (pasariTab{}).groups(pc) {
		if g.ID == GroupMortality || g.ID == GroupSale {
			groups = append(groups, g)
		}
	}
	if !legacy && feedShown(c) {
		for _, g := range (hranaTab{}).groups(c) {
			if g.ID != GroupFeedG {
				continue
			}
			g.Leaves = slices.DeleteFunc(slices.Clone(g.Leaves), func(l Leaf) bool {
				return l.ID != KeyFeedGF && l.ID != KeyFeedGGuideF
			})
			groups = append(groups, g)
		}
	}
	return groups
}

// buildReportProduction is Build for view=report-production. The page read is
// the cycle read, the leaf day query once, the guide weeks and the settings
// (the farm view's own reads); a growth cycle is ErrTabNotForCycle, as the
// Producție tab's.
//
// A hall is shown when it held birds in the cycle (heldBirds); in a week
// whose every day comes after it emptied, its row has no cells and reads
// "goală din 14.11.2026 · H7.1, H7.2" with reasons["*"] = "empty_since:…"
// (the M6 label, as the Consum table's).
func buildReportProduction(ctx context.Context, db dbq.DBTX, in Input) (TableResponse, error) {
	q := in.Query
	if q.FarmID == nil || q.Detail != "" || q.Types != nil || (q.Grain != "" && q.Grain != grainDay && q.Grain != grainWeek) {
		return TableResponse{}, ErrUnsupported
	}
	p, err := farmPage(ctx, db, in)
	if err != nil {
		return TableResponse{}, err
	}
	p.detail = detailHalls
	p.ctx.view, p.ctx.types = viewFarm, nil
	p.resp.Scope.View = viewReportProduction
	if p.empty {
		return empty(p.resp), nil
	}
	resp := p.resp
	page, err := calc.Paginate(p.rp, calc.PageRequest{Before: q.Before, Count: q.Count, Sapt: q.Sapt, FromSapt: q.FromSapt})
	if err != nil {
		return TableResponse{}, err
	}
	ld, err := ReadLeafDays(ctx, db, LeafQuery{Windows: p.windows(page.Loaded.From, page.Loaded.To), WithChips: true})
	if err != nil {
		return TableResponse{}, err
	}
	if len(ld.Chips) == 0 { // no record in the period
		return empty(resp), nil
	}
	c, noGuide, err := p.tabContext(ctx, db, ld, tabProductie, page.Loaded.SaptFrom, page.Loaded.SaptTo)
	if err != nil {
		return TableResponse{}, err
	}
	resp.NoGuide = noGuide
	resp.Chips = ld.Chips

	scopes, err := p.scopes(ctx, db, ld, c, page.Loaded.From)
	if err != nil {
		return TableResponse{}, err
	}
	sales := slices.ContainsFunc(scopes[0].days, func(d ScopeDay) bool { return d.Sold.F+d.Sold.M > 0 })
	resp.Groups = productionGroups(c, sales)
	leaves := leafSet(resp.Groups)
	var t productionTab
	farm := rowWriter{t: t, leaves: leaves, scopes: scopes[:1], age: p.rp.Age}
	halls := make([]rowWriter, 0, len(scopes)-1)
	hallCodes := make([][]string, 0, len(scopes)-1)
	for _, s := range scopes[1:] {
		s.suffix = ""
		halls = append(halls, rowWriter{t: t, leaves: leaves, scopes: []shownScope{s}, age: p.rp.Age})
		hallCodes = append(hallCodes, leafCodes(ld, s.scope))
	}

	for _, w := range page.Weeks {
		row := farm.week(w, q.Grain != grainWeek)
		for i, hw := range halls {
			s := hw.scopes[0].scope
			cells, status, reasons := hw.row(rowWeek, w.Sapt, w.From, w.To)
			h := WeekRow{
				Code: s.Code, Sapt: w.Sapt, From: w.From, To: w.To, DaysInRow: w.DaysInRow(), Partial: w.Partial(),
				Label: s.Code, Cells: cells, Status: status, Reasons: reasons,
			}
			if since, ok := strings.CutPrefix(reasons[ReasonAllCells], ReasonEmptySince); ok {
				if day, err := timex.ParseDay(since); err == nil {
					h.Label = messages.EmptyHallTile(day, hallCodes[i])
				}
			}
			row.Halls = append(row.Halls, h)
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
	cells, status, reasons := farm.totals(page.Loaded.From, page.Loaded.To)
	resp.Totals = &Totals{Label: page.TotalsLabel, Cells: cells, Status: status, Reasons: reasons}

	resp.Notes = []string{messages.NoteProductionLayout()}
	if c.variant == variantLegacy {
		notes, err := p.legacyNotes(ctx, db, scopes[1:])
		if err != nil {
			return TableResponse{}, err
		}
		resp.Notes = append(resp.Notes, notes...)
		return resp, nil
	}
	resp.Notes = append(productieTab{}.notes(c), resp.Notes...)
	if feedShown(c) {
		resp.Notes = append(resp.Notes, messages.NoteProductionFeed())
	}
	return resp, nil
}

// legacyNotes are the notes of a cycle without a flock count: where the
// register starts, that it has no flock, and the halls whose emptying days
// are not mortality (each hall's first emptying day of the loaded days).
func (p *pageSpec) legacyNotes(ctx context.Context, db dbq.DBTX, halls []shownScope) ([]string, error) {
	cycle, _, err := TableCycle(ctx, db, p.cycle)
	if err != nil {
		return nil, err
	}
	notes := []string{
		messages.NoteRegisterFrom(cycle.StartDate, calc.SAPT(cycle.Age, cycle.StartDate)),
		messages.NoteNoFlock(p.cycle.SeriesName),
	}
	var emptied []messages.EmptiedHall
	for _, h := range halls {
		for _, d := range h.days {
			if d.EmptyingRows.F+d.EmptyingRows.M > 0 {
				emptied = append(emptied, messages.EmptiedHall{Hall: h.scope.Code, Day: d.Date})
				break
			}
		}
	}
	if len(emptied) > 0 {
		notes = append(notes, messages.NoteEmptyingNotMortality(emptied))
	}
	return notes, nil
}

// leafCodes are the codes of the leaf sections of scope s (a hall's
// compartments, or the section itself), in tree order.
func leafCodes(ld LeafDays, s LeafScope) []string {
	var rows []LeafRow
	for _, r := range ld.Seeds {
		if s.leafIn(r) {
			rows = append(rows, r)
		}
	}
	slices.SortStableFunc(rows, func(a, b LeafRow) int { return a.TreeOrder - b.TreeOrder })
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Code
	}
	return out
}
