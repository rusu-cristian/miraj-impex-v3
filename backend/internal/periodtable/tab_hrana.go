package periodtable

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// The Hrană tab (§7.4, S4 Hrană board; plan M6 T5, Q3, Q16, Q18):
//   - gPasare "Hrană · g/pasăre": per sex efectiv · ghid. A day's g is the
//     register's (1000 × Σ kg ÷ Σ the birds the kg was rationed for, the
//     Consum day rule, §5.7 M3 T7); a week's and the totals' is kg ÷ fed
//     bird-days (D38, D165). The guide is weighted by fed bird-days and the
//     status compares the deviation with tolerance.feed_pct.
//   - hranaKg "Hrană · kg": ♀ · ♂, null and "missing" when the row had birds
//     and no ration.
//   - on the farm scope only (not on a detail group, a section or a series):
//     livrari "Livrări kg", one leaf per feed type delivered in the period
//     (Σ kg of the row, 0 without one); lei "Lei", the priced deliveries'
//     Σ total_lei, null and "unpriced" when every delivery of the row is
//     unpriced, 0 without a delivery, owner and manager only (D200: for the
//     viewer the leaf doesn't exist); stoc "Stoc kg", one leaf per feed type
//     with a movement up to the period's end, its stock at the end of the
//     row's last day (calc.StockSeries).
//
// Every group rides with the hrana chip. The farm figures are read once per
// page (forPage, hranasql.go).

// Hrană group ids (the g/pasăre and kg groups are GroupFeedG and GroupFeedKg).
const (
	GroupDeliveries = "livrari"
	GroupLei        = "lei"
	GroupStock      = "stoc"
)

// Hrană cell keys: a Livrări or Stoc key is the prefix + the feed type id.
const (
	KeyDeliveryKgPrefix = "delivery.kg."
	KeyDeliveryLei      = "delivery.lei"
	KeyStockKgPrefix    = "stock.kg."
)

// ReasonUnpriced: a row whose every delivery is unpriced has no lei ("fără
// preț", M6 Q3, proposed).
const ReasonUnpriced = "unpriced"

// hranaTab is the Hrană tab. The registered value has no page; forPage
// returns one bound to the page's farm figures and notes.
type hranaTab struct {
	feed      *farmFeed // the farm view's deliveries and stock; nil on the other views
	pageNotes []string  // the page's lei and D163 notes
}

func init() { registerTab(tabHrana, hranaTab{}) }

// forPage reads the farm view's deliveries and stock (two statements; none
// when the hrana groups are not shown) and works out the page's notes. The
// D163 note may need tolerance.feed_pct, which Build reads only with a guide:
// without one it is read here, and only when a loaded row needs it.
func (h hranaTab) forPage(ctx context.Context, db dbq.DBTX, pg tabPage) (tab, error) {
	c := pg.c
	out := hranaTab{pageNotes: []string{}}
	if !feedShown(c) {
		return out, nil
	}
	if c.view == viewFarm {
		feed, err := readFarmFeed(ctx, db, pg.farmID, pg.period, pg.loaded)
		if err != nil {
			return nil, err
		}
		out.feed = &feed
		if count, kg, first := feed.unpricedSpan(pg.loaded.From, pg.loaded.To); c.prices && count > 0 {
			out.pageNotes = append(out.pageNotes, messages.NoteLeiUnpriced(count, kg, first))
		}
	}
	if c.view == viewFarm || c.view == viewSection {
		rows, recorded := recordedKgRows(pg.leaves, pg.scope)
		if recorded {
			tol := c.tolFeed
			if c.guide.weeks == nil {
				settings, err := calc.ReadAppSettings(ctx, db)
				if err != nil {
					return nil, err
				}
				tol = settings.ToleranceFeedPct
			}
			out.pageNotes = append(out.pageNotes, newConsum(rows, consumRules{tolFeed: tol, age: pg.period.Age}).recordedKgNotes()...)
		}
	}
	return out, nil
}

// feedShown reports whether the hrana groups are shown: the period has a
// ration (D45) and the query's types, when given, name hrana.
func feedShown(c tabCtx) bool {
	return slices.Contains(c.chips, ChipFeed) && (c.types == nil || slices.Contains(c.types, ChipFeed))
}

