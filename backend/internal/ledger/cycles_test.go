package ledger

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// cyFixture is two hand-built farms: A (laying, guide G) and B (growth, no
// guide), one leaf section each, and two series: Seria 2026 (placed 07.10.2025
// at age 0) and Seria 2027 (placed 07.10.2026). Days are 2026 January days
// (today is 20.01.2026, passed explicitly).
type cyFixture struct {
	t            *testing.T
	d            *testdb.DB
	user         uuid.UUID
	farmA, farmB uuid.UUID
	secA, secB   uuid.UUID
	guide        uuid.UUID
	s26, s27     uuid.UUID
}

var (
	cyToday = jan(20)
	s26Age  = calc.SeriesAge{PlacementDate: timex.MustDay(2025, time.October, 7)}
)

func newCyFixture(t *testing.T) *cyFixture {
	t.Helper()
	f := &cyFixture{t: t, d: testdb.New(t)}
	f.user = f.id(`insert into app_user (name, login, password_hash, role) values ('Test', 'test.cycles', 'x', 'owner')`)
	f.guide = f.id(`insert into guide (name, name_key, type) values ('Ross 308 ouat', 'ross 308 ouat', 'laying')`)
	f.farmA = f.id(`insert into farm (name, name_key, type, guide_id) values ('Ferma A', 'ferma a', 'laying', $1)`, f.guide)
	f.farmB = f.id(`insert into farm (name, name_key, type) values ('Ferma B', 'ferma b', 'growth')`)
	f.secA = f.id(`insert into section (farm_id, code) values ($1, 'H1')`, f.farmA)
	f.secB = f.id(`insert into section (farm_id, code) values ($1, 'H1')`, f.farmB)
	f.s26 = f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2026', 'seria 2026', 2026, $1)`,
		timex.MustDay(2025, time.October, 7))
	f.s27 = f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2027', 'seria 2027', 2027, $1)`,
		timex.MustDay(2026, time.October, 7))
	return f
}

func (f *cyFixture) id(sql string, args ...any) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	if err := f.d.App.QueryRow(f.t.Context(), sql+" returning id", args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *cyFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.App.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// entry is a daily-style entry (Zilnic, adjustment) of farm on day with one bird row.
func (f *cyFixture) entry(farm, sec uuid.UUID, day timex.Day, typ string, qty int) {
	f.t.Helper()
	e := f.id(`insert into entry (kind, farm_id, date, source) values ('daily', $1, $2, 'manual')`, farm, day)
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', $5, $6)`,
		e, farm, sec, day, typ, qty)
}

