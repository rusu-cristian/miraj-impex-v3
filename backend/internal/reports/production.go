package reports

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ProductionInput is what BuildProduction reads a report with. AllWeeks asks
// the table for every week of the period (the export) instead of the newest
// four.
type ProductionInput struct {
	Principal auth.Principal
	Query     ProductionQuery
	AllWeeks  bool
	Today     timex.Day
	Now       time.Time
}

// Production is Rapoarte › Producție for p (§7.11, M9-D8): see BuildProduction.
// An interval that ends after today is 400 VALIDATION on `period`.
func (s *Service) Production(ctx context.Context, p auth.Principal, q ProductionQuery) (ProductionResponse, error) {
	now := s.clock.Now()
	var res ProductionResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = BuildProduction(ctx, tx, ProductionInput{Principal: p, Query: q, Today: timex.DayOf(now), Now: now})
		return err
	})
	return res, err
}

// BuildProduction builds GET /api/reports/production (§7.11) for one farm
// (the query's, else the caller's first laying farm in bootstrap order):
//   - filters.farms are the caller's farms with laying and note;
//   - table is the report-production PeriodTable (the newest 4 weeks of the
//     period, every week with AllWeeks);
//   - readout and the six stats are over the whole cycle whatever the period
//     (Q15): the weekly lay vs the guide (farms.Readout), or the eggs per week
//     for a past cycle without a flock count, which has no lay, mortality or
//     feed stat;
//   - a caller without a laying farm gets {filters, empty} (no title, table,
//     readout or stats).
//
// Errors are envelope errors: 403 FARM_FORBIDDEN for a farm outside the
// caller's farms, 404 NOT_FOUND for an owner's unknown farm or a cycle of
// another farm, 400 VALIDATION on farmId for a growth farm and on period for
// an interval in the future. Call it inside one read transaction.
func BuildProduction(ctx context.Context, db dbq.DBTX, in ProductionInput) (ProductionResponse, error) {
	p, q := in.Principal, in.Query
	res := ProductionResponse{AsOf: timex.At(in.Now)}
	period := q.Period
	if period.Kind == "" {
		period.Kind = calc.PeriodCycle
	}
	if period.Kind == calc.PeriodInterval && period.To.After(in.Today) {
		return res, httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.IntervalInFuture(period.To, in.Today),
		})
	}
	ids := p.FarmIDs
	if ids == nil {
		ids = []uuid.UUID{}
	}
	rows, err := dbq.New(db).FarmsListFarms(ctx, dbq.FarmsListFarmsParams{AllFarms: p.Role == auth.Owner, FarmIds: ids})
	if err != nil {
		return res, err
	}
	res.Filters = ProductionFilters{Farms: make([]ProductionFarm, 0, len(rows)), Period: ProductionPeriod{Kind: period.Kind}}
	for _, r := range rows {
		f := ProductionFarm{ID: r.ID, Name: r.Name, Laying: r.Type == dbq.FarmTypeLaying}
		if !f.Laying {
			f.Note = messages.FarmOptionGrowth()
		}
		res.Filters.Farms = append(res.Filters.Farms, f)
	}

	var farm *dbq.FarmsListFarmsRow
	if q.FarmID != nil {
		if !p.CanSeeFarm(*q.FarmID) {
			return res, httpx.FarmForbidden()
		}
		i := slices.IndexFunc(rows, func(r dbq.FarmsListFarmsRow) bool { return r.ID == *q.FarmID })
		if i < 0 {
			return res, httpx.NotFound()
		}
		if farm = &rows[i]; farm.Type != dbq.FarmTypeLaying {
			return res, growthFarmError(farm.Name)
		}
	} else if i := slices.IndexFunc(rows, func(r dbq.FarmsListFarmsRow) bool { return r.Type == dbq.FarmTypeLaying }); i >= 0 {
		farm = &rows[i]
	}
	if farm == nil {
		return noLayingState(ctx, db, res, rows)
	}
	res.Filters.FarmID = &farm.ID

	cycles, err := calc.FarmCycles(ctx, db, farm.ID)
	if err != nil {
		return res, err
	}
	var cyc calc.CycleInfo
	var ok bool
	if q.CycleID != nil {
		if i := slices.IndexFunc(cycles, func(c calc.CycleInfo) bool { return c.ID == *q.CycleID }); i >= 0 {
			cyc, ok = cycles[i], true
		} else {
			return res, httpx.NotFound()
		}
	} else {
		cyc, ok = calc.DefaultCycle(cycles)
	}

	tq := periodtable.TableQuery{
		View: viewReportProduct, FarmID: &farm.ID, Period: periodtable.Period(period),
	}
	if ok {
		tq.CycleID = &cyc.ID
		res.Filters.CycleID = &cyc.ID
	}
	tc, legacy := calc.Cycle{}, false
	rpTable := calc.ResolvedPeriod{}
	if ok {
		if tc, legacy, err = periodtable.TableCycle(ctx, db, cyc); err != nil {
			return res, err
		}
		if rpTable, err = calc.ResolvePeriod(tc, calc.Period(period), in.Today); err != nil {
			return res, buildError(err, farm.Name)
		}
		if in.AllWeeks && !rpTable.Empty {
			from := rpTable.SaptFrom
			tq.FromSapt = &from
		}
	}
	table, err := periodtable.Build(ctx, db, periodtable.Input{
		Query: tq, Today: in.Today, Now: in.Now,
		Farms: calc.FarmFilter{All: p.Role == auth.Owner, IDs: ids}, Prices: false,
	})
	if err != nil {
		return res, buildError(err, farm.Name)
	}
	res.Table = &table
	if !ok {
		return res, nil
	}

	words := messages.PeriodWords{From: rpTable.SaptFrom, To: rpTable.SaptTo}
	if table.Loaded != nil {
		words.From, words.To = table.Loaded.SaptFrom, table.Loaded.SaptTo
	}
	rpCycle, err := calc.ResolvePeriod(tc, calc.Period{Kind: calc.PeriodCycle}, in.Today)
	if err != nil {
		return res, err
	}
	if cyc.EndDate != nil && words.To-words.From < rpCycle.SaptTo-rpCycle.SaptFrom {
		words.OfFrom, words.OfTo = rpCycle.SaptFrom, rpCycle.SaptTo
	}
	res.Title = messages.ProductionTitle(farm.Name, cyc.SeriesName, words)
	res.Stats = []ProductionStat{}
	if rpCycle.Empty {
		return res, nil
	}

	days, err := periodtable.ReadDays(ctx, db, periodtable.DaysQuery{
		FarmID: farm.ID, Scope: periodtable.ScopeFarm, From: rpCycle.From, To: rpCycle.To,
	})
	if err != nil {
		return res, err
	}
	var guide calc.GuideWeeks
	if cyc.Guide != nil {
		if guide, err = calc.ReadGuideWeeks(ctx, db, cyc.Guide.ID, rpCycle.SaptFrom, rpCycle.SaptTo); err != nil {
			return res, err
		}
	}
	settings, err := calc.ReadAppSettings(ctx, db)
	if err != nil {
		return res, err
	}
	f := cycleFigures{
		cycle: cyc, start: tc.StartDate, rp: rpCycle, days: days.Rows,
		series: periodtable.Series(rpCycle, days.Rows, guide), guide: guide, settings: settings, legacy: legacy,
	}
	res.Readout = f.readout()
	res.Stats = f.stats()
	return res, nil
}