// farmScope reports whether c is the farm view's own group set, the only
// one with Livrări, lei and Stoc (D7: detail groups hold g/pasăre and kg).
func (h hranaTab) farmScope(c tabCtx) bool {
	return h.feed != nil && c.view == viewFarm && !c.detail
}

func (h hranaTab) groups(c tabCtx) []Group {
	if !feedShown(c) {
		return []Group{}
	}
	g := []Leaf{
		{ID: KeyFeedGF, Label: messages.SexLeaf("F", messages.LeafActual()), Kind: KindRate},
		{ID: KeyFeedGGuideF, Label: messages.SexLeaf("F", messages.LeafGuide()), Kind: KindGuide},
		{ID: KeyFeedGM, Label: messages.SexLeaf("M", messages.LeafActual()), Kind: KindRate},
		{ID: KeyFeedGGuideM, Label: messages.SexLeaf("M", messages.LeafGuide()), Kind: KindGuide},
	}
	if c.noGuide {
		g = slices.DeleteFunc(g, func(l Leaf) bool { return l.Kind == KindGuide })
	}
	groups := []Group{
		{ID: GroupFeedG, Record: ChipFeed, Label: messages.GroupConsumG(), Scope: scopeFarm, Leaves: g},
		{ID: GroupFeedKg, Record: ChipFeed, Label: messages.GroupConsumKg(), Scope: scopeFarm, Leaves: sexed("feed.kg", KindCount)},
	}
	if !h.farmScope(c) {
		return groups
	}
	if len(h.feed.delivered) > 0 {
		groups = append(groups, Group{ID: GroupDeliveries, Record: ChipFeed, Label: messages.GroupDeliveriesKg(), Scope: scopeFarm,
			Leaves: typeLeaves(KeyDeliveryKgPrefix, h.feed.delivered, KindCount)})
		if c.prices {
			groups = append(groups, Group{ID: GroupLei, Record: ChipFeed, Label: messages.GroupLei(), Scope: scopeFarm,
				Leaves: []Leaf{{ID: KeyDeliveryLei, Kind: KindCount}}})
		}
	}
	if len(h.feed.stocked) > 0 {
		groups = append(groups, Group{ID: GroupStock, Record: ChipFeed, Label: messages.GroupStockKg(), Scope: scopeFarm,
			Leaves: typeLeaves(KeyStockKgPrefix, h.feed.stocked, KindLevel)})
	}
	return groups
}

// typeLeaves are one leaf per feed type: id prefix + type id, label the
// type's name, sex its for_sex (none for ambele sexe).
func typeLeaves(prefix string, types []feedTypeCol, kind string) []Leaf {
	out := make([]Leaf, 0, len(types))
	for _, t := range types {
		l := Leaf{ID: prefix + t.id.String(), Label: t.name, Kind: kind}
		if t.forSex != nil {
			l.Sex = *t.forSex
		}
		out = append(out, l)
	}
	return out
}

func (h hranaTab) notes(tabCtx) []string {
	return append([]string{messages.NoteHranaG()}, h.pageNotes...)
}

func (h hranaTab) cells(w *cellWriter, a acc, r rowCtx) {
	thousand := decimal.NewFromInt(1000)
	for _, s := range []struct {
		sex           dbq.Sex
		g, guided     string
		kg            decimal.Decimal
		registerBirds decimal.Decimal
		kgKey         string
	}{
		{dbq.SexF, KeyFeedGF, KeyFeedGGuideF, a.r.FeedKg.F, a.sum.RegisterBirds.F, KeyFeedKgF},
		{dbq.SexM, KeyFeedGM, KeyFeedGGuideM, a.r.FeedKg.M, a.sum.RegisterBirds.M, KeyFeedKgM},
	} {
		actual, guideG, gap := r.guide.feedGFigures(a, r.sapt, r.kind, s.sex)
		if r.kind == rowDay {
			actual = calc.Ratio{Num: s.kg, Den: s.registerBirds}.Times(thousand)
		}
		w.set(s.g, numDec(actual))
		if actual == nil && a.feedRows == 0 && a.birdDays > 0 {
			w.reason(s.g, ReasonMissing)
		}
		if r.guide.weeks != nil {
			w.set(s.guided, numDec(guideG))
			if gap {
				w.reason(s.guided, ReasonNoGuide)
			}
			w.compare(s.g, calc.DeviationPct(actual, guideG), r.tolFeed)
		}
		if a.feedRows > 0 {
			w.set(s.kgKey, numDecV(s.kg))
		} else {
			w.set(s.kgKey, nil)
			if a.birdDays > 0 {
				w.reason(s.kgKey, ReasonMissing)
			}
		}
	}
	if !h.farmScope(r.tabCtx) {
		return
	}
	byType, all := h.feed.deliveriesIn(r.from, r.to)
	for _, t := range h.feed.delivered {
		w.set(KeyDeliveryKgPrefix+t.id.String(), numDecV(byType[t.id]))
	}
	if r.prices {
		if all.unpriced > 0 && all.unpricedKg.Equal(all.kg) { // every delivery of the row is unpriced
			w.set(KeyDeliveryLei, nil)
			w.reason(KeyDeliveryLei, ReasonUnpriced)
		} else {
			w.set(KeyDeliveryLei, numDecV(all.lei))
		}
	}
	for _, t := range h.feed.stocked {
		if kg, ok := h.feed.stockAt(t.id, r.to); ok {
			w.set(KeyStockKgPrefix+t.id.String(), numDecV(kg))
		}
	}
}

