// Package history is Istoric modificări (SPEC §7.10, S17, D104–D106, D178):
// the read side of audit_log for the manager and the owner. It imports audit
// for the stored change pairs only, never entries, farms, reports or home.
package history

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Service is the Istoric service.
type Service struct {
	store *db.Store
	clock timex.Clock
}

// NewService builds the Istoric service on the app pool's store.
func NewService(store *db.Store, clock timex.Clock) *Service {
	return &Service{store: store, clock: clock}
}

// forbidden is the 403 of a vet or a viewer (§3.3).
func forbidden() *httpx.Error {
	return httpx.NewError(403, httpx.CodeForbidden, messages.HistoryForbidden())
}

// List is GET /api/audit for p (§7.10). The owner sees every row, a manager
// the rows that touch his farms minus the owner-only setup and user actions
// (M9-D7); a vet or a viewer is refused before any read. Errors are envelope
// errors: 403 FARM_FORBIDDEN for a farm filter outside a manager's farms, 404
// for an owner's unknown farm and for an entryId the caller cannot see, 400
// on `period` for an interval that ends after today.
func (s *Service) List(ctx context.Context, p auth.Principal, q Query) (Response, error) {
	if p.Role != auth.Owner && p.Role != auth.Manager {
		return Response{}, forbidden()
	}
	if q.FarmID != nil && !p.CanSeeFarm(*q.FarmID) {
		return Response{}, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	if q.Period.Kind == calc.PeriodInterval && q.Period.To.After(today) {
		return Response{}, httpx.Validation(httpx.Issue{
			Path: paramPeriod, Code: httpx.IssueOutOfRange, Message: messages.IntervalInFuture(q.Period.To, today),
		})
	}
	limit := q.Limit
	if limit == 0 {
		limit = DefaultLimit
	}
	owner := p.Role == auth.Owner
	scope := p.FarmIDs
	if owner || scope == nil {
		scope = []uuid.UUID{}
	}

	// The window: weeks are calendar days ending today (§7.10), an interval its
	// days, and "all" or a one-record view no bound at all.
	var window *[2]timex.Day
	switch {
	case q.EntryID != nil:
	case q.Period.Kind == calc.PeriodWeeks:
		window = &[2]timex.Day{today.AddDays(-(7*q.Period.Weeks - 1)), today}
	case q.Period.Kind == calc.PeriodInterval:
		window = &[2]timex.Day{q.Period.From, q.Period.To}
	}
	rowsP := dbq.HistoryRowsParams{
		Owner: owner, Farms: scope, EntryID: q.EntryID, UserID: q.UserID, FarmID: q.FarmID, Types: q.Types,
		RowLimit: int32(limit + 1),
	}
	chipsP := dbq.HistoryChipTypesParams{Owner: owner, Farms: scope, FarmID: q.FarmID}
	if window != nil {
		from, to := windowBounds(window[0], window[1])
		rowsP.FromAt, rowsP.ToAt = &from, &to
		chipsP.FromAt, chipsP.ToAt = &from, &to
		chipsP.FromDay, chipsP.ToDay = &window[0], &window[1]
	}
	if q.Cursor != nil {
		rowsP.CursorAt, rowsP.CursorID = &q.Cursor.At, &q.Cursor.ID
	}

	res := Response{AsOf: timex.At(now), Chips: []Chip{}, Users: []UserOption{}, Farms: []FarmOption{}, Rows: []Row{}}
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) error {
		qs := dbq.New(tx)
		farms, err := qs.FarmsListFarms(ctx, dbq.FarmsListFarmsParams{AllFarms: owner, FarmIds: scope})
		if err != nil {
			return err
		}
		known := false
		for _, f := range farms {
			res.Farms = append(res.Farms, FarmOption{ID: f.ID, Name: f.Name})
			known = known || (q.FarmID != nil && f.ID == *q.FarmID)
		}
		if q.FarmID != nil && !known {
			return httpx.NotFound()
		}
		if q.EntryID != nil {
			head, err := qs.HistoryEntryHead(ctx, dbq.HistoryEntryHeadParams{EntryID: *q.EntryID, Owner: owner, Farms: scope})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NotFound()
			}
			if err != nil {
				return err
			}
			b := messages.HistoryBanner(head.Summary, &head.Date, head.FarmName)
			res.Banner = &b
		}
		stored, err := qs.HistoryRows(ctx, rowsP)
		if err != nil {
			return err
		}
		count, err := qs.HistoryCount(ctx, dbq.HistoryCountParams{
			Owner: owner, Farms: scope, FromAt: rowsP.FromAt, ToAt: rowsP.ToAt,
			EntryID: q.EntryID, UserID: q.UserID, FarmID: q.FarmID, Types: q.Types,
		})
		if err != nil {
			return err
		}
		res.Total = count.Total
		users, err := qs.HistoryUsers(ctx, dbq.HistoryUsersParams{Owner: owner, Farms: scope})
		if err != nil {
			return err
		}
		res.Users = userOptions(users, p.UserID, p.Role)
		found, err := qs.HistoryChipTypes(ctx, chipsP)
		if err != nil {
			return err
		}
		res.Chips = chipsOf(found)

		more := len(stored) > limit
		if more {
			stored = stored[:limit]
		}
		for _, r := range stored {
			row, err := toRow(r)
			if err != nil {
				return err
			}
			res.Rows = append(res.Rows, row)
		}
		if more {
			last := stored[len(stored)-1]
			c := Cursor{At: last.At, ID: last.ID}.String()
			res.Next = &c
		}
		res.Period = periodOf(q, window, today, count)
		return nil
	})
	if err != nil {
		return Response{}, err
	}
	res.Sub = messages.HistorySub(int(res.Total), res.Period.From, res.Period.To)
	return res, nil
}

// periodOf is the period the response names. A window is the days asked for;
// the whole history (or a one-record view) spans from its oldest listed row's
// day to today.
func periodOf(q Query, window *[2]timex.Day, today timex.Day, count dbq.HistoryCountRow) Period {
	if window != nil {
		p := Period{Kind: q.Period.Kind, From: window[0], To: window[1], Label: fmtx.Range(window[0], window[1])}
		if q.Period.Kind == calc.PeriodWeeks {
			p.Weeks = q.Period.Weeks
		}
		return p
	}
	from := today
	if count.Total > 0 {
		from = timex.DayOf(count.FirstAt)
	}
	return Period{Kind: periodAll, From: from, To: today, Label: fmtx.Range(from, today)}
}
