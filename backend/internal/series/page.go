package series

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ErrSeriesNotFound is returned for a series id that doesn't exist, and for
// a series with no cycle on the caller's farms (M4 Q4: no existence leak).
var ErrSeriesNotFound = errors.New("series: series not found")

// Input is what BuildPage takes (ARC-6): the caller, the series and the
// business day and instant, explicit so that the builder never reads
// app_today().
type Input struct {
	Principal auth.Principal
	SeriesID  uuid.UUID
	Today     timex.Day
	Now       time.Time
}

// BuildPage builds GET /api/series/{id}/page (§7.3, M4 D7, Q2–Q5) on db for
// in.Principal: the owner sees every farm, anyone else the user_farm farms
// (the role check is the route's). Run it in one snapshot (InReadTx): it reads
// the series, its farms and cycles, the transfer links, each visible farm's
// count today (active series), each panel's cycle stats
// (farms.BuildCycleStats) and its tab Stats (Q15: one leaf query over the
// cycle, periodtable.BuildLeafStats). ErrSeriesNotFound names an
// unknown series or one without a cycle on the caller's farms.
func BuildPage(ctx context.Context, db dbq.DBTX, in Input) (PageResponse, error) {
	td, err := readTrackData(ctx, db, in)
	if err != nil {
		return PageResponse{}, err
	}
	s, all, ids := td.series, td.all, td.ids
	farmRows, cycleRows, farmsByID := td.farms, td.cycles, td.farmsByID
	cyclesByFarm, mine, transfers := td.cyclesByFarm, td.mine, td.transfers

	age := calc.SeriesAge{PlacementDate: s.PlacementDate, AgeAtPlacementDays: int(s.AgeAtPlacementDays)}
	active := s.Status == dbq.SeriesStatusActive
	res := PageResponse{
		Series: Info{
			ID: s.ID, Name: s.Name, Status: string(s.Status), PlacementDate: s.PlacementDate,
			PlacementInferred: s.PlacementInferred, AgeAtPlacementDays: int(s.AgeAtPlacementDays),
		},
		SaptSpan: saptSpanOf(age, mine, in.Today),
		Track:    Track{Lanes: []Lane{}, Today: in.Today},
		Farms:    make([]Panel, 0, len(farmRows)),
		Tabs:     []string{farms.TabPasari, farms.TabHrana, farms.TabGreutate},
		AsOf:     timex.At(in.Now),
	}
	if active {
		sapt := calc.SAPT(age, in.Today)
		res.SaptToday = &sapt
	} else {
		res.End = endOf(mine)
	}
	if first := cycleRows[0]; farmsByID[first.FarmID].Visible {
		res.Placement = &Placement{Date: first.StartDate, Inferred: first.StartInferred, Farm: farmsByID[first.FarmID].Name}
		// Only the birds placed at the caller's farms (M4 COR-1).
		placed, err := calc.SeriesPlacement(ctx, db, s.ID, calc.FarmFilter{All: all, IDs: ids})
		if err != nil {
			return PageResponse{}, err
		}
		if placed.F+placed.M > 0 {
			res.Placement.Placed = &httpx.SexPair[int]{F: placed.F, M: placed.M}
		}
	}
	if slices.ContainsFunc(mine, func(c dbq.SeriesCyclesRow) bool {
		return cycleType(c, farmsByID[c.FarmID].Type) == dbq.FarmTypeLaying
	}) {
		res.Tabs = append(res.Tabs, farms.TabProductie)
	}

	var alive httpx.SexPair[int]
	for _, f := range farmRows {
		if !f.Visible {
			res.OwnFarmsOnly = true
			res.Farms = append(res.Farms, HiddenFarmPanel{Farm: HiddenFarm{Name: f.Name}})
			continue
		}
		cycles := cyclesByFarm[f.ID]
		res.Track.Lanes = append(res.Track.Lanes, lane(f, cycles, transfers, s.Name, age, in.Today))
		p, err := panel(ctx, db, in, f, cycles, age)
		if err != nil {
			return PageResponse{}, err
		}
		res.Farms = append(res.Farms, p)
		if active && p.Cycle != nil && p.Cycle.Open {
			day, err := calc.ReadFarmDay(ctx, db, f.ID, in.Today)
			if err != nil {
				return PageResponse{}, err
			}
			alive.F += day.AliveEnd.F
			alive.M += day.AliveEnd.M
		}
	}
	if active {
		res.Alive = &alive
	}
	return res, nil
}

