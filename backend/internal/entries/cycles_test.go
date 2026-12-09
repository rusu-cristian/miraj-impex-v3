package entries

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The cycle side of a Zilnic save (M7-D3): on a hand-built farm with one
// section of 10 ♀ placed 01.11.2026 in an open auto cycle, a mortality of 10
// on the day closes the cycle; deleting or lowering that save reopens it.

var (
	cycNov1  = timex.MustDay(2026, time.November, 1)
	cycNov10 = timex.MustDay(2026, time.November, 10)
	cycNov12 = timex.MustDay(2026, time.November, 12)
)

type cycleFixture struct {
	*saveFixture
	svc   *Service
	h1    uuid.UUID // the farm's only section, a leaf of 10 ♀ from 01.11.2026
	cycle uuid.UUID // the farm's open auto cycle, Seria 2026 from 01.11.2026
}

func newCycleFixture(t *testing.T) *cycleFixture {
	t.Helper()
	f := &cycleFixture{saveFixture: newSaveFixture(t)}
	f.svc = NewService(db.NewStore(f.d.App), f.d.Clock)
	series := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2026', 'seria 2026', 2026, $1) returning id`, cycNov1)
	f.cycle = f.id(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto') returning id`,
		series, f.farmA, cycNov1)
	f.h1 = f.id(`insert into section (farm_id, code) values ($1, 'H1') returning id`, f.farmA)
	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`,
		f.farmA, cycNov1, series)
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'placement', 10)`,
		placement, f.farmA, f.h1, cycNov1)
	return f
}

