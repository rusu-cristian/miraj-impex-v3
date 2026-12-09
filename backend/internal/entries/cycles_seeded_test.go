package entries_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The §11.8 cycle rules on the dev seed (M7 T14 cases a–e), through
// entries.Service and farms.Service as the handlers call them. Each case has
// its own seeded database. Ion Rusu moves birds, the owner corrects, deletes
// and starts cycles.

var (
	cycNov16 = timex.MustDay(2026, time.November, 16)
	cycNov17 = timex.MustDay(2026, time.November, 17)
	cycNov18 = timex.MustDay(2026, time.November, 18)
)

// cycleSeed is the seeded database, both services and the principals.
type cycleSeed struct {
	ctx      context.Context
	d        *testdb.DB
	svc      *entries.Service
	farms    *farms.Service
	ion      auth.Principal
	owner    auth.Principal
	hirbovat uuid.UUID
	telita   uuid.UUID
	hSec     map[string]uuid.UUID // Hîrbovăț's sections by code
	tSec     map[string]uuid.UUID // Telița's sections by code
}

func newCycleSeed(t *testing.T) cycleSeed {
	t.Helper()
	d := testdb.NewSeeded(t)
	c := cycleSeed{
		ctx:      t.Context(),
		d:        d,
		svc:      entries.NewService(db.NewStore(d.App), d.Clock),
		farms:    farms.NewService(db.NewStore(d.App), d.Clock),
		ion:      seededUser(t, d.App, "ion.rusu"),
		owner:    seededUser(t, d.App, "proprietar"),
		hirbovat: seededFarm(t, d.App, "hirbovat"),
		telita:   seededFarm(t, d.App, "telita"),
	}
	c.hSec = seededSectionIDs(t, d, c.hirbovat)
	c.tSec = seededSectionIDs(t, d, c.telita)
	return c
}

