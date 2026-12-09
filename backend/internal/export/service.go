package export

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Service builds the .xlsx files of §7.14 on the app pool. Everything is read
// in one read-only snapshot and written to the workbook before the handler
// sends the first byte, so a failure is still a normal JSON error.
type Service struct {
	store *db.Store
	clock timex.Clock
}

// NewService builds the export service on the app pool's store.
func NewService(store *db.Store, clock timex.Clock) *Service {
	return &Service{store: store, clock: clock}
}

// File is a finished workbook and its download name.
type File struct {
	Name string
	wb   *Workbook
}

// WriteTo writes the .xlsx to w.
func (f *File) WriteTo(w io.Writer) (int64, error) { return f.wb.WriteTo(w) }

// Close releases the workbook.
func (f *File) Close() error { return f.wb.Close() }

// Page is the export of a farm, section or series page (§7.14, M9-D9): one
// sheet per tab of the page, each with every week of the period. q has passed
// periodtable.ParseQuery and Validate and names the farm, section or series
// view; its paging parameters are ignored. Viewers get no price leaf (the
// builders get Prices=false). Errors are envelope errors, as GET /api/table:
// 403 FARM_FORBIDDEN, 404 NOT_FOUND, 400 VALIDATION on period or tab.
func (s *Service) Page(ctx context.Context, p auth.Principal, q periodtable.TableQuery) (*File, error) {
	if q.FarmID != nil && !p.CanSeeFarm(*q.FarmID) {
		return nil, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	in := periodtable.Input{
		Today: today, Now: now,
		Farms:  calc.FarmFilter{All: p.Role == auth.Owner, IDs: p.FarmIDs},
		Prices: p.Role == auth.Owner || p.Role == auth.Manager,
	}
	var pg page
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) error {
		if q.FarmID != nil {
			if _, err := dbq.New(tx).FarmsGetFarm(ctx, *q.FarmID); errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound()
			} else if err != nil {
				return fmt.Errorf("export: farm: %w", err)
			}
		}
		var err error
		if pg, err = readPage(ctx, tx, in, q); err != nil {
			return tableError(err, q, today, p.Role == auth.Owner)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return pg.workbook(p.Name, now)
}

// tableError turns the builder's errors into envelope errors, as
// periodtable.Service does for GET /api/table.
func tableError(err error, q periodtable.TableQuery, today timex.Day, owner bool) error {
	var pe *calc.PageError
	invalid := func(path, msg string) error {
		return httpx.Validation(httpx.Issue{Path: path, Code: httpx.IssueOutOfRange, Message: msg})
	}
	switch {
	case errors.Is(err, calc.ErrNoCycle), errors.Is(err, periodtable.ErrSeriesNotFound):
		return httpx.NotFound()
	case errors.Is(err, periodtable.ErrSectionNotFound) && owner:
		return httpx.NotFound()
	case errors.Is(err, periodtable.ErrSectionNotFound), errors.Is(err, periodtable.ErrFarmForbidden):
		return httpx.FarmForbidden()
	case errors.Is(err, periodtable.ErrTabNotForCycle), errors.Is(err, periodtable.ErrUnsupported):
		return invalid("tab", messages.InvalidData())
	case errors.Is(err, calc.ErrIntervalFuture):
		return invalid("period", messages.IntervalInFuture(q.Period.To, today))
	case errors.Is(err, calc.ErrPeriod):
		return invalid("period", messages.InvalidData())
	case errors.As(err, &pe):
		return invalid(pe.Param, messages.InvalidData())
	}
	return err
}
