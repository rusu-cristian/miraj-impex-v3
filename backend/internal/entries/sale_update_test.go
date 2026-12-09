package entries

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// column is the first column of sql's rows as strings.
func (f *saleFixture) column(sql string, args ...any) []string {
	f.t.Helper()
	rows, err := f.d.App.Query(context.Background(), sql, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// rowsOf are the bird rows of sale id: section, sex, qty and whether live.
func (f *saleFixture) rowsOf(id uuid.UUID) []string {
	f.t.Helper()
	return f.column(`select concat_ws(' ', s.code, b.sex::text, b.qty::text, case when b.deleted_at is null then 'live' else 'deleted' end)
		from bird_event b join section s on s.id = b.section_id where b.entry_id = $1
		order by s.code, b.sex, b.qty, b.deleted_at nulls first`, id)
}

// put is a PUT of sale id as p: the values, ifVersion ver and the Motiv ("" sends none).
func (f *saleFixture) put(p auth.Principal, id uuid.UUID, ver string, v SaleValues, reason string, dry bool) (Result, error) {
	f.t.Helper()
	req := SaleUpdateRequest{IfVersion: ver, Values: v, DryRun: dry}
	if reason != "" {
		req.Reason = &reason
	}
	return f.svc.UpdateSale(context.Background(), p, id, req)
}

// putOK is put that must be saved (200), its decoded answer.
func (f *saleFixture) putOK(p auth.Principal, id uuid.UUID, ver string, v SaleValues, reason string) EntryWriteResponse {
	f.t.Helper()
	res, err := f.put(p, id, ver, v, reason, false)
	if err != nil || res.Status != http.StatusOK {
		f.t.Fatalf("put: %v %s", err, res.Body)
	}
	var resp EntryWriteResponse
	trDecode(f.t, res.Body, &resp)
	return resp
}

// created saves a sale as p and returns its id and version.
func (f *saleFixture) created(p auth.Principal, req SaleCreateRequest) (uuid.UUID, string) {
	f.t.Helper()
	res, err := f.sale(p, req)
	if err != nil || res.Status != http.StatusCreated {
		f.t.Fatalf("create: %v %s", err, res.Body)
	}
	a := moveAnswer(f.t, res.Body)
	return a.Entry.ID, a.Entry.Version
}

// values is the sale of farmA on 18.11 with the rows and the buyer and note.
func (f *saleFixture) values(buyer, note *string, rows ...SaleRow) SaleValues {
	return SaleValues{FarmID: f.farmA, Date: nov18, Buyer: buyer, Note: note, Rows: rows}
}

func ptrStr(s string) *string { return &s }

// A manager's correction of one count (T10 criterion 3, 4): the count moves in
// place, the Toast names the value and the section's birds of that sex at the
// end of today, the audit row names the count with its old and new values.
func TestSaleUpdateCorrection(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))

	resp := f.putOK(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 40, 5)), "Numărare greșită.")
	if resp.Toast != "Corecție salvată · H6.1 ♀ vânzare 50 → 40 · în viață ♀ 160" {
		t.Errorf("toast = %q", resp.Toast)
	}
	if got := f.rowsOf(id); !slices.Equal(got, []string{"H6.1 F -40 live", "H6.1 M -5 live"}) {
		t.Errorf("rows = %v", got)
	}
	var reason, changes string
	var corrected bool
	if err := f.d.App.QueryRow(context.Background(),
		`select a.reason, a.changes::text, e.corrected from audit_log a join entry e on e.id = a.entry_id
		 where a.action = 'update' and a.entry_id = $1`, id).Scan(&reason, &changes, &corrected); err != nil {
		t.Fatal(err)
	}
	// changes is jsonb: its text puts a space after each colon.
	if reason != "Numărare greșită." || !strings.Contains(changes, "H6.1 · găini vândute") ||
		!strings.Contains(changes, `"old": 50`) || !strings.Contains(changes, `"new": 40`) || !corrected {
		t.Errorf("audit reason %q, corrected %v, changes %s", reason, corrected, changes)
	}
	if got := f.column(`select summary from audit_log where action = 'update' and entry_id = $1`, id); !slices.Equal(got, []string{"Vânzare · H6.1"}) {
		t.Errorf("update summary = %v", got)
	}
}

// An author's same-day edit needs no Motiv and answers the create's Toast; the
// audit row is the same-day author's.
func TestSaleUpdateAuthorEdit(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))

	resp := f.putOK(f.ion, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 45, 5)), "")
	if resp.Toast != "Vânzare înregistrată · ♀ 45 · ♂ 5 · Hîrbovăț · ciclul continuă" {
		t.Errorf("edit toast = %q", resp.Toast)
	}
	var sameDay bool
	if err := f.d.App.QueryRow(context.Background(), `select same_day_author from audit_log where action = 'update' and entry_id = $1`, id).Scan(&sameDay); err != nil || !sameDay {
		t.Errorf("same_day_author = %v, %v", sameDay, err)
	}
}

