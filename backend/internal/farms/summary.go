package farms

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// BuildSummary builds GET /api/farms/{id}/summary (§7.6, §5.13, M2 D6) on db
// for the cycle in.CycleID (nil: the open one, else the latest) and the
// period in.Period (zero: the whole cycle). Everything is taken on the
// period's last day ("day": today for the open cycle by default), the stats
// that sum over time from the cycle start. The lamp "lipsa" is shown only
// when day is in.Today, from the missing.from_hour of in.Now. The period is
// resolved on periodtable.TableCycle, as the table resolves it: a past cycle
// without a flock count runs from its first register day (M2 Q7), and its
// alive and cumulative mortality figures are null (M2 D5, M3 Q10). The feed
// days left (§5.8) are the stock as of in.Today, shown only for the open
// cycle with a period that ends on in.Today (M3 D10). The latest records are
// the Jurnal's LatestRows newest rows of the cycle up to day (Latest, Q10).
//
// A farm without a cycle, or a period with no day in the cycle, gives a
// summary with no readout and empty lists. Alerts are the role's alert items
// for today and an open cycle, else [] (M8, Q5). It does not
// check the caller's access (the service does, M2 D4); the principal only
// decides the latest records' actions. ErrFarmNotFound and ErrCycleNotFound
// name a missing farm or cycle; a period that doesn't apply is calc's error
// (calc.ErrPeriod, calc.ErrIntervalFuture).
func BuildSummary(ctx context.Context, db dbq.DBTX, in Input) (SummaryResponse, error) {
	return buildSummary(ctx, db, in, nil)
}

// buildSummary is BuildSummary on the farm (sec nil) or on a section's
// scope (BuildSectionSummary).
func buildSummary(ctx context.Context, db dbq.DBTX, in Input, sec *section) (SummaryResponse, error) {
	res := SummaryResponse{Stats: []Stat{}, Tiles: []Tile{}, Alerts: []alerts.Item{}, Latest: []JournalRow{}}
	s, rp, ok, err := loadSummary(ctx, db, in, sec, true)
	if err != nil || !ok {
		return res, err
	}
	if s.laying {
		res.Readout = s.layReadout(periodtable.Series(rp, s.farmDays, s.guide))
	} else {
		res.Readout = s.growthReadout()
	}
	res.Stats = s.stats()
	res.Tiles = s.tiles()
	if res.Alerts, err = s.alertItems(ctx, db, in, sec); err != nil {
		return SummaryResponse{}, err
	}
	var sectionID *uuid.UUID
	if sec != nil {
		sectionID = &sec.id
	}
	if res.Latest, err = Latest(ctx, db, in.Principal, in.FarmID, sectionID, s.cycle.Cycle, s.day, in.Today); err != nil {
		return SummaryResponse{}, err
	}
	return res, nil
}

// BuildCycleStats is the stats of BuildSummary for the same input, without
// the readout, tiles, alerts or latest records: the series page's farm panels
// (M4 D7, Q3) take it with in.CycleID set and a zero period (the whole
// cycle). It reads the farm's days of the period's last day only (the readout
// series is not built). Its errors are BuildSummary's; a farm without a
// cycle, or a period with no day in the cycle, gives [].
func BuildCycleStats(ctx context.Context, db dbq.DBTX, in Input) ([]Stat, error) {
	s, _, ok, err := loadSummary(ctx, db, in, nil, false)
	if err != nil || !ok {
		return []Stat{}, err
	}
	return s.stats(), nil
}

