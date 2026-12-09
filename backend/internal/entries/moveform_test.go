package entries

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// T7 criterion 1: the query parameters of both forms, strictly.
func TestParseMoveFormQueries(t *testing.T) {
	id := uuid.New()
	const invalid = "Datele trimise nu sunt valide."
	for _, tc := range []struct {
		name  string
		query string
		sale  bool
		want  []httpx.Issue // nil = ok
	}{
		{"transfer ok", "date=2026-11-18", false, nil},
		{"transfer missing date", "", false, []httpx.Issue{{Path: "date", Code: httpx.IssueBadDate, Message: invalid}}},
		{"transfer bad date", "date=2026-02-30", false, []httpx.Issue{{Path: "date", Code: httpx.IssueBadDate, Message: invalid}}},
		{"transfer repeated date", "date=2026-11-18&date=2026-11-18", false, []httpx.Issue{{Path: "date", Code: httpx.IssueBadType, Message: invalid}}},
		{"transfer unknown", "date=2026-11-18&farmId=" + id.String(), false, []httpx.Issue{{Path: "farmId", Code: httpx.IssueUnknownField, Message: invalid}}},
		{"sale ok", "farmId=" + id.String() + "&date=2026-11-18", true, nil},
		{"sale missing farm", "date=2026-11-18", true, []httpx.Issue{{Path: "farmId", Code: httpx.IssueRequired, Message: invalid}}},
		{"sale missing date", "farmId=" + id.String(), true, []httpx.Issue{{Path: "date", Code: httpx.IssueBadDate, Message: invalid}}},
		{"sale malformed farm", "farmId=x&date=2026-11-18", true, []httpx.Issue{{Path: "farmId", Code: httpx.IssueBadType, Message: invalid}}},
		{"sale repeated and unknown", "farmId=" + id.String() + "&farmId=" + id.String() + "&date=2026-11-18&x=1", true, []httpx.Issue{
			{Path: "farmId", Code: httpx.IssueBadType, Message: invalid},
			{Path: "x", Code: httpx.IssueUnknownField, Message: invalid},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := http.NewRequest(http.MethodGet, "/api/forms/x?"+tc.query, nil)
			var err error
			if tc.sale {
				_, _, err = parseSaleFormQuery(r.URL.Query())
			} else {
				_, err = parseTransferFormQuery(r.URL.Query())
			}
			if tc.want == nil {
				if err != nil {
					t.Errorf("err = %v", err)
				}
				return
			}
			body := wantCode(t, err, http.StatusBadRequest, httpx.CodeValidation)
			if !slices.Equal(body.Issues, tc.want) {
				t.Errorf("issues = %+v,\nwant %+v", body.Issues, tc.want)
			}
		})
	}
}