// Several values (T10 criterion 1, 3): a new section × sex inserts, a count to
// 0 (a dropped row) soft-deletes, a changed count is written in place; the buyer
// and the note are written and named in the changes. The Toast counts 5 values
// and the farm's birds at the end of today.
func TestSaleUpdateRowsAndFreeText(t *testing.T) {
	f := newSaleFixture(t)
	create := f.saleReq(saleRow(f.sec["H6.1"], 50, 5), saleRow(f.sec["H6.2"], 10, 0))
	create.Buyer = ptrStr("Ion Rusu")
	id, ver := f.created(f.ion, create)

	v := f.values(ptrStr("Maria Pop"), ptrStr("Livrare la fermă"), saleRow(f.sec["H5"], 3, 0), saleRow(f.sec["H6.1"], 40, 5))
	resp := f.putOK(f.maria, id, ver, v, "Numărare.")
	if resp.Toast != "Corecție salvată · 5 valori · în viață azi ♀ 307 · ♂ 30" {
		t.Errorf("toast = %q", resp.Toast)
	}
	want := []string{"H5 F -3 live", "H6.1 F -40 live", "H6.1 M -5 live", "H6.2 F -10 deleted"}
	if got := f.rowsOf(id); !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	var buyer, note *string
	if err := f.d.App.QueryRow(context.Background(), `select buyer, note from entry where id = $1`, id).Scan(&buyer, &note); err != nil {
		t.Fatal(err)
	}
	if buyer == nil || *buyer != "Maria Pop" || note == nil || *note != "Livrare la fermă" {
		t.Errorf("buyer %v, note %v", buyer, note)
	}
	var changes string
	if err := f.d.App.QueryRow(context.Background(), `select changes::text from audit_log where action = 'update' and entry_id = $1`, id).Scan(&changes); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cumpărător", "notă", "H5 · găini vândute", "H6.2 · găini vândute"} {
		if !strings.Contains(changes, key) {
			t.Errorf("changes lack %q: %s", key, changes)
		}
	}
}

// The buyer and the note alone are a change (no count moves): the Toast names
// the one value, and no alive figure is sent.
func TestSaleUpdateBuyerOnly(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))

	res, err := f.put(f.maria, id, ver, f.values(ptrStr("Maria Pop"), nil, saleRow(f.sec["H6.1"], 50, 5)), "Cumpărătorul.", false)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("buyer change: %v %s", err, res.Body)
	}
	var resp EntryWriteResponse
	trDecode(t, res.Body, &resp)
	if resp.Toast != "Corecție salvată · cumpărător – → Maria Pop" || resp.Alive != nil {
		t.Errorf("toast %q, alive %v", resp.Toast, resp.Alive)
	}
}

// T10 criterion 2: a raised sale that takes a pair below 0 is refused with the
// Corectează removal form on the count and the §6.1 banner; nothing is written.
// The dry run answers the same refusal in its preview.
func TestSaleUpdateRaisedBelowZero(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))
	before := f.rowsOf(id)

	_, err := f.put(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 50, 25)), "Mai mulți cocoși.", false)
	body := wantCode(t, err, http.StatusUnprocessableEntity, httpx.CodeRefused)
	if body.Message != "Corecția ar lăsa H6.1 cu −5 cocoși azi, 18.11.2026. Nicio secțiune nu poate scădea sub 0." {
		t.Errorf("banner = %q", body.Message)
	}
	if len(body.Refusals) != 1 {
		t.Fatalf("refusals = %+v", body.Refusals)
	}
	r := body.Refusals[0]
	if r.Field != "values.rows[0].M" || r.Message != "H6.1 ♂ 25: ar lăsa −5 cocoși azi, 18.11.2026. Scrie cel mult 20." || r.Max == nil || *r.Max != 20 {
		t.Errorf("refusal = %+v", r)
	}
	if got := f.rowsOf(id); !slices.Equal(got, before) {
		t.Errorf("a refused correction wrote rows: %v", got)
	}

	res, err := f.put(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 50, 25)), "Mai mulți cocoși.", true)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("dry run: %v %d %s", err, res.Status, res.Body)
	}
	var p CorrectionPreview
	trDecode(t, res.Body, &p)
	if len(p.Refusals) != 1 || p.Refusals[0].Message != r.Message || len(p.Changes) != 1 {
		t.Errorf("preview = %+v", p)
	}
	if got := f.rowsOf(id); !slices.Equal(got, before) {
		t.Errorf("a dry run wrote rows: %v", got)
	}
}