// recordedKgRows turns scope s's leaf rows into Consum rows (feedsql.go) so
// that the D163 note (consum.recordedKgNotes) reads them as Consum does,
// without the Consum day query: by day, then tree order, ♀ before ♂. A fed
// row (kg > 0) whose register birds (1000 × kg ÷ g) differ from its birds at
// the start is a migrated row with kg and g: it gets g = 1000 × kg ÷ register
// birds and kg_recorded = kg; recorded reports whether there is one. Moved is
// Consum's: the row had birds placed, sold, transferred, re-sexed or adjusted
// that day. Consum also notes an unfed (0 kg) migrated row of a day without
// moves, which this can't see; the register has none (a 0 kg row is a
// sell-out day).
func recordedKgRows(ld LeafDays, s LeafScope) (rows []feedRow, recorded bool) {
	unitCode := map[uuid.UUID]string{}
	for _, u := range ld.Units {
		unitCode[u.UnitID] = u.Code
	}
	leaves := make([]LeafRow, 0, len(ld.Leaves))
	for _, r := range ld.Leaves {
		if s.leafIn(r) {
			leaves = append(leaves, r)
		}
	}
	slices.SortStableFunc(leaves, func(a, b LeafRow) int {
		if c := a.Date.DaysSince(b.Date); c != 0 {
			return c
		}
		return a.TreeOrder - b.TreeOrder
	})
	thousand := decimal.NewFromInt(1000)
	for _, r := range leaves {
		for _, x := range []struct {
			sex                                            dbq.Sex
			start, end, placed, sold, sexing, tin, tout, d int
			kg, register                                   decimal.Decimal
			fed                                            int
		}{
			{dbq.SexF, r.AliveStart.F, r.AliveEnd.F, r.Placed.F, r.Sold.F, r.Sexing.F, r.TransferIn.F, r.TransferOut.F,
				r.Mortality.F + r.Culls.F, r.FeedKg.F, r.RegisterBirds.F, r.FedBirds.F},
			{dbq.SexM, r.AliveStart.M, r.AliveEnd.M, r.Placed.M, r.Sold.M, r.Sexing.M, r.TransferIn.M, r.TransferOut.M,
				r.Mortality.M + r.Culls.M, r.FeedKg.M, r.RegisterBirds.M, r.FedBirds.M},
		} {
			moved := x.placed != 0 || x.sold != 0 || x.sexing != 0 || x.tin != 0 || x.tout != 0 ||
				x.end-x.start != x.placed-x.d-x.sold+x.sexing+x.tin-x.tout // an adjustment
			row := feedRow{
				SectionID: r.SectionID, Code: r.Code, HallID: r.UnitID, HallCode: unitCode[r.UnitID], Date: r.Date,
				Sex: x.sex, BirdsStart: x.start, AliveEnd: x.end, Moved: moved, Allocated: x.fed > 0, Kg: x.kg,
			}
			if fed := decimal.NewFromInt(int64(x.fed)); x.fed > 0 && x.register.IsPositive() && !x.register.Equal(fed) {
				row.G = decimal.NewNullDecimal(thousand.Mul(x.kg).Div(x.register))
				row.KgRecorded = decimal.NewNullDecimal(x.kg)
				recorded = true
			}
			rows = append(rows, row)
		}
	}
	return rows, recorded
}
