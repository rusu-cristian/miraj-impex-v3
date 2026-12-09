package entries

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

func wrapToday(what string, err error) error { return fmt.Errorf("entries: today %s: %w", what, err) }

// todayBuilder holds what BuildToday reads once for all the caller's entries:
// the child rows by entry, the settings, and per farm (and per farm × date)
// the figures the rows compare with. Every read is lazy and cached, so a
// caller with one farm and one date pays for what its rows need.
type todayBuilder struct {
	p        auth.Principal
	db       dbq.DBTX
	q        *dbq.Queries
	today    timex.Day
	settings calc.AppSettings

	manyFarms bool
	byKey     map[todayKey]*TodayGroup

	birds    map[uuid.UUID][]dbq.TodayBirdRowsRow
	eggs     map[uuid.UUID][]dbq.TodayEggRowsRow
	feed     map[uuid.UUID][]dbq.TodayFeedRowsRow
	delivery map[uuid.UUID][]dbq.TodayDeliveryRowsRow
	weighing map[uuid.UUID][]dbq.TodayWeighingRowsRow

	alive map[uuid.UUID]farmAlive // per farm, at the end of today
	days  map[farmDay]*todayDay   // per farm × date
	slots map[farmDay]map[slotKey]dbq.EntriesFeedDaySlotsRow
	stock map[uuid.UUID][]calc.Stock
}

type farmDay struct {
	farm uuid.UUID
	day  timex.Day
}

// farmAlive is a farm's birds at the end of today: per section and in total.
type farmAlive struct {
	sections map[uuid.UUID]calc.PerSex[int]
	total    calc.PerSex[int]
}

// todayDay is a farm's context on a day: the cycle's guide at its SAPT and
// the lay % of the farm and of each egg unit (hall).
type todayDay struct {
	head    weighingHead
	guide   calc.GuideWeeks // the guide's row of head.SAPT, nil without a guide
	farmLay *decimal.Decimal
	unitLay map[uuid.UUID]*decimal.Decimal
}

func newTodayBuilder(ctx context.Context, db dbq.DBTX, p auth.Principal, today timex.Day, heads []dbq.TodayEntriesRow) (*todayBuilder, error) {
	b := &todayBuilder{
		p: p, db: db, q: dbq.New(db), today: today, byKey: map[todayKey]*TodayGroup{},
		alive: map[uuid.UUID]farmAlive{}, days: map[farmDay]*todayDay{}, slots: map[farmDay]map[slotKey]dbq.EntriesFeedDaySlotsRow{},
		stock: map[uuid.UUID][]calc.Stock{},
	}
	n, err := b.q.TodayFarmCount(ctx, dbq.TodayFarmCountParams{AllFarms: p.Role == auth.Owner, FarmIds: nonNilIDs(p.FarmIDs)})
	if err != nil {
		return nil, wrapToday("farm count", err)
	}
	b.manyFarms = n > 1

	var birdIDs, eggIDs, feedIDs, deliveryIDs, weighingIDs []uuid.UUID
	for _, e := range heads {
		switch e.Kind {
		case dbq.EntryKindDaily:
			birdIDs, eggIDs = append(birdIDs, e.ID), append(eggIDs, e.ID)
		case dbq.EntryKindSale, dbq.EntryKindTransfer:
			birdIDs = append(birdIDs, e.ID)
		case dbq.EntryKindFeedDaily:
			feedIDs = append(feedIDs, e.ID)
		case dbq.EntryKindDelivery:
			deliveryIDs = append(deliveryIDs, e.ID)
		case dbq.EntryKindWeighing:
			weighingIDs = append(weighingIDs, e.ID)
		}
	}
	b.birds, b.eggs, b.feed = map[uuid.UUID][]dbq.TodayBirdRowsRow{}, map[uuid.UUID][]dbq.TodayEggRowsRow{}, map[uuid.UUID][]dbq.TodayFeedRowsRow{}
	b.delivery, b.weighing = map[uuid.UUID][]dbq.TodayDeliveryRowsRow{}, map[uuid.UUID][]dbq.TodayWeighingRowsRow{}
	if len(birdIDs) > 0 {
		rows, err := b.q.TodayBirdRows(ctx, birdIDs)
		if err != nil {
			return nil, wrapToday("bird rows", err)
		}
		for _, r := range rows {
			b.birds[r.EntryID] = append(b.birds[r.EntryID], r)
		}
	}
	if len(eggIDs) > 0 {
		rows, err := b.q.TodayEggRows(ctx, eggIDs)
		if err != nil {
			return nil, wrapToday("egg rows", err)
		}
		for _, r := range rows {
			b.eggs[r.EntryID] = append(b.eggs[r.EntryID], r)
		}
	}
	if len(feedIDs) > 0 {
		rows, err := b.q.TodayFeedRows(ctx, feedIDs)
		if err != nil {
			return nil, wrapToday("feed rows", err)
		}
		for _, r := range rows {
			b.feed[r.EntryID] = append(b.feed[r.EntryID], r)
		}
	}
	if len(deliveryIDs) > 0 {
		rows, err := b.q.TodayDeliveryRows(ctx, deliveryIDs)
		if err != nil {
			return nil, wrapToday("delivery rows", err)
		}
		for _, r := range rows {
			b.delivery[r.EntryID] = append(b.delivery[r.EntryID], r)
		}
	}
	if len(weighingIDs) > 0 {
		rows, err := b.q.TodayWeighingRows(ctx, weighingIDs)
		if err != nil {
			return nil, wrapToday("weighing rows", err)
		}
		for _, r := range rows {
			b.weighing[r.EntryID] = append(b.weighing[r.EntryID], r)
		}
	}
	if b.settings, err = calc.ReadAppSettings(ctx, db); err != nil {
		return nil, err
	}
	return b, nil
}

