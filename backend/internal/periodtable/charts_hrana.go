package periodtable

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Hrană charts and Stats (§7.4b, §5.7, §5.8, D46, D58, Q8, Q9, proposed):
//   - feedG: g/pasăre per SAPT ♀ · ♂ (kg ÷ fed bird-days, D38, as the Hrană
//     tab's week rows) against the guide's feed_g (weighted by fed
//     bird-days), band ± tolerance.feed_pct;
//   - feedKg: kg per day ♀ · ♂, two lines without a guide line; its caption
//     lamp (Chart.Status, D58) compares Σ kg with Σ guide g × birds at the
//     start of the fed days, per sex, the worse of the two;
//   - stock (farm view only): each feed type's stock at the end of every day
//     (calc.StockSeries), one series per type with its name and for_sex.
//
// Stats: consumption ("Consum · ciclu": kg, and Σ register g against Σ guide
// over the same fed days, D46), deliveries ("Livrări · ciclu", farm view
// only; lei for the owner and the manager only, D200), and, when the cycle
// is open and the period ends today, feedToday and (farm view) feedDaysLeft
// in the §7.6 shapes. The series view compares with no guide (Q7).

// Chart ids of the Hrană tab (Q8).
const (
	ChartFeedG  = "feedG"
	ChartFeedKg = "feedKg"
	ChartStock  = "stock"
)

// Stat ids of the Hrană tab (Q9); feedToday and feedDaysLeft are the §7.6
// ids.
const (
	StatConsumption  = "consumption"
	StatDeliveries   = "deliveries"
	StatFeedToday    = "feedToday"
	StatFeedDaysLeft = "feedDaysLeft"
)

func (ConsumptionStat) chartStat()  {}
func (DeliveriesStat) chartStat()   {}
func (FeedTodayStat) chartStat()    {}
func (FeedDaysLeftStat) chartStat() {}

// ConsumptionStat is "Consum · ciclu" (Q9, D46): the period's kg per sex
// (null without any allocation in the period), and like for like the Σ of
// the day register g (§5.7 M3 T7) over the sex's fed days (kg > 0 with
// birds at the start) against the Σ of the guide's feed_g of those same
// days, their deviation % and status (the worse sex against
// tolerance.feed_pct). Days counts the days with feed (Σ kg > 0, the
// days the kg covers: Telița 143, from the placement day). A fed day the
// guide lacks leaves that sex's guide null with Reason "no_guide"; the
// series view has no guide (Q7).
type ConsumptionStat struct {
	ID      string                  `json:"id"`
	Kg      httpx.SexPair[*num.Num] `json:"kg"`
	G       httpx.SexPair[*num.Num] `json:"g"`
	Guide   httpx.SexPair[*num.Num] `json:"guide"`
	DiffPct httpx.SexPair[*num.Num] `json:"diffPct"`
	Status  *calc.Status            `json:"status,omitzero"`
	Reason  string                  `json:"reason,omitzero"`
	Days    int                     `json:"days"`
}

// DeliveriesStat is "Livrări · ciclu" (Q9), the farm view only: the
// period's live deliveries per feed type (the types delivered, by name) and
// in all. Lei is the priced deliveries' Σ total_lei and Note the Hrană lei
// note when some are unpriced; both exist for the owner and the manager
// only (D200).
type DeliveriesStat struct {
	ID     string          `json:"id"`
	ByType []DeliveredType `json:"byType"`
	Kg     num.Num         `json:"kg"`
	Lei    *num.Num        `json:"lei,omitzero"`
	Note   string          `json:"note,omitzero"`
}

// DeliveredType is one feed type's deliveries of the period; Sex is its
// for_sex, absent for ambele sexe.
type DeliveredType struct {
	FeedTypeID uuid.UUID `json:"feedTypeId"`
	Type       string    `json:"type"`
	Sex        dbq.Sex   `json:"sex,omitzero"`
	Kg         num.Num   `json:"kg"`
}

// FeedTodayStat is the §7.6 "Hrană azi pe pasăre" on the period's last day
// (today): g per sex = kg ÷ birds at the start of the fed rows, the guide
// of its SAPT, the status (the worse sex against tolerance.feed_pct) and the
// note of the halls emptied in the cycle ("H7 goală din 14.11").
type FeedTodayStat struct {
	ID     string       `json:"id"`
	F      *num.Num     `json:"F"`
	M      *num.Num     `json:"M"`
	GuideF *num.Num     `json:"guideF"`
	GuideM *num.Num     `json:"guideM"`
	Status *calc.Status `json:"status,omitzero"`
	Reason string       `json:"reason,omitzero"`
	Note   string       `json:"note,omitzero"`
}