// loadSummary reads what BuildSummary and BuildCycleStats show: the cycle
// and period of in, resolved as BuildSummary documents, on the farm (sec
// nil) or on sec's scope. ok is false for a farm without a cycle or a
// period with no day in the cycle. readout reads the scope's days of the
// whole period for the readout series; without it only the last day is
// read.
func loadSummary(ctx context.Context, db dbq.DBTX, in Input, sec *section, readout bool) (summary, calc.ResolvedPeriod, bool, error) {
	farm, err := dbq.New(db).FarmsGetFarm(ctx, in.FarmID)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary{}, calc.ResolvedPeriod{}, false, ErrFarmNotFound
	}
	if err != nil {
		return summary{}, calc.ResolvedPeriod{}, false, fmt.Errorf("farms: summary farm: %w", err)
	}
	cycles, err := calc.FarmCycles(ctx, db, in.FarmID)
	if err != nil {
		return summary{}, calc.ResolvedPeriod{}, false, err
	}
	cycle, err := pickCycle(cycles, in.CycleID)
	if err != nil || cycle == nil {
		return summary{}, calc.ResolvedPeriod{}, false, err
	}
	period := in.Period
	if period.Kind == "" {
		period.Kind = calc.PeriodCycle
	}
	// The period is resolved on the cycle as the table counts it, so a past
	// cycle without a flock count runs from its first register day (M2 Q7).
	tableCycle, legacy, err := periodtable.TableCycle(ctx, db, *cycle)
	if err != nil {
		return summary{}, calc.ResolvedPeriod{}, false, err
	}
	rp, err := calc.ResolvePeriod(tableCycle, period, in.Today)
	if err != nil {
		return summary{}, calc.ResolvedPeriod{}, false, err
	}
	if rp.Empty {
		return summary{}, rp, false, nil
	}

	laying := cycle.Type(farm.Type) == dbq.FarmTypeLaying
	s, err := readSummary(ctx, db, *cycle, rp, laying, readout, sec, in)
	if err != nil {
		return summary{}, rp, false, err
	}
	s.noFlockCount = legacy
	s.farm = FarmRef{ID: farm.ID, Name: farm.Name}
	return s, rp, true, nil
}

// summary is what the summary reads for one cycle and day.
type summary struct {
	cycle        calc.CycleInfo
	day          timex.Day
	sapt         int
	laying       bool
	farm         FarmRef
	noFlockCount bool // a past cycle without a flock count (Seria 2025, D52, D54)
	settings     calc.AppSettings
	guide        calc.GuideWeeks // nil for a cycle without a guide
	// scope is the section of a section summary, nil for the farm's: then
	// farmDays, farmDay, arrivals, deaths, sold, weighed are the scope's, and
	// hallDays, sections, week and stock are left empty (no tiles, no feed
	// days left, plan M6-D10).
	scope *section
	// farmDays are the scope's days of the readout series (the whole period,
	// or the last day only for BuildCycleStats); farmDay is the last.
	farmDays []periodtable.ScopeDay
	farmDay  periodtable.ScopeDay
	hallDays map[uuid.UUID]periodtable.ScopeDay // by egg unit
	arrivals calc.PerSex[int]
	deaths   calc.PerSex[int]
	sold     calc.PerSex[int]
	weighed  calc.LatestWeighings
	sections []calc.SectionDay
	week     map[uuid.UUID]calc.PerSex[int] // deaths per section in SAPT(day) ∩ cycle
	empty    map[uuid.UUID]calc.SectionEmpty
	missing  bool // today, after missing.from_hour: the §5.11 gaps show
	// stock is the farm's stock and days left as of today, nil unless the
	// cycle is the open one and day is today (M3 D10).
	stock *calc.StockDays
}

