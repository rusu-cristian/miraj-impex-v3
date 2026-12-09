package export_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

const (
	pathProduction = "/api/export/production"
	pathFeed       = "/api/export/feed"
)

// TestProductionExport: the owner's Producție export of Hîrbovăț (the whole
// cycle) has the table with every week (SAPT 59 farm row: 11 806 eggs),
// the weekly readout (peak SAPT 30 at 90,3 %) and the stats (golden 23).
func TestProductionExport(t *testing.T) {
	d := testdb.NewSeeded(t)
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner})
	rec := getPath(h, pathProduction, "farmId="+farmID(t, d, "hirbovat").String())
	f := open(t, rec)
	if want := []string{"Producție", "Ouat pe săptămâni", "Indicatori"}; !slices.Equal(f.GetSheetList(), want) {
		t.Fatalf("sheets = %v, want %v", f.GetSheetList(), want)
	}
	if got, want := rec.Header().Get("Content-Disposition"), `attachment; filename="Hirbovat-Productie-SAPT20-59.xlsx"`; got != want {
		t.Errorf("Content-Disposition = %q, want %q", got, want)
	}

	prod := rows(t, f, "Producție")
	r := rowStarting(t, prod, "SAPT 59")
	var hdr []string
	for _, row := range prod {
		if slices.Contains(row, "ouă") {
			hdr = row
			break
		}
	}
	i := slices.Index(hdr, "ouă")
	if i < 0 {
		t.Fatalf("no ouă column in the Producție table")
	}
	cell, _ := excelize.CoordinatesToCellName(i+1, r)
	if got, _ := f.GetCellValue("Producție", cell, excelize.Options{RawCellValue: true}); got != "11806" {
		t.Errorf("SAPT 59 eggs = %q, want the number 11806", got)
	}
	rowStarting(t, prod, "SAPT 20") // every week of the cycle, not the newest four

	weekly := rows(t, f, "Ouat pe săptămâni")
	if len(weekly) < 40 {
		t.Errorf("Ouat pe săptămâni has %d rows, want a row per week of SAPT 20–59", len(weekly))
	}
	w := rowStarting(t, weekly, "30")
	if got, _ := f.GetCellValue("Ouat pe săptămâni", cellOf(2, w)); got != "90.3" {
		t.Errorf("SAPT 30 efectiv = %q, want 90.3", got)
	}

	stats := rows(t, f, "Indicatori")
	if got, want := stats[rowStarting(t, stats, "Indicator")-1], messages.ExportHeadersStats(); !slices.Equal(got, want) {
		t.Errorf("Indicatori header = %v, want %v", got, want)
	}
	p := rowStarting(t, stats, "Vârf de ouat")
	if got, _ := f.GetCellValue("Indicatori", cellOf(2, p)); got != "90.3" {
		t.Errorf("Vârf de ouat = %q, want 90.3 (golden 23)", got)
	}
	if got, _ := f.GetCellValue("Indicatori", cellOf(4, p)); got != "%" {
		t.Errorf("Vârf de ouat unit = %q, want %%", got)
	}
}

func cellOf(col, row int) string {
	c, _ := excelize.CoordinatesToCellName(col, row)
	return c
}

// TestProductionExportViewer: a viewer gets the same file, with no lei.
func TestProductionExportViewer(t *testing.T) {
	d := testdb.NewSeeded(t)
	hirbovat := farmID(t, d, "hirbovat")
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Observator", Role: auth.Viewer, FarmIDs: []uuid.UUID{hirbovat}})
	f := open(t, getPath(h, pathProduction, ""))
	if want := []string{"Producție", "Ouat pe săptămâni", "Indicatori"}; !slices.Equal(f.GetSheetList(), want) {
		t.Fatalf("sheets = %v, want %v", f.GetSheetList(), want)
	}
	noLei(t, f)
}

func noLei(t *testing.T, f *excelize.File) {
	t.Helper()
	for _, sheet := range f.GetSheetList() {
		for i, r := range rows(t, f, sheet) {
			for _, c := range r {
				if leiWord.MatchString(c) {
					t.Errorf("%s row %d: cell %q mentions lei", sheet, i+1, c)
				}
			}
		}
	}
}

var dateCell = regexp.MustCompile(`^\d\d\.\d\d\.\d{4}$`)