// FeedDaysLeftStat is the §7.6 feed days left: the farm's stock rows as of
// today (§5.8), in feed type name order.
type FeedDaysLeftStat struct {
	ID    string             `json:"id"`
	Items []FeedDaysLeftItem `json:"items"`
}

// FeedDaysLeftItem is one feed type's stock at the end of today, as §7.6.
type FeedDaysLeftItem struct {
	Type   string      `json:"type"`
	ForSex *string     `json:"forSex"`
	Days   *num.Num    `json:"days"`
	RunOut *timex.Day  `json:"runOut"`
	Kg     num.Num     `json:"kg"`
	Lamp   calc.Status `json:"lamp"`
	Reason string      `json:"reason,omitzero"`
}

// hranaCharts is the Hrană chart tab. The registered value has no reads;
// forCharts returns one with them.
type hranaCharts struct {
	feed *farmFeed // the farm view's deliveries and stock of the period; nil on the other views
	// today is true when the cycle is open and the period ends today: the
	// Stats then add feedToday (and feedDaysLeft on the farm view).
	today     bool
	emptyNote string          // feedToday's note
	stock     *calc.StockDays // the farm view's stock as of today
	settings  calc.AppSettings
}

func init() { registerChartTab(tabHrana, hranaCharts{}) }

// forCharts reads what the leaf query doesn't hold:
//   - the farm view: the period's deliveries and stock (readFarmFeed, one or
//     two statements);
//   - with today on the farm view: the settings, the stock days
//     (calc.ReadStockDays, three statements) and the sections' empty_since
//     (feedToday's note). The section view takes its note from its own days.
//
// The series view reads nothing.
func (hranaCharts) forCharts(ctx context.Context, db dbq.DBTX, c chartCtx) (chartTab, error) {
	out := hranaCharts{}
	if c.view == viewSeries {
		return out, nil
	}
	if c.view == viewFarm {
		loaded := calc.PageLoaded{SaptFrom: c.rp.SaptFrom, SaptTo: c.rp.SaptTo, Weeks: c.rp.WeeksTotal(), From: c.rp.From, To: c.rp.To}
		feed, err := readFarmFeed(ctx, db, c.farmID, c.rp, loaded)
		if err != nil {
			return nil, err
		}
		out.feed = &feed
	}
	cycle := c.page.cycle
	out.today = cycle.EndDate == nil && c.rp.To == timex.DayOf(c.page.resp.AsOf.Time)
	if !out.today {
		return out, nil
	}
	if c.view == viewSection {
		if n := len(c.days); n > 0 {
			if since := c.days[n-1].EmptySince; since != nil && !since.Before(cycle.StartDate) {
				out.emptyNote = messages.HallEmptySince(c.days[n-1].Code, *since)
			}
		}
		return out, nil
	}
	var err error
	if out.settings, err = calc.ReadAppSettings(ctx, db); err != nil {
		return nil, err
	}
	stock, err := calc.ReadStockDays(ctx, db, c.farmID, c.rp.To, out.settings)
	if err != nil {
		return nil, err
	}
	out.stock = &stock
	empties, err := calc.EmptySince(ctx, db, c.farmID, c.rp.To)
	if err != nil {
		return nil, err
	}
	out.emptyNote = emptiedHallsNote(c.leaves, empties, cycle.StartDate)
	return out, nil
}

// emptiedHallsNote is the farm's feedToday note (§7.6, as the summary's):
// its egg units (halls, sections without a parent) without a bird at the
// end of the day that were emptied on or after the cycle start, in tree
// order, "H7 goală din 14.11" joined with ", ".
func emptiedHallsNote(ld LeafDays, empties []calc.SectionEmpty, cycleStart timex.Day) string {
	units := map[uuid.UUID]bool{}
	for _, r := range ld.Leaves {
		units[r.UnitID] = true
	}
	var notes []string
	for _, e := range empties {
		if !units[e.SectionID] || e.AliveEnd != 0 || e.EmptySince == nil || e.EmptySince.Before(cycleStart) {
			continue
		}
		notes = append(notes, messages.HallEmptySince(e.Code, *e.EmptySince))
	}
	return strings.Join(notes, ", ")
}