// placement is a Serie placement entry of series on day with qty birds in sec.
func (f *cyFixture) placement(farm, sec, series uuid.UUID, day timex.Day, qty int) {
	f.t.Helper()
	e := f.id(`insert into entry (kind, farm_id, date, series_id, source) values ('placement', $1, $2, $3, 'manual')`,
		farm, day, series)
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'placement', $5)`,
		e, farm, sec, day, qty)
}

// reconcile runs ReconcileCycles in a transaction, as a save does, and commits it.
func (f *cyFixture) reconcile(farm uuid.UUID, from timex.Day) ([]CycleChange, error) {
	f.t.Helper()
	ctx := f.t.Context()
	tx, err := f.d.App.Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	changes, err := ReconcileCycles(ctx, tx, farm, from, cyToday)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		f.t.Fatal(err)
	}
	return changes, nil
}

// mustReconcile is reconcile on a write that must succeed.
func (f *cyFixture) mustReconcile(farm uuid.UUID, from timex.Day) []CycleChange {
	f.t.Helper()
	changes, err := f.reconcile(farm, from)
	if err != nil {
		f.t.Fatalf("ReconcileCycles from %s: %v", from, err)
	}
	return changes
}

// cycRow is one cycle row as the tests compare it.
type cycRow struct {
	ID        uuid.UUID
	Series    uuid.UUID
	Start     timex.Day
	End       *timex.Day
	StartedBy string
	EndedBy   *string
	Guide     *uuid.UUID
}

// cycles reads the farm's cycle rows in start order.
func (f *cyFixture) cycles(farm uuid.UUID) []cycRow {
	f.t.Helper()
	rows, err := f.d.App.Query(f.t.Context(), `select id, series_id, start_date, end_date, started_by::text, ended_by::text, guide_id
		from cycle where farm_id = $1 order by start_date`, farm)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []cycRow
	for rows.Next() {
		var c cycRow
		if err := rows.Scan(&c.ID, &c.Series, &c.Start, &c.End, &c.StartedBy, &c.EndedBy, &c.Guide); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *cyFixture) diffCycles(want []cycRow, farm uuid.UUID) {
	f.t.Helper()
	if diff := cmp.Diff(want, f.cycles(farm), cmp.AllowUnexported(timex.Day{})); diff != "" {
		f.t.Errorf("cycle rows (-want +got):\n%s", diff)
	}
}

func str(s string) *string { return &s }

// openedA is the state after a first placement on jan10: one open auto cycle.
func (f *cyFixture) openedA(t *testing.T) (uuid.UUID, []CycleChange) {
	t.Helper()
	f.placement(f.farmA, f.secA, f.s26, jan(10), 10)
	changes := f.mustReconcile(f.farmA, jan(10))
	if len(changes) != 1 || changes[0].Kind != CycleOpen {
		t.Fatalf("first placement: changes = %+v, want one open", changes)
	}
	return changes[0].CycleID, changes
}

// TestReconcileOpensAutoCycleOnPlacement (D2 rule 5): a placement with no open
// cycle opens an auto cycle on its series, with the farm's guide, and the
// next write with birds on an open cycle changes nothing.
func TestReconcileOpensAutoCycleOnPlacement(t *testing.T) {
	f := newCyFixture(t)
	id, changes := f.openedA(t)
	want := []CycleChange{{Kind: CycleOpen, FarmID: f.farmA, FarmName: "Ferma A", CycleID: id, NewIndex: 0,
		SeriesID: f.s26, SeriesName: "Seria 2026", Date: jan(10), SAPT: calc.SAPT(s26Age, jan(10))}}
	if diff := cmp.Diff(want, changes, cmp.AllowUnexported(timex.Day{})); diff != "" {
		t.Errorf("changes (-want +got):\n%s", diff)
	}
	f.diffCycles([]cycRow{{ID: id, Series: f.s26, Start: jan(10), StartedBy: "auto", Guide: &f.guide}}, f.farmA)

	f.placement(f.farmA, f.secA, f.s26, jan(15), 5)
	if got := f.mustReconcile(f.farmA, jan(15)); len(got) != 0 {
		t.Errorf("a placement on an open cycle changed %+v", got)
	}
}

// TestReconcileClosesWhenEmptied (rule 3): the first day with farm total 0
// after the cycle held birds closes an auto cycle with ended_by emptied.
func TestReconcileClosesWhenEmptied(t *testing.T) {
	f := newCyFixture(t)
	id, _ := f.openedA(t)
	f.entry(f.farmA, f.secA, jan(12), "mortality", -10)
	changes := f.mustReconcile(f.farmA, jan(12))
	want := []CycleChange{{Kind: CycleClose, FarmID: f.farmA, FarmName: "Ferma A", CycleID: id, NewIndex: -1,
		SeriesID: f.s26, SeriesName: "Seria 2026", Date: jan(12), SAPT: calc.SAPT(s26Age, jan(12))}}
	if diff := cmp.Diff(want, changes, cmp.AllowUnexported(timex.Day{})); diff != "" {
		t.Errorf("changes (-want +got):\n%s", diff)
	}
	f.diffCycles([]cycRow{{ID: id, Series: f.s26, Start: jan(10), End: ptrDay(jan(12)), StartedBy: "auto",
		EndedBy: str("emptied"), Guide: &f.guide}}, f.farmA)
}

// TestReconcileMoveEnd (rule 3): a correction that puts birds back on the
// emptied day moves the end to the next empty day.
func TestReconcileMoveEnd(t *testing.T) {
	f := newCyFixture(t)
	id, _ := f.openedA(t)
	f.entry(f.farmA, f.secA, jan(12), "mortality", -10)
	f.mustReconcile(f.farmA, jan(12))
	f.entry(f.farmA, f.secA, jan(12), "adjustment", 3) // the day is no longer empty
	f.entry(f.farmA, f.secA, jan(14), "mortality", -3) // the next empty day
	changes := f.mustReconcile(f.farmA, jan(12))
	if len(changes) != 1 || changes[0].Kind != CycleMoveEnd || changes[0].Date != jan(14) ||
		changes[0].OldEnd == nil || *changes[0].OldEnd != jan(12) || changes[0].CycleID != id {
		t.Fatalf("changes = %+v, want one move_end of cycle %s from 12.01 to 14.01", changes, id)
	}
	f.diffCycles([]cycRow{{ID: id, Series: f.s26, Start: jan(10), End: ptrDay(jan(14)), StartedBy: "auto",
		EndedBy: str("emptied"), Guide: &f.guide}}, f.farmA)
}

// TestReconcileReopens (rule 4): birds on the emptied day reopen the cycle
// when no later cycle is in the way.
func TestReconcileReopens(t *testing.T) {
	f := newCyFixture(t)
	id, _ := f.openedA(t)
	f.entry(f.farmA, f.secA, jan(12), "mortality", -10)
	f.mustReconcile(f.farmA, jan(12))
	f.entry(f.farmA, f.secA, jan(12), "adjustment", 5)
	changes := f.mustReconcile(f.farmA, jan(12))
	if len(changes) != 1 || changes[0].Kind != CycleReopen || changes[0].OldEnd == nil || *changes[0].OldEnd != jan(12) {
		t.Fatalf("changes = %+v, want one reopen of the cycle ended 12.01", changes)
	}
	f.diffCycles([]cycRow{{ID: id, Series: f.s26, Start: jan(10), StartedBy: "auto", Guide: &f.guide}}, f.farmA)
}

// TestReconcileReopenBlocked (rule 4, §6.4 step 4): the reopen would run into
// a later cycle, so the write is refused and no row changes.
func TestReconcileReopenBlocked(t *testing.T) {
	f := newCyFixture(t)
	f.openedA(t)
	f.entry(f.farmA, f.secA, jan(12), "mortality", -10)
	f.mustReconcile(f.farmA, jan(12))
	f.entry(f.farmA, f.secA, jan(12), "adjustment", 5)
	f.id(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason)
		values ($1, $2, $3, 'manual', 'Motiv test')`, f.s27, f.farmA, jan(15))
	before := f.cycles(f.farmA)

	_, err := f.reconcile(f.farmA, jan(12))
	var blocked *ReopenBlockedError
	if !errors.As(err, &blocked) {
		t.Fatalf("err = %v, want a *ReopenBlockedError", err)
	}
	if blocked.NextStart != jan(15) || blocked.SeriesName != "Seria 2026" || blocked.FarmName != "Ferma A" {
		t.Errorf("ReopenBlockedError = %+v, want the later start 15.01 of Seria 2026 at Ferma A", *blocked)
	}
	if diff := cmp.Diff(before, f.cycles(f.farmA), cmp.AllowUnexported(timex.Day{})); diff != "" {
		t.Errorf("a refused reopen changed the cycles (-before +after):\n%s", diff)
	}
}