// readSummary reads what the summary shows on the period's last day, on the
// farm (sec nil) or on sec's scope. Each figure is read once: the guide
// weeks cover both the weighings (from the week before the cycle's first,
// §5.10) and the readout series, and the scope's last day is the last row
// of the series' day query. series reads the scope's days of the whole
// period (the readout series: weekly lay %, or the weighing days); without
// it only the last day is read.
func readSummary(ctx context.Context, db dbq.DBTX, c calc.CycleInfo, rp calc.ResolvedPeriod, laying, series bool, sec *section, in Input) (summary, error) {
	day := rp.To
	s := summary{cycle: c, day: day, sapt: calc.SAPT(c.Age, day), laying: laying, scope: sec}
	var err error
	if s.settings, err = calc.ReadAppSettings(ctx, db); err != nil {
		return s, err
	}
	if c.Guide != nil {
		// Weighings compare with SAPT − 1 (§5.10): one week before the cycle's
		// first. The series' weeks (rp.SaptFrom ≥ the cycle's first) fall inside.
		from := max(1, calc.SAPT(c.Age, c.StartDate)-1)
		if s.guide, err = calc.ReadGuideWeeks(ctx, db, c.Guide.ID, from, max(from, s.sapt)); err != nil {
			return s, err
		}
	}
	from := day
	if series {
		from = rp.From
	}
	if sec != nil {
		err = s.readScope(ctx, db, *sec, from)
	} else {
		err = s.readFarm(ctx, db, from)
	}
	if err != nil {
		return s, err
	}
	if n := len(s.farmDays); n > 0 {
		s.farmDay = s.farmDays[n-1]
	}
	if sec != nil {
		return s, nil
	}
	s.missing = day == in.Today && in.Now.In(timex.Chisinau).Hour() >= s.settings.MissingFromHour
	if c.EndDate == nil && day == in.Today {
		stock, err := calc.ReadStockDays(ctx, db, c.FarmID, in.Today, s.settings)
		if err != nil {
			return s, err
		}
		s.stock = &stock
	}
	return s, nil
}

// readFarm reads the farm's figures of the summary: its days from from to
// the summary's day, its egg units' last day, the §5.5 base, the removals
// and the latest weighings from the cycle start, the sections of the tiles
// and their deaths this week, and empty_since.
func (s *summary) readFarm(ctx context.Context, db dbq.DBTX, from timex.Day) error {
	c, day := s.cycle, s.day
	farmDays, err := periodtable.ReadDays(ctx, db, periodtable.DaysQuery{FarmID: c.FarmID, Scope: periodtable.ScopeFarm, From: from, To: day})
	if err != nil {
		return err
	}
	s.farmDays = farmDays.Rows
	hallDays, err := periodtable.ReadDays(ctx, db, periodtable.DaysQuery{FarmID: c.FarmID, Scope: periodtable.ScopeHall, From: day, To: day})
	if err != nil {
		return err
	}
	s.hallDays = make(map[uuid.UUID]periodtable.ScopeDay, len(hallDays.Rows))
	for _, r := range hallDays.Rows {
		s.hallDays[r.ScopeID] = r
	}
	if s.arrivals, err = calc.FarmBase(ctx, db, c.FarmID, c.StartDate, day); err != nil {
		return err
	}
	removals, err := calc.FarmRemovals(ctx, db, c.FarmID, c.StartDate, day)
	if err != nil {
		return err
	}
	s.deaths, s.sold = removals.Deaths, removals.Sold
	if s.weighed, err = calc.ReadLatestWeighings(ctx, db, c.FarmID, c.StartDate, day); err != nil {
		return err
	}
	if s.sections, err = calc.SectionsOnDay(ctx, db, c.FarmID, day); err != nil {
		return err
	}
	weekFrom := calc.WeekFirstDay(c.Age, s.sapt)
	if weekFrom.Before(c.StartDate) {
		weekFrom = c.StartDate
	}
	sectionRemovals, err := calc.SectionsRemovals(ctx, db, c.FarmID, weekFrom, day)
	if err != nil {
		return err
	}
	s.week = make(map[uuid.UUID]calc.PerSex[int], len(sectionRemovals))
	for _, r := range sectionRemovals {
		s.week[r.SectionID] = r.Deaths()
	}
	return s.readEmpty(ctx, db)
}