// TestFeedExportOwner: the owner's Hrană export of Hîrbovăț has Stoc, every
// delivery of the cycle (69, T8's figure; the unpriced one has no lei), Consum
// and Cost.
func TestFeedExportOwner(t *testing.T) {
	d := testdb.NewSeeded(t)
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner})
	rec := getPath(h, pathFeed, "farmId="+farmID(t, d, "hirbovat").String())
	f := open(t, rec)
	if want := []string{"Stoc", "Livrări", "Consum", "Cost"}; !slices.Equal(f.GetSheetList(), want) {
		t.Fatalf("sheets = %v, want %v", f.GetSheetList(), want)
	}
	if got, want := rec.Header().Get("Content-Disposition"), `attachment; filename="Hirbovat-Hrana-SAPT20-59.xlsx"`; got != want {
		t.Errorf("Content-Disposition = %q, want %q", got, want)
	}
	n, unpriced := 0, 0
	for _, r := range rows(t, f, "Livrări") {
		if len(r) > 1 && dateCell.MatchString(r[1]) {
			n++
			if len(r) < 7 || r[6] == "" {
				unpriced++
			}
		}
	}
	if n != 69 {
		t.Errorf("Livrări has %d deliveries, want 69", n)
	}
	if unpriced == 0 || unpriced == n {
		t.Errorf("%d of %d deliveries unpriced, want some but not all", unpriced, n)
	}
	rowStarting(t, rows(t, f, "Consum"), "SAPT 20")
	stock := rows(t, f, "Stoc")
	if got, want := stock[rowStarting(t, stock, "Fermă")-1], append(messages.ExportHeadersStock(), messages.ExportHeadReason(), messages.ExportHeadLastCycle()); !slices.Equal(got, want) {
		t.Errorf("Stoc header = %v, want %v", got, want)
	}
	rowStarting(t, stock, "Hîrbovăț")
	dels := rows(t, f, "Livrări")
	if got, want := dels[rowStarting(t, dels, messages.ExportHeadersDeliveries(true)[0])-1], messages.ExportHeadersDeliveries(true); !slices.Equal(got, want) {
		t.Errorf("Livrări header = %v, want %v", got, want)
	}
	cost := rows(t, f, "Cost")
	if !slices.ContainsFunc(cost, func(r []string) bool { return slices.Equal(r, messages.ExportHeadersCost()) }) {
		t.Errorf("Cost has no header row %v", messages.ExportHeadersCost())
	}
	rowStarting(t, cost, "Hîrbovăț · Seria 2026")
}

// TestFeedExportViewerHasNoCost: a viewer's feed export has no Cost sheet and
// no lei column or note anywhere.
func TestFeedExportViewerHasNoCost(t *testing.T) {
	d := testdb.NewSeeded(t)
	hirbovat := farmID(t, d, "hirbovat")
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Observator", Role: auth.Viewer, FarmIDs: []uuid.UUID{hirbovat}})
	f := open(t, getPath(h, pathFeed, "farmId="+hirbovat.String()))
	if want := []string{"Stoc", "Livrări", "Consum"}; !slices.Equal(f.GetSheetList(), want) {
		t.Fatalf("sheets = %v, want %v", f.GetSheetList(), want)
	}
	noLei(t, f)
	dels := rows(t, f, "Livrări")
	want := messages.ExportHeadersDeliveries(false)
	if got := dels[rowStarting(t, dels, want[0])-1]; !slices.Equal(got, want) {
		t.Errorf("viewer Livrări header = %v, want %v (no lei columns)", got, want)
	}
	n := 0
	for _, r := range dels {
		if len(r) > 1 && dateCell.MatchString(r[1]) {
			n++
			if len(r) > 5 {
				t.Errorf("viewer delivery row %v has more than farm, date, type, sex, kg", r)
			}
		}
	}
	if n != 69 {
		t.Errorf("Livrări has %d deliveries, want 69", n)
	}
}