// entry builds the saves of one entry into the groups.
func (b *todayBuilder) entry(ctx context.Context, e dbq.TodayEntriesRow) error {
	can, err := b.canChange(ctx, e)
	if err != nil {
		return err
	}
	c := todayCtx{b: b, e: e, can: can}
	switch e.Kind {
	case dbq.EntryKindDaily:
		if err := b.mortality(ctx, c); err != nil {
			return err
		}
		return b.eggRows(ctx, c)
	case dbq.EntryKindFeedDaily:
		return b.feedSave(ctx, c)
	case dbq.EntryKindWeighing:
		return b.weighingSave(ctx, c)
	case dbq.EntryKindTransfer:
		b.transferSave(c)
	case dbq.EntryKindSale:
		return b.saleSave(ctx, c)
	case dbq.EntryKindDelivery:
		return b.deliverySave(ctx, c)
	}
	return nil // a placement or a migration entry has no group
}

// canChange is the entry's Editable action for the caller today (M9-D6); an
// entry the routes do not serve (a transfer of several section pairs) has none.
func (b *todayBuilder) canChange(ctx context.Context, e dbq.TodayEntriesRow) (bool, error) {
	farms := []uuid.UUID{e.FarmID}
	if e.PeerFarmID != nil {
		farms = append(farms, *e.PeerFarmID)
	}
	a := Actions(b.p, EntryMeta{FarmIDs: farms, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt, SeriesClosed: e.ClosedSeries != ""}, b.today)
	if !a.Editable || e.Kind != dbq.EntryKindTransfer {
		return a.Editable, nil
	}
	return EntryServable(ctx, b.db, e.ID, e.Kind)
}

// todayCtx is the entry being built.
type todayCtx struct {
	b   *todayBuilder
	e   dbq.TodayEntriesRow
	can bool
}

// row is a row of the entry with the shared fields filled.
func (c todayCtx) row(label string) TodayRow {
	r := TodayRow{EntryID: c.e.ID, Label: label, CanEdit: c.can, CanDelete: c.can, Until: messages.TodayUntil()}
	if c.e.UpdatedAt != nil {
		at := timex.At(*c.e.UpdatedAt)
		r.ModifiedAt = &at
	}
	return r
}

// meta sets a row's meta line, with the date prefix of a row dated before
// today (a manager filling a past day, Q7).
func (c todayCtx) meta(r *TodayRow, s string) {
	if c.e.Date.Before(c.b.today) {
		s = messages.TodayDatePrefix(c.e.Date) + s
	}
	r.Meta = &s
}

// prefixOnly sets the date prefix as a row's meta when it has no other.
func (c todayCtx) datePrefixOnly(r *TodayRow) {
	if c.e.Date.Before(c.b.today) {
		s := messages.TodayDatePrefix(c.e.Date)
		r.Meta = &s
	}
}

func (c todayCtx) save(head string, rows []TodayRow) TodaySave {
	return TodaySave{EntryID: c.e.ID, Kind: string(c.e.Kind), Head: head, Rows: rows}
}

var lampAbatere = string(calc.Abatere)