func (h hranaCharts) charts(c chartCtx) []Chart {
	out := []Chart{feedGChart(c, c.weeks()), feedKgChart(c)}
	if h.feed != nil {
		out = append(out, stockChart(c, *h.feed))
	}
	return out
}

// sexFeed is one sex's figures of a scope day or row.
type sexFeed struct {
	sex dbq.Sex
	key string
}

var feedSexes = []sexFeed{{dbq.SexF, SeriesF}, {dbq.SexM, SeriesM}}

func pickD(p calc.PerSex[decimal.Decimal], sex dbq.Sex) decimal.Decimal {
	if sex == dbq.SexF {
		return p.F
	}
	return p.M
}

func pickI(p calc.PerSex[int], sex dbq.Sex) int {
	if sex == dbq.SexF {
		return p.F
	}
	return p.M
}

// feedGChart is g/pasăre per week (kg ÷ fed bird-days) against the guide,
// as the Hrană tab's week rows: a week without a fed bird-day of a sex has
// that sex's guide of its SAPT. A missing guide figure is a null guide
// point with "F.guide": "no_guide" (partialGuide); a week with birds and no
// ration has its values null with "missing".
func feedGChart(c chartCtx, weeks []chartWeek) Chart {
	ch := Chart{ID: ChartFeedG, Axis: AxisSapt, Unit: UnitG, Band: c.band(BandPct, c.tolFeed), NoGuide: c.noGuideTag}
	points := map[string][]Point{SeriesF: {}, SeriesM: {}}
	ch.Table = make([]ChartRow, 0, len(weeks))
	for _, w := range weeks {
		row := ChartRow{Sapt: w.Sapt, Farm: c.farm(w.From, w.To), Cells: Cells{}}
		rs := map[string]string{}
		for _, s := range feedSexes {
			actual, guide, _ := c.guide.feedGFigures(w.a, w.Sapt, rowWeek, s.sex)
			p := Point{Sapt: w.Sapt, Value: numDec(actual)}
			row.Cells[s.key] = numDec(actual)
			if actual == nil && w.a.feedRows == 0 && w.a.birdDays > 0 {
				rs[s.key] = ReasonMissing
			}
			if c.guideLine() {
				p.Guide = guideOf(guide)
				row.Cells[s.key+guideSuffix] = numDec(guide)
				if guide == nil {
					rs[s.key+guideSuffix] = ReasonNoGuide
					ch.PartialGuide = true
				}
			}
			points[s.key] = append(points[s.key], p)
		}
		row.Reasons = nilIfEmpty(rs)
		ch.Table = append(ch.Table, row)
	}
	ch.Series = sexSeries(points[SeriesF], points[SeriesM])
	return ch
}

// feedKgChart is the kg of each day per sex (null and "missing" on a day
// with birds and no ration), without a guide line; its Status is the
// caption lamp (D58): per sex Σ kg against Σ guide g × birds at the start
// over the fed days that have a guide figure, the worse of the two against
// tolerance.feed_pct. No guide (or the series view): no status.
func feedKgChart(c chartCtx) Chart {
	ch := Chart{ID: ChartFeedKg, Axis: AxisDate, Unit: UnitKg}
	points := map[string][]Point{SeriesF: {}, SeriesM: {}}
	ch.Table = make([]ChartRow, 0, len(c.days))
	var kg, guideKg calc.PerSex[decimal.Decimal]
	thousand := decimal.NewFromInt(1000)
	for _, d := range c.days {
		date := d.Date
		row := ChartRow{Date: &date, Farm: c.farm(date, date), Cells: Cells{}}
		rs := map[string]string{}
		sapt := calc.SAPT(c.rp.Age, date)
		for _, s := range feedSexes {
			var v *num.Num
			if d.FeedRows > 0 {
				v = numDecV(pickD(d.FeedKg, s.sex))
			} else if d.AliveStart.F+d.AliveStart.M > 0 {
				rs[s.key] = ReasonMissing
			}
			row.Cells[s.key] = v
			points[s.key] = append(points[s.key], Point{Date: &date, Value: v})
			fed := pickI(d.FedBirdDays, s.sex)
			if g := c.guide.weeks.FeedG(sapt, s.sex); c.guideLine() && fed > 0 && g != nil {
				gk := g.Mul(decimal.NewFromInt(int64(fed))).Div(thousand)
				if s.sex == dbq.SexF {
					kg.F, guideKg.F = kg.F.Add(d.FeedKg.F), guideKg.F.Add(gk)
				} else {
					kg.M, guideKg.M = kg.M.Add(d.FeedKg.M), guideKg.M.Add(gk)
				}
			}
		}
		row.Reasons = nilIfEmpty(rs)
		ch.Table = append(ch.Table, row)
	}
	ch.Series = sexSeries(points[SeriesF], points[SeriesM])
	if c.guideLine() {
		var cmp []calc.Comparison
		for _, x := range []struct{ kg, guide decimal.Decimal }{{kg.F, guideKg.F}, {kg.M, guideKg.M}} {
			if x.guide.IsPositive() {
				cmp = append(cmp, calc.Compared(calc.StatusOf(calc.DeviationPct(&x.kg, &x.guide), c.tolFeed)))
			}
		}
		if s, ok := calc.Worst(cmp...); ok {
			ch.Status = &s
		}
	}
	return ch
}

