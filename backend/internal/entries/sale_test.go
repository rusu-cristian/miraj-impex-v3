package entries

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// saleFixture is a laying farm "Hîrbovăț" (farmA) with the leaf H5, the hall
// H6 {H6.1, H6.2}, the retired leaf H8, one open auto cycle (Seria T from
// 01.11.2026) and, at the start of 18.11: H5 ♀ 50 · ♂ 5, H6.1 ♀ 200 · ♂ 20,
// H6.2 ♀ 100 · ♂ 10. The growth farm "Telița" (farmB, no birds, no cycle) has
// the leaf T1 and a closed Seria 2025 cycle until 10.11.2026.
type saleFixture struct {
	*saveFixture
	svc *Service
	sec map[string]uuid.UUID
	// vet, viewer and outsider (a manager of farmB only) are refused on farmA.
	vet, viewer, outsider, owner auth.Principal
}

func newSaleFixture(t *testing.T) *saleFixture {
	t.Helper()
	f := &saleFixture{saveFixture: newSaveFixture(t), sec: map[string]uuid.UUID{}}
	f.svc = NewService(db.NewStore(f.d.App), f.d.Clock)
	A, B := f.farmA, f.farmB

	f.sec["H5"] = f.id(`insert into section (farm_id, code, sort_order) values ($1, 'H5', 1) returning id`, A)
	f.sec["H6"] = f.id(`insert into section (farm_id, code, sort_order) values ($1, 'H6', 2) returning id`, A)
	f.sec["H6.1"] = f.id(`insert into section (farm_id, code, parent_id, sort_order) values ($1, 'H6.1', $2, 1) returning id`, A, f.sec["H6"])
	f.sec["H6.2"] = f.id(`insert into section (farm_id, code, parent_id, sort_order) values ($1, 'H6.2', $2, 2) returning id`, A, f.sec["H6"])
	f.sec["H8"] = f.id(`insert into section (farm_id, code, retired_at) values ($1, 'H8', $2) returning id`, A, testdb.Now())
	f.sec["T1"] = f.id(`insert into section (farm_id, code) values ($1, 'T1') returning id`, B)

	series := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria T', 'seria t', 2026, $1) returning id`, nov1)
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto')`, series, A, nov1)
	closed := f.id(`insert into series (name, name_key, year, placement_date, status, closed_at)
		values ('Seria 2025', 'seria 2025', 2025, $1, 'closed', $2) returning id`, timex.MustDay(2025, time.March, 7), testdb.Now())
	f.exec(`insert into cycle (series_id, farm_id, start_date, end_date, started_by, ended_by)
		values ($1, $2, $3, $4, 'auto', 'emptied')`, closed, B, timex.MustDay(2026, time.October, 1), timex.MustDay(2026, time.November, 10))

	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`, A, nov1, series)
	for _, b := range []struct {
		code, sex string
		qty       int
	}{{"H5", "F", 50}, {"H5", "M", 5}, {"H6.1", "F", 200}, {"H6.1", "M", 20}, {"H6.2", "F", 100}, {"H6.2", "M", 10}} {
		f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, $5, 'placement', $6)`,
			placement, A, f.sec[b.code], nov1, b.sex, b.qty)
	}

	user := func(name, login, role string, farms ...uuid.UUID) auth.Principal {
		id := f.id(`insert into app_user (name, login, password_hash, role) values ($1, $2, 'x', $3) returning id`, name, login, role)
		if farms == nil && role != "owner" {
			farms = []uuid.UUID{}
		}
		return auth.Principal{UserID: id, Name: name, Role: auth.Role(role), FarmIDs: farms}
	}
	f.vet = user("Dr. Ceban", "ceban", "vet", A)
	f.viewer = user("Ana", "ana", "viewer", A)
	f.outsider = user("Vasile", "vasile", "manager", B)
	f.owner = user("Proprietar", "owner", "owner")
	return f
}