// T10 criterion 2: a raised sale that empties the farm needs no confirm on a
// PUT and closes the cycle; a lowered sale reopens it (audit cycle_reopen).
func TestSaleUpdateEmptiesAndReopensCycle(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H5"], 50, 5), saleRow(f.sec["H6.1"], 200, 20)))
	if end, _ := f.cycleEnd(); end != "" {
		t.Fatalf("the partial sale closed the cycle at %q", end)
	}

	resp := f.putOK(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H5"], 50, 5), saleRow(f.sec["H6.1"], 200, 20), saleRow(f.sec["H6.2"], 100, 10)), "Restul vândut.")
	if resp.Toast != "Corecție salvată · 2 valori · în viață azi ♀ 0 · ♂ 0" {
		t.Errorf("toast = %q", resp.Toast)
	}
	if end, endedBy := f.cycleEnd(); end != "2026-11-18" || endedBy != "emptied" {
		t.Errorf("cycle after the emptying: end %q ended_by %q", end, endedBy)
	}
	if kinds := f.liveKinds(); !slices.Contains(kinds, "cycle.closed") {
		t.Errorf("live = %v, want cycle.closed", kinds)
	}

	ver = resp.Entry.Version
	resp = f.putOK(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H5"], 50, 5), saleRow(f.sec["H6.1"], 200, 20), saleRow(f.sec["H6.2"], 90, 10)), "Mai puțini.")
	if resp.Toast != "Corecție salvată · H6.2 ♀ vânzare 100 → 90 · în viață ♀ 10" {
		t.Errorf("reopen toast = %q", resp.Toast)
	}
	if end, endedBy := f.cycleEnd(); end != "" || endedBy != "" {
		t.Errorf("cycle after the reopening: end %q ended_by %q", end, endedBy)
	}
	if got := f.column(`select action::text from audit_log where action::text like 'cycle%' order by id`); !slices.Contains(got, "cycle_reopen") {
		t.Errorf("cycle audit = %v", got)
	}
}

// The undo of a correction puts the rows and the buyer back (planUndoMove).
func TestSaleUpdateUndo(t *testing.T) {
	f := newSaleFixture(t)
	create := f.saleReq(saleRow(f.sec["H6.1"], 50, 5))
	create.Buyer = ptrStr("Ion Rusu")
	id, ver := f.created(f.ion, create)
	f.putOK(f.maria, id, ver, f.values(ptrStr("Maria Pop"), nil, saleRow(f.sec["H6.1"], 40, 5)), "Numărare.")

	res, err := f.svc.UndoEntry(context.Background(), f.maria, id)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("undo: %v %d %s", err, res.Status, res.Body)
	}
	var resp EntryWriteResponse
	trDecode(t, res.Body, &resp)
	if resp.Toast != "Corecție anulată · 2 valori" {
		t.Errorf("undo toast = %q", resp.Toast)
	}
	if got := f.rowsOf(id); !slices.Equal(got, []string{"H6.1 F -50 live", "H6.1 M -5 live"}) {
		t.Errorf("rows after the undo = %v", got)
	}
	var buyer *string
	if err := f.d.App.QueryRow(context.Background(), `select buyer from entry where id = $1`, id).Scan(&buyer); err != nil || buyer == nil || *buyer != "Ion Rusu" {
		t.Errorf("buyer after the undo = %v, %v", buyer, err)
	}
}

// A single count's undo names the count (CorrectionUndone).
func TestSaleUpdateUndoOneCount(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))
	f.putOK(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 40, 5)), "Numărare.")

	res, err := f.svc.UndoEntry(context.Background(), f.maria, id)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("undo: %v %d", err, res.Status)
	}
	var resp EntryWriteResponse
	trDecode(t, res.Body, &resp)
	if resp.Toast != "Corecție anulată · H6.1 ♀ vânzare 40 → 50" {
		t.Errorf("undo toast = %q", resp.Toast)
	}
}

// T10 failure paths: a correction without its Motiv (400 on reason with the
// sentence that names the change), no change at all (422 "Nu ai schimbat nicio
// cifră."), and a vet (403 before any read of the body).
func TestSaleUpdateRefusalsAndRoles(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))

	_, err := f.put(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 40, 5)), "", false)
	body := wantCode(t, err, http.StatusBadRequest, httpx.CodeValidation)
	if len(body.Issues) != 1 || body.Issues[0].Path != "reason" || body.Issues[0].Code != httpx.IssueRequired ||
		body.Issues[0].Message != "Motiv lipsă. Scrie de ce se schimbă H6.1 ♀ vânzare din 50 în 40; fără motiv corecția nu se salvează." {
		t.Errorf("reason issue = %+v", body.Issues)
	}

	_, err = f.put(f.maria, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 50, 5)), "Nimic.", false)
	body = wantCode(t, err, http.StatusUnprocessableEntity, httpx.CodeRefused)
	if body.Message != "Nu ai schimbat nicio cifră." {
		t.Errorf("nothing changed = %q", body.Message)
	}

	res, err := f.put(f.vet, id, ver, f.values(nil, nil, saleRow(f.sec["H6.1"], 40, 5)), "Numărare.", false)
	if err == nil && res.Status == http.StatusOK {
		t.Errorf("a vet changed a sale")
	}
	if got := f.rowsOf(id); !slices.Equal(got, []string{"H6.1 F -50 live", "H6.1 M -5 live"}) {
		t.Errorf("rows after the refusals = %v", got)
	}
}