// stockChart is each feed type's stock at the end of every day of the
// period (the types with a movement up to its end, by name): one series per
// type, id = the type's id, label its name, sex its for_sex. The table has
// one row per day, cells keyed by the type's id.
func stockChart(c chartCtx, feed farmFeed) Chart {
	ch := Chart{ID: ChartStock, Axis: AxisDate, Unit: UnitKg, Series: make([]ChartSeries, 0, len(feed.stocked))}
	for _, t := range feed.stocked {
		s := ChartSeries{ID: t.id.String(), Label: t.name, Points: make([]Point, 0, len(c.days))}
		if t.forSex != nil {
			s.Sex = *t.forSex
		}
		ch.Series = append(ch.Series, s)
	}
	ch.Table = make([]ChartRow, 0, len(c.days))
	for _, d := range c.days {
		date := d.Date
		row := ChartRow{Date: &date, Cells: Cells{}}
		for i, t := range feed.stocked {
			var v *num.Num
			if kg, ok := feed.stockAt(t.id, date); ok {
				v = numDecV(kg)
			}
			row.Cells[t.id.String()] = v
			ch.Series[i].Points = append(ch.Series[i].Points, Point{Date: &date, Value: v})
		}
		ch.Table = append(ch.Table, row)
	}
	return ch
}

func (h hranaCharts) stats(c chartCtx) []ChartStat {
	out := []ChartStat{consumptionStat(c)}
	if h.feed != nil {
		out = append(out, h.deliveriesStat(c))
	}
	if !h.today {
		return out
	}
	out = append(out, h.feedTodayStat(c))
	if h.stock != nil {
		out = append(out, h.feedDaysLeftStat())
	}
	return out
}

// consumptionStat is "Consum · ciclu" over the period's days (D46, Q9).
func consumptionStat(c chartCtx) ConsumptionStat {
	st := ConsumptionStat{ID: StatConsumption}
	thousand := decimal.NewFromInt(1000)
	var (
		kg, g, guide calc.PerSex[decimal.Decimal]
		fed          calc.PerSex[int]
		gap          calc.PerSex[bool]
		feedRows     int
	)
	for _, d := range c.days {
		feedRows += d.FeedRows
		kg = addPD(kg, d.FeedKg)
		sapt := calc.SAPT(c.rp.Age, d.Date)
		if d.FeedKg.F.Add(d.FeedKg.M).IsPositive() {
			st.Days++
		}
		for _, s := range feedSexes {
			dayKg, birds := pickD(d.FeedKg, s.sex), pickD(d.RegisterBirds, s.sex)
			if !dayKg.IsPositive() || pickI(d.AliveStart, s.sex) <= 0 || !birds.IsPositive() {
				continue
			}
			dayG := thousand.Mul(dayKg).Div(birds)
			dayGuide := c.guide.weeks.FeedG(sapt, s.sex)
			if s.sex == dbq.SexF {
				g.F, fed.F = g.F.Add(dayG), fed.F+1
				if dayGuide == nil {
					gap.F = true
				} else {
					guide.F = guide.F.Add(*dayGuide)
				}
			} else {
				g.M, fed.M = g.M.Add(dayG), fed.M+1
				if dayGuide == nil {
					gap.M = true
				} else {
					guide.M = guide.M.Add(*dayGuide)
				}
			}
		}
	}
	if feedRows > 0 {
		st.Kg = httpx.SexPair[*num.Num]{F: numDecV(kg.F), M: numDecV(kg.M)}
	}
	var cmp []calc.Comparison
	for _, x := range []struct {
		fed      int
		gap      bool
		g, guide decimal.Decimal
		gOut     **num.Num
		guideOut **num.Num
		diffOut  **num.Num
	}{
		{fed.F, gap.F, g.F, guide.F, &st.G.F, &st.Guide.F, &st.DiffPct.F},
		{fed.M, gap.M, g.M, guide.M, &st.G.M, &st.Guide.M, &st.DiffPct.M},
	} {
		if x.fed == 0 {
			continue
		}
		*x.gOut = numDecV(x.g)
		if !c.guideLine() {
			continue
		}
		if x.gap {
			st.Reason = ReasonNoGuide
			continue
		}
		diff := calc.DeviationPct(&x.g, &x.guide)
		*x.guideOut, *x.diffOut = numDecV(x.guide), numDec(diff)
		cmp = append(cmp, calc.Compared(calc.StatusOf(diff, c.tolFeed)))
	}
	if s, ok := calc.Worst(cmp...); ok {
		st.Status = &s
	}
	return st
}