func (f *formFixture) buildSale(farm uuid.UUID, date timex.Day) SaleFormResponse {
	f.t.Helper()
	res, err := BuildSaleForm(f.t.Context(), f.d.App, MoveFormInput{FarmID: farm, Date: date, Today: testdb.Today, Now: testdb.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func (f *formFixture) buildTransfer(p auth.Principal, date timex.Day) TransferFormResponse {
	f.t.Helper()
	res, err := BuildTransferForm(f.t.Context(), f.d.App, MoveFormInput{Principal: p, Date: date, Today: testdb.Today, Now: testdb.Now()})
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

// T7 criterion 2 on hand-built data: the Vânzare form of Hîrbovăț on 18.11
// (its active sections with birds, the retired H8 left out of the list and
// the hint, the emptied H7 as an empty hall), the same form on 13.11 before
// H7.1 was emptied, and the Telița cycle states.
func TestBuildMoveForms(t *testing.T) {
	f := newFormFixture(t)
	sale := f.buildSale(f.hirbovat, testdb.Today)
	if sale.Farm != (FormFarm{ID: f.hirbovat, Name: "Hîrbovăț", Type: "laying"}) || sale.SAPT == nil || *sale.SAPT != 46 ||
		sale.Cycle == nil || sale.Cycle.ID != f.cycle || sale.Cycle.Series != "Seria 2026" || sale.Empty != nil || sale.LockedReason != nil {
		t.Errorf("sale head = %+v", sale)
	}
	// Hîrbovăț on 18.11: H5.1 100 · 10, H5.2 50 · 0 (H7.1 is empty since 14.11, H8 is retired).
	if want := (httpx.SexPair[int]{F: 155, M: 10}); sale.Alive != want {
		t.Errorf("alive = %+v, want %+v", sale.Alive, want)
	}
	if want := messages.SaleFarmHint("laying", 3, 2, 155, 10); sale.Summary != want {
		t.Errorf("summary = %q, want %q", sale.Summary, want)
	}
	if got := moveCodes(sale.Sections); !slices.Equal(got, []string{"H5.1", "H5.2"}) {
		t.Errorf("sections = %v, want H5.1 and H5.2", got)
	}
	if sale.Sections[0].HallCode != "H5" || sale.Sections[0].Alive != (httpx.SexPair[int]{F: 100, M: 10}) {
		t.Errorf("H5.1 = %+v", sale.Sections[0])
	}
	wantHalls := []FormEmptyHall{{Hall: "H7", EmptySince: fday(time.November, 14), Label: messages.EmptyHallTile(fday(time.November, 14), []string{"H7.1"})}}
	if !slices.Equal(sale.EmptyHalls, wantHalls) {
		t.Errorf("emptyHalls = %+v, want %+v", sale.EmptyHalls, wantHalls)
	}

	// On 13.11 H7.1 still holds its 30 hens: it is listed, and H7 is not empty yet.
	before := f.buildSale(f.hirbovat, fday(time.November, 13))
	if got := moveCodes(before.Sections); !slices.Equal(got, []string{"H5.1", "H5.2", "H7.1"}) || len(before.EmptyHalls) != 0 {
		t.Errorf("13.11 sections = %v, emptyHalls = %+v", got, before.EmptyHalls)
	}

	// Telița (growth, no cycle on 18.11): the empty state, no sections with birds.
	telita := f.buildSale(f.telita, testdb.Today)
	if telita.Cycle != nil || telita.SAPT != nil || telita.Empty == nil || telita.Empty.Since == nil ||
		telita.Empty.Since.String() != "2025-12-31" || len(telita.Sections) != 0 || telita.EmptyHalls == nil {
		t.Errorf("Telița 18.11: %+v", telita)
	}
	// Telița on 1.06.2025 is in the closed Seria 2025 cycle: the lock sentence.
	closed := f.buildSale(f.telita, timex.MustDay(2025, time.June, 1))
	if closed.Cycle == nil || closed.Cycle.Series != "Seria 2025" || closed.LockedReason == nil ||
		*closed.LockedReason != messages.SeriesClosed("Seria 2025") {
		t.Errorf("Telița 1.06.2025: cycle %+v, lockedReason %v", closed.Cycle, closed.LockedReason)
	}

	// The transfer form for the manager (both farms): Hîrbovăț's active
	// sections in tree order, Telița with no cycle and its empty state.
	tr := f.buildTransfer(f.mgr, testdb.Today)
	if len(tr.Farms) != 2 || tr.Farms[0].Farm.ID != f.hirbovat || tr.Farms[1].Farm.ID != f.telita {
		t.Fatalf("farms = %+v", tr.Farms)
	}
	h := tr.Farms[0]
	if h.Cycle == nil || h.Cycle.SAPT != 46 || h.Cycle.StartDate != fday(time.January, 1) || h.Empty != nil ||
		h.Alive != (httpx.SexPair[int]{F: 155, M: 10}) || !slices.Equal(moveCodes(h.Sections), []string{"H5.1", "H5.2", "H7.1"}) {
		t.Errorf("Hîrbovăț transfer = %+v", h)
	}
	if h.Sections[2].Alive != (httpx.SexPair[int]{}) || h.Sections[2].HallCode != "H7" {
		t.Errorf("H7.1 = %+v, want 0 · 0 in hall H7", h.Sections[2])
	}
	te := tr.Farms[1]
	if te.Cycle != nil || te.Empty == nil || te.Empty.Since == nil || te.Empty.Since.String() != "2025-12-31" ||
		!slices.Equal(moveCodes(te.Sections), []string{"T1"}) {
		t.Errorf("Telița transfer = %+v", te)
	}
}

// moveCodes are the section codes of a form, in order.
func moveCodes(s []MoveFormSection) []string {
	out := []string{}
	for _, x := range s {
		out = append(out, x.Code)
	}
	return out
}

// T7 criterion 2 (access): vet and viewer 403 FORBIDDEN on both forms; a
// manager's other farm 403 FARM_FORBIDDEN; an owner's unknown farm 404; a day
// after today 400 on date; a manager sees only his own farms on Transfer.
func TestMoveFormService(t *testing.T) {
	f := newFormFixture(t)
	svc := NewService(db.NewStore(f.d.App), f.d.Clock)
	ctx := t.Context()
	viewer := auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{f.hirbovat}}
	onlyTelita := f.user("Tel", "tel", auth.Manager, f.telita)
	owner := auth.Principal{UserID: uuid.New(), Role: auth.Owner}
	today := testdb.Today

	for _, p := range []auth.Principal{f.vet, viewer} {
		_, err := svc.TransferForm(ctx, p, today)
		if body := wantCode(t, err, http.StatusForbidden, httpx.CodeForbidden); body.Message != "Nu ai acces la această pagină." {
			t.Errorf("transfer %s message = %q", p.Role, body.Message)
		}
		_, err = svc.SaleForm(ctx, p, f.hirbovat, today)
		wantCode(t, err, http.StatusForbidden, httpx.CodeForbidden)
	}
	_, err := svc.SaleForm(ctx, onlyTelita, f.hirbovat, today)
	wantCode(t, err, http.StatusForbidden, httpx.CodeFarmForbidden)
	_, err = svc.SaleForm(ctx, owner, uuid.New(), today)
	wantCode(t, err, http.StatusNotFound, httpx.CodeNotFound)

	tomorrow := today.AddDays(1)
	_, err = svc.TransferForm(ctx, f.mgr, tomorrow)
	body := wantCode(t, err, http.StatusBadRequest, httpx.CodeValidation)
	if want := []httpx.Issue{{Path: "date", Code: httpx.IssueOutOfRange, Message: messages.FutureDate(tomorrow, today)}}; !slices.Equal(body.Issues, want) {
		t.Errorf("transfer future: issues = %+v", body.Issues)
	}
	_, err = svc.SaleForm(ctx, f.mgr, f.hirbovat, tomorrow)
	wantCode(t, err, http.StatusBadRequest, httpx.CodeValidation)

	tr, err := svc.TransferForm(ctx, onlyTelita, today)
	if err != nil || len(tr.Farms) != 1 || tr.Farms[0].Farm.ID != f.telita {
		t.Errorf("manager with Telița only: %+v, %v", tr.Farms, err)
	}
	if res, err := svc.SaleForm(ctx, f.mgr, f.hirbovat, today); err != nil || res.Summary == "" {
		t.Errorf("manager on his farm: %+v, %v", res, err)
	}
}

// moveNoNullArrays fails for every array key of the list that is null in
// body (T7 criterion 3).
func moveNoNullArrays(t *testing.T, body []byte) {
	t.Helper()
	arrays := map[string]bool{"farms": true, "sections": true, "emptyHalls": true}
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				if val == nil && arrays[k] {
					t.Errorf("%s.%s is null", path, k)
				}
				walk(path+"."+k, val)
			}
		case []any:
			for i, e := range x {
				walk(fmt.Sprintf("%s[%d]", path, i), e)
			}
		}
	}
	walk("$", root)
}