// TestFeedExportAllFarms: without a farm the owner gets every farm, one
// Consum sheet each, named by the dates of the period.
func TestFeedExportAllFarms(t *testing.T) {
	d := testdb.NewSeeded(t)
	h := serve(t, d, &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner})
	for _, q := range []string{"", "farmId=all"} {
		rec := getPath(h, pathFeed, q)
		f := open(t, rec)
		if want := []string{"Stoc", "Livrări", "Consum Hîrbovăț", "Consum Telița", "Cost"}; !slices.Equal(f.GetSheetList(), want) {
			t.Errorf("%q: sheets = %v, want %v", q, f.GetSheetList(), want)
		}
		if got := rec.Header().Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="Toate-fermele-Hrana-\d\d\.\d\d\.\d{4}-\d\d\.\d\d\.\d{4}\.xlsx"$`).MatchString(got) {
			t.Errorf("%q: Content-Disposition = %q", q, got)
		}
	}
}

// TestReportExportErrors: the report exports refuse as their report routes do.
func TestReportExportErrors(t *testing.T) {
	d := testdb.NewSeeded(t)
	hirbovat, telita := farmID(t, d, "hirbovat"), farmID(t, d, "telita")
	owner := &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner}
	telitaManager := &auth.Principal{UserID: uuid.New(), Name: "Manager", Role: auth.Manager, FarmIDs: []uuid.UUID{telita}}
	for _, tc := range []struct {
		name   string
		caller *auth.Principal
		path   string
		query  string
		status int
		code   string
		param  string
		issue  string
	}{
		{"production, no session", nil, pathProduction, "", 401, "UNAUTHENTICATED", "", ""},
		{"feed, no session", nil, pathFeed, "", 401, "UNAUTHENTICATED", "", ""},
		{"production, vet", &auth.Principal{UserID: uuid.New(), Role: auth.Vet, FarmIDs: []uuid.UUID{hirbovat}}, pathProduction, "", 403, "FORBIDDEN", "", ""},
		{"feed, vet", &auth.Principal{UserID: uuid.New(), Role: auth.Vet, FarmIDs: []uuid.UUID{hirbovat}}, pathFeed, "", 403, "FORBIDDEN", "", ""},
		{"production, another farm", &auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{telita}}, pathProduction, "farmId=" + hirbovat.String(), 403, "FARM_FORBIDDEN", "", ""},
		{"feed, another farm", &auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{telita}}, pathFeed, "farmId=" + hirbovat.String(), 403, "FARM_FORBIDDEN", "", ""},
		{"production, unknown farm", owner, pathProduction, "farmId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"feed, unknown farm", owner, pathFeed, "farmId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"production, a growth farm", owner, pathProduction, "farmId=" + telita.String(), 400, "VALIDATION", "farmId", ""},
		{"production, no laying farm", telitaManager, pathProduction, "", 404, "NOT_FOUND", "", ""},
		{"production, a cycle of another farm", owner, pathProduction, "farmId=" + hirbovat.String() + "&cycleId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"production, farmId all", owner, pathProduction, "farmId=all", 400, "VALIDATION", "farmId", httpx.IssueBadType},
		{"production, repeated farmId", owner, pathProduction, "farmId=" + hirbovat.String() + "&farmId=" + telita.String(), 400, "VALIDATION", "farmId", httpx.IssueBadType},
		{"feed, cycleId", owner, pathFeed, "cycleId=" + uuid.NewString(), 400, "VALIDATION", "cycleId", httpx.IssueUnknownField},
		{"production, paging", owner, pathProduction, "count=4", 400, "VALIDATION", "count", httpx.IssueUnknownField},
		{"feed, cursor", owner, pathFeed, "cursor=x", 400, "VALIDATION", "cursor", httpx.IssueUnknownField},
		{"feed, format csv", owner, pathFeed, "format=csv", 400, "VALIDATION", "format", httpx.IssueOutOfRange},
		{"feed, bad period", owner, pathFeed, "period=weeks:0", 400, "VALIDATION", "period", httpx.IssueOutOfRange},
		{"feed, period in the future", owner, pathFeed, "period=interval:2026-11-01,2026-12-31", 400, "VALIDATION", "period", httpx.IssueOutOfRange},
		{"production, period in the future", owner, pathProduction, "farmId=" + hirbovat.String() + "&period=interval:2026-11-01,2026-12-31", 400, "VALIDATION", "period", httpx.IssueOutOfRange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := getPath(serve(t, d, tc.caller), tc.path, tc.query)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			var body struct {
				Error struct {
					Code   string        `json:"code"`
					Issues []httpx.Issue `json:"issues"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("not a JSON error: %v: %q", err, rec.Body)
			}
			if body.Error.Code != tc.code {
				t.Errorf("code %q, want %q", body.Error.Code, tc.code)
			}
			if tc.param != "" && (len(body.Error.Issues) == 0 || body.Error.Issues[0].Path != tc.param ||
				(tc.issue != "" && body.Error.Issues[0].Code != tc.issue)) {
				t.Errorf("issues %+v, want %s %s", body.Error.Issues, tc.param, tc.issue)
			}
		})
	}
}