// deliveriesStat is "Livrări · ciclu": the period's deliveries per type and
// in all, with the lei and the lei note for the owner and the manager.
func (h hranaCharts) deliveriesStat(c chartCtx) DeliveriesStat {
	byType, all := h.feed.deliveriesIn(c.rp.From, c.rp.To)
	st := DeliveriesStat{ID: StatDeliveries, ByType: make([]DeliveredType, 0, len(h.feed.delivered)), Kg: num.Of(all.kg)}
	for _, t := range h.feed.delivered {
		d := DeliveredType{FeedTypeID: t.id, Type: t.name, Kg: num.Of(byType[t.id])}
		if t.forSex != nil {
			d.Sex = *t.forSex
		}
		st.ByType = append(st.ByType, d)
	}
	if !c.prices {
		return st
	}
	st.Lei = numDecV(all.lei)
	if count, kg, first := h.feed.unpricedSpan(c.rp.From, c.rp.To); count > 0 {
		st.Note = messages.NoteLeiUnpriced(count, kg, first)
	}
	return st
}

// feedTodayStat is §7.6's feedToday on the period's last day, as the
// summary computes it.
func (h hranaCharts) feedTodayStat(c chartCtx) FeedTodayStat {
	st := FeedTodayStat{ID: StatFeedToday, Note: h.emptyNote}
	n := len(c.days)
	if n == 0 {
		return st
	}
	d := c.days[n-1]
	var r calc.Rollup
	r.Add(d.DayFigures)
	g := r.FeedGPerBird()
	st.F, st.M = numDec(g.F), numDec(g.M)
	if !c.guideLine() {
		return st
	}
	sapt := calc.SAPT(c.rp.Age, d.Date)
	guideF, guideM := c.guide.weeks.FeedG(sapt, dbq.SexF), c.guide.weeks.FeedG(sapt, dbq.SexM)
	st.GuideF, st.GuideM = numDec(guideF), numDec(guideM)
	if guideF == nil || guideM == nil {
		st.Reason = ReasonNoGuide
	}
	if s, ok := calc.Worst(
		calc.Compared(calc.StatusOf(calc.DeviationPct(g.F, guideF), c.tolFeed)),
		calc.Compared(calc.StatusOf(calc.DeviationPct(g.M, guideM), c.tolFeed)),
	); ok {
		st.Status = &s
	}
	return st
}

// feedDaysLeftStat is §7.6's feedDaysLeft: one item per feed type of the
// farm's stock as of today.
func (h hranaCharts) feedDaysLeftStat() FeedDaysLeftStat {
	st := FeedDaysLeftStat{ID: StatFeedDaysLeft, Items: make([]FeedDaysLeftItem, 0, len(h.stock.Items))}
	for _, it := range h.stock.Items {
		st.Items = append(st.Items, FeedDaysLeftItem{
			Type: it.Name, ForSex: it.ForSexText(), Days: numDec(it.Left.Days), RunOut: it.Left.RunOut, Kg: num.Of(it.Kg),
			Lamp: it.Left.Lamp, Reason: it.Left.Reason.Text(h.settings),
		})
	}
	return st
}
