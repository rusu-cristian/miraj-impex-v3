package farms

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ErrSectionNotFound is returned for a section id that is not a section of
// the farm.
var ErrSectionNotFound = errors.New("farms: section not found at the farm")

// The Jurnal's paging (§7.5, Q10): page 1 holds the rows of the last
// journalWindowDays days, at most the limit; the limit is 1–50, 15 by
// default; the Rezumat's latest records are the newest LatestRows rows.
const (
	JournalDefaultLimit = 15
	JournalMaxLimit     = 50
	LatestRows          = 15
	journalWindowDays   = 7
)

// JournalCursor is the keyset position of a Jurnal row (plan M6-D9): its
// date, its sort instant (the entry's created_at, or a cycle mark's fixed
// instant) and its id. A page after the cursor holds the rows strictly
// before it in (date desc, k desc, id desc) order.
type JournalCursor struct {
	Date timex.Day
	K    time.Time
	ID   uuid.UUID
}

// String is the opaque wire form: base64url of "date|unix µs|id".
func (c JournalCursor) String() string {
	raw := c.Date.String() + "|" + strconv.FormatInt(c.K.UnixMicro(), 10) + "|" + c.ID.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// The cursor instant's sane range: a forged extreme value is a malformed
// cursor (400), never a database error. The upper bound is the cycle-end
// mark's sentinel instant (db/queries/journal.sql): anything later is forged.
var (
	journalCursorMinUS = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	journalCursorMaxUS = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC).UnixMicro()
)

// ParseJournalCursor reads a cursor written by String.
func ParseJournalCursor(s string) (JournalCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return JournalCursor{}, err
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		return JournalCursor{}, errors.New("farms: journal cursor: want 3 parts")
	}
	day, err := timex.ParseDay(parts[0])
	if err != nil {
		return JournalCursor{}, err
	}
	us, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return JournalCursor{}, err
	}
	if us < journalCursorMinUS || us > journalCursorMaxUS {
		return JournalCursor{}, errors.New("farms: journal cursor: instant out of range")
	}
	id, err := uuid.Parse(parts[2])
	if err != nil {
		return JournalCursor{}, err
	}
	return JournalCursor{Date: day, K: time.UnixMicro(us).UTC(), ID: id}, nil
}

// windowCursor is the cursor of an empty first page with older rows: before
// every row dated on or after from (lower than any sort instant of that day,
// a cycle start mark's included).
func windowCursor(from timex.Day) JournalCursor {
	return JournalCursor{Date: from, K: time.UnixMicro(-1).UTC(), ID: uuid.Nil}
}

// JournalInput is what BuildJournal reads (ARC-6: the day and instant are
// explicit). SectionID nil = the whole farm; Types nil = every type;
// CycleID nil = every row of the farm; Cursor nil = page 1; Limit 0 = the
// default.
type JournalInput struct {
	Principal auth.Principal
	FarmID    uuid.UUID
	SectionID *uuid.UUID
	Types     []string
	CycleID   *uuid.UUID
	Cursor    *JournalCursor
	Limit     int
	Today     timex.Day
	Now       time.Time
}