// TestReconcileRemovesAutoCycleThatNeverHeldBirds (rule 4, Q2 d): the undo of
// the write that opened an auto cycle deletes the cycle.
func TestReconcileRemovesAutoCycleThatNeverHeldBirds(t *testing.T) {
	f := newCyFixture(t)
	f.openedA(t)
	f.exec(`update entry set deleted_at = $1, deleted_by = $2 where farm_id = $3`, testdb.Now(), f.user, f.farmA)
	changes := f.mustReconcile(f.farmA, jan(10))
	if len(changes) != 1 || changes[0].Kind != CycleRemove || changes[0].Date != jan(10) {
		t.Fatalf("changes = %+v, want one remove from 10.01", changes)
	}
	f.diffCycles(nil, f.farmA)
}

// TestReconcileOverlapRefused (§6.4 step 5): an inflow opens a cycle that would
// run into a later manual cycle; the write is refused and nothing is written.
func TestReconcileOverlapRefused(t *testing.T) {
	f := newCyFixture(t)
	f.placement(f.farmA, f.secA, f.s26, jan(10), 10)
	f.id(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason)
		values ($1, $2, $3, 'manual', 'Motiv test')`, f.s27, f.farmA, jan(15))
	before := f.cycles(f.farmA)

	if _, err := f.reconcile(f.farmA, jan(10)); !errors.Is(err, ErrCycleOverlap) {
		t.Fatalf("err = %v, want ErrCycleOverlap", err)
	}
	if diff := cmp.Diff(before, f.cycles(f.farmA), cmp.AllowUnexported(timex.Day{})); diff != "" {
		t.Errorf("a refused open changed the cycles (-before +after):\n%s", diff)
	}
}

// TestReconcileOpensFromAnotherFarmsTransfer (rule 5): a transfer in from
// another farm opens an auto cycle on the source farm's series, with the
// receiving farm's guide.
func TestReconcileOpensFromAnotherFarmsTransfer(t *testing.T) {
	f := newCyFixture(t)
	f.placement(f.farmB, f.secB, f.s26, jan(1), 20)
	if got := f.mustReconcile(f.farmB, jan(1)); len(got) != 1 || got[0].Kind != CycleOpen {
		t.Fatalf("source farm: changes = %+v, want its own open", got)
	}
	tr := f.id(`insert into entry (kind, farm_id, peer_farm_id, date, source) values ('transfer', $1, $2, $3, 'manual')`,
		f.farmB, f.farmA, jan(5))
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'transfer', -5)`,
		tr, f.farmB, f.secB, jan(5))
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'transfer', 5)`,
		tr, f.farmA, f.secA, jan(5))

	changes := f.mustReconcile(f.farmA, jan(5))
	if len(changes) != 1 || changes[0].Kind != CycleOpen || changes[0].SeriesID != f.s26 || changes[0].Date != jan(5) {
		t.Fatalf("changes = %+v, want one open of Seria 2026 on 05.01", changes)
	}
	f.diffCycles([]cycRow{{ID: changes[0].CycleID, Series: f.s26, Start: jan(5), StartedBy: "auto", Guide: &f.guide}}, f.farmA)
}

// TestReconcileFailureWritesNothing: a cancelled context fails the read and
// returns an error, never a plan.
func TestReconcileFailureWritesNothing(t *testing.T) {
	f := newCyFixture(t)
	f.placement(f.farmA, f.secA, f.s26, jan(10), 10)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	changes, err := ReconcileCycles(ctx, f.d.App, f.farmA, jan(10), cyToday)
	if err == nil || changes != nil {
		t.Fatalf("ReconcileCycles on a cancelled context = %v, %v; want nil and an error", changes, err)
	}
	f.diffCycles(nil, f.farmA)
}

func ptrDay(d timex.Day) *timex.Day { return &d }
