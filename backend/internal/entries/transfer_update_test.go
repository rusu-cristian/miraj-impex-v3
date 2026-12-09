package entries

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

var (
	trNov2  = timex.MustDay(2026, time.November, 2)
	trNov3  = timex.MustDay(2026, time.November, 3)
	trNov14 = timex.MustDay(2026, time.November, 14)
)

// ts is the thousands separator of the copy (fmtx.ThinSpace).
const ts = fmtx.ThinSpace

// put is a PUT of transfer id as p: the values date, Din, În and the counts
// (0 sends no count), ifVersion ver and the Motiv reason ("" sends none).
func (f *transferFixture) put(p auth.Principal, id uuid.UUID, ver string, day timex.Day, from, to string, fN, mN int64, reason string, dry bool) (Result, error) {
	f.t.Helper()
	v := TransferValues{Date: day, FromSectionID: f.sec[from], ToSectionID: f.sec[to]}
	if fN != 0 {
		v.F = dnum(fN)
	}
	if mN != 0 {
		v.M = dnum(mN)
	}
	req := TransferUpdateRequest{IfVersion: ver, Values: v, DryRun: dry}
	if reason != "" {
		req.Reason = &reason
	}
	return f.svc.UpdateTransfer(context.Background(), p, id, req)
}

// putHTTP sends PUT /api/entries/{id} as p through updateRoutes.
func (f *transferFixture) putHTTP(p auth.Principal, id uuid.UUID, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	mux := http.NewServeMux()
	NewHandler(f.svc).updateRoutes(mux, httpx.NewChain())
	req := httptest.NewRequestWithContext(auth.WithPrincipal(context.Background(), p), http.MethodPut, "/api/entries/"+id.String(), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

// putOK is put that must be saved (200): its decoded answer.
func (f *transferFixture) putOK(p auth.Principal, id uuid.UUID, ver string, day timex.Day, from, to string, fN, mN int64, reason string) EntryWriteResponse {
	f.t.Helper()
	res, err := f.put(p, id, ver, day, from, to, fN, mN, reason, false)
	if err != nil || res.Status != http.StatusOK {
		f.t.Fatalf("put %s → %s on %s: %v %s", from, to, day, err, res.Body)
	}
	var resp EntryWriteResponse
	trDecode(f.t, res.Body, &resp)
	return resp
}

// birdRowsOf are the bird rows of entry id: section, sex, qty and whether live.
func (f *transferFixture) birdRowsOf(id uuid.UUID) []string {
	f.t.Helper()
	return f.column(`select concat_ws(' ', s.code, b.sex::text, b.qty::text, case when b.deleted_at is null then 'live' else 'deleted' end)
		from bird_event b join section s on s.id = b.section_id where b.entry_id = $1
		order by s.code, b.sex, b.qty, b.deleted_at nulls first`, id)
}

// audits are the summaries of the audit rows of one action, in order.
func (f *transferFixture) audits(action string) []string {
	f.t.Helper()
	return f.column(`select summary from audit_log where action = $1::audit_action order by id`, action)
}

// The transfer PUT (T9 acceptance 1–2, 5): a correction by a manager who did not
// write the transfer moves the count in place on both rows, names the change in
// the Toast, the audit row (Motiv, changes, snapshots) and the live events.
func TestTransferUpdateCorrection(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 10)
	before := len(f.column(`select type from live_event order by id`))

	resp := f.putOK(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 150, 10, "Numărare greșită.")
	if resp.Toast != "Corecție salvată · H5.1 → H1 ♀ 200 → 150" {
		t.Errorf("toast = %q", resp.Toast)
	}
	// Din (H5.1) lost 200 and gets 50 back: 1 000 + 500 − 150 = 1 350 hens in the farm.
	if resp.Alive == nil || resp.Alive.F != 1350 || resp.Alive.M != 140 {
		t.Errorf("alive = %+v, want ♀ 1350 · ♂ 140", resp.Alive)
	}
	want := []string{"H1 F 150 live", "H1 M 10 live", "H5.1 F -150 live", "H5.1 M -10 live"}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if got := f.audits("update"); !slices.Equal(got, []string{"Transfer · Hîrbovăț → Telița · 2 secțiuni"}) {
		t.Errorf("update audit = %v", got)
	}
	var reason, changes string
	if err := f.d.App.QueryRow(context.Background(),
		`select reason, changes::text from audit_log where action = 'update' and entry_id = $1`, saved.Entry.ID).Scan(&reason, &changes); err != nil {
		t.Fatal(err)
	}
	if reason != "Numărare greșită." || !strings.Contains(changes, "H5.1 → H1 · găini mutate") {
		t.Errorf("audit reason %q, changes %s", reason, changes)
	}
	if got := f.liveSince(before); !slices.Equal(got, []string{"entry.updated", "counts.changed", "counts.changed"}) {
		t.Errorf("live after the correction = %v", got)
	}
	var corrected bool
	if err := f.d.App.QueryRow(context.Background(), `select corrected from entry where id = $1`, saved.Entry.ID).Scan(&corrected); err != nil || !corrected {
		t.Errorf("corrected = %v, %v", corrected, err)
	}
}

// An author's same-day edit needs no Motiv and answers the create's Toast; a
// correction with the same figures is 422 "Nu ai schimbat nicio cifră."; a
// correction without a Motiv is 400 on reason with the TransferLabel sentence.
func TestTransferUpdateEditAndRefusals(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 10)

	resp := f.putOK(f.ion, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 150, 10, "")
	if resp.Toast != "Transfer salvat · ♀ 150 · ♂ 10 · Hîrbovăț H5.1 → Telița H1" {
		t.Errorf("edit toast = %q", resp.Toast)
	}
	if got := f.audits("update"); len(got) != 1 {
		t.Fatalf("update audit = %v", got)
	}
	var sameDay bool
	if err := f.d.App.QueryRow(context.Background(), `select same_day_author from audit_log where action = 'update' and entry_id = $1`, saved.Entry.ID).Scan(&sameDay); err != nil || !sameDay {
		t.Errorf("same_day_author = %v, %v", sameDay, err)
	}
	// A manager's correction of ♀ 150 → 140 with a Motiv, then the same figures again.
	corr := f.putOK(f.maria, saved.Entry.ID, resp.Entry.Version, trNov17, "H5.1", "H1", 140, 10, "Numărare.")
	_, err := f.put(f.maria, saved.Entry.ID, corr.Entry.Version, trNov17, "H5.1", "H1", 140, 10, "Numărare.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, "REFUSED")
	if body.Message != "Nu ai schimbat nicio cifră." {
		t.Errorf("nothing changed = %q", body.Message)
	}

	// A change of ♂ without a Motiv.
	_, err = f.put(f.maria, saved.Entry.ID, corr.Entry.Version, trNov17, "H5.1", "H1", 140, 12, "", false)
	body = wantCode(t, err, http.StatusBadRequest, "VALIDATION")
	if len(body.Issues) != 1 || body.Issues[0].Path != "reason" || body.Issues[0].Code != httpx.IssueRequired {
		t.Fatalf("issues = %+v", body.Issues)
	}
	if want := "Motiv lipsă. Scrie de ce se schimbă H5.1 → H1 ♂ din 10 în 12; fără motiv corecția nu se salvează."; body.Issues[0].Message != want {
		t.Errorf("reason sentence = %q", body.Issues[0].Message)
	}
}

// A sex whose count goes to 0 soft-deletes both its rows; a sex whose count
// comes from 0 inserts a pair (T9 acceptance 2).
func TestTransferUpdateSexRows(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)

	resp := f.putOK(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 200, 5, "Mai mult cocoș.")
	want := []string{"H1 F 200 live", "H1 M 5 live", "H5.1 F -200 live", "H5.1 M -5 live"}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, want) {
		t.Errorf("after the ♂ pair is added: rows = %v, want %v", got, want)
	}

	f.putOK(f.maria, saved.Entry.ID, resp.Entry.Version, trNov17, "H5.1", "H1", 200, 0, "Fără cocoși.")
	want = []string{"H1 F 200 live", "H1 M 5 deleted", "H5.1 F -200 live", "H5.1 M -5 deleted"}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, want) {
		t.Errorf("after the ♂ count is 0: rows = %v, want %v", got, want)
	}
}