func lamp(off bool) *string {
	if off {
		return &lampAbatere
	}
	return nil
}

// aliveEnd is the farm's birds at the end of today, read once per farm.
func (b *todayBuilder) aliveEnd(ctx context.Context, farm uuid.UUID) (farmAlive, error) {
	if a, ok := b.alive[farm]; ok {
		return a, nil
	}
	secs, err := calc.SectionsAliveEnd(ctx, b.db, farm, b.today)
	if err != nil {
		return farmAlive{}, err
	}
	a := farmAlive{sections: make(map[uuid.UUID]calc.PerSex[int], len(secs))}
	for _, s := range secs {
		a.sections[s.SectionID] = s.AliveEnd
		a.total.F += s.AliveEnd.F
		a.total.M += s.AliveEnd.M
	}
	b.alive[farm] = a
	return a, nil
}

// day is the farm's context on date: the cycle, its guide at the SAPT and the
// lay % of the farm and of each hall that day.
func (b *todayBuilder) day(ctx context.Context, farm uuid.UUID, date timex.Day, withLay bool) (*todayDay, error) {
	k := farmDay{farm, date}
	d, ok := b.days[k]
	if !ok {
		head, found, err := loadWeighingHead(ctx, b.db, farm, date)
		if err != nil {
			return nil, err
		}
		d = &todayDay{head: head}
		if found && head.Age != nil && head.GuideID != nil && head.SAPT >= 1 {
			if d.guide, err = calc.ReadGuideWeeks(ctx, b.db, *head.GuideID, head.SAPT, head.SAPT); err != nil {
				return nil, err
			}
		}
		b.days[k] = d
	}
	if withLay && d.unitLay == nil {
		d.unitLay = map[uuid.UUID]*decimal.Decimal{}
		halls, err := periodtable.ReadDays(ctx, b.db, periodtable.DaysQuery{FarmID: farm, Scope: periodtable.ScopeHall, From: date, To: date})
		if err != nil {
			return nil, err
		}
		for _, r := range halls.Rows {
			var roll calc.Rollup
			roll.Add(r.DayFigures)
			d.unitLay[r.ScopeID] = roll.LayPct()
		}
		whole, err := periodtable.ReadDays(ctx, b.db, periodtable.DaysQuery{FarmID: farm, Scope: periodtable.ScopeFarm, From: date, To: date})
		if err != nil {
			return nil, err
		}
		for _, r := range whole.Rows {
			var roll calc.Rollup
			roll.Add(r.DayFigures)
			d.farmLay = roll.LayPct()
		}
	}
	return d, nil
}

// guideLay is the lay guide of the day's SAPT, nil without one.
func (d *todayDay) guideLay() *decimal.Decimal {
	if d.guide == nil {
		return nil
	}
	return d.guide.LayPct(d.head.SAPT)
}

// mortality is the Mortalitate save of a Zilnic entry: one row per section
// with a mortality, cull or sexing row, in tree order, the caller's deaths
// (mortality + culls, signed) as ♀ and ♂.
func (b *todayBuilder) mortality(ctx context.Context, c todayCtx) error {
	type sec struct {
		id   uuid.UUID
		code string
		f, m int
	}
	var secs []sec
	for _, r := range b.birds[c.e.ID] {
		i := slices.IndexFunc(secs, func(s sec) bool { return s.id == r.SectionID })
		if i < 0 {
			secs = append(secs, sec{id: r.SectionID, code: r.Code})
			i = len(secs) - 1
		}
		if r.Type != dbq.BirdEventTypeMortality && r.Type != dbq.BirdEventTypeCull {
			continue
		}
		if r.Sex == dbq.SexF {
			secs[i].f += int(r.Qty)
		} else {
			secs[i].m += int(r.Qty)
		}
	}
	if len(secs) == 0 {
		return nil
	}
	alive, err := b.aliveEnd(ctx, c.e.FarmID)
	if err != nil {
		return err
	}
	rows := make([]TodayRow, 0, len(secs))
	var f, m int
	for _, s := range secs {
		f, m = f+s.f, m+s.m
		r := c.row(messages.TodayRowMortality(s.code, s.f, s.m))
		id := s.id
		r.SectionID = &id
		if a, ok := alive.sections[s.id]; ok {
			c.meta(&r, messages.TodayAlive(&a.F, &a.M))
		} else {
			c.datePrefixOnly(&r)
		}
		rows = append(rows, r)
	}
	b.add(TodayMortality, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadDaily(c.e.CreatedAt, f, m), rows))
	return nil
}