func (f *cycleFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.App.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// zilnic is the Zilnic values of H1 on day: mortality n ♀ (0 = no losses).
func (f *cycleFixture) zilnic(day timex.Day, n int64) DailyValues {
	return DailyValues{FarmID: f.farmA, Date: day, Sections: []DailySection{{SectionID: f.h1, F: &DailySex{Mortality: dnum(n)}}}}
}

// save runs a Zilnic save of mortality n on day by Ion (dry or not).
func (f *cycleFixture) save(day timex.Day, n int64, dry bool) (Result, error) {
	f.t.Helper()
	return f.svc.CreateDaily(context.Background(), f.ion, DailyCreateRequest{
		WriteMeta: httpx.WriteMeta{DryRun: dry}, DailyValues: f.zilnic(day, n),
	})
}

// entryRef reads the entry a save answered (its id and version).
func (f *cycleFixture) entryRef(res Result) httpx.EntryRef {
	f.t.Helper()
	var body struct {
		Entry httpx.EntryRef `json:"entry"`
	}
	if err := json.Unmarshal(res.Body, &body); err != nil {
		f.t.Fatal(err)
	}
	return body.Entry
}

// cycleRow is the farm's cycle: its end date and ended_by ("" when open).
func (f *cycleFixture) cycleRow() (end, endedBy string) {
	f.t.Helper()
	var e, b *string
	if err := f.d.App.QueryRow(context.Background(), `select end_date::text, ended_by::text from cycle where id = $1`,
		f.cycle).Scan(&e, &b); err != nil {
		f.t.Fatal(err)
	}
	if e != nil {
		end = *e
	}
	if b != nil {
		endedBy = *b
	}
	return end, endedBy
}

// cycleAudit counts the audit rows of action and reports whether all have no user.
func (f *cycleFixture) cycleAudit(action string) (n int, systemOnly bool) {
	f.t.Helper()
	if err := f.d.App.QueryRow(context.Background(),
		`select count(*), coalesce(bool_and(user_id is null), true) from audit_log where action = $1::audit_action`, action).Scan(&n, &systemOnly); err != nil {
		f.t.Fatal(err)
	}
	return n, systemOnly
}

// liveCount counts the live events of typ on the farm A.
func (f *cycleFixture) liveCount(typ string) int {
	f.t.Helper()
	var n int
	if err := f.d.App.QueryRow(context.Background(),
		`select count(*) from live_event where type = $1 and farm_ids = array[$2::uuid]`, typ, f.farmA).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestZilnicMortalityClosesCycle(t *testing.T) {
	f := newCycleFixture(t)
	res, err := f.save(testdb.Today, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 201 {
		t.Fatalf("status %d", res.Status)
	}
	if end, by := f.cycleRow(); end != "2026-11-18" || by != "emptied" {
		t.Errorf("cycle end %q ended_by %q, want 2026-11-18 emptied", end, by)
	}
	if n, system := f.cycleAudit("cycle_auto_close"); n != 1 || !system {
		t.Errorf("cycle_auto_close rows %d, user null %v; want 1 system row", n, system)
	}
	var summary string
	if err := f.d.App.QueryRow(context.Background(), `select summary from audit_log where action = 'cycle_auto_close'`).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if summary != messages.JournalCycleEnd("Seria 2026") {
		t.Errorf("summary %q", summary)
	}
	if n := f.liveCount(live.TypeCycleClosed); n != 1 {
		t.Errorf("cycle.closed events %d, want 1", n)
	}
	if n := f.liveCount(live.TypeCycleOpened); n != 0 {
		t.Errorf("cycle.opened events %d, want 0", n)
	}
}

func TestDryRunPreviewsCycleClose(t *testing.T) {
	f := newCycleFixture(t)
	before := f.rows()
	res, err := f.save(testdb.Today, 10, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 {
		t.Fatalf("dry run status %d", res.Status)
	}
	var dry DryRunResponse
	if err := json.Unmarshal(res.Body, &dry); err != nil {
		t.Fatal(err)
	}
	want := []Effect{{Farm: "Hîrbovăț", Line: messages.EffectCycleClosed("Hîrbovăț", 3), Sub: messages.EffectFarmToZero(), Cycle: "close"}}
	if !slices.Equal(dry.Effects, want) || len(dry.Refusals) != 0 {
		t.Errorf("effects %+v refusals %+v, want %+v", dry.Effects, dry.Refusals, want)
	}
	if got := f.rows(); got != before {
		t.Errorf("a dry run wrote rows: %v → %v", before, got)
	}
	if end, _ := f.cycleRow(); end != "" {
		t.Errorf("a dry run closed the cycle at %s", end)
	}
}

func TestDeleteReopensCycle(t *testing.T) {
	f := newCycleFixture(t)
	res, err := f.save(testdb.Today, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DeleteEntry(context.Background(), f.ion, f.entryRef(res).ID, DeleteRequest{}); err != nil {
		t.Fatal(err)
	}
	if end, by := f.cycleRow(); end != "" || by != "" {
		t.Errorf("cycle end %q ended_by %q after the delete, want open", end, by)
	}
	if n, system := f.cycleAudit("cycle_reopen"); n != 1 || !system {
		t.Errorf("cycle_reopen rows %d, user null %v; want 1 system row", n, system)
	}
	if n := f.liveCount(live.TypeCycleReopened); n != 1 {
		t.Errorf("cycle.reopened events %d, want 1", n)
	}
}

func TestCorrectionReopensCycle(t *testing.T) {
	f := newCycleFixture(t)
	res, err := f.save(testdb.Today, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	ref := f.entryRef(res)
	if _, err := f.svc.UpdateDaily(context.Background(), f.ion, ref.ID, DailyUpdateRequest{
		IfVersion: ref.Version, Values: f.zilnic(testdb.Today, 9),
	}); err != nil {
		t.Fatal(err)
	}
	if end, by := f.cycleRow(); end != "" || by != "" {
		t.Errorf("cycle end %q ended_by %q after the correction to 9, want open", end, by)
	}
	if n, _ := f.cycleAudit("cycle_reopen"); n != 1 {
		t.Errorf("cycle_reopen rows %d, want 1", n)
	}
	if n := f.liveCount(live.TypeCycleReopened); n != 1 {
		t.Errorf("cycle.reopened events %d, want 1", n)
	}
}

// A correction that would reopen a closed cycle while the farm has a later one
// is refused before any write: 422 with the §6.4 sentence, in the dry run's
// refusals too (CycleReopenBlocked).
func TestReopenBlockedRefusesCorrection(t *testing.T) {
	f := newCycleFixture(t)
	res, err := f.save(cycNov10, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	ref := f.entryRef(res)
	if end, by := f.cycleRow(); end != "2026-11-10" || by != "emptied" {
		t.Fatalf("cycle end %q ended_by %q after the save, want 2026-11-10 emptied", end, by)
	}
	// A manual cycle from 12.11.2026 in the same series (D201): the farm has a later cycle.
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason, created_by)
		values ((select series_id from cycle where id = $1), $2, $3, 'manual', 'Test', $4)`, f.cycle, f.farmA, cycNov12, f.ion.UserID)

	want := messages.CycleReopenBlocked(messages.ActionSave, "Seria 2026", "Hîrbovăț", cycNov12)
	dry, err := f.svc.UpdateDaily(context.Background(), f.ion, ref.ID, DailyUpdateRequest{
		IfVersion: ref.Version, Values: f.zilnic(cycNov10, 9), DryRun: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var preview CorrectionPreview
	if err := json.Unmarshal(dry.Body, &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Refusals) != 1 || preview.Refusals[0].Message != want {
		t.Errorf("dry run refusals %+v, want one with %q", preview.Refusals, want)
	}

	_, err = f.svc.UpdateDaily(context.Background(), f.ion, ref.ID, DailyUpdateRequest{
		IfVersion: ref.Version, Values: f.zilnic(cycNov10, 9),
	})
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 422 || he.Code != httpx.CodeRefused || he.Message != want {
		t.Fatalf("save error %v, want 422 REFUSED %q", err, want)
	}
	if len(he.Refusals) != 1 || he.Refusals[0].Message != want {
		t.Errorf("save refusals %+v, want one with %q", he.Refusals, want)
	}
	if end, by := f.cycleRow(); end != "2026-11-10" || by != "emptied" {
		t.Errorf("the refused correction changed the cycle: end %q ended_by %q", end, by)
	}
	if n, _ := f.cycleAudit("cycle_reopen"); n != 0 {
		t.Errorf("cycle_reopen rows %d after a refusal, want 0", n)
	}
}

// TestCycleEffects covers each planned change's effect line and event, and
// that a move of the end has neither.
func TestCycleEffects(t *testing.T) {
	farm := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	cycle := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	series := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	for _, tc := range []struct {
		name    string
		change  ledger.CycleChange
		effect  []Effect
		event   string
		summary string
		action  dbq.AuditAction
	}{
		{"close", ledger.CycleChange{Kind: ledger.CycleClose, FarmID: farm, FarmName: "Telița", CycleID: cycle, SeriesID: series, SeriesName: "Seria 2026", Date: cycNov10, SAPT: 21},
			[]Effect{{Farm: "Telița", Line: "Ciclu închis la Telița, sapt. 21", Sub: "ferma ajunge la 0 păsări", Cycle: "close"}},
			live.TypeCycleClosed, messages.JournalCycleEnd("Seria 2026"), dbq.AuditActionCycleAutoClose},
		{"open", ledger.CycleChange{Kind: ledger.CycleOpen, FarmID: farm, FarmName: "Telița", CycleID: cycle, SeriesID: series, SeriesName: "Seria 2026", Date: cycNov10, SAPT: 59},
			[]Effect{{Farm: "Telița", Line: "Ciclu nou la Telița, sapt. 59", Sub: "ferma e goală", Cycle: "open"}},
			live.TypeCycleOpened, messages.JournalCycleStart("Seria 2026"), dbq.AuditActionCycleAutoOpen},
		{"reopen", ledger.CycleChange{Kind: ledger.CycleReopen, FarmID: farm, FarmName: "Telița", CycleID: cycle, SeriesID: series, SeriesName: "Seria 2026", Date: cycNov10, SAPT: 21},
			[]Effect{{Farm: "Telița", Line: "Ciclu redeschis la Telița, sapt. 21", Sub: "ferma nu mai ajunge la 0 păsări", Cycle: "open"}},
			live.TypeCycleReopened, messages.JournalCycleReopened("Seria 2026"), dbq.AuditActionCycleReopen},
		{"remove", ledger.CycleChange{Kind: ledger.CycleRemove, FarmID: farm, FarmName: "Telița", CycleID: cycle, SeriesID: series, SeriesName: "Seria 2026", Date: cycNov10, SAPT: 1},
			[]Effect{{Farm: "Telița", Line: "Ciclu anulat la Telița, sapt. 1", Sub: "ferma rămâne goală", Cycle: "close"}},
			live.TypeCycleClosed, messages.JournalCycleRemoved("Seria 2026"), dbq.AuditActionCycleAutoClose},
		{"move_end", ledger.CycleChange{Kind: ledger.CycleMoveEnd, FarmID: farm, FarmName: "Telița", CycleID: cycle, SeriesID: series, SeriesName: "Seria 2026", Date: cycNov10, SAPT: 21},
			nil, live.TypeCycleClosed, messages.JournalCycleEnd("Seria 2026"), dbq.AuditActionCycleAutoClose},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changes := []ledger.CycleChange{tc.change}
			if got := cycleEffects(changes); !slices.Equal(got, tc.effect) {
				t.Errorf("effects %+v, want %+v", got, tc.effect)
			}
			wantLines := []string{}
			for _, e := range tc.effect {
				wantLines = append(wantLines, e.Line)
			}
			if got := cycleLines(changes); !slices.Equal(got, wantLines) {
				t.Errorf("lines %q, want %q", got, wantLines)
			}
			ev := cycleEvent(tc.change)
			if ev.Type != tc.event || !slices.Equal(ev.FarmIDs, []uuid.UUID{farm}) {
				t.Errorf("event %s %v, want %s [%s]", ev.Type, ev.FarmIDs, tc.event, farm)
			}
			row := cycleAuditRow(tc.change, testdb.Now())
			if row.Action != tc.action || row.Entity != "cycle" || row.EntityID != cycle || row.UserID != nil ||
				row.Summary == nil || *row.Summary != tc.summary || !slices.Equal(row.RecordTypes, []string{"ciclu"}) {
				t.Errorf("audit row %+v, want action %s summary %q, no user", row, tc.action, tc.summary)
			}
		})
	}
}

// TestMoveFarmEffects are the S9 and S10 effect lines (§7.8): a farm with a
// cycle change gets its effects; a farm without one says its cycle continues,
// with the birds left when it lost some.
func TestMoveFarmEffects(t *testing.T) {
	hirb := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	tel := uuid.MustParse("11111111-1111-1111-1111-111111111112")
	cycle := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	series := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	hirbEnd := func(f, m int) MoveFarm {
		return MoveFarm{ID: hirb, Name: "Hîrbovăț", Lost: true, After: calc.PerSex[int]{F: f, M: m}, SAPT: 59}
	}
	telOpen := ledger.CycleChange{Kind: ledger.CycleOpen, FarmID: tel, FarmName: "Telița", CycleID: cycle, SeriesID: series,
		SeriesName: "Seria 2026", Date: timex.MustDay(2026, time.November, 18), SAPT: 59}
	hirbClose := ledger.CycleChange{Kind: ledger.CycleClose, FarmID: hirb, FarmName: "Hîrbovăț", CycleID: cycle, SeriesID: series,
		SeriesName: "Seria 2026", Date: timex.MustDay(2026, time.November, 18), SAPT: 59}

	for _, tc := range []struct {
		name    string
		farms   []MoveFarm
		changes []ledger.CycleChange
		want    []Effect
	}{
		{"S9 ciclu nou: continues at the out farm, opens at the in farm",
			[]MoveFarm{hirbEnd(12086, 789), {ID: tel, Name: "Telița", SAPT: 59}}, []ledger.CycleChange{telOpen},
			[]Effect{
				{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 59", Sub: "rămân ♀ 12" + fmtx.ThinSpace + "086 · ♂ 789", Cycle: "continue"},
				{Farm: "Telița", Line: "Ciclu nou la Telița, sapt. 59", Sub: "ferma e goală", Cycle: "open"},
			}},
		{"S10 confirmare: the emptied farm closes its cycle, nothing left",
			[]MoveFarm{{ID: hirb, Name: "Hîrbovăț", Lost: true, After: calc.PerSex[int]{}, SAPT: 59}}, []ledger.CycleChange{hirbClose},
			[]Effect{{Farm: "Hîrbovăț", Line: "Ciclu închis la Hîrbovăț, sapt. 59", Sub: "ferma ajunge la 0 păsări", Cycle: "close"}}},
		{"S10 partială: the cycle continues with the birds left",
			[]MoveFarm{hirbEnd(12561, 794)}, nil,
			[]Effect{{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 59", Sub: "rămân ♀ 12" + fmtx.ThinSpace + "561 · ♂ 794", Cycle: "continue"}}},
		{"a farm that did not lose birds has no sub line",
			[]MoveFarm{{ID: hirb, Name: "Hîrbovăț", After: calc.PerSex[int]{F: 1, M: 1}, SAPT: 59}}, nil,
			[]Effect{{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 59", Cycle: "continue"}}},
		{"no farms", nil, nil, []Effect{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := moveFarmEffects(tc.farms, tc.changes); !slices.Equal(got, tc.want) {
				t.Errorf("effects %+v\nwant     %+v", got, tc.want)
			}
		})
	}
}

// TestNewMoveDryRunLists: nil effects, warnings and refusals are [] in JSON; a
// nil sections list and a nil confirm are omitted.
func TestNewMoveDryRunLists(t *testing.T) {
	b, err := json.Marshal(NewMoveDryRun(nil, nil, nil, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"effects":[],"warnings":[],"refusals":[]}`; string(b) != want {
		t.Errorf("dry run JSON %s, want %s", b, want)
	}
	dialog := &httpx.Dialog{Title: "t", Body: "b"}
	b, err = json.Marshal(NewMoveDryRun(nil, []MoveSection{}, nil, nil, dialog))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"effects":[],"sections":[],"warnings":[],"refusals":[],"confirm":{"title":"t","body":"b"}}`; string(b) != want {
		t.Errorf("dry run JSON with confirm %s, want %s", b, want)
	}
}

// A save whose inflow would open an auto cycle that cannot close before a later
// cycle of the farm (ErrCycleOverlap, §6.4 step 5) is refused: 422 with the
// overlap sentence (CycleOverlap, proposed), in the dry run's refusals too, and
// no row changes.
func TestCycleOverlapRefusesSave(t *testing.T) {
	sf := newSaveFixture(t)
	f := &cycleFixture{saveFixture: sf, svc: NewService(db.NewStore(sf.d.App), sf.d.Clock)}
	series := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2026', 'seria 2026', 2026, $1) returning id`, cycNov10)
	f.h1 = f.id(`insert into section (farm_id, code) values ($1, 'H1') returning id`, f.farmA)
	// The inflow: 10 ♀ placed on 10.11.2026 in Seria 2026, with no cycle yet.
	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`,
		f.farmA, cycNov10, series)
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'placement', 10)`,
		placement, f.farmA, f.h1, cycNov10)
	// A manual cycle from 12.11.2026: the gap 10.11–11.11 is all the new cycle may use.
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason, created_by)
		values ($1, $2, $3, 'manual', 'Test', $4)`, series, f.farmA, cycNov12, f.ion.UserID)
	before := f.rows()

	want := messages.CycleOverlap(messages.ActionSave)
	dry, err := f.save(cycNov10, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	var preview DryRunResponse
	if err := json.Unmarshal(dry.Body, &preview); err != nil {
		t.Fatal(err)
	}
	if dry.Status != 200 || len(preview.Refusals) != 1 || preview.Refusals[0].Message != want {
		t.Errorf("dry run %d refusals %+v, want one with %q", dry.Status, preview.Refusals, want)
	}

	_, err = f.save(cycNov10, 1, false)
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != 422 || he.Code != httpx.CodeRefused || he.Message != want {
		t.Fatalf("save error %v, want 422 REFUSED %q", err, want)
	}
	if len(he.Refusals) != 1 || he.Refusals[0].Message != want {
		t.Errorf("save refusals %+v, want one with %q", he.Refusals, want)
	}
	if got := f.rows(); got != before {
		t.Errorf("a refused save changed rows: %v → %v", before, got)
	}
	if n, _ := f.cycleAudit("cycle_auto_open"); n != 0 {
		t.Errorf("cycle_auto_open rows %d after a refusal, want 0", n)
	}
	if n := f.count("cycle"); n != 1 {
		t.Errorf("cycle rows %d, want only the manual one", n)
	}
}
