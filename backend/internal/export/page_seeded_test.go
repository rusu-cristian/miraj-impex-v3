package export_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/export"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

func serve(t *testing.T, d *testdb.DB, p *auth.Principal) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	export.NewHandler(export.NewService(db.NewStore(d.App), d.Clock)).Routes(mux, httpx.NewChain(withCaller))
	return mux
}

func farmID(t *testing.T, d *testdb.DB, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from farm where name_key = $1`, key).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func get(h http.Handler, query string) *httptest.ResponseRecorder {
	return getPath(h, "/api/export", query)
}

func getPath(h http.Handler, path, query string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path+"?"+query, nil))
	return rec
}

func open(t *testing.T, rec *httptest.ResponseRecorder) *excelize.File {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func rows(t *testing.T, f *excelize.File, sheet string) [][]string {
	t.Helper()
	r, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// rowStarting is the 1-based row whose first cell starts with prefix.
func rowStarting(t *testing.T, rs [][]string, prefix string) int {
	t.Helper()
	for i, r := range rs {
		if len(r) > 0 && strings.HasPrefix(r[0], prefix) {
			return i + 1
		}
	}
	t.Fatalf("no row starts with %q", prefix)
	return 0
}

// pageQuery is the Hîrbovăț Păsări page, the whole cycle by day.
func pageQuery(t *testing.T, d *testdb.DB) string {
	return "format=xlsx&view=farm&farmId=" + farmID(t, d, "hirbovat").String() + "&tab=pasari&period=cycle&grain=day"
}

// TestPageExportOwner: the owner's export of the Hîrbovăț page has one sheet
// per tab with every week of the cycle (SAPT 20–59); the Producție week row
// of SAPT 58 is golden 20 (47 512 eggs, 30,4 %), a day is a real date, the
// Păsări foot is "Total SAPT 20–59" and Hrană has the Lei column.
func TestPageExportOwner(t *testing.T) {
	d := testdb.NewSeeded(t)
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner})
	rec := get(h, pageQuery(t, d))
	f := open(t, rec)
	if want := []string{"Rezumat", "Păsări", "Hrană", "Greutate", "Producție"}; !slices.Equal(f.GetSheetList(), want) {
		t.Fatalf("sheets = %v, want %v", f.GetSheetList(), want)
	}
	if got, want := rec.Header().Get("Content-Disposition"), `attachment; filename="Hirbovat-Pasari-SAPT20-59.xlsx"`; got != want {
		t.Errorf("Content-Disposition = %q, want %q", got, want)
	}

	prod := rows(t, f, "Producție")
	r := rowStarting(t, prod, "SAPT 58")
	hdr := prod[6] // the leaf header row
	col := func(label string) string {
		i := slices.Index(hdr, label)
		if i < 0 {
			t.Fatalf("no column %q in %v", label, hdr)
		}
		name, _ := excelize.CoordinatesToCellName(i+1, r)
		return name
	}
	if got, _ := f.GetCellValue("Producție", col("ouă"), excelize.Options{RawCellValue: true}); got != "47512" {
		t.Errorf("SAPT 58 eggs = %q, want the number 47512", got)
	}
	if got, _ := f.GetCellValue("Producție", col("% ouat")); got != "30.4" {
		t.Errorf("SAPT 58 lay = %q, want 30.4", got)
	}

	dayRow := rowStarting(t, rows(t, f, "Rezumat"), "18.11.2026")
	cell, _ := excelize.CoordinatesToCellName(1, dayRow)
	style, err := f.GetCellStyle("Rezumat", cell)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.GetStyle(style)
	if err != nil || st.CustomNumFmt == nil || *st.CustomNumFmt != "dd.mm.yyyy" {
		t.Errorf("18.11.2026 style = %+v (%v), want the dd.mm.yyyy date format", st, err)
	}
	if raw, _ := f.GetCellValue("Rezumat", cell, excelize.Options{RawCellValue: true}); raw != "46344" {
		t.Errorf("18.11.2026 raw = %q, want the serial 46344", raw)
	}

	rowStarting(t, rows(t, f, "Păsări"), "Total SAPT 20–59")
	if !slices.Contains(rows(t, f, "Hrană")[6], "Lei") {
		t.Errorf("Hrană header %v has no Lei column for the owner", rows(t, f, "Hrană")[6])
	}
}

// leiWord is the word "lei" (not "zilei").
var leiWord = regexp.MustCompile(`(?i)\blei\b`)

// TestPageExportViewerHasNoLei: a viewer's export carries no lei anywhere:
// no Lei column, no lei note (the builders are called without prices).
func TestPageExportViewerHasNoLei(t *testing.T) {
	d := testdb.NewSeeded(t)
	hirbovat := farmID(t, d, "hirbovat")
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Observator", Role: auth.Viewer, FarmIDs: []uuid.UUID{hirbovat}})
	f := open(t, get(h, pageQuery(t, d)))
	for _, sheet := range f.GetSheetList() {
		for i, r := range rows(t, f, sheet) {
			for _, c := range r {
				if leiWord.MatchString(c) {
					t.Errorf("%s row %d: viewer cell %q mentions lei", sheet, i+1, c)
				}
			}
		}
	}
}
