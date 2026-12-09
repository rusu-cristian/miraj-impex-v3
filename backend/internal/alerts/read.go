package alerts

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// layChunkDays is how many days one hall-days read covers when the lay run
// of M8-D7 is walked back from today.
const layChunkDays = 28

// Input is what ForFarm reads and computes (M8-D2).
type Input struct {
	Farm  FarmRef
	Today timex.Day
	Now   time.Time
	// Settings are the app settings; nil = ForFarm reads them.
	Settings *calc.AppSettings
	// WithUnpriced asks for Set.Unpriced (the owner only; M8-D8).
	WithUnpriced bool
	// Unpriced is the farm's unpriced set read for several farms at once
	// (ReadUnpriced); nil with WithUnpriced = ForFarm reads this farm's.
	Unpriced *Unpriced
	// MissingOnly skips lay, feed and stock (the vet sees Lipsesc date only).
	MissingOnly bool
}

// ForFarm reads and computes the alert set of one farm as of in.Today and
// in.Now (M8-D2). A farm without an open cycle gets Empty (the end of its
// newest cycle) and at most Unpriced; with no cycle at all, Empty is nil too.
func ForFarm(ctx context.Context, db dbq.DBTX, in Input) (Set, error) {
	settings, err := settingsOf(ctx, db, in)
	if err != nil {
		return Set{}, err
	}
	set := Set{
		Farm:           in.Farm,
		Today:          in.Today,
		MissingTodayIn: in.Now.In(timex.Chisinau).Hour() >= settings.MissingFromHour,
	}
	if in.WithUnpriced {
		set.Unpriced = in.Unpriced
		if set.Unpriced == nil {
			m, err := ReadUnpriced(ctx, db, []uuid.UUID{in.Farm.ID})
			if err != nil {
				return Set{}, err
			}
			set.Unpriced = m[in.Farm.ID]
		}
	}

	cycles, err := calc.FarmCycles(ctx, db, in.Farm.ID)
	if err != nil {
		return Set{}, err
	}
	var open *calc.CycleInfo
	for i := range cycles {
		if cycles[i].EndDate == nil {
			open = &cycles[i]
			break
		}
	}
	if open == nil {
		if len(cycles) > 0 && cycles[0].EndDate != nil {
			e := *cycles[0].EndDate
			set.Empty = &e
		}
		return set, nil
	}
	sapt := calc.SAPT(open.Age, in.Today)
	set.Sapt = &sapt

	// The window is [today − days_back, today]; the query starts one day
	// earlier, for "ieri g".
	from := in.Today.AddDays(-settings.MissingDaysBack)
	days, err := readWindow(ctx, db, in.Farm.ID, from.AddDays(-1), in.Today)
	if err != nil {
		return Set{}, err
	}

	// A day outside every cycle has no birds: it gives no row.
	saptOf := map[timex.Day]int{}
	inCycle := days[:0:0]
	for _, d := range days {
		if _, ok := saptOf[d.Day]; !ok {
			if c := cycleOn(cycles, d.Day); c != nil {
				saptOf[d.Day] = calc.SAPT(c.Age, d.Day)
			}
		}
		if _, ok := saptOf[d.Day]; ok {
			inCycle = append(inCycle, d)
		}
	}
	set.Missing = MissingRows(inCycle, from, in.Today, set.MissingTodayIn, func(d timex.Day) int { return saptOf[d] })
	if in.MissingOnly {
		return set, nil
	}

	var guide calc.GuideWeeks
	if open.Guide != nil {
		first := max(1, calc.SAPT(open.Age, open.StartDate))
		if guide, err = calc.ReadGuideWeeks(ctx, db, open.Guide.ID, first, max(first, sapt)); err != nil {
			return Set{}, err
		}
		var todayRows []SectionSexDay
		for _, d := range days {
			if d.Day == in.Today {
				todayRows = append(todayRows, d)
			}
		}
		feedGuide := calc.PerSex[*decimal.Decimal]{F: guide.FeedG(sapt, dbq.SexF), M: guide.FeedG(sapt, dbq.SexM)}
		set.Feed = FeedAlerts(in.Today, sapt, todayRows, feedGuide, settings.ToleranceFeedPct)
		if open.Guide.Type == dbq.FarmTypeLaying {
			if set.Lay, err = readLay(ctx, db, *open, days, guide, sapt, in.Today, settings.ToleranceLayPts); err != nil {
				return Set{}, err
			}
		}
	}

	stock, err := calc.ReadStockDays(ctx, db, in.Farm.ID, in.Today, settings)
	if err != nil {
		return Set{}, err
	}
	set.Stock = StockAlerts(stock.Items, nil)
	return set, nil
}

func settingsOf(ctx context.Context, db dbq.DBTX, in Input) (calc.AppSettings, error) {
	if in.Settings != nil {
		return *in.Settings, nil
	}
	return calc.ReadAppSettings(ctx, db)
}

// cycleOn is the cycle of cycles whose [start, end] contains day, nil when
// none does.
func cycleOn(cycles []calc.CycleInfo, day timex.Day) *calc.CycleInfo {
	for i := range cycles {
		c := &cycles[i]
		if !day.Before(c.StartDate) && (c.EndDate == nil || !day.After(*c.EndDate)) {
			return c
		}
	}
	return nil
}