// id is the single uuid a query returns.
func (c cycleSeed) id(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := c.d.App.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// cycles lists farm's cycles starting on or after from, one line each:
// "start end ended_by" ("-" for a null end or ended_by).
func (c cycleSeed) cycles(t *testing.T, farm uuid.UUID, from timex.Day) []string {
	t.Helper()
	rows, err := c.d.App.Query(t.Context(), `select concat_ws(' ', start_date::text, coalesce(end_date::text, '-'), coalesce(ended_by::text, '-'))
		from cycle where farm_id = $1 and start_date >= $2 order by start_date`, farm, from)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// startedBy is the started_by of the cycle of farm that starts on day.
func (c cycleSeed) startedBy(t *testing.T, farm uuid.UUID, day timex.Day) string {
	t.Helper()
	var by string
	if err := c.d.App.QueryRow(t.Context(), `select started_by::text from cycle where farm_id = $1 and start_date = $2`,
		farm, day).Scan(&by); err != nil {
		t.Fatal(err)
	}
	return by
}

// auditActions are the cycle audit actions of the database, in order.
func (c cycleSeed) auditActions(t *testing.T) []string {
	t.Helper()
	rows, err := c.d.App.Query(t.Context(), `select action::text from audit_log where action::text like 'cycle%' order by id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// liveCount counts the live events of typ that name farm.
func (c cycleSeed) liveCount(t *testing.T, typ string, farm uuid.UUID) int {
	t.Helper()
	var n int
	if err := c.d.App.QueryRow(t.Context(), `select count(*) from live_event where type = $1 and farm_ids = array[$2::uuid]`,
		typ, farm).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// move saves (dry = false, with a clientRequestId) or dry-runs a Transfer of
// f ♀ on day from section from to section to, as p.
func (c cycleSeed) move(p auth.Principal, day timex.Day, from, to uuid.UUID, f int64, dry bool) (entries.Result, error) {
	req := entries.TransferCreateRequest{TransferValues: entries.TransferValues{Date: day, FromSectionID: from, ToSectionID: to}}
	n := num.FromInt(f)
	req.F = &n
	if !dry {
		key := uuid.New()
		req.ClientRequestID = &key
	}
	req.DryRun = dry
	return c.svc.CreateTransfer(c.ctx, p, req)
}

// save is move as a save that must be 201 (savedMove).
func (c cycleSeed) save(t *testing.T, p auth.Principal, day timex.Day, from, to uuid.UUID, f int64) entries.MoveWriteResponse {
	t.Helper()
	res, err := c.move(p, day, from, to, f, false)
	return savedMove(t, res, err)
}

// savedMove is a Transfer or a Vânzare save's 201 as its answer.
func savedMove(t *testing.T, res entries.Result, err error) entries.MoveWriteResponse {
	t.Helper()
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("save: %d %v %s", res.Status, err, res.Body)
	}
	return decodeResult[entries.MoveWriteResponse](t, res, nil)
}

// fix is a correction of the transfer ref to f ♀ on day from → to, as p with
// the Motiv reason, or its dry run.
func (c cycleSeed) fix(p auth.Principal, ref httpx.EntryRef, day timex.Day, from, to uuid.UUID, f int64, reason string, dry bool) (entries.Result, error) {
	n := num.FromInt(f)
	req := entries.TransferUpdateRequest{
		IfVersion: ref.Version,
		Values:    entries.TransferValues{Date: day, FromSectionID: from, ToSectionID: to, F: &n},
		DryRun:    dry,
	}
	if reason != "" {
		req.Reason = &reason
	}
	return c.svc.UpdateTransfer(c.ctx, p, ref.ID, req)
}

// startCycle is the owner's manual start of farm on day with series and guide
// and the Motiv "Ciclu nou".
func (c cycleSeed) startCycle(farm uuid.UUID, day timex.Day, series, guide uuid.UUID) (entries.Result, error) {
	reason := "Ciclu nou"
	return c.farms.NewCycle(c.ctx, c.owner, farm, farms.CycleNewRequest{Date: &day, GuideID: &guide, SeriesID: &series, Reason: &reason})
}

// refusedWith asserts that res or err is a 422 REFUSED answer whose banner or
// one of whose refusals reads msg.
func refusedWith(t *testing.T, res entries.Result, err error, msg string) {
	t.Helper()
	var (
		status int
		body   httpx.APIError
	)
	if err != nil {
		status, body = seededErr(t, err)
	} else {
		status = res.Status
		if e := json.Unmarshal(res.Body, &body); e != nil {
			t.Fatalf("%d %s: %v", res.Status, res.Body, e)
		}
	}
	if status != http.StatusUnprocessableEntity || body.Code != "REFUSED" {
		t.Fatalf("status %d %s, want 422 REFUSED with %q", status, body.Code, msg)
	}
	if body.Message != msg && !slices.ContainsFunc(body.Refusals, func(r httpx.Refusal) bool { return r.Message == msg }) {
		t.Errorf("refusal %+v, want %q", body, msg)
	}
}

// TestCycleTransferEmptiesTelita is case (a): 17.11 Ion Rusu moves ♀ 400 from
// Hîrbovăț H6.2 to Telița H1 and Telița's auto cycle opens; 18.11 the birds
// go back and the cycle closes (ended_by emptied), with its effect lines, its
// Toast, its audit rows and its live events.
func TestCycleTransferEmptiesTelita(t *testing.T) {
	c := newCycleSeed(t)
	c.save(t, c.ion, cycNov17, c.hSec["H6.2"], c.tSec["H1"], 400)
	if got := c.cycles(t, c.telita, cycNov17); !slices.Equal(got, []string{"2026-11-17 - -"}) {
		t.Fatalf("Telița cycles after the transfer in = %v, want one open from 17.11", got)
	}

	back := c.save(t, c.ion, cycNov18, c.tSec["H1"], c.hSec["H6.2"], 400)
	if got := c.cycles(t, c.telita, cycNov17); !slices.Equal(got, []string{"2026-11-17 2026-11-18 emptied"}) {
		t.Errorf("Telița cycles after the transfer out = %v, want closed on 18.11 by emptied", got)
	}
	closes := slices.ContainsFunc(back.Effects, func(e entries.Effect) bool {
		return e.Farm == "Telița" && e.Line == "Ciclu închis la Telița, sapt. 59" && e.Sub == "ferma ajunge la 0 păsări"
	})
	if !closes {
		t.Errorf("effects %+v, want the Telița close with \"ferma ajunge la 0 păsări\"", back.Effects)
	}
	if !strings.HasSuffix(back.Toast, "· ciclul Telița închis") {
		t.Errorf("toast %q, want it to end with \"· ciclul Telița închis\"", back.Toast)
	}
	if got := c.auditActions(t); !slices.Contains(got, "cycle_auto_open") || !slices.Contains(got, "cycle_auto_close") {
		t.Errorf("cycle audit rows %v, want cycle_auto_open and cycle_auto_close", got)
	}
	if n := c.liveCount(t, live.TypeCycleOpened, c.telita); n != 1 {
		t.Errorf("cycle.opened events for Telița = %d, want 1", n)
	}
	if n := c.liveCount(t, live.TypeCycleClosed, c.telita); n != 1 {
		t.Errorf("cycle.closed events for Telița = %d, want 1", n)
	}
}

// TestCycleCorrectionRaisingReopens is case (b): the owner corrects the 18.11
// return to ♀ 399 with a Motiv. Telița keeps a bird, so its cycle reopens
// (audit cycle_reopen, live cycle.reopened). The dry run names it first and
// writes nothing.
func TestCycleCorrectionRaisingReopens(t *testing.T) {
	c := newCycleSeed(t)
	c.save(t, c.ion, cycNov17, c.hSec["H6.2"], c.tSec["H1"], 400)
	back := c.save(t, c.ion, cycNov18, c.tSec["H1"], c.hSec["H6.2"], 400)
	reason := "Numărare greșită."
	from, to := c.tSec["H1"], c.hSec["H6.2"]

	res, err := c.fix(c.owner, back.Entry, cycNov18, from, to, 399, reason, true)
	dry := decodeResult[entries.CorrectionPreview](t, res, err)
	if res.Status != http.StatusOK || !slices.Contains(dry.Effects, "Ciclu redeschis la Telița, sapt. 59") {
		t.Errorf("dry run %d %s, want the effect \"Ciclu redeschis la Telița, sapt. 59\"", res.Status, res.Body)
	}
	if got := c.cycles(t, c.telita, cycNov17); !slices.Equal(got, []string{"2026-11-17 2026-11-18 emptied"}) {
		t.Fatalf("Telița cycles after the dry run = %v, want unchanged", got)
	}

	res, err = c.fix(c.owner, back.Entry, cycNov18, from, to, 399, reason, false)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("correction: %d %v %s", res.Status, err, res.Body)
	}
	if got := c.cycles(t, c.telita, cycNov17); !slices.Equal(got, []string{"2026-11-17 - -"}) {
		t.Errorf("Telița cycles after the correction = %v, want reopened", got)
	}
	if got := c.auditActions(t); !slices.Contains(got, "cycle_reopen") {
		t.Errorf("cycle audit rows %v, want cycle_reopen", got)
	}
	if n := c.liveCount(t, live.TypeCycleReopened, c.telita); n != 1 {
		t.Errorf("cycle.reopened events for Telița = %d, want 1", n)
	}
}

// TestCycleManualStartAndSaleClose is case (c): the owner starts a manual
// cycle at Hîrbovăț on 18.11 (Seria 2026, "Ross 308 ouat", Motiv): the old
// cycle ends 17.11 by manual, the new one starts 18.11 by manual. A sale of
// every bird afterwards closes the manual cycle (Q2 a), and deleting that sale
// reopens it.
func TestCycleManualStartAndSaleClose(t *testing.T) {
	c := newCycleSeed(t)
	series26 := c.id(t, `select id from series where name = 'Seria 2026'`)
	guideLay := c.id(t, `select guide_id from farm where id = $1`, c.hirbovat)

	res, err := c.startCycle(c.hirbovat, cycNov18, series26, guideLay)
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("manual start: %d %v %s", res.Status, err, res.Body)
	}
	if got := c.cycles(t, c.hirbovat, timex.MustDay(2026, time.February, 1)); !slices.Equal(got, []string{
		"2026-02-22 2026-11-17 manual",
		"2026-11-18 - -",
	}) {
		t.Fatalf("Hîrbovăț cycles after the manual start = %v", got)
	}
	if by := c.startedBy(t, c.hirbovat, cycNov18); by != "manual" {
		t.Errorf("started_by of the new cycle = %q, want manual", by)
	}

	// Every bird of the farm at the end of 18.11 is sold: the farm empties.
	alive, err := calc.SectionsAliveEnd(t.Context(), c.d.App, c.hirbovat, cycNov18)
	if err != nil {
		t.Fatal(err)
	}
	rows := []entries.SaleRow{}
	for _, s := range alive {
		row := entries.SaleRow{SectionID: s.SectionID}
		if s.AliveEnd.F > 0 {
			n := num.FromInt(int64(s.AliveEnd.F))
			row.F = &n
		}
		if s.AliveEnd.M > 0 {
			n := num.FromInt(int64(s.AliveEnd.M))
			row.M = &n
		}
		if row.F != nil || row.M != nil {
			rows = append(rows, row)
		}
	}
	res, err = c.svc.CreateSale(c.ctx, c.owner, entries.SaleCreateRequest{
		SaleValues:         entries.SaleValues{FarmID: c.hirbovat, Date: cycNov18, Rows: rows},
		ConfirmEmptiesFarm: true,
	})
	sale := savedMove(t, res, err)
	if got := c.cycles(t, c.hirbovat, cycNov18); !slices.Equal(got, []string{"2026-11-18 2026-11-18 emptied"}) {
		t.Fatalf("Hîrbovăț cycles after the sale = %v, want the manual cycle closed by the sale", got)
	}

	reason := "Vânzare greșită."
	if _, err := c.svc.DeleteEntry(c.ctx, c.owner, sale.Entry.ID, entries.DeleteRequest{Reason: &reason}); err != nil {
		t.Fatal(err)
	}
	if got := c.cycles(t, c.hirbovat, cycNov18); !slices.Equal(got, []string{"2026-11-18 - -"}) {
		t.Errorf("Hîrbovăț cycles after deleting the sale = %v, want the manual cycle reopened", got)
	}
}

// TestCycleManualSeriesMismatch is case (d), C2 and the D201 pass: a test-only
// Seria 2027 (placed 01.10.2026, active) lets Telița's manual cycle of 18.11
// hold 400 ♀ of Seria 2027. A transfer of 10 ♀ into Telița is refused with
// the C2 copy until Hîrbovăț starts its own manual cycle with Seria 2027, and
// then the same transfer is saved.
func TestCycleManualSeriesMismatch(t *testing.T) {
	c := newCycleSeed(t)
	// A test-only row, inserted as the owner role (the table's owner, not il_app).
	var series27 uuid.UUID
	if err := c.d.Pool(testdb.RoleOwner).QueryRow(c.ctx, `insert into series (name, name_key, year, placement_date, status, age_at_placement_days)
		values ('Seria 2027', 'seria 2027', 2027, '2026-10-01', 'active', 0) returning id`).Scan(&series27); err != nil {
		t.Fatal(err)
	}
	guideLay := c.id(t, `select guide_id from farm where id = $1`, c.hirbovat)
	guideGrow := c.id(t, `select guide_id from farm where id = $1`, c.telita)

	c.save(t, c.ion, cycNov17, c.hSec["H6.2"], c.tSec["H1"], 400)
	res, err := c.startCycle(c.telita, cycNov18, series27, guideGrow)
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("manual start at Telița: %d %v %s", res.Status, err, res.Body)
	}

	res, err = c.move(c.ion, cycNov18, c.hSec["H6.1"], c.tSec["H2"], 10, false)
	refusedWith(t, res, err, "Telița are încă 400 de păsări din Seria 2027. Mută-le sau vinde-le înainte, sau începe un ciclu nou manual.")

	res, err = c.startCycle(c.hirbovat, cycNov18, series27, guideLay)
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("manual start at Hîrbovăț: %d %v %s", res.Status, err, res.Body)
	}
	res, err = c.move(c.ion, cycNov18, c.hSec["H6.1"], c.tSec["H2"], 10, false)
	if err != nil || res.Status != http.StatusCreated {
		t.Errorf("the same transfer after Hîrbovăț's manual start: %d %v %s, want 201", res.Status, err, res.Body)
	}
}

// TestCycleCorrectionReopenBlocked is case (e): Telița's auto cycle of 16.11
// closes on 17.11 when its 400 ♀ return; a manual cycle at Telița starts on
// 18.11 (Seria 2026). The owner's correction of the 17.11 return to ♀ 399
// would reopen the closed cycle under that new one, so it is refused with
// the reopen copy, and no cycle row changes.
func TestCycleCorrectionReopenBlocked(t *testing.T) {
	c := newCycleSeed(t)
	c.save(t, c.ion, cycNov16, c.hSec["H6.2"], c.tSec["H1"], 400)
	back := c.save(t, c.ion, cycNov17, c.tSec["H1"], c.hSec["H6.2"], 400)

	series26 := c.id(t, `select id from series where name = 'Seria 2026'`)
	guideGrow := c.id(t, `select guide_id from farm where id = $1`, c.telita)
	res, err := c.startCycle(c.telita, cycNov18, series26, guideGrow)
	if err != nil || res.Status != http.StatusCreated {
		t.Fatalf("manual start at Telița: %d %v %s", res.Status, err, res.Body)
	}
	before := c.cycles(t, c.telita, cycNov16)

	reason := "Numărare greșită."
	res, err = c.fix(c.owner, back.Entry, cycNov17, c.tSec["H1"], c.hSec["H6.2"], 399, reason, false)
	refusedWith(t, res, err, "Corecția ar redeschide ciclul Seria 2026 la Telița, dar ferma are un ciclu nou din 18.11.2026. Corectează întâi ciclul nou.")
	if after := c.cycles(t, c.telita, cycNov16); !slices.Equal(after, before) {
		t.Errorf("Telița cycles after the refused correction = %v, want %v", after, before)
	}
}
