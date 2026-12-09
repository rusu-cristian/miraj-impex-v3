package farms_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// manualSeed is the seed's facts the manual cycle tests use (SPEC §5.3, the
// boards): Hîrbovăț (laying, open Seria 2026 from 22.02.2026, last record
// 18.11.2026), Telița (growth, no open cycle, its last cycle ended 28.02.2026),
// Seria 2026 (active) and Seria 2025 (closed), the owner.
type manualSeed struct {
	d         *testdb.DB
	svc       *farms.Service
	owner     auth.Principal
	hirbovat  uuid.UUID
	telita    uuid.UUID
	series26  uuid.UUID
	series25  uuid.UUID
	guideLay  uuid.UUID // Hîrbovăț's guide, "Ross 308 ouat"
	guideGrow uuid.UUID // Telița's guide, "Ross 308 creștere"
}

func newManualSeed(t *testing.T) manualSeed {
	t.Helper()
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	s := manualSeed{d: d, svc: farms.NewService(db.NewStore(d.App), d.Clock)}
	must := func(sql string, dst any, args ...any) {
		t.Helper()
		if err := d.App.QueryRow(ctx, sql, args...).Scan(dst); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	must(`select id from farm where name_key = 'hirbovat'`, &s.hirbovat)
	must(`select id from farm where name_key = 'telita'`, &s.telita)
	must(`select guide_id from farm where id = $1`, &s.guideLay, s.hirbovat)
	must(`select guide_id from farm where id = $1`, &s.guideGrow, s.telita)
	must(`select id from series where name = 'Seria 2026'`, &s.series26)
	must(`select id from series where name = 'Seria 2025'`, &s.series25)
	must(`select id from app_user where role = 'owner' order by created_at, id limit 1`, &s.owner.UserID)
	s.owner.Role = auth.Owner
	return s
}

func (s manualSeed) start(t *testing.T, farm uuid.UUID, p auth.Principal, req farms.CycleNewRequest) (entries.Result, error) {
	t.Helper()
	return s.svc.NewCycle(t.Context(), p, farm, req)
}

func (s manualSeed) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := s.d.App.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// envelopeErr is err as the envelope error it must be.
func envelopeErr(t *testing.T, err error) *httpx.Error {
	t.Helper()
	var he *httpx.Error
	if !errors.As(err, &he) {
		t.Fatalf("want an envelope error, got %v", err)
	}
	return he
}

func manualDay(y int, m time.Month, d int) timex.Day { return timex.MustDay(y, m, d) }

func ptr[T any](v T) *T { return &v }

// manualReq is a manual start on date with the Motiv "Ciclu nou".
func manualReq(date timex.Day, guide *uuid.UUID) farms.CycleNewRequest {
	return farms.CycleNewRequest{Date: &date, GuideID: guide, Reason: ptr("Ciclu nou")}
}

// TestManualCycleDryRunHirbovat: the S4 preview on 18.11.2026 with the farm's
// guide: the two effect lines and the close line, and nothing written.
func TestManualCycleDryRunHirbovat(t *testing.T) {
	s := newManualSeed(t)
	cycles := s.count(t, `select count(*) from cycle where farm_id = $1`, s.hirbovat)
	events := s.count(t, `select count(*) from live_event`)

	req := manualReq(manualDay(2026, time.November, 18), ptr(s.guideLay))
	req.DryRun = true
	res, err := s.start(t, s.hirbovat, s.owner, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 {
		t.Fatalf("status %d, want 200", res.Status)
	}
	var dry entries.DryRunResponse
	if err := json.Unmarshal(res.Body, &dry); err != nil {
		t.Fatal(err)
	}
	want := []entries.Effect{
		{Farm: "Hîrbovăț", Line: "Ciclu nou la Hîrbovăț · Seria 2026 · sapt. 59 de la 18.11.2026", Sub: "SAPT 59 · ciclu nou din 18.11.2026", Cycle: "open"},
		{Farm: "Hîrbovăț", Line: "Ciclul curent (sapt. 59) se închide pe 18.11.2026. Săptămâna rămâne cea de vârstă a păsărilor.", Cycle: "close"},
	}
	if len(dry.Effects) != len(want) {
		t.Fatalf("effects %+v, want %+v", dry.Effects, want)
	}
	for i := range want {
		if dry.Effects[i] != want[i] {
			t.Fatalf("effect %d %+v, want %+v", i, dry.Effects[i], want[i])
		}
	}
	if len(dry.Refusals) != 0 || len(dry.Warnings) != 0 {
		t.Fatalf("refusals %v warnings %v", dry.Refusals, dry.Warnings)
	}
	if n := s.count(t, `select count(*) from cycle where farm_id = $1`, s.hirbovat); n != cycles {
		t.Fatalf("dry run wrote cycle rows: %d, was %d", n, cycles)
	}
	if n := s.count(t, `select count(*) from live_event`); n != events {
		t.Fatalf("dry run wrote %d live events", n-events)
	}
}

// TestManualCycleSaveHirbovat: the save closes the open cycle on 17.11.2026
// (manual), opens the new one on 18.11.2026 (manual, Motiv, guide, author),
// writes one cycle_start audit row and cycle.closed then cycle.opened.
func TestManualCycleSaveHirbovat(t *testing.T) {
	s := newManualSeed(t)
	var openID uuid.UUID
	if err := s.d.App.QueryRow(t.Context(), `select id from cycle where farm_id = $1 and end_date is null`, s.hirbovat).Scan(&openID); err != nil {
		t.Fatal(err)
	}
	var events int
	if err := s.d.App.QueryRow(t.Context(), `select coalesce(max(id), 0) from live_event`).Scan(&events); err != nil {
		t.Fatal(err)
	}

	res, err := s.start(t, s.hirbovat, s.owner, manualReq(manualDay(2026, time.November, 18), ptr(s.guideLay)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 201 {
		t.Fatalf("status %d, want 201", res.Status)
	}
	var out farms.CycleNewResponse
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatal(err)
	}
	if out.Closed == nil || out.Closed.ID != openID || out.Closed.EndDate != manualDay(2026, time.November, 17) {
		t.Fatalf("closed %+v, want %s ending 17.11.2026", out.Closed, openID)
	}
	if out.Cycle.Series.Name != "Seria 2026" || out.Cycle.Sapt != 59 || out.Cycle.Guide == nil || out.Cycle.Guide.ID != s.guideLay {
		t.Fatalf("cycle %+v", out.Cycle)
	}

	var endDate, endedBy string
	if err := s.d.App.QueryRow(t.Context(), `select end_date::text, ended_by::text from cycle where id = $1`, openID).Scan(&endDate, &endedBy); err != nil {
		t.Fatal(err)
	}
	if endDate != "2026-11-17" || endedBy != "manual" {
		t.Fatalf("closed cycle %s %s, want 2026-11-17 manual", endDate, endedBy)
	}
	var startDate, startedBy, reason, createdBy string
	var guide *string
	if err := s.d.App.QueryRow(t.Context(),
		`select start_date::text, started_by::text, start_reason, guide_id::text, created_by::text from cycle where id = $1`,
		out.Cycle.ID).Scan(&startDate, &startedBy, &reason, &guide, &createdBy); err != nil {
		t.Fatal(err)
	}
	if startDate != "2026-11-18" || startedBy != "manual" || reason != "Ciclu nou" || guide == nil || *guide != s.guideLay.String() ||
		createdBy != s.owner.UserID.String() {
		t.Fatalf("new cycle %s %s %q guide %v by %s", startDate, startedBy, reason, guide, createdBy)
	}

	var action, auditReason, summary string
	var recordTypes, farmIDs []string
	var recordDate, oldValues, newValues string
	if err := s.d.App.QueryRow(t.Context(),
		`select action::text, reason, summary, record_types, farm_ids::text[], record_date::text,
		        old_values::text, new_values::text
		   from audit_log where entity_id = $1`, out.Cycle.ID).Scan(
		&action, &auditReason, &summary, &recordTypes, &farmIDs, &recordDate, &oldValues, &newValues); err != nil {
		t.Fatal(err)
	}
	if action != "cycle_start" || auditReason != "Ciclu nou" || summary != messages.JournalCycleStart("Seria 2026") ||
		len(recordTypes) != 1 || recordTypes[0] != "ciclu" || len(farmIDs) != 1 || farmIDs[0] != s.hirbovat.String() ||
		recordDate != "2026-11-18" {
		t.Fatalf("audit %s %q %q %v %v %s", action, auditReason, summary, recordTypes, farmIDs, recordDate)
	}
	var oldV, newV map[string]any
	if err := json.Unmarshal([]byte(oldValues), &oldV); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(newValues), &newV); err != nil {
		t.Fatal(err)
	}
	if oldV["closedCycleId"] != openID.String() || oldV["endDate"] != "2026-11-17" ||
		newV["cycleId"] != out.Cycle.ID.String() || newV["startDate"] != "2026-11-18" || newV["guideId"] != s.guideLay.String() {
		t.Fatalf("audit values old %v new %v", oldV, newV)
	}

	rows, err := s.d.App.Query(t.Context(),
		`select type, farm_ids::text[] from live_event where id > $1 and type like 'cycle.%' order by id`, events)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var types []string
	for rows.Next() {
		var typ string
		var farmIDs []string
		if err := rows.Scan(&typ, &farmIDs); err != nil {
			t.Fatal(err)
		}
		if len(farmIDs) != 1 || farmIDs[0] != s.hirbovat.String() {
			t.Fatalf("%s farm_ids %v", typ, farmIDs)
		}
		types = append(types, typ)
	}
	if rows.Err() != nil || len(types) != 2 || types[0] != "cycle.closed" || types[1] != "cycle.opened" {
		t.Fatalf("live events %v (%v)", types, rows.Err())
	}
}

// TestManualCycleTooEarly: 17.11.2026 is before the last record of the open
// cycle (18.11.2026): a save answers 422 naming 18.11.2026, a dry run answers
// the same refusal in its 200 body, and no cycle row changes.
func TestManualCycleTooEarly(t *testing.T) {
	s := newManualSeed(t)
	cycles := s.count(t, `select count(*) from cycle where farm_id = $1`, s.hirbovat)
	const want = "Ciclul nou poate începe cel mai devreme pe 18.11.2026, după ultima înregistrare a ciclului curent."

	_, err := s.start(t, s.hirbovat, s.owner, manualReq(manualDay(2026, time.November, 17), nil))
	he := envelopeErr(t, err)
	if he.Status != 422 || he.Code != httpx.CodeRefused || he.Message != want || len(he.Refusals) != 1 ||
		he.Refusals[0].Field != "date" || he.Refusals[0].Message != want {
		t.Fatalf("save: %d %s %q refusals %+v", he.Status, he.Code, he.Message, he.Refusals)
	}

	req := manualReq(manualDay(2026, time.November, 17), nil)
	req.DryRun = true
	res, err := s.start(t, s.hirbovat, s.owner, req)
	if err != nil {
		t.Fatal(err)
	}
	var dry entries.DryRunResponse
	if err := json.Unmarshal(res.Body, &dry); err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 || len(dry.Refusals) != 1 || dry.Refusals[0].Field != "date" || dry.Refusals[0].Message != want || len(dry.Effects) != 0 {
		t.Fatalf("dry run: %d %+v", res.Status, dry)
	}
	if n := s.count(t, `select count(*) from cycle where farm_id = $1`, s.hirbovat); n != cycles {
		t.Fatalf("refused start wrote cycle rows")
	}
}

// TestManualCycleSeriesClosed: Seria 2025 is closed, so a start in it is 409
// SERIES_CLOSED whatever the date.
func TestManualCycleSeriesClosed(t *testing.T) {
	s := newManualSeed(t)
	req := manualReq(manualDay(2026, time.November, 18), nil)
	req.SeriesID = ptr(s.series25)
	_, err := s.start(t, s.hirbovat, s.owner, req)
	he := envelopeErr(t, err)
	if he.Status != 409 || he.Code != httpx.CodeSeriesClosed {
		t.Fatalf("closed series: %d %s", he.Status, he.Code)
	}
}

// TestManualCycleGuideWrongType: a growth guide on a laying farm is the C5
// refusal on guideId (422, nothing written).
func TestManualCycleGuideWrongType(t *testing.T) {
	s := newManualSeed(t)
	_, err := s.start(t, s.hirbovat, s.owner, manualReq(manualDay(2026, time.November, 18), ptr(s.guideGrow)))
	he := envelopeErr(t, err)
	const want = "Ghidul „Ross 308 creștere” este pentru creștere. Ferma Hîrbovăț este de ouat. Alege un ghid de ouat sau schimbă tipul."
	if he.Status != 422 || len(he.Refusals) != 1 || he.Refusals[0].Field != "guideId" || he.Refusals[0].Message != want {
		t.Fatalf("guide: %d %+v", he.Status, he.Refusals)
	}
}

// TestManualCycleTelita: Telița has no open cycle, so without seriesId the
// start is 400 on seriesId. With Seria 2026 it starts on 18.11.2026 (201); a
// start before its earliest day (01.03.2026, after the cycle ended 28.02.2026)
// is refused.
func TestManualCycleTelita(t *testing.T) {
	s := newManualSeed(t)
	_, err := s.start(t, s.telita, s.owner, manualReq(manualDay(2026, time.November, 18), nil))
	he := envelopeErr(t, err)
	if he.Status != 400 || he.Code != httpx.CodeValidation || len(he.Issues) != 1 || he.Issues[0].Path != "seriesId" ||
		he.Issues[0].Code != httpx.IssueRequired {
		t.Fatalf("no series: %d %+v", he.Status, he.Issues)
	}

	req := manualReq(manualDay(2026, time.February, 28), nil)
	req.SeriesID = ptr(s.series26)
	_, err = s.start(t, s.telita, s.owner, req)
	he = envelopeErr(t, err)
	if he.Status != 422 || he.Message != "Ciclul nou poate începe cel mai devreme pe 01.03.2026, după ultima înregistrare a ciclului curent." {
		t.Fatalf("too early: %d %q", he.Status, he.Message)
	}

	req = manualReq(manualDay(2026, time.November, 18), nil)
	req.SeriesID = ptr(s.series26)
	res, err := s.start(t, s.telita, s.owner, req)
	if err != nil {
		t.Fatal(err)
	}
	var out farms.CycleNewResponse
	if err := json.Unmarshal(res.Body, &out); err != nil {
		t.Fatal(err)
	}
	if res.Status != 201 || out.Closed != nil || len(out.Effects) != 1 || out.Cycle.Series.Name != "Seria 2026" {
		t.Fatalf("telița start: %d closed %+v effects %+v", res.Status, out.Closed, out.Effects)
	}
	if n := s.count(t, `select count(*) from cycle where farm_id = $1 and end_date is null`, s.telita); n != 1 {
		t.Fatalf("Telița open cycles %d, want 1", n)
	}
}

// TestManualCycleFutureDate: 19.11.2026 is after today (18.11.2026): 422 on
// date, the FutureDate sentence.
func TestManualCycleFutureDate(t *testing.T) {
	s := newManualSeed(t)
	_, err := s.start(t, s.hirbovat, s.owner, manualReq(manualDay(2026, time.November, 19), nil))
	he := envelopeErr(t, err)
	if he.Status != 422 || len(he.Refusals) != 1 || he.Refusals[0].Field != "date" ||
		he.Refusals[0].Message != "19.11.2026 e în viitor. Alege o dată până la 18.11.2026." {
		t.Fatalf("future: %d %+v", he.Status, he.Refusals)
	}
}

// TestManualCycleAccess: an owner's unknown farm is 404; a manager of another
// farm is 403 FARM_FORBIDDEN; an unknown seriesId is 400 on seriesId.
func TestManualCycleAccess(t *testing.T) {
	s := newManualSeed(t)
	req := manualReq(manualDay(2026, time.November, 18), nil)

	_, err := s.start(t, uuid.New(), s.owner, req)
	if he := envelopeErr(t, err); he.Status != 404 || he.Code != httpx.CodeNotFound {
		t.Fatalf("unknown farm: %d %s", he.Status, he.Code)
	}

	manager := auth.Principal{UserID: s.owner.UserID, Role: auth.Manager, FarmIDs: []uuid.UUID{s.telita}}
	_, err = s.start(t, s.hirbovat, manager, req)
	if he := envelopeErr(t, err); he.Status != 403 || he.Code != httpx.CodeFarmForbidden {
		t.Fatalf("other farm: %d %s", he.Status, he.Code)
	}

	bad := req
	bad.SeriesID = ptr(uuid.New())
	_, err = s.start(t, s.hirbovat, s.owner, bad)
	he := envelopeErr(t, err)
	if he.Status != 400 || len(he.Issues) != 1 || he.Issues[0].Path != "seriesId" {
		t.Fatalf("unknown series: %d %+v", he.Status, he.Issues)
	}
}