// exec runs a statement of the fixture's setup.
func (f *saleFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.App.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// saleRow is one section of a sale with its F and M counts.
func saleRow(sec uuid.UUID, f, m int64) SaleRow {
	return SaleRow{SectionID: sec, F: dnum(f), M: dnum(m)}
}

// saleReq is a create of farmA on 18.11 with the rows.
func (f *saleFixture) saleReq(rows ...SaleRow) SaleCreateRequest {
	return SaleCreateRequest{SaleValues: SaleValues{FarmID: f.farmA, Date: nov18, Rows: rows}}
}

func (f *saleFixture) sale(p auth.Principal, req SaleCreateRequest) (Result, error) {
	f.t.Helper()
	return f.svc.CreateSale(context.Background(), p, req)
}

func (f *saleFixture) countWhere(table, where string) int {
	f.t.Helper()
	var n int
	if err := f.d.App.QueryRow(context.Background(), "select count(*) from "+table+" where "+where).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// liveKinds are the live_event types of the test so far, in order.
func (f *saleFixture) liveKinds() []string {
	f.t.Helper()
	rows, err := f.d.App.Query(context.Background(), `select type from live_event order by id`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// cycleEnd is the end date and ended_by of farmA's only cycle ("" when open).
func (f *saleFixture) cycleEnd() (string, string) {
	f.t.Helper()
	var end, endedBy *string
	if err := f.d.App.QueryRow(context.Background(),
		`select end_date::text, ended_by::text from cycle where farm_id = $1`, f.farmA).Scan(&end, &endedBy); err != nil {
		f.t.Fatal(err)
	}
	e, b := "", ""
	if end != nil {
		e = *end
	}
	if endedBy != nil {
		b = *endedBy
	}
	return e, b
}

// moveAnswer decodes a 201 or 200 move answer.
func moveAnswer(t *testing.T, body []byte) MoveWriteResponse {
	t.Helper()
	var r MoveWriteResponse
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return r
}

// T6 criterion 5 (validation): every level-1 issue with its path and sentence.
func TestSaleValidate(t *testing.T) {
	h5, h6, h6x, h8, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	refs := SaleRefs{Sections: map[uuid.UUID]SaleSectionRef{
		h5:  {Code: "H5", Leaf: true},
		h6:  {Code: "H6", Leaf: false},
		h6x: {Code: "H6.1", Leaf: true},
		h8:  {Code: "H8", Leaf: true, Retired: true},
	}}
	farm := uuid.New()
	day := timex.MustDay(2026, time.November, 18)
	dec := func(s string) *num.Num { x := num.MustParse(s); return &x }
	base := func(rows ...SaleRow) SaleCreateRequest {
		return SaleCreateRequest{SaleValues: SaleValues{FarmID: farm, Date: day, Rows: rows}}
	}
	row := func(sec uuid.UUID, f, m *num.Num) SaleRow { return SaleRow{SectionID: sec, F: f, M: m} }
	for _, tc := range []struct {
		name string
		req  SaleCreateRequest
		want []httpx.Issue
	}{
		{"valid", base(saleRow(h5, 10, 2), saleRow(h6x, 0, 1)), nil},
		{"missing farm, date and rows", SaleCreateRequest{}, []httpx.Issue{
			{Path: "farmId", Code: "required", Message: messages.InvalidData()},
			{Path: "date", Code: "required", Message: messages.InvalidData()},
			{Path: "rows", Code: "required", Message: messages.InvalidData()},
		}},
		{"unknown, hall, retired and repeated sections", base(
			row(other, dec("1"), nil), row(h6, dec("1"), nil), row(h8, dec("1"), nil), row(h5, dec("1"), nil), row(h5, dec("1"), nil)), []httpx.Issue{
			{Path: "rows[0].sectionId", Code: "out_of_range", Message: messages.InvalidData()},
			{Path: "rows[1].sectionId", Code: "out_of_range", Message: messages.InvalidData()},
			{Path: "rows[2].sectionId", Code: "out_of_range", Message: messages.InvalidData()},
			{Path: "rows[4].sectionId", Code: "out_of_range", Message: messages.InvalidData()},
		}},
		{"counts not integral, negative or too big", base(
			row(h5, dec("1.5"), dec("-1")), row(h6x, dec("3000000000"), nil)), []httpx.Issue{
			{Path: "rows[0].F", Code: "not_integer", Message: messages.NotAnInteger("H5", dbq.SexF)},
			{Path: "rows[0].M", Code: "out_of_range", Message: messages.NotAnInteger("H5", dbq.SexM)},
			{Path: "rows[1].F", Code: "out_of_range", Message: messages.InvalidData()},
		}},
		{"nothing typed", base(row(h5, dec("0"), nil), row(h6x, nil, dec("0"))), []httpx.Issue{
			{Path: "rows", Code: "out_of_range", Message: messages.SaleNothing()},
		}},
		{"buyer and note too long, blank buyer", func() SaleCreateRequest {
			r := base(row(h5, dec("1"), nil))
			r.Buyer = ptr(strings.Repeat("a", 121))
			r.Note = ptr(strings.Repeat("n", 501))
			return r
		}(), []httpx.Issue{
			{Path: "buyer", Code: "too_long", Message: messages.InvalidData()},
			{Path: "note", Code: "too_long", Message: messages.InvalidData()},
		}},
		{"blank buyer and note are none", func() SaleCreateRequest {
			r := base(row(h5, dec("1"), nil))
			r.Buyer = ptr("   ")
			r.Note = ptr(" ")
			return r
		}(), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v httpx.Validator
			tc.req.Validate(&v, refs)
			got := v.Issues()
			if len(got) != len(tc.want) {
				t.Fatalf("issues %+v, want %+v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("issue %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// T6 criterion 5: a partial sale continues the line; the sale is written as
// negative sale rows, the buyer trimmed, the audit and the live events.
func TestSaleCreatePartial(t *testing.T) {
	f := newSaleFixture(t)
	ctx := context.Background()
	before := f.rows()
	req := f.saleReq(saleRow(f.sec["H6.1"], 50, 5))
	req.Buyer = ptr("  Ion Rusu  ")
	req.Note = ptr("  ")

	res, err := f.sale(f.ion, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusCreated {
		t.Fatalf("status %d", res.Status)
	}
	body := string(res.Body)
	if !strings.Contains(body, `"warnings":[]`) || strings.Contains(body, `"sections"`) {
		t.Errorf("body %s: want warnings [] and no sections", body)
	}
	got := moveAnswer(t, res.Body)
	wantEffects := []Effect{{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 3", Sub: "rămân ♀ 300 · ♂ 30", Cycle: "continue"}}
	if len(got.Effects) != 1 || got.Effects[0] != wantEffects[0] {
		t.Errorf("effects %+v, want %+v", got.Effects, wantEffects)
	}
	if got.Toast != "Vânzare înregistrată · ♀ 50 · ♂ 5 · Hîrbovăț · ciclul continuă" {
		t.Errorf("toast %q", got.Toast)
	}
	if got.Alive == nil || *got.Alive != (httpx.SexPair[int]{F: 300, M: 30}) {
		t.Errorf("alive %+v", got.Alive)
	}

	var kind, buyer string
	var note *string
	if err := f.d.App.QueryRow(ctx, `select kind::text, buyer, note from entry where id = $1`, got.Entry.ID).Scan(&kind, &buyer, &note); err != nil {
		t.Fatal(err)
	}
	if kind != "sale" || buyer != "Ion Rusu" || note != nil {
		t.Errorf("entry kind %q buyer %q note %v", kind, buyer, note)
	}
	if n := f.countWhere("bird_event", "type = 'sale' and section_id = '"+f.sec["H6.1"].String()+"' and ((sex = 'F' and qty = -50) or (sex = 'M' and qty = -5))"); n != 2 {
		t.Errorf("sale rows %d, want 2", n)
	}
	if n := f.countWhere("bird_event", "type = 'sale'"); n != 2 {
		t.Errorf("sale rows %d, want 2 (no row for a sex with no count)", n)
	}
	var action, summary string
	var types []string
	if err := f.d.App.QueryRow(ctx, `select action::text, summary, record_types from audit_log where entry_id = $1`, got.Entry.ID).
		Scan(&action, &summary, &types); err != nil {
		t.Fatal(err)
	}
	if action != "create" || summary != "Vânzare · H6.1" || len(types) != 1 || types[0] != "vanzare" {
		t.Errorf("audit %q %q %v", action, summary, types)
	}
	if kinds := f.liveKinds(); strings.Join(kinds, ",") != "entry.created,counts.changed" {
		t.Errorf("live %v", kinds)
	}
	if end, _ := f.cycleEnd(); end != "" {
		t.Errorf("the cycle closed on a partial sale: end %q", end)
	}
	if after := f.rows(); after[0] != before[0]+1 || after[1] != before[1]+1 || after[2] != before[2]+2 || after[3] != before[3] {
		t.Errorf("rows %v -> %v", before, after)
	}
}

// T6 criterion 5: selling everything asks for the confirmation (409 with the
// Dialog, nothing written), a dry run carries it as confirm, and the confirmed
// save closes the cycle with audit cycle_auto_close.
func TestSaleEmptiesFarm(t *testing.T) {
	f := newSaleFixture(t)
	ctx := context.Background()
	before := f.rows()
	all := f.saleReq(saleRow(f.sec["H5"], 50, 5), saleRow(f.sec["H6.1"], 200, 20), saleRow(f.sec["H6.2"], 100, 10))

	_, err := f.sale(f.ion, all)
	status, body := errBody(t, err)
	wantTitle := "Înregistrează vânzarea și închide ciclul la Hîrbovăț"
	wantBody := "Vinzi toate păsările din Hîrbovăț pe 18.11.2026: ♀ 350 · ♂ 35. Ferma ajunge la 0 păsări și ciclul ei se închide."
	if status != http.StatusConflict || body.Code != httpx.CodeConfirmRequired || body.Message != wantTitle ||
		body.Dialog == nil || body.Dialog.Title != wantTitle || body.Dialog.Body != wantBody {
		t.Fatalf("status %d body %+v", status, body)
	}
	if f.rows() != before {
		t.Errorf("a refused confirmation wrote rows: %v -> %v", before, f.rows())
	}

	res, err := f.svc.CreateSale(ctx, f.ion, SaleCreateRequest{WriteMeta: httpx.WriteMeta{DryRun: true}, SaleValues: all.SaleValues})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusOK {
		t.Fatalf("dry run status %d", res.Status)
	}
	var preview MoveDryRun
	if err := json.Unmarshal(res.Body, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Confirm == nil || preview.Confirm.Title != wantTitle || preview.Confirm.Body != wantBody {
		t.Errorf("confirm %+v", preview.Confirm)
	}
	wantLines := []Effect{
		{Farm: "Hîrbovăț", Line: "Ciclu închis la Hîrbovăț, sapt. 3", Sub: "ferma ajunge la 0 păsări", Cycle: "close"},
	}
	if len(preview.Effects) != 1 || preview.Effects[0] != wantLines[0] {
		t.Errorf("dry run effects %+v", preview.Effects)
	}
	if f.rows() != before {
		t.Errorf("a dry run wrote rows: %v -> %v", before, f.rows())
	}

	all.ConfirmEmptiesFarm = true
	res, err = f.sale(f.ion, all)
	if err != nil {
		t.Fatal(err)
	}
	got := moveAnswer(t, res.Body)
	if got.Toast != "Vânzare înregistrată · ♀ 350 · ♂ 35 · Hîrbovăț · ciclul închis" {
		t.Errorf("toast %q", got.Toast)
	}
	if len(got.Effects) != 1 || got.Effects[0] != wantLines[0] {
		t.Errorf("effects %+v", got.Effects)
	}
	if got.Alive == nil || *got.Alive != (httpx.SexPair[int]{}) {
		t.Errorf("alive %+v", got.Alive)
	}
	if end, endedBy := f.cycleEnd(); end != "2026-11-18" || endedBy != "emptied" {
		t.Errorf("cycle end %q ended_by %q", end, endedBy)
	}
	if n := f.countWhere("audit_log", "action = 'cycle_auto_close' and entity = 'cycle'"); n != 1 {
		t.Errorf("cycle_auto_close rows %d, want 1", n)
	}
	if kinds := f.liveKinds(); strings.Join(kinds, ",") != "entry.created,counts.changed,cycle.closed" {
		t.Errorf("live %v", kinds)
	}
}

// T6 criterion 5: a sale over the birds alive in its section is refused with the
// field and the banner (§6.1); exactly the alive count passes; a dry run carries
// the refusal in its body.
func TestSaleOverAlive(t *testing.T) {
	f := newSaleFixture(t)
	before := f.rows()
	over := f.saleReq(saleRow(f.sec["H6.2"], 0, 98))

	_, err := f.sale(f.ion, over)
	status, body := errBody(t, err)
	wantField := messages.SaleOverAlive("H6.2", dbq.SexM, 98, 10, nov18)
	wantBanner := messages.SaleRefused("Hîrbovăț", "H6.2", dbq.SexM, -88, nov18)
	if status != http.StatusUnprocessableEntity || body.Code != httpx.CodeRefused || body.Message != wantBanner {
		t.Fatalf("status %d body %+v", status, body)
	}
	if len(body.Refusals) != 1 || body.Refusals[0].Field != "rows[0].M" || body.Refusals[0].Message != wantField ||
		body.Refusals[0].Max == nil || *body.Refusals[0].Max != 10 || body.Refusals[0].SectionCode != "H6.2" {
		t.Errorf("refusals %+v, want field %q", body.Refusals, wantField)
	}
	if f.rows() != before {
		t.Errorf("a refused sale wrote rows: %v -> %v", before, f.rows())
	}

	dry := f.saleReq(saleRow(f.sec["H6.2"], 0, 98))
	dry.DryRun = true
	res, err := f.sale(f.ion, dry)
	if err != nil {
		t.Fatal(err)
	}
	var preview MoveDryRun
	if err := json.Unmarshal(res.Body, &preview); err != nil || res.Status != http.StatusOK {
		t.Fatalf("dry run %d %s", res.Status, res.Body)
	}
	if len(preview.Refusals) != 1 || preview.Refusals[0].Message != wantField {
		t.Errorf("dry run refusals %+v", preview.Refusals)
	}

	exact := f.saleReq(saleRow(f.sec["H6.2"], 0, 10))
	if _, err := f.sale(f.ion, exact); err != nil {
		t.Errorf("the exact alive count is refused: %v", err)
	}
}

// T6 criterion 5: a sale whose §6.1 check is not reached (a closed series) is
// 409 SERIES_CLOSED, a future date 422 on date; neither writes a row.
func TestSaleFutureAndClosedSeries(t *testing.T) {
	f := newSaleFixture(t)
	before := f.rows()
	future := f.saleReq(saleRow(f.sec["H5"], 1, 0))
	future.Date = timex.MustDay(2026, time.November, 19)
	_, err := f.sale(f.ion, future)
	status, body := errBody(t, err)
	if status != http.StatusUnprocessableEntity || len(body.Refusals) != 1 || body.Refusals[0].Field != "date" ||
		body.Message != messages.FutureDate(future.Date, nov18) {
		t.Errorf("future: status %d body %+v", status, body)
	}

	closed := SaleCreateRequest{SaleValues: SaleValues{FarmID: f.farmB, Date: timex.MustDay(2026, time.November, 5),
		Rows: []SaleRow{saleRow(f.sec["T1"], 1, 0)}}}
	_, err = f.sale(f.ion, closed)
	status, body = errBody(t, err)
	if status != http.StatusConflict || body.Code != httpx.CodeSeriesClosed || body.Message != messages.SeriesClosed("Seria 2025") {
		t.Errorf("closed: status %d body %+v", status, body)
	}
	if f.rows() != before {
		t.Errorf("refused sales wrote rows: %v -> %v", before, f.rows())
	}
}

// T6 criterion 5: vet and viewer are 403 FORBIDDEN, a manager without the farm
// 403 FARM_FORBIDDEN; the handler answers in the order decode → role → farm →
// sections → Validate, with the envelope of each refusal.
func TestSaleAccessAndHandler(t *testing.T) {
	f := newSaleFixture(t)
	req := f.saleReq(saleRow(f.sec["H5"], 1, 0))
	for _, tc := range []struct {
		name string
		p    auth.Principal
		code string
		stat int
	}{
		{"vet", f.vet, httpx.CodeForbidden, http.StatusForbidden},
		{"viewer", f.viewer, httpx.CodeForbidden, http.StatusForbidden},
		{"manager without the farm", f.outsider, httpx.CodeFarmForbidden, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.sale(tc.p, req)
			status, body := errBody(t, err)
			if status != tc.stat || body.Code != tc.code {
				t.Errorf("status %d code %s", status, body.Code)
			}
		})
	}

	mux := http.NewServeMux()
	NewHandler(f.svc).saleSaveRoutes(mux, httpx.NewChain())
	post := func(p auth.Principal, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(auth.WithPrincipal(context.Background(), p), http.MethodPost,
			"/api/entries/sale", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	body := func(farm uuid.UUID, rows string) string {
		return `{"farmId":"` + farm.String() + `","date":"2026-11-18","rows":[` + rows + `]}`
	}
	h5 := `{"sectionId":"` + f.sec["H5"].String() + `","F":1}`
	retired := `{"sectionId":"` + f.sec["H8"].String() + `","F":1}`
	for _, tc := range []struct {
		name string
		p    auth.Principal
		body string
		stat int
		code string
	}{
		{"created", f.ion, body(f.farmA, h5), http.StatusCreated, ""},
		{"retired section", f.ion, body(f.farmA, retired), http.StatusBadRequest, httpx.CodeValidation},
		{"vet", f.vet, body(f.farmA, h5), http.StatusForbidden, httpx.CodeForbidden},
		{"other farm", f.outsider, body(f.farmA, h5), http.StatusForbidden, httpx.CodeFarmForbidden},
		{"owner's unknown farm", f.owner, body(uuid.New(), h5), http.StatusNotFound, httpx.CodeNotFound},
		{"unknown field", f.ion, `{"farmId":"` + f.farmA.String() + `","date":"2026-11-18","rows":[` + h5 + `],"price":1}`, http.StatusBadRequest, httpx.CodeValidation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := post(tc.p, tc.body)
			if w.Code != tc.stat {
				t.Fatalf("status %d body %s", w.Code, w.Body)
			}
			if tc.code != "" && !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Errorf("body %s, want code %s", w.Body, tc.code)
			}
		})
	}
}

// A failed create of a sale holds no key: the sale can be sent again after the
// refusal with the same clientRequestId and succeeds (no replay row is kept).
func TestSaleRefusalKeepsNoReplay(t *testing.T) {
	f := newSaleFixture(t)
	key := uuid.New()
	req := f.saleReq(saleRow(f.sec["H6.2"], 0, 98))
	req.ClientRequestID = &key
	if _, err := f.sale(f.ion, req); err == nil {
		t.Fatal("over-alive sale accepted")
	}
	req.Rows[0].M = dnum(10)
	if _, err := f.sale(f.ion, req); err != nil {
		t.Fatalf("the corrected sale: %v", err)
	}
	if n := f.countWhere("request_replay", "client_request_id = '"+key.String()+"'"); n != 1 {
		t.Errorf("replay rows for the key: %d", n)
	}
}

// COR-1: the `alive` of a sale's delete, restore and undo is the farm's birds
// after the change.
func TestSaleRemovalAlive(t *testing.T) {
	f := newSaleFixture(t)
	ctx := context.Background()
	res, err := f.sale(f.ion, f.saleReq(saleRow(f.sec["H6.1"], 50, 5)))
	if err != nil {
		t.Fatal(err)
	}
	ref := moveAnswer(t, res.Body).Entry
	res, err = f.sale(f.ion, f.saleReq(saleRow(f.sec["H5"], 10, 0)))
	if err != nil {
		t.Fatal(err)
	}
	second := moveAnswer(t, res.Body).Entry // the undo target: its create is the latest action
	for _, step := range []struct {
		name string
		do   func() (Result, error)
		want httpx.SexPair[int]
	}{
		{"delete", func() (Result, error) { return f.svc.DeleteEntry(ctx, f.ion, ref.ID, DeleteRequest{}) }, httpx.SexPair[int]{F: 340, M: 35}},
		{"restore", func() (Result, error) { return f.svc.RestoreEntry(ctx, f.ion, ref.ID) }, httpx.SexPair[int]{F: 290, M: 30}},
		{"undo", func() (Result, error) { return f.svc.UndoEntry(ctx, f.ion, second.ID) }, httpx.SexPair[int]{F: 300, M: 30}},
	} {
		r, err := step.do()
		if err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		var got EntryWriteResponse
		if err := json.Unmarshal(r.Body, &got); err != nil {
			t.Fatal(err)
		}
		if got.Alive == nil || *got.Alive != step.want {
			t.Errorf("%s alive %+v, want %+v", step.name, got.Alive, step.want)
		}
	}
}