// BuildJournal builds GET /api/farms/{id}/journal (§7.5, plan M6-D9, Q10)
// on db. Page 1 is the rows dated in the 7 days ending on the window's last
// day (today, or the asked cycle's end), newest first, at most the limit;
// nextCursor is set when any older row exists. A page after a cursor is the
// next `limit` rows, with no day window. With a cycle, every row is dated in
// it. The caller's access to the farm is the service's check; the principal
// only decides the actions. ErrFarmNotFound, ErrSectionNotFound and
// ErrCycleNotFound name a missing farm, section or cycle. The Jurnal never
// returns an audit row or a price, for any role; it reads audit_log only for
// the `corrected` tag, as the entry read does (M5 COR-1).
func BuildJournal(ctx context.Context, db dbq.DBTX, in JournalInput) (JournalResponse, error) {
	q := dbq.New(db)
	if _, err := q.FarmsGetFarm(ctx, in.FarmID); errors.Is(err, pgx.ErrNoRows) {
		return JournalResponse{}, ErrFarmNotFound
	} else if err != nil {
		return JournalResponse{}, fmt.Errorf("farms: journal farm: %w", err)
	}
	if in.SectionID != nil {
		ok, err := q.JournalSectionOnFarm(ctx, dbq.JournalSectionOnFarmParams{SectionID: *in.SectionID, FarmID: in.FarmID})
		if err != nil {
			return JournalResponse{}, fmt.Errorf("farms: journal section: %w", err)
		}
		if !ok {
			return JournalResponse{}, ErrSectionNotFound
		}
	}
	hi, lo := in.Today, (*timex.Day)(nil)
	if in.CycleID != nil {
		cycles, err := calc.FarmCycles(ctx, db, in.FarmID)
		if err != nil {
			return JournalResponse{}, err
		}
		c, err := pickCycle(cycles, in.CycleID)
		if err != nil {
			return JournalResponse{}, err
		}
		start := c.StartDate
		hi, lo = lastDay(c.Cycle, in.Today), &start
	}
	limit := in.Limit
	if limit <= 0 {
		limit = JournalDefaultLimit
	}

	params := dbq.JournalPageParams{
		FarmID: in.FarmID, SectionID: in.SectionID, Types: in.Types, Hi: hi, Lo: lo, Lim: int32(limit + 1),
	}
	if in.Cursor != nil {
		params.CDate, params.CK, params.CID = &in.Cursor.Date, &in.Cursor.K, &in.Cursor.ID
	}
	rows, err := q.JournalPage(ctx, params)
	if err != nil {
		return JournalResponse{}, fmt.Errorf("farms: journal page: %w", err)
	}

	// Page 1 keeps the rows of the 7-day window; a later page keeps limit rows.
	n := min(len(rows), limit)
	var from timex.Day
	if in.Cursor == nil {
		from = hi.AddDays(-(journalWindowDays - 1))
		for i := range n {
			if rows[i].Date.Before(from) {
				n = i
				break
			}
		}
	}
	res := JournalResponse{Rows: make([]JournalRow, 0, n), AsOf: timex.At(in.Now)}
	for _, r := range rows[:n] {
		row, err := journalRow(ctx, db, in.Principal, r, in.Today)
		if err != nil {
			return JournalResponse{}, err
		}
		res.Rows = append(res.Rows, row)
	}
	if len(rows) > n {
		next := windowCursor(from)
		if n > 0 {
			last := rows[n-1]
			next = JournalCursor{Date: last.Date, K: last.K, ID: last.ID}
		}
		s := next.String()
		res.NextCursor = &s
	}
	return res, nil
}

// Latest is the Rezumat's latest records (§5.13, §7.6, Q10): the LatestRows
// newest Jurnal rows of farmID dated in cycle up to day (the period's last
// day), with no day window; section non-nil keeps the rows touching that
// section (its compartments too for a hall), as the Jurnal's sectionId. p
// and today decide the actions. Never nil.
func Latest(ctx context.Context, db dbq.DBTX, p auth.Principal, farmID uuid.UUID, section *uuid.UUID, cycle calc.Cycle, day, today timex.Day) ([]JournalRow, error) {
	hi := day
	if cycle.EndDate != nil && cycle.EndDate.Before(hi) {
		hi = *cycle.EndDate
	}
	start := cycle.StartDate
	rows, err := dbq.New(db).JournalPage(ctx, dbq.JournalPageParams{
		FarmID: farmID, SectionID: section, Hi: hi, Lo: &start, Lim: LatestRows,
	})
	if err != nil {
		return nil, fmt.Errorf("farms: latest records: %w", err)
	}
	out := make([]JournalRow, 0, len(rows))
	for _, r := range rows {
		row, err := journalRow(ctx, db, p, r, today)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// Journal is the Jurnal of farmID for p (§7.5), read in one snapshot at the
// clock's instant. Errors are envelope errors as the farm page's (M2 D4):
// 403 FARM_FORBIDDEN for a farm outside the caller's farms, 404 NOT_FOUND
// for an owner's unknown farm, a section or a cycle not of the farm.
func (s *Service) Journal(ctx context.Context, in JournalInput) (JournalResponse, error) {
	if !in.Principal.CanSeeFarm(in.FarmID) {
		return JournalResponse{}, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	in.Today, in.Now = timex.DayOf(now), now
	var res JournalResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = BuildJournal(ctx, tx, in)
		return err
	})
	if errors.Is(err, ErrFarmNotFound) || errors.Is(err, ErrSectionNotFound) || errors.Is(err, ErrCycleNotFound) {
		return JournalResponse{}, httpx.NotFound()
	}
	return res, err
}