// trackData is what the track and the page read of a series for the caller.
type trackData struct {
	series       dbq.SeriesGetRow
	all          bool
	ids          []uuid.UUID
	farms        []dbq.SeriesFarmsRow
	cycles       []dbq.SeriesCyclesRow // every farm's, oldest first
	farmsByID    map[uuid.UUID]dbq.SeriesFarmsRow
	cyclesByFarm map[uuid.UUID][]dbq.SeriesCyclesRow // oldest first
	mine         []dbq.SeriesCyclesRow               // the caller's cycles of the series, oldest first
	transfers    []dbq.SeriesTransfersRow
}

// readTrackData reads the series, its farms, cycles and transfer links for
// in.Principal. ErrSeriesNotFound names an unknown series or one without a
// cycle on the caller's farms.
func readTrackData(ctx context.Context, db dbq.DBTX, in Input) (trackData, error) {
	q := dbq.New(db)
	s, err := q.SeriesGet(ctx, in.SeriesID)
	if errors.Is(err, pgx.ErrNoRows) {
		return trackData{}, ErrSeriesNotFound
	}
	if err != nil {
		return trackData{}, fmt.Errorf("series: page series: %w", err)
	}
	td := trackData{series: s, all: in.Principal.Role == auth.Owner, ids: in.Principal.FarmIDs}
	if td.ids == nil {
		td.ids = []uuid.UUID{}
	}
	td.farms, err = q.SeriesFarms(ctx, dbq.SeriesFarmsParams{AllFarms: td.all, FarmIds: td.ids, SeriesID: s.ID})
	if err != nil {
		return trackData{}, fmt.Errorf("series: page farms: %w", err)
	}
	td.cycles, err = q.SeriesCycles(ctx, s.ID)
	if err != nil {
		return trackData{}, fmt.Errorf("series: page cycles: %w", err)
	}
	td.farmsByID = make(map[uuid.UUID]dbq.SeriesFarmsRow, len(td.farms))
	for _, f := range td.farms {
		td.farmsByID[f.ID] = f
	}
	td.cyclesByFarm = map[uuid.UUID][]dbq.SeriesCyclesRow{}
	for _, c := range td.cycles {
		td.cyclesByFarm[c.FarmID] = append(td.cyclesByFarm[c.FarmID], c)
		if td.farmsByID[c.FarmID].Visible {
			td.mine = append(td.mine, c)
		}
	}
	if len(td.mine) == 0 {
		return trackData{}, ErrSeriesNotFound
	}
	td.transfers, err = q.SeriesTransfers(ctx, dbq.SeriesTransfersParams{AllFarms: td.all, FarmIds: td.ids, SeriesID: s.ID})
	if err != nil {
		return trackData{}, fmt.Errorf("series: page transfers: %w", err)
	}
	return td, nil
}

