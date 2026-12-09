package periodtable

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Service serves the PeriodTable on the app pool: a thin wrapper that adds
// the store, the clock, the caller's farms and price right and the farm
// check to Build (ARC-6), and runs them in one read-only snapshot
// (db.Store.InReadTx).
type Service struct {
	store *db.Store
	clock timex.Clock
}

// NewService builds the PeriodTable service on the app pool's store.
func NewService(store *db.Store, clock timex.Clock) *Service {
	return &Service{store: store, clock: clock}
}

// Table is the PeriodTable of q for p (§7.4), q having passed ParseQuery and
// Validate. The route lets only viewers, managers and the owner in (vets
// never reach the scope tables). Errors are envelope errors:
//   - farm view and report-feed: 403 FARM_FORBIDDEN for a farm outside the
//     caller's farms, an unknown id included for anyone but the owner (M2
//     D4); 404 NOT_FOUND for an owner's unknown farm;
//   - section view: the same rules on the section's farm (an unknown section
//     is 404 for the owner, 403 FARM_FORBIDDEN for anyone else);
//   - series view: 404 NOT_FOUND for an unknown series or one with no cycle
//     on the caller's farms (as the series page; only those farms count);
//   - 404 NOT_FOUND for a cycleId that is not one of the farm's cycles;
//   - 400 VALIDATION on `period` for an interval that ends after today ("Până
//     la {to} e în viitor. Alege o dată până la {today}."), on the paging
//     parameter out of range for the period (before, count, sapt, fromSapt),
//     and on `tab` for a tab the cycle doesn't have (productie on a growth
//     cycle) or that isn't served.
func (s *Service) Table(ctx context.Context, p auth.Principal, q TableQuery) (TableResponse, error) {
	var res TableResponse
	err := s.read(ctx, p, q, func(tx dbq.DBTX, in Input) error {
		built, err := Build(ctx, tx, in)
		res = built
		return err
	})
	if err != nil {
		return TableResponse{}, err
	}
	return res, nil
}

// read runs build for p on q in one read-only snapshot, with the Input of
// the caller (today, now, farms, price right): the farm view and report-feed
// first check the farm (403 FARM_FORBIDDEN outside the caller's farms, 404
// for an owner's unknown farm); build's errors become envelope errors
// (buildError). Table and Charts share it, so both have the same access.
func (s *Service) read(ctx context.Context, p auth.Principal, q TableQuery, build func(tx dbq.DBTX, in Input) error) error {
	farmView := q.View == viewFarm || q.View == viewReportFeed || q.View == viewReportProduction
	if farmView {
		if q.FarmID == nil {
			return httpx.Validation(httpx.Issue{
				Path: paramFarmID, Code: httpx.IssueRequired, Message: messages.InvalidData()})
		}
		if !p.CanSeeFarm(*q.FarmID) {
			return httpx.FarmForbidden()
		}
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	in := Input{
		Query: q, Today: today, Now: now,
		Farms:  calc.FarmFilter{All: p.Role == auth.Owner, IDs: p.FarmIDs},
		Prices: p.Role == auth.Owner || p.Role == auth.Manager,
	}
	return s.store.InReadTx(ctx, func(tx dbq.DBTX) error {
		if farmView {
			if _, err := dbq.New(tx).FarmsGetFarm(ctx, *q.FarmID); errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound()
			} else if err != nil {
				return fmt.Errorf("periodtable: farm: %w", err)
			}
		}
		if err := build(tx, in); err != nil {
			return buildError(err, q, today, p.Role == auth.Owner)
		}
		return nil
	})
}

// buildError turns Build's errors into envelope errors; anything else stays
// as it is (a 500). owner tells an owner's unknown section (404) from anyone
// else's (403, no existence leak).
func buildError(err error, q TableQuery, today timex.Day, owner bool) error {
	var pe *calc.PageError
	switch {
	case errors.Is(err, calc.ErrNoCycle), errors.Is(err, ErrSeriesNotFound):
		return httpx.NotFound()
	case errors.Is(err, ErrSectionNotFound) && owner:
		return httpx.NotFound()
	case errors.Is(err, ErrSectionNotFound), errors.Is(err, ErrFarmForbidden):
		return httpx.FarmForbidden()
	case errors.Is(err, ErrTabNotForCycle), errors.Is(err, ErrUnsupported):
		return httpx.Validation(httpx.Issue{Path: paramTab, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	case errors.Is(err, calc.ErrIntervalFuture):
		return httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.IntervalInFuture(q.Period.To, today)})
	case errors.Is(err, calc.ErrPeriod):
		return httpx.Validation(httpx.Issue{Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	case errors.As(err, &pe):
		return httpx.Validation(httpx.Issue{Path: pe.Param, Code: httpx.IssueOutOfRange, Message: messages.InvalidData()})
	}
	return err
}