// eggRows is the Ouă save of a Zilnic entry: one row per hall, with the
// incubabile, the hall's lay % that day and its guide.
func (b *todayBuilder) eggRows(ctx context.Context, c todayCtx) error {
	eggs := b.eggs[c.e.ID]
	if len(eggs) == 0 {
		return nil
	}
	d, err := b.day(ctx, c.e.FarmID, c.e.Date, true)
	if err != nil {
		return err
	}
	guide := d.guideLay()
	rows := make([]TodayRow, 0, len(eggs))
	total := 0
	for _, g := range eggs {
		n := 0
		if g.TotalEggs != nil {
			n = int(*g.TotalEggs)
		}
		inc := 0
		if g.HatchingEggs != nil {
			inc = int(*g.HatchingEggs)
		}
		total += n
		lay := d.unitLay[g.SectionID]
		diff := calc.DiffPts(lay, guide)
		st, compared := calc.StatusOf(diff, b.settings.ToleranceLayPts)
		off := compared && st == calc.Abatere
		r := c.row(messages.TodayRowEggs(g.Code, n))
		id := g.SectionID
		r.SectionID = &id
		c.meta(&r, messages.TodayEggsMeta(inc, lay, guide, diff, off))
		r.Lamp = lamp(off)
		rows = append(rows, r)
	}
	b.add(TodayEggs, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadEggs(c.e.CreatedAt, total, d.farmLay), rows))
	return nil
}

// feedSave is the Hrană zilnică save: one row for the whole form (D98), its
// head the kg per feed type.
func (b *todayBuilder) feedSave(ctx context.Context, c todayCtx) error {
	rows := b.feed[c.e.ID]
	if len(rows) == 0 {
		return nil
	}
	k := farmDay{c.e.FarmID, c.e.Date}
	slots, ok := b.slots[k]
	if !ok {
		var err error
		if slots, err = loadFeedSlots(ctx, b.q, c.e.FarmID, c.e.Date); err != nil {
			return wrapToday("feed slots", err)
		}
		b.slots[k] = slots
	}
	expected := 0
	for _, s := range slots {
		if fed(s) {
			expected++
		}
	}
	d, err := b.day(ctx, c.e.FarmID, c.e.Date, false)
	if err != nil {
		return err
	}
	var byType []messages.TypeKg
	var total decimal.Decimal
	var gF, gM []decimal.Decimal
	off := false
	for _, r := range rows {
		kg := decimal.Zero
		switch {
		case r.KgRecorded.Valid:
			kg = r.KgRecorded.Decimal
		case r.GPerBird.Valid:
			kg = r.GPerBird.Decimal.Mul(decimal.NewFromInt(int64(slots[slotKey{r.SectionID, r.Sex}].AliveStart))).Div(decimal.NewFromInt(1000))
		}
		total = total.Add(kg)
		if i := slices.IndexFunc(byType, func(t messages.TypeKg) bool { return t.Type == r.FeedTypeName }); i >= 0 {
			byType[i].Kg = byType[i].Kg.Add(kg)
		} else {
			byType = append(byType, messages.TypeKg{Type: r.FeedTypeName, Kg: kg})
		}
		if !r.GPerBird.Valid {
			continue
		}
		g := r.GPerBird.Decimal
		if r.Sex == dbq.SexF {
			gF = append(gF, g)
		} else {
			gM = append(gM, g)
		}
		if d.guide != nil {
			dev := calc.DeviationPct(&g, d.guide.FeedG(d.head.SAPT, r.Sex))
			if st, ok := calc.StatusOf(dev, b.settings.ToleranceFeedPct); ok && st == calc.Abatere {
				off = true
			}
		}
	}
	r := c.row(messages.TodayRowFeed(len(rows), expected, total))
	c.meta(&r, messages.TodayFeedMeta(gRange(gF), gRange(gM)))
	r.Lamp = lamp(off)
	b.add(TodayFeed, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadFeed(c.e.CreatedAt, byType), []TodayRow{r}))
	return nil
}

func gRange(gs []decimal.Decimal) messages.GRange {
	var r messages.GRange
	for i, g := range gs {
		if i == 0 || g.LessThan(r.Min) {
			r.Min = g
		}
		if i == 0 || g.GreaterThan(r.Max) {
			r.Max = g
		}
	}
	return r
}