// panel is the farm panel of f, a farm the caller sees, with cycles its
// cycles of the series (oldest first).
func panel(ctx context.Context, db dbq.DBTX, in Input, f dbq.SeriesFarmsRow, cycles []dbq.SeriesCyclesRow, age calc.SeriesAge) (FarmPanel, error) {
	p := FarmPanel{
		Farm:   PanelFarm{ID: f.ID, Name: f.Name, Type: auth.FarmType(f.Type)},
		Access: true,
		Stats:  []PanelStat{},
	}
	c, ok := shownCycle(cycles)
	if !ok {
		return p, nil
	}
	p.Cycle = &PanelCycle{
		ID: c.ID, StartDate: c.StartDate, EndDate: c.EndDate, Open: c.EndDate == nil,
		StartInferred: c.StartInferred, SaptSpan: saptSpan(age, c, in.Today),
	}
	if c.GuideID != nil && c.GuideName != nil {
		p.Guide = &farms.GuideRef{ID: *c.GuideID, Name: *c.GuideName}
	}
	stats, err := farms.BuildCycleStats(ctx, db, farms.Input{
		Principal: in.Principal, FarmID: f.ID, CycleID: &c.ID, Today: in.Today, Now: in.Now,
	})
	if err != nil {
		return FarmPanel{}, fmt.Errorf("series: panel %s: %w", f.Name, err)
	}
	for _, st := range stats {
		p.Stats = append(p.Stats, st)
	}
	tabStats, err := panelTabStats(ctx, db, in, f.ID, c.ID, cycleType(c, f.Type), noFlockCount(stats))
	if err != nil {
		return FarmPanel{}, fmt.Errorf("series: panel %s: %w", f.Name, err)
	}
	p.Stats = append(p.Stats, tabStats...)
	return p, nil
}

// panelStatIDs are the tab Stats a panel shows after its §7.6 stats (Q15),
// in tab order, for a cycle of type t (noFlock: a past cycle without a flock
// count):
//   - Păsări's deaths, only without a flock count, whose §7.6 cumMortality
//     has no deaths (the S3 closed-series board's "Mortalitate cumulată ♀
//     6 948 · ♂ …", without the emptying);
//   - Hrană's consumption, on every cycle with feed rows (panelTabStats
//     drops it without one);
//   - Producție's eggs, incPct and eggWeight on a laying cycle, Greutate's
//     weighings on a growth one.
func panelStatIDs(t dbq.FarmType, noFlock bool) []string {
	var ids []string
	if noFlock {
		ids = append(ids, periodtable.StatDeaths)
	}
	ids = append(ids, periodtable.StatConsumption)
	if t == dbq.FarmTypeGrowth {
		return append(ids, periodtable.StatWeighings)
	}
	return append(ids, periodtable.StatEggs, periodtable.StatIncPct, periodtable.StatEggWeight)
}

// panelTabStats are the panelStatIDs Stats of the farm's cycle of type t
// with period=cycle as of in.Today, from one leaf query
// (periodtable.BuildLeafStats, ARC-4); noFlock is true for a cycle without a
// flock count. The farm view doesn't check the caller's farms: the series
// page shows only the farms it may see. Prices is the caller's price right
// (D200), though none of these Stats has a price. consumption is left out
// when the cycle has no feed row (its kg is null: Seria 2025).
func panelTabStats(ctx context.Context, db dbq.DBTX, in Input, farmID, cycleID uuid.UUID, t dbq.FarmType, noFlock bool) ([]PanelStat, error) {
	stats, err := periodtable.BuildLeafStats(ctx, db, periodtable.Input{
		Query: periodtable.TableQuery{
			View: "farm", FarmID: &farmID, CycleID: &cycleID,
			Period: periodtable.Period{Kind: calc.PeriodCycle},
		},
		Today:  in.Today,
		Now:    in.Now,
		Prices: in.Principal.Role.In(auth.Manager, auth.Owner),
	}, panelStatIDs(t, noFlock))
	if err != nil {
		return nil, fmt.Errorf("tab stats: %w", err)
	}
	out := make([]PanelStat, 0, len(stats))
	for _, st := range stats {
		if cs, ok := st.(periodtable.ConsumptionStat); ok && cs.Kg.F == nil && cs.Kg.M == nil {
			continue
		}
		out = append(out, st)
	}
	return out, nil
}

// noFlockCount reports whether stats (a cycle's §7.6 stats) are a cycle's
// without a flock count: its cumMortality has no deaths (M3 Q10).
func noFlockCount(stats []farms.Stat) bool {
	for _, st := range stats {
		if cm, ok := st.(farms.CumMortalityStat); ok {
			return cm.Deaths.F == nil && cm.Deaths.M == nil
		}
	}
	return false
}