// The values fixed by D101 (date, Din, În) and the access rules, through the
// handler: a changed date is 400 on values.date; a changed Din is 400 on
// values.fromSectionId; a vet is 403 FORBIDDEN before any read of the body.
func TestTransferUpdateHandler(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	id := saved.Entry.ID
	ver := saved.Entry.Version
	body := func(date string, from, to string, fN int) string {
		b, err := json.Marshal(map[string]any{
			"ifVersion": ver, "reason": "Numărare.",
			"values": map[string]any{"date": date, "fromSectionId": f.sec[from], "toSectionId": f.sec[to], "F": fN},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	if w := f.putHTTP(f.vet, id, body("2026-11-17", "H5.1", "H1", 150)); w.Code != http.StatusForbidden {
		t.Errorf("vet: %d %s", w.Code, w.Body)
	}
	if w := f.putHTTP(f.maria, id, body("2026-11-16", "H5.1", "H1", 150)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "values.date") {
		t.Errorf("date changed: %d %s", w.Code, w.Body)
	}
	if w := f.putHTTP(f.maria, id, body("2026-11-17", "H5.2", "H1", 150)); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "values.fromSectionId") {
		t.Errorf("din changed: %d %s", w.Code, w.Body)
	}
	if w := f.putHTTP(f.maria, id, body("2026-11-17", "H5.1", "H1", 150)); w.Code != http.StatusOK {
		t.Errorf("correction: %d %s", w.Code, w.Body)
	}
}

// §6.1 on Din raised (M7-D4): the removal form names the most that may leave,
// the banner is the correction's, and nothing is written.
func TestTransferUpdateRaisedRemoval(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	before := f.birdRowsOf(saved.Entry.ID)

	_, err := f.put(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 1200, 0, "Mai multe.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, "REFUSED")
	if body.Message != "Corecția ar lăsa H5.1 cu −200 de găini pe 17.11.2026 și cu −200 de găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 {
		t.Fatalf("refusals = %+v", body.Refusals)
	}
	r := body.Refusals[0]
	if r.Field != "values.F" || r.Message != "H5.1 ♀ 1"+ts+"200: ar lăsa −200 de găini azi, 18.11.2026. Scrie cel mult 1"+ts+"000." || r.Max == nil || *r.Max != 1000 {
		t.Errorf("refusal = %+v", r)
	}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, before) {
		t.Errorf("a refused correction wrote rows: %v", got)
	}
}

// S16 (T9 acceptance 3): a transfer In corrected below what a later sale took
// out of its section gets the sale form in the field and the banner.
func TestTransferUpdateLoweredInflowSale(t *testing.T) {
	f := newTransferFixture(t)
	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`, f.farmA, trNov1, f.series)
	f.bird(placement, f.farmA, "H5.1", trNov1, "F", "placement", 5000)
	f.sec["H7.2"] = f.id(`insert into section (farm_id, code) values ($1, 'H7.2') returning id`, f.farmA)

	saved, _ := f.save(f.ion, trNov2, "H5.1", "H7.2", 4383, 0)
	mortality := f.id(`insert into entry (kind, farm_id, date) values ('daily', $1, $2) returning id`, f.farmA, trNov3)
	f.bird(mortality, f.farmA, "H7.2", trNov3, "F", "mortality", -1692)
	sale := f.id(`insert into entry (kind, farm_id, date) values ('sale', $1, $2) returning id`, f.farmA, trNov14)
	f.bird(sale, f.farmA, "H7.2", trNov14, "F", "sale", -2691)

	_, err := f.put(f.maria, saved.Entry.ID, saved.Entry.Version, trNov2, "H5.1", "H7.2", 4381, 0, "Numărare greșită.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, "REFUSED")
	if body.Message != "Corecția ar lăsa Hîrbovăț H7.2 cu −2 găini de pe 14.11.2026 până azi: vânzarea din 14.11.2026 a golit secțiunea. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 {
		t.Fatalf("refusals = %+v", body.Refusals)
	}
	r := body.Refusals[0]
	if r.Field != "values.F" || r.Message != "H7.2 ♀ 4"+ts+"381: vânzarea din 14.11.2026 a scos 2"+ts+"691 găini din H7.2. Scrie cel puțin 4"+ts+"383." || r.Min == nil || *r.Min != 4383 {
		t.Errorf("refusal = %+v", r)
	}
}

// §6.1 on În lowered with no sale on the first negative day: the Corectează
// inflow form ("ar lăsa … Scrie cel puțin …").
func TestTransferUpdateLoweredInflowPlain(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	f.save(f.ion, trNov18, "H1", "H2", 150, 0)

	_, err := f.put(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 100, 0, "Numărare.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, "REFUSED")
	if body.Message != "Corecția ar lăsa H1 cu −50 de găini azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 || body.Refusals[0].Field != "values.F" || body.Refusals[0].Message != "H1 ♀ 100: ar lăsa −50 de găini azi, 18.11.2026. Scrie cel puțin 150." {
		t.Errorf("refusals = %+v", body.Refusals)
	}
}

// T9 acceptance 4: a correction that leaves birds at a farm the transfer emptied
// reopens that farm's cycle (audit cycle_reopen).
func TestTransferUpdateReopensCycle(t *testing.T) {
	f := newTransferFixture(t)
	f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)           // Telița's cycle opens 17.11
	out, _ := f.save(f.ion, trNov18, "H1", "H5.1", 200, 0) // Telița is emptied 18.11: its cycle closes
	cycles := func() []string {
		return f.column(`select concat_ws(' ', start_date::text, coalesce(end_date::text, '-')) from cycle where farm_id = $1 order by start_date`, f.farmB)
	}
	if got := cycles(); !slices.Equal(got, []string{"2026-11-17 2026-11-18"}) {
		t.Fatalf("Telița cycles after the emptying = %v", got)
	}

	f.putOK(f.maria, out.Entry.ID, out.Entry.Version, trNov18, "H1", "H5.1", 190, 0, "Recount.")
	if got := cycles(); !slices.Equal(got, []string{"2026-11-17 -"}) {
		t.Errorf("Telița cycles after the correction = %v, want reopened", got)
	}
	if got := f.column(`select action::text from audit_log where action::text like 'cycle%' order by id`); !slices.Contains(got, "cycle_reopen") {
		t.Errorf("cycle audit = %v", got)
	}
}

// A dry run answers the CorrectionPreview and writes nothing (M7-D8).
func TestTransferUpdateDryRun(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	before := f.birdRowsOf(saved.Entry.ID)

	res, err := f.put(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 150, 0, "", true)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("dry run: %v %d %s", err, res.Status, res.Body)
	}
	var p CorrectionPreview
	trDecode(t, res.Body, &p)
	if len(p.Changes) != 1 || p.Changes[0].Key != "H5.1 → H1 · găini mutate" || len(p.Alive) == 0 || p.CheckedDays == 0 {
		t.Errorf("preview = %+v", p)
	}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, before) {
		t.Errorf("a dry run wrote rows: %v", got)
	}

	res, err = f.put(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 200, 0, "", true)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("dry run of the same figures: %v %d", err, res.Status)
	}
	trDecode(t, res.Body, &p)
	if len(p.Refusals) != 1 || p.Refusals[0].Field != "values" || p.Refusals[0].Message != "Nu ai schimbat nicio cifră." {
		t.Errorf("unchanged preview = %+v", p.Refusals)
	}
}

// The undo of a correction puts the rows back and names the undo (planUndoMove).
func TestTransferUpdateUndo(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	f.putOK(f.maria, saved.Entry.ID, saved.Entry.Version, trNov17, "H5.1", "H1", 150, 0, "Numărare.")

	res, err := f.svc.UndoEntry(context.Background(), f.maria, saved.Entry.ID)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("undo: %v %d", err, res.Status)
	}
	var resp EntryWriteResponse
	trDecode(t, res.Body, &resp)
	if resp.Toast != "Corecție anulată · H5.1 → H1 ♀ 150 → 200" {
		t.Errorf("undo toast = %q", resp.Toast)
	}
	want := []string{"H1 F 200 live", "H5.1 F -200 live"}
	if got := f.birdRowsOf(saved.Entry.ID); !slices.Equal(got, want) {
		t.Errorf("rows after the undo = %v, want %v", got, want)
	}
}

// Level 1 of the PUT's counts (T9 criterion 1): a count is an integer ≥ 0 and
// the two together are more than 0; the answer is 400 on the count's path.
func TestTransferUpdateCountsLevelOne(t *testing.T) {
	f := newTransferFixture(t)
	saved, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	body := func(counts map[string]any) string {
		vals := map[string]any{"date": "2026-11-17", "fromSectionId": f.sec["H5.1"], "toSectionId": f.sec["H1"]}
		for k, x := range counts {
			vals[k] = x
		}
		b, err := json.Marshal(map[string]any{"ifVersion": saved.Entry.Version, "reason": "Numărare.", "values": vals})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, tc := range []struct {
		name   string
		counts map[string]any
		path   string
	}{
		{"negative ♀", map[string]any{"F": -5}, "values.F"},
		{"fractional ♂", map[string]any{"F": 200, "M": 1.5}, "values.M"},
		{"both zero", map[string]any{"F": 0, "M": 0}, "values.F"},
	} {
		w := f.putHTTP(f.maria, saved.Entry.ID, body(tc.counts))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tc.path) {
			t.Errorf("%s: %d %s, want 400 on %s", tc.name, w.Code, w.Body, tc.path)
		}
	}
}