// growthFarmError is the 400 on farmId for a growth farm (Q16).
func growthFarmError(name string) error {
	return httpx.Validation(httpx.Issue{Path: paramFarmID, Code: httpx.IssueOutOfRange, Message: messages.ProductionGrowthFarm(name)})
}

// noLayingState is the answer for a caller without a laying farm: the board's
// "fără ouat" text for the first growth farm, with its last cycle when closed.
func noLayingState(ctx context.Context, db dbq.DBTX, res ProductionResponse, rows []dbq.FarmsListFarmsRow) (ProductionResponse, error) {
	if len(rows) == 0 {
		return res, httpx.NotFound()
	}
	farm := rows[0]
	cycles, err := calc.FarmCycles(ctx, db, farm.ID)
	if err != nil {
		return res, err
	}
	var last *messages.LastCycle
	if len(cycles) > 0 && cycles[0].EndDate != nil {
		c := cycles[0]
		last = &messages.LastCycle{
			Series: c.SeriesName, Weeks: calc.SAPT(c.Age, *c.EndDate) - calc.SAPT(c.Age, c.StartDate) + 1, Closed: *c.EndDate,
		}
	}
	res.Empty = &ProductionEmpty{
		Title: messages.ProductionNoLayingTitle(),
		Text:  messages.ProductionNoLaying(farm.Name, last),
		Link:  ProductionLink{Label: messages.LinkOpenFeedReport(), To: routeFeedReport},
	}
	return res, nil
}

// buildError maps what periodtable.Build and calc.ResolvePeriod return to an
// envelope error (as the table's own handler does): a cycle of another farm
// is 404, a period or paging problem 400 on its parameter, a growth farm 400
// on farmId.
func buildError(err error, farm string) error {
	var page *calc.PageError
	switch {
	case errors.Is(err, calc.ErrNoCycle):
		return httpx.NotFound()
	case errors.Is(err, calc.ErrIntervalFuture):
		return httpx.Validation(httpx.Issue{Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	case errors.Is(err, calc.ErrPeriod):
		return httpx.Validation(httpx.Issue{Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	case errors.As(err, &page):
		return httpx.Validation(httpx.Issue{Path: page.Param, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	case errors.Is(err, periodtable.ErrTabNotForCycle):
		return growthFarmError(farm)
	case errors.Is(err, periodtable.ErrUnsupported):
		return httpx.Validation(httpx.Issue{Path: paramPeriod, Code: httpx.IssueBadType, Message: messages.InvalidData()})
	}
	return err
}