// lane is f's track lane: its cycles of the series, oldest first, and the
// links that leave f, by date.
func lane(f dbq.SeriesFarmsRow, cycles []dbq.SeriesCyclesRow, transfers []dbq.SeriesTransfersRow, seriesName string, age calc.SeriesAge, today timex.Day) Lane {
	l := Lane{
		Farm:      farms.FarmRef{ID: f.ID, Name: f.Name},
		Cycles:    make([]LaneCycle, 0, len(cycles)),
		Transfers: []farms.TrackTransfer{},
	}
	for _, c := range cycles {
		l.Cycles = append(l.Cycles, LaneCycle{
			TrackCycle: farms.TrackCycle{
				ID: c.ID, Series: seriesName, StartDate: c.StartDate, EndDate: c.EndDate,
				Open: c.EndDate == nil, StartInferred: c.StartInferred, SaptSpan: saptSpan(age, c, today),
			},
			Type: auth.FarmType(cycleType(c, f.Type)),
		})
	}
	for _, t := range transfers {
		if t.FromFarmID == f.ID {
			l.Transfers = append(l.Transfers, farms.TrackTransfer{
				Date: t.Date, FromFarm: t.FromFarm, ToFarm: t.ToFarm, F: int(t.F), M: int(t.M),
			})
		}
	}
	return l
}

// shownCycle is the farm's cycle of the series shown on its panel: the open
// one, else the latest. cycles are oldest first.
func shownCycle(cycles []dbq.SeriesCyclesRow) (dbq.SeriesCyclesRow, bool) {
	if i := slices.IndexFunc(cycles, func(c dbq.SeriesCyclesRow) bool { return c.EndDate == nil }); i >= 0 {
		return cycles[i], true
	}
	if n := len(cycles); n > 0 {
		return cycles[n-1], true
	}
	return dbq.SeriesCyclesRow{}, false
}

// cycleType is the cycle's type: its guide's, else the farm's (as
// calc.CycleInfo.Type).
func cycleType(c dbq.SeriesCyclesRow, farm dbq.FarmType) dbq.FarmType {
	if c.GuideType != nil {
		return *c.GuideType
	}
	return farm
}

// lastDay is the cycle's last shown day: its end, or today while it is open
// (or when it ends after today).
func lastDay(c dbq.SeriesCyclesRow, today timex.Day) timex.Day {
	if c.EndDate != nil && c.EndDate.Before(today) {
		return *c.EndDate
	}
	return today
}

// saptSpan is the cycle's weeks up to its last shown day.
func saptSpan(age calc.SeriesAge, c dbq.SeriesCyclesRow, today timex.Day) [2]int {
	return [2]int{calc.SAPT(age, c.StartDate), calc.SAPT(age, lastDay(c, today))}
}

// saptSpanOf is the weeks of cycles (non-empty, oldest first): from the
// first start to the latest last shown day.
func saptSpanOf(age calc.SeriesAge, cycles []dbq.SeriesCyclesRow, today timex.Day) [2]int {
	last := lastDay(cycles[0], today)
	for _, c := range cycles[1:] {
		if d := lastDay(c, today); d.After(last) {
			last = d
		}
	}
	return [2]int{calc.SAPT(age, cycles[0].StartDate), calc.SAPT(age, last)}
}

// endOf is a closed series' end over cycles (non-empty): the latest end and
// how that cycle ended; nil while one of them is open. A cycle closed by the
// history import (ended_by migration) ended by emptying, as the workbook's
// flocks did (S3 "încheiată prin golire 28.01.2026").
func endOf(cycles []dbq.SeriesCyclesRow) *End {
	var end *End
	for _, c := range cycles {
		if c.EndDate == nil || c.EndedBy == nil {
			return nil
		}
		if end != nil && !c.EndDate.After(end.Date) {
			continue
		}
		by := EndEmptied
		if *c.EndedBy == dbq.CycleEndKindManual {
			by = EndManual
		}
		end = &End{Date: *c.EndDate, By: by}
	}
	return end
}