// readScope reads sec's figures of the summary (plan M6-D10): its days
// from from to the summary's day (one leaf query, rolled up to the scope; a
// compartment's eggs are its hall's, Q5), the scope's §5.5 base, removals
// and latest weighings from the cycle start, and empty_since.
func (s *summary) readScope(ctx context.Context, db dbq.DBTX, sec section, from timex.Day) error {
	c, day := s.cycle, s.day
	ld, err := periodtable.ReadLeafDays(ctx, db, periodtable.LeafQuery{
		Windows: []periodtable.FarmWindow{{FarmID: c.FarmID, From: from, To: day}},
	})
	if err != nil {
		return err
	}
	s.farmDays = periodtable.Rollup(ld, sec.leafScope())
	scope := sec.calcScope()
	if s.arrivals, err = calc.ScopeBase(ctx, db, scope, c.StartDate, day); err != nil {
		return err
	}
	removals, err := calc.ScopeRemovals(ctx, db, scope, c.StartDate, day)
	if err != nil {
		return err
	}
	s.deaths, s.sold = removals.Deaths, removals.Sold
	if s.weighed, err = calc.ReadScopeLatestWeighings(ctx, db, scope, c.StartDate, day); err != nil {
		return err
	}
	return s.readEmpty(ctx, db)
}

// readEmpty reads every section's empty_since at the end of the day.
func (s *summary) readEmpty(ctx context.Context, db dbq.DBTX) error {
	empties, err := calc.EmptySince(ctx, db, s.cycle.FarmID, s.day)
	if err != nil {
		return err
	}
	s.empty = make(map[uuid.UUID]calc.SectionEmpty, len(empties))
	for _, e := range empties {
		s.empty[e.SectionID] = e
	}
	return nil
}

// guideWeight is the body weight of the guide for sex at the end of the
// week before the weighing's (§5.10).
func (s summary) guideWeight(at timex.Day, sex dbq.Sex) *decimal.Decimal {
	return s.guide.BodyWeightG(calc.SAPT(s.cycle.Age, at)-1, sex)
}

// guideFeed is the guide's g/pasăre per sex for week k.
func (s summary) guideFeed(k int) calc.PerSex[*decimal.Decimal] {
	return calc.PerSex[*decimal.Decimal]{F: s.guide.FeedG(k, dbq.SexF), M: s.guide.FeedG(k, dbq.SexM)}
}

// layReadout is the latest week of the series with a lay % (§5.13), with the
// whole series; nil when no week has one. A compartment's is its hall's,
// named by hall (Q5, Q12).
func (s summary) layReadout(series []periodtable.SeriesPoint) *Readout {
	points := make([]ReadoutPoint, 0, len(series))
	var last *periodtable.SeriesPoint
	for i, p := range series {
		points = append(points, ReadoutPoint{Sapt: p.Sapt, Value: numPtr(p.Lay), Guide: numPtr(p.Guide)})
		if p.Lay != nil {
			last = &series[i]
		}
	}
	if last == nil {
		return nil
	}
	r := &Readout{Kind: ReadoutKindLay, Value: num.Of(*last.Lay), Guide: numPtr(last.Guide), Series: points, Hall: s.eggHall()}
	diff := calc.DiffPts(last.Lay, last.Guide)
	if diff == nil {
		r.Label = messages.ReadoutLayNoGuide(last.Sapt, *last.Lay, s.cycle.Guide != nil)
		return r
	}
	r.Label = messages.ReadoutLay(last.Sapt, *last.Lay, *last.Guide, *diff)
	r.Status = status(calc.StatusOf(diff, s.settings.ToleranceLayPts))
	return r
}