// weighingSave is the Cântărire save: one row (section × sex) with the guide
// line and the difference from the guide.
func (b *todayBuilder) weighingSave(ctx context.Context, c todayCtx) error {
	rows := b.weighing[c.e.ID]
	if len(rows) == 0 {
		return nil
	}
	d, err := b.day(ctx, c.e.FarmID, c.e.Date, false)
	if err != nil {
		return err
	}
	out := make([]TodayRow, 0, len(rows))
	for _, w := range rows {
		cmp := d.head.compare(w.AvgWeightG, w.Sex)
		r := c.row(messages.TodayRowWeighing(w.Code, w.Sex, w.AvgWeightG))
		c.meta(&r, messages.TodayWeighingMeta(cmp.GuideWeek, cmp.GuideG, cmp.DiffPct))
		r.Lamp = lamp(cmp.Status != nil && *cmp.Status == calc.Abatere)
		out = append(out, r)
	}
	b.add(TodayWeighing, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadAt(c.e.CreatedAt), out))
	return nil
}

// transferSave is the Transfer save: one row named as the Jurnal names it.
func (b *todayBuilder) transferSave(c todayCtx) {
	var out, in, mine []string
	for _, r := range b.birds[c.e.ID] {
		if r.FarmID != c.e.FarmID || r.Type != dbq.BirdEventTypeTransfer {
			continue
		}
		if !slices.Contains(mine, r.Code) {
			mine = append(mine, r.Code)
		}
		if r.Qty < 0 && !slices.Contains(out, r.Code) {
			out = append(out, r.Code)
		}
		if r.Qty > 0 && !slices.Contains(in, r.Code) {
			in = append(in, r.Code)
		}
	}
	if len(mine) == 0 {
		return
	}
	label := messages.JournalTransfer(out, in)
	if c.e.PeerFarmID != nil && *c.e.PeerFarmID != c.e.FarmID {
		to := ""
		if c.e.PeerFarmName != nil {
			to = *c.e.PeerFarmName
		}
		label = messages.JournalTransferFarms(c.e.FarmName, to, len(mine))
	}
	r := c.row(label)
	c.datePrefixOnly(&r)
	b.add(TodayTransfer, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadAt(c.e.CreatedAt), []TodayRow{r}))
}

// saleSave is the Vânzare save: one row for the sections sold, with the
// farm's birds alive at the end of today.
func (b *todayBuilder) saleSave(ctx context.Context, c todayCtx) error {
	var codes []string
	var f, m int
	for _, r := range b.birds[c.e.ID] {
		if r.Type != dbq.BirdEventTypeSale {
			continue
		}
		if !slices.Contains(codes, r.Code) {
			codes = append(codes, r.Code)
		}
		if r.Sex == dbq.SexF {
			f += int(r.Qty)
		} else {
			m += int(r.Qty)
		}
	}
	if len(codes) == 0 {
		return nil
	}
	alive, err := b.aliveEnd(ctx, c.e.FarmID)
	if err != nil {
		return err
	}
	r := c.row(messages.TodayRowSale(codes, f, m))
	c.meta(&r, messages.TodayAlive(&alive.total.F, &alive.total.M))
	b.add(TodaySale, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadSale(c.e.CreatedAt, f, m), []TodayRow{r}))
	return nil
}

// deliverySave is the Livrare hrană save: kg and type, the type's stock at
// the farm at the end of today; never a price.
func (b *todayBuilder) deliverySave(ctx context.Context, c todayCtx) error {
	rows := b.delivery[c.e.ID]
	if len(rows) == 0 {
		return nil
	}
	stock, ok := b.stock[c.e.FarmID]
	if !ok {
		var err error
		if stock, err = calc.StockAt(ctx, b.db, c.e.FarmID, b.today); err != nil {
			return err
		}
		b.stock[c.e.FarmID] = stock
	}
	out := make([]TodayRow, 0, len(rows))
	for _, d := range rows {
		r := c.row(messages.TodayRowDelivery(d.QtyKg, d.FeedTypeName))
		kg := decimal.Zero
		for _, s := range stock {
			if s.FeedTypeID == d.FeedTypeID {
				kg = s.Kg
			}
		}
		c.meta(&r, messages.TodayStock(c.e.FarmName, kg))
		out = append(out, r)
	}
	b.add(TodayDelivery, c.e.FarmID, c.e.FarmName, c.save(messages.TodayHeadAt(c.e.CreatedAt), out))
	return nil
}