// readWindow reads every bird-holding section × sex × day of [from, to].
func readWindow(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, from, to timex.Day) ([]SectionSexDay, error) {
	rows, err := dbq.New(db).AlertsSectionWindow(ctx, dbq.AlertsSectionWindowParams{FarmID: farmID, FromDay: from, ToDay: to})
	if err != nil {
		return nil, fmt.Errorf("alerts: section window %s–%s: %w", from, to, err)
	}
	out := make([]SectionSexDay, 0, len(rows))
	for _, r := range rows {
		var g *decimal.Decimal
		if r.G.Valid {
			v := r.G.Decimal
			g = &v
		}
		out = append(out, SectionSexDay{
			SectionID: r.SectionID, Code: r.Code, HallCode: r.HallCode, HallID: r.HallID, Sex: r.Sex, Day: r.Day,
			AliveStart: int(r.AliveStart), AliveEnd: int(r.AliveEnd),
			MortalityEntered: r.MortalityEntered, Fed: r.Fed, G: g,
		})
	}
	return out, nil
}

// readLay is the halls below the lay guide today with the start of their
// run (M8-D7). Hall days are read in chunks of layChunkDays, newest first,
// while a run still reaches the oldest day read and the cycle has older days.
// The halls come in the window's tree order (hall, then code).
func readLay(ctx context.Context, db dbq.DBTX, c calc.CycleInfo, window []SectionSexDay, guide calc.GuideWeeks, sapt int, today timex.Day, tol decimal.Decimal) ([]LayAlert, error) {
	var order []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, d := range window {
		if !seen[d.HallID] {
			seen[d.HallID] = true
			order = append(order, d.HallID)
		}
	}
	guideOn := func(d timex.Day) *decimal.Decimal { return guide.LayPct(calc.SAPT(c.Age, d)) }

	byHall := map[uuid.UUID][]HallDay{} // newest first
	chunkTo := today
	var halls []HallDay // today's, in tree order
	for first := true; ; first = false {
		chunkFrom := chunkTo.AddDays(-(layChunkDays - 1))
		if chunkFrom.Before(c.StartDate) {
			chunkFrom = c.StartDate
		}
		read, err := periodtable.ReadDays(ctx, db, periodtable.DaysQuery{FarmID: c.FarmID, Scope: periodtable.ScopeHall, From: chunkFrom, To: chunkTo})
		if err != nil {
			return nil, err
		}
		chunk := map[uuid.UUID][]HallDay{}
		for _, r := range read.Rows {
			var roll calc.Rollup
			roll.Add(r.DayFigures)
			chunk[r.ScopeID] = append(chunk[r.ScopeID], HallDay{HallID: r.ScopeID, Code: r.Code, Day: r.Date, EggRows: r.EggRows, Lay: roll.LayPct()})
			if !seen[r.ScopeID] {
				seen[r.ScopeID] = true
				order = append(order, r.ScopeID)
			}
		}
		for id, ds := range chunk {
			// Rows of a hall come oldest first: reverse to newest first.
			for i, j := 0, len(ds)-1; i < j; i, j = i+1, j-1 {
				ds[i], ds[j] = ds[j], ds[i]
			}
			byHall[id] = append(byHall[id], ds...)
		}
		if first {
			for _, id := range order {
				if len(byHall[id]) > 0 {
					halls = append(halls, byHall[id][0])
				}
			}
		}

		// Which halls are below the guide today, and how far back their run goes.
		below := LayAlerts(today, sapt, halls, guideOn(today), tol, nil)
		since := map[uuid.UUID]timex.Day{}
		more := false
		for _, a := range below {
			s, needMore := LaySince(byHall[a.HallID], guideOn, tol)
			if s != nil {
				since[a.HallID] = *s
			}
			more = more || needMore
		}
		if !more || !chunkFrom.After(c.StartDate) {
			return LayAlerts(today, sapt, halls, guideOn(today), tol, since), nil
		}
		chunkTo = chunkFrom.AddDays(-1)
	}
}

// ReadUnpriced reads the unpriced deliveries (M8-D8) of the asked farms with
// one query: the farms with at least one are in the map, the others are not.
func ReadUnpriced(ctx context.Context, db dbq.DBTX, farmIDs []uuid.UUID) (map[uuid.UUID]*Unpriced, error) {
	out := map[uuid.UUID]*Unpriced{}
	if len(farmIDs) == 0 {
		return out, nil
	}
	rows, err := dbq.New(db).AlertsUnpriced(ctx, farmIDs)
	if err != nil {
		return nil, fmt.Errorf("alerts: unpriced: %w", err)
	}
	for _, r := range rows {
		u := out[r.FarmID]
		if u == nil {
			u = &Unpriced{From: r.FirstDate, To: r.LastDate}
			out[r.FarmID] = u
		}
		u.Count += int(r.Count)
		u.Kg = u.Kg.Add(r.Kg)
		if r.FirstDate.Before(u.From) {
			u.From = r.FirstDate
		}
		if r.LastDate.After(u.To) {
			u.To = r.LastDate
		}
		u.ByType = append(u.ByType, UnpricedType{Type: r.FeedTypeName, ForSex: r.ForSex, Count: int(r.Count), Kg: r.Kg})
	}
	return out, nil
}