// growthReadout is the latest ♀ weighing day of the period vs the guide of
// SAPT − 1 (§5.13, §5.10, Q13), with the series: one point per weighing day
// of the period, the scope's bird-weighted ♀ weight (Σ weight × birds at the
// end of the day over the day's weighings, §5.10 farm rule) vs the guide.
// nil without a ♀ weighing (with birds) in the period.
func (s summary) growthReadout() *Readout {
	points := []ReadoutPoint{}
	var (
		lastSapt  int
		lastValue decimal.Decimal
		lastGuide *decimal.Decimal
	)
	for _, d := range s.farmDays {
		var w calc.Ratio
		w.Add(d.WeightGrams.F, decimal.NewFromInt(int64(d.WeighedBirds.F)))
		value := w.Value()
		if d.Weighings.F == 0 || value == nil {
			continue
		}
		date, sapt := d.Date, calc.SAPT(s.cycle.Age, d.Date)
		guide := s.guideWeight(date, dbq.SexF)
		points = append(points, ReadoutPoint{Sapt: sapt, Date: &date, Value: numPtr(value), Guide: numPtr(guide)})
		lastSapt, lastValue, lastGuide = sapt, *value, guide
	}
	if len(points) == 0 {
		return nil
	}
	r := &Readout{Kind: ReadoutKindWeight, Value: num.Of(lastValue), Guide: numPtr(lastGuide), Series: points}
	diff := calc.DeviationPct(&lastValue, lastGuide)
	if diff == nil {
		r.Label = messages.ReadoutGrowthNoGuide(lastSapt, lastValue, s.cycle.Guide != nil)
		return r
	}
	r.Label = messages.ReadoutGrowth(lastSapt, lastValue, *lastGuide, *diff)
	r.Status = status(calc.StatusOf(diff, s.settings.ToleranceWeightPct))
	return r
}

func (s summary) stats() []Stat {
	out := []Stat{s.aliveStat(), s.cumMortalityStat(), s.weightStat(), s.feedTodayStat()}
	if s.stock != nil {
		out = append(out, s.feedDaysLeftStat())
	}
	if s.laying {
		out = append(out, s.layTodayStat())
	}
	return out
}

func (s summary) aliveStat() AliveStat {
	st := AliveStat{ID: StatAlive, Arrivals: s.countPair(s.arrivals), Sold: s.countPair(s.sold)}
	if !s.noFlockCount {
		f, m := s.farmDay.AliveEnd.F, s.farmDay.AliveEnd.M
		st.F, st.M = &f, &m
	}
	return st
}

// countPair is a count per sex, null for both sexes on a cycle without a
// flock count: it has no bird event to count (M3 Q10).
func (s summary) countPair(p calc.PerSex[int]) httpx.SexPair[*int] {
	if s.noFlockCount {
		return httpx.SexPair[*int]{}
	}
	return httpx.SexPair[*int]{F: &p.F, M: &p.M}
}

func (s summary) cumMortalityStat() CumMortalityStat {
	var pct calc.PerSex[*decimal.Decimal]
	if !s.noFlockCount { // no flock count, no base (§5.5)
		pct.F, pct.M = calc.CumMortalityPct(s.deaths.F, s.arrivals.F), calc.CumMortalityPct(s.deaths.M, s.arrivals.M)
	}
	st := CumMortalityStat{ID: StatCumMortality, F: numPtr(pct.F), M: numPtr(pct.M), Deaths: s.countPair(s.deaths)}
	var guide *decimal.Decimal
	if c := s.guide[s.sapt].F; c != nil {
		guide = c.MortalityCumPct
	}
	st.GuideF = numPtr(guide)
	if guide == nil {
		st.Reason = ReasonNoGuide
	}
	st.Status = status(calc.CumMortalityStatus(pct.F, guide))
	if s.laying {
		st.Note = messages.CumMortalityGuideNote()
	}
	return st
}

func (s summary) weightStat() WeightStat {
	st := WeightStat{ID: StatWeight}
	f, m := s.weighed.Farm.F, s.weighed.Farm.M
	if f != nil {
		st.F = numPtr(&f.AvgWeightG)
	}
	if m != nil {
		st.M = numPtr(&m.AvgWeightG)
	}
	shown, sex := f, dbq.SexF
	if shown == nil {
		shown, sex = m, dbq.SexM
	}
	if shown == nil {
		st.Reason = ReasonNoWeighing
		return st
	}
	at, code := shown.Date, shown.Code
	st.At, st.Section = &at, &code
	guide := s.guideWeight(at, sex)
	st.Guide = numPtr(guide)
	if guide == nil {
		st.Reason = ReasonNoGuide
	}
	st.Status = status(calc.StatusOf(calc.DeviationPct(&shown.AvgWeightG, guide), s.settings.ToleranceWeightPct))
	return st
}