// Level 1 of the PUT over HTTP (T10 criterion 1): a changed farm or date is 400
// on its path, a negative or fractional count 400 on its path, a buyer over 120
// characters 400 on buyer, and a vet is 403 FORBIDDEN before any read.
func TestSaleUpdateHandler(t *testing.T) {
	f := newSaleFixture(t)
	id, ver := f.created(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))
	mux := http.NewServeMux()
	NewHandler(f.svc).updateRoutes(mux, httpx.NewChain())
	put := func(p auth.Principal, values map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		vals := map[string]any{"farmId": f.farmA, "date": "2026-11-18", "rows": []any{map[string]any{"sectionId": f.sec["H6.1"], "F": 40, "M": 5}}}
		for k, x := range values {
			vals[k] = x
		}
		b, err := json.Marshal(map[string]any{"ifVersion": ver, "reason": "Numărare.", "values": vals})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(auth.WithPrincipal(context.Background(), p), http.MethodPut, "/api/entries/"+id.String(), strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	cases := []struct {
		name   string
		p      auth.Principal
		values map[string]any
		status int
		want   string // a path the body names
	}{
		{"vet", f.vet, nil, http.StatusForbidden, ""},
		{"date changed", f.maria, map[string]any{"date": "2026-11-17"}, http.StatusBadRequest, "values.date"},
		{"farm changed", f.maria, map[string]any{"farmId": f.farmB}, http.StatusBadRequest, "values.farmId"},
		{"negative count", f.maria, map[string]any{"rows": []any{map[string]any{"sectionId": f.sec["H6.1"], "F": -5}}}, http.StatusBadRequest, "values.rows[0].F"},
		{"fractional count", f.maria, map[string]any{"rows": []any{map[string]any{"sectionId": f.sec["H6.1"], "F": 40, "M": 1.5}}}, http.StatusBadRequest, "values.rows[0].M"},
		{"buyer too long", f.maria, map[string]any{"buyer": strings.Repeat("a", 121)}, http.StatusBadRequest, "values.buyer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := put(tc.p, tc.values)
			if w.Code != tc.status || (tc.want != "" && !strings.Contains(w.Body.String(), tc.want)) {
				t.Errorf("%d %s, want %d on %s", w.Code, w.Body, tc.status, tc.want)
			}
		})
	}
	if got := f.rowsOf(id); !slices.Equal(got, []string{"H6.1 F -50 live", "H6.1 M -5 live"}) {
		t.Errorf("rows after the refused PUTs = %v", got)
	}
}

// The undo of an update that inserted a row, dropped one and changed one puts
// the dropped row back, takes the inserted row away and changes the rest back.
func TestSaleUpdateUndoRows(t *testing.T) {
	f := newSaleFixture(t)
	create := f.saleReq(saleRow(f.sec["H6.1"], 50, 5), saleRow(f.sec["H6.2"], 10, 0))
	create.Buyer = ptrStr("Ion Rusu")
	id, ver := f.created(f.ion, create)
	f.putOK(f.maria, id, ver, f.values(ptrStr("Maria Pop"), ptrStr("Livrare la fermă"), saleRow(f.sec["H5"], 3, 0), saleRow(f.sec["H6.1"], 40, 5)), "Numărare.")

	res, err := f.svc.UndoEntry(context.Background(), f.maria, id)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("undo: %v %d %s", err, res.Status, res.Body)
	}
	var resp EntryWriteResponse
	trDecode(t, res.Body, &resp)
	if resp.Toast != "Corecție anulată · 5 valori" {
		t.Errorf("undo toast = %q", resp.Toast)
	}
	want := []string{"H5 F -3 deleted", "H6.1 F -50 live", "H6.1 M -5 live", "H6.2 F -10 live"}
	if got := f.rowsOf(id); !slices.Equal(got, want) {
		t.Errorf("rows after the undo = %v, want %v", got, want)
	}
	var buyer, note *string
	if err := f.d.App.QueryRow(context.Background(), `select buyer, note from entry where id = $1`, id).Scan(&buyer, &note); err != nil {
		t.Fatal(err)
	}
	if buyer == nil || *buyer != "Ion Rusu" || note != nil {
		t.Errorf("buyer %v, note %v after the undo", buyer, note)
	}
}