// T7 criterion 1 and 3 over HTTP: the handler on a test mux (Routes mounts
// moveFormRoutes in T15): 200 with the shape, the strict query codes, vet
// 403, no session 401, no null array.
func TestMoveFormHandler(t *testing.T) {
	f := newFormFixture(t)
	mux := http.NewServeMux()
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).moveFormRoutes(mux, httpx.NewChain())
	serve := func(p *auth.Principal, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if p != nil {
			r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	w := serve(&f.mgr, "/api/forms/transfer?date=2026-11-18")
	var tr TransferFormResponse
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &tr) != nil || len(tr.Farms) != 2 {
		t.Errorf("transfer 200: %d %s", w.Code, w.Body)
	}
	moveNoNullArrays(t, w.Body.Bytes())

	sale := "/api/forms/sale?farmId=" + f.telita.String() + "&date=2026-11-18"
	w = serve(&f.mgr, sale)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"emptyHalls":[]`) || !strings.Contains(w.Body.String(), `"sections":[]`) {
		t.Errorf("sale 200: %d %s", w.Code, w.Body)
	}
	moveNoNullArrays(t, w.Body.Bytes())

	for _, tc := range []struct {
		path, code string
		status     int
		issue      string
	}{
		{"/api/forms/transfer", "bad_date", http.StatusBadRequest, `"path":"date","code":"bad_date"`},
		{"/api/forms/transfer?date=2026-11-18&x=1", "unknown_field", http.StatusBadRequest, `"path":"x","code":"unknown_field"`},
		{"/api/forms/sale?farmId=" + f.telita.String(), "bad_date", http.StatusBadRequest, `"path":"date","code":"bad_date"`},
		{"/api/forms/sale?farmId=" + f.telita.String() + "&date=2026-11-19", "out_of_range", http.StatusBadRequest, `"path":"date","code":"out_of_range"`},
	} {
		if w := serve(&f.mgr, tc.path); w.Code != tc.status || !strings.Contains(w.Body.String(), tc.issue) {
			t.Errorf("%s: %d %s, want %s", tc.path, w.Code, w.Body, tc.issue)
		}
	}
	if w := serve(&f.vet, "/api/forms/transfer?date=2026-11-18"); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"FORBIDDEN"`) {
		t.Errorf("vet transfer: %d %s", w.Code, w.Body)
	}
	if w := serve(&f.vet, sale); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"code":"FORBIDDEN"`) {
		t.Errorf("vet sale: %d %s", w.Code, w.Body)
	}
	if w := serve(nil, sale); w.Code != http.StatusUnauthorized {
		t.Errorf("no session: %d %s", w.Code, w.Body)
	}
}

// T7 criterion 1: one read snapshot per form (InReadTx, repeatable read,
// read only). The Vânzare form reads 3 statements; the Transfer form the
// farm list, then 3 per farm.
func TestMoveFormStatements(t *testing.T) {
	f := newFormFixture(t)
	var st formStatements
	pc, err := db.PoolConfig(testdb.DSN(f.d.Name), 1, &testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	prepare := pc.AfterConnect
	pc.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if _, err := conn.Exec(ctx, "set role "+testdb.RoleApp); err != nil {
			return err
		}
		return prepare(ctx, conn)
	}
	pc.ConnConfig.Tracer = &st
	pool, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	st.take()
	svc := NewService(db.NewStore(pool), f.d.Clock)

	run := func(want []string, call func() error) {
		t.Helper()
		if err := call(); err != nil {
			t.Fatal(err)
		}
		got := st.take()
		if len(got) < 2 || !strings.HasPrefix(got[0], "begin") || !strings.Contains(got[0], "repeatable read") ||
			!strings.Contains(got[0], "read only") || got[len(got)-1] != "commit" {
			t.Fatalf("statements %q: want one repeatable read, read only transaction", got)
		}
		if reads := got[1 : len(got)-1]; !slices.Equal(reads, want) {
			t.Errorf("reads %q,\nwant %q", reads, want)
		}
	}
	run([]string{"DailyFormHead", "DailyFormSections", "CalcSectionAliveEnd"}, func() error {
		_, err := svc.SaleForm(t.Context(), f.mgr, f.hirbovat, testdb.Today)
		return err
	})
	perFarm := []string{"DailyFormHead", "DailyFormSections", "CalcSectionAliveEnd"}
	run(append(append([]string{"FarmsListFarms"}, perFarm...), perFarm...), func() error {
		_, err := svc.TransferForm(t.Context(), f.mgr, testdb.Today)
		return err
	})
}