func (s summary) feedTodayStat() FeedTodayStat {
	var r calc.Rollup
	r.Add(s.farmDay.DayFigures)
	g := r.FeedGPerBird()
	guide := s.guideFeed(s.sapt)
	st := FeedTodayStat{
		ID: StatFeedToday, F: numPtr(g.F), M: numPtr(g.M), GuideF: numPtr(guide.F), GuideM: numPtr(guide.M),
		Note: s.emptyNote(),
	}
	if guide.F == nil || guide.M == nil {
		st.Reason = ReasonNoGuide
	}
	st.Status = status(calc.Worst(
		calc.Compared(calc.StatusOf(calc.DeviationPct(g.F, guide.F), s.settings.ToleranceFeedPct)),
		calc.Compared(calc.StatusOf(calc.DeviationPct(g.M, guide.M), s.settings.ToleranceFeedPct)),
	))
	return st
}

// feedDaysLeftStat is the stock rows of the farm as of today (§5.8): one
// item per feed type with a movement, in name order.
func (s summary) feedDaysLeftStat() FeedDaysLeftStat {
	st := FeedDaysLeftStat{ID: StatFeedDaysLeft, Items: make([]FeedDaysLeftItem, 0, len(s.stock.Items))}
	for _, it := range s.stock.Items {
		st.Items = append(st.Items, FeedDaysLeftItem{
			Type: it.Name, ForSex: it.ForSexText(), Days: numPtr(it.Left.Days), RunOut: it.Left.RunOut, Kg: num.Of(it.Kg),
			Lamp: it.Left.Lamp, Reason: it.Left.Reason.Text(s.settings),
		})
	}
	return st
}

func (s summary) layTodayStat() LayTodayStat {
	var r calc.Rollup
	r.Add(s.farmDay.DayFigures)
	st := LayTodayStat{ID: StatLayToday, Eggs: r.Eggs, Hall: s.eggHall()}
	var lay *decimal.Decimal
	if s.farmDay.EggRows > 0 {
		lay = r.LayPct()
	}
	guide := s.guide.LayPct(s.sapt)
	diff := calc.DiffPts(lay, guide)
	st.Value, st.Guide, st.DiffPts = numPtr(lay), numPtr(guide), numPtr(diff)
	if guide == nil {
		st.Reason = ReasonNoGuide
	}
	st.Status = status(calc.StatusOf(diff, s.settings.ToleranceLayPts))
	for _, h := range s.hallDays {
		if h.EggRows > 0 {
			st.Halls++
		}
	}
	if s.scope != nil && s.farmDay.EggRows > 0 { // a scope has one egg unit
		st.Halls = 1
	}
	return st
}

// eggHall is the hall named on a compartment's egg figures (Q12), "" for
// the farm and any other scope.
func (s summary) eggHall() string {
	if s.scope == nil {
		return ""
	}
	return s.scope.eggHall()
}

// emptyHalls are the halls (egg units) with no bird at the end of the day
// that were emptied during the cycle, in tree order, with their sections.
func (s summary) emptyHalls() []EmptyHallTile {
	var out []EmptyHallTile
	for _, h := range s.halls() {
		if e, ok := s.emptiedInCycle(h); ok {
			out = append(out, e)
		}
	}
	return out
}

// emptyNote is feedToday's note: the farm's halls emptied in the cycle, or
// the scope itself when it is empty and was emptied in the cycle.
func (s summary) emptyNote() string {
	if s.scope != nil {
		e, ok := s.empty[s.scope.id]
		if !ok {
			return ""
		}
		if since := emptiedSince(e, s.cycle.StartDate); since != nil {
			return messages.HallEmptySince(s.scope.code, *since)
		}
		return ""
	}
	var notes []string
	for _, e := range s.emptyHalls() {
		notes = append(notes, messages.HallEmptySince(e.Hall, e.EmptySince))
	}
	return strings.Join(notes, ", ")
}

// hall is one egg unit with its bird-holding sections, in tree order.
type hall struct {
	id       uuid.UUID
	code     string
	sections []calc.SectionDay
}

func (s summary) halls() []hall {
	var out []hall
	for _, sec := range s.sections {
		if n := len(out); n > 0 && out[n-1].id == sec.HallID {
			out[n-1].sections = append(out[n-1].sections, sec)
			continue
		}
		out = append(out, hall{id: sec.HallID, code: sec.HallCode, sections: []calc.SectionDay{sec}})
	}
	return out
}

// emptiedInCycle is the empty-hall line of h when it has no bird at the end
// of the day and was emptied on or after the cycle start (golden 38: H7
// "goală din 14.11.2026"); false otherwise.
func (s summary) emptiedInCycle(h hall) (EmptyHallTile, bool) {
	e, ok := s.empty[h.id]
	if !ok || e.AliveEnd != 0 || e.EmptySince == nil || e.EmptySince.Before(s.cycle.StartDate) {
		return EmptyHallTile{}, false
	}
	codes := make([]string, 0, len(h.sections))
	for _, sec := range h.sections {
		codes = append(codes, sec.Code)
	}
	return EmptyHallTile{Hall: h.code, EmptySince: *e.EmptySince, Label: messages.EmptyHallTile(*e.EmptySince, codes)}, true
}

// tiles are the section tiles (D41, M2 D6): per hall in tree order its
// sections that hold birds at the start or end of the day, or one empty-hall
// line. A hall without birds that wasn't emptied in this cycle is left out.
// A section summary has none.
func (s summary) tiles() []Tile {
	out := []Tile{}
	if s.scope != nil { // a section summary has no tiles (plan M6-D10)
		return out
	}
	feedGuide := s.guideFeed(s.sapt)
	layGuide := s.guide.LayPct(s.sapt)
	for _, h := range s.halls() {
		if e, ok := s.emptiedInCycle(h); ok {
			out = append(out, e)
			continue
		}
		var layHall, layDiff *decimal.Decimal
		if d, ok := s.hallDays[h.id]; ok && d.EggRows > 0 {
			var r calc.Rollup
			r.Add(d.DayFigures)
			layHall = r.LayPct()
			layDiff = calc.DiffPts(layHall, layGuide)
		}
		layBelow := layDiff != nil && layDiff.LessThan(s.settings.ToleranceLayPts.Neg())
		var growth []TileSection
		var laying []LayingTileSection
		for _, sec := range h.sections {
			if sec.AliveStart.F+sec.AliveStart.M+sec.AliveEnd.F+sec.AliveEnd.M == 0 {
				continue
			}
			t := s.tileSection(sec, feedGuide, layBelow)
			if s.laying {
				laying = append(laying, LayingTileSection{TileSection: t, LayHall: numPtr(layHall)})
			} else {
				growth = append(growth, t)
			}
		}
		switch {
		case len(laying) > 0:
			out = append(out, HallTile[LayingTileSection]{Hall: h.code, Sections: laying})
		case len(growth) > 0:
			out = append(out, HallTile[TileSection]{Hall: h.code, Sections: growth})
		}
	}
	return out
}

func (s summary) tileSection(sec calc.SectionDay, feedGuide calc.PerSex[*decimal.Decimal], layBelow bool) TileSection {
	t := TileSection{
		Code:       sec.Code,
		Alive:      sexPair(sec.AliveEnd),
		DeathsWeek: sexPair(s.week[sec.SectionID]),
		GToday:     httpx.SexPair[*num.Num]{F: numPtr(sec.G.F), M: numPtr(sec.G.M)},
		Lamps:      []string{},
	}
	if w := s.weighed.Sections[sec.SectionID].F; w != nil {
		guide := s.guideWeight(w.Date, dbq.SexF)
		t.Weight = &TileWeight{F: num.Of(w.AvgWeightG), At: w.Date, Guide: numPtr(guide)}
		if guide == nil {
			t.Weight.Reason = ReasonNoGuide
		}
	}
	if s.missing && sectionMissing(sec) {
		t.Lamps = append(t.Lamps, LampMissing)
	}
	if layBelow || feedOff(sec.G.F, feedGuide.F, s.settings.ToleranceFeedPct) ||
		feedOff(sec.G.M, feedGuide.M, s.settings.ToleranceFeedPct) {
		t.Lamps = append(t.Lamps, LampAbatere)
	}
	return t
}

// sectionMissing reports a §5.11 gap of the section on the day: a sex with
// birds at the start and the end of the day (the emptying day is not
// missing) without a mortality row (Zilnic) or without an allocation (Hrană).
func sectionMissing(sec calc.SectionDay) bool {
	gap := func(start, end int, mortality, fed bool) bool { return start > 0 && end > 0 && (!mortality || !fed) }
	return gap(sec.AliveStart.F, sec.AliveEnd.F, sec.MortalityEntered.F, sec.Fed.F) ||
		gap(sec.AliveStart.M, sec.AliveEnd.M, sec.MortalityEntered.M, sec.Fed.M)
}

// feedOff reports a typed g more than tolerance % off the guide (§5.7, D19).
func feedOff(g, guide *decimal.Decimal, tolerance decimal.Decimal) bool {
	st, ok := calc.StatusOf(calc.DeviationPct(g, guide), tolerance)
	return ok && st == calc.Abatere
}

func status(st calc.Status, ok bool) *calc.Status {
	if !ok {
		return nil
	}
	return &st
}

func numPtr(d *decimal.Decimal) *num.Num {
	if d == nil {
		return nil
	}
	n := num.Of(*d)
	return &n
}

func sexPair(p calc.PerSex[int]) httpx.SexPair[int] { return httpx.SexPair[int]{F: p.F, M: p.M} }

// alertItems is the summary's alerts (M8-D5): the farm's alert set of in.Today
// for the caller's role, on the farm's view or on the section's (Q6). It is
// [] unless the summary's day is today and the shown cycle is open (Q5).
func (s summary) alertItems(ctx context.Context, db dbq.DBTX, in Input, sec *section) ([]alerts.Item, error) {
	if s.cycle.EndDate != nil || s.day != in.Today {
		return []alerts.Item{}, nil
	}
	var view alerts.View = alerts.ViewFarm
	if sec != nil {
		v := alerts.ViewSection{HallID: sec.id, SectionIDs: []uuid.UUID{sec.id}}
		if sec.hall != nil {
			v.HallID = sec.hall.ID
		}
		if sec.kind == SectionKindHall {
			rows, err := dbq.New(db).SectionsCompartments(ctx, sec.id)
			if err != nil {
				return nil, fmt.Errorf("farms: summary compartments: %w", err)
			}
			v.SectionIDs = v.SectionIDs[:0]
			for _, r := range rows {
				v.SectionIDs = append(v.SectionIDs, r.ID)
			}
		}
		view = v
	}
	role := in.Principal.Role
	set, err := alerts.ForFarm(ctx, db, alerts.Input{
		Farm:     alerts.FarmRef{ID: s.farm.ID, Name: s.farm.Name},
		Today:    in.Today,
		Now:      in.Now,
		Settings: &s.settings,
		// Only the farm view shows the unpriced kind (Q6).
		WithUnpriced: role == auth.Owner && sec == nil,
	})
	if err != nil {
		return nil, err
	}
	return set.Items(role, view), nil
}
