package reports_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

func (s seeded) production(t *testing.T, p auth.Principal, q reports.ProductionQuery) reports.ProductionResponse {
	t.Helper()
	res, err := reports.BuildProduction(t.Context(), s.d.App, reports.ProductionInput{
		Principal: p, Query: q, Today: testdb.Today, Now: testdb.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// statLine is a stat at the precision the board prints: the value, the ♂
// value, the guide and the difference, "-" for none.
type statLine struct {
	ID, Value, ValueM, Guide, Diff, Status string
	Lines                                  []string
}

func statLines(res reports.ProductionResponse) []statLine {
	fix := func(n *num.Num, places int32) string {
		if n == nil {
			return "-"
		}
		return n.Decimal().StringFixed(places)
	}
	out := []statLine{}
	for _, st := range res.Stats {
		valuePlaces, guidePlaces := int32(1), int32(1)
		switch st.ID {
		case reports.StatEggsCycle:
			valuePlaces = 0
		case reports.StatCumMortality:
			valuePlaces, guidePlaces = 2, 2
		}
		l := statLine{
			ID: st.ID, Value: fix(st.Value, valuePlaces), ValueM: fix(st.ValueM, valuePlaces),
			Guide: fix(st.Guide, guidePlaces), Diff: fix(st.Diff, 1), Status: "-", Lines: st.Lines,
		}
		if st.Status != nil {
			l.Status = string(*st.Status)
		}
		out = append(out, l)
	}
	return out
}

// TestProductionOwnerSeeded: the owner's default Producție report (S14): the
// farm select, the title, the newest 4 weeks, the readout of the cycle's lay
// and the six stats (golden 10, 23).
func TestProductionOwnerSeeded(t *testing.T) {
	s := newSeeded(t)
	res := s.production(t, s.owner, reports.ProductionQuery{})

	wantFarms := []reports.ProductionFarm{
		{ID: s.hirbovat, Name: "Hîrbovăț", Laying: true},
		{ID: s.telita, Name: "Telița", Note: "creștere, fără ouă"},
	}
	if !cmp.Equal(res.Filters.Farms, wantFarms) {
		t.Errorf("filters.farms = %+v, want %+v", res.Filters.Farms, wantFarms)
	}
	if res.Filters.FarmID == nil || *res.Filters.FarmID != s.hirbovat || res.Filters.Period.Kind != "cycle" {
		t.Errorf("filters = %+v, want Hîrbovăț, period cycle", res.Filters)
	}
	if want := "Producție · Hîrbovăț · Seria 2026 · SAPT 56–59 · pe zile și hale"; res.Title != want {
		t.Errorf("title = %q, want %q", res.Title, want)
	}
	if res.Empty != nil {
		t.Errorf("empty = %+v, want null", res.Empty)
	}
	if res.Table == nil || res.Table.Scope.View != "report-production" || len(res.Table.Weeks) != 4 ||
		res.Table.Loaded == nil || res.Table.Loaded.SaptFrom != 56 || res.Table.Loaded.SaptTo != 59 {
		t.Errorf("table = %+v, want the 4 weeks SAPT 56–59", res.Table)
	}

	r := res.Readout
	if r == nil || r.Kind != "lay" || r.Label != "SAPT 59 · efectiv 40,4% · ghid 57,6% · −17,2 pct" {
		t.Fatalf("readout = %+v", r)
	}
	if r.Status == nil || *r.Status != calc.Abatere {
		t.Errorf("readout status = %v, want abatere", r.Status)
	}
	// Verify 6: the SAPT 30 point holds the exact ratio, 168 122 ÷ 186 088.
	i := slices.IndexFunc(r.Series, func(p farms.ReadoutPoint) bool { return p.Sapt == 30 })
	if i < 0 || r.Series[i].Value == nil || r.Series[i].Value.Decimal().StringFixed(1) != "90.3" ||
		r.Series[i].Guide.Decimal().StringFixed(1) != "88.1" {
		t.Errorf("readout SAPT 30 = %+v, want 90.3 vs 88.1", r.Series[i])
	}

	want := []statLine{
		{"eggsCycle", "5073155", "-", "-", "-", "-", []string{
			"10.03–18.11.2026 · Cat. 1–3 + incubabile", "primele ouă 10.03.2026 · SAPT 23"}},
		{"peakLay", "90.3", "-", "88.1", "2.2", "in_norma", []string{"ghid 88,1% · +2,2 pct", "SAPT 30 · 28.04–04.05.2026"}},
		{"incubableCycle", "96.6", "-", "-", "-", "-", []string{"4 902 522 din 5 073 155 ouă", "ghid: – fără date în ghid"}},
		{"eggWeightCycle", "62.1", "-", "-", "-", "-", []string{"medie pe ouă · din 15.03 fără 5 119 ouă fără masă"}},
		{"cumMortality", "5.66", "34.66", "7.25", "-", "in_norma", []string{
			"ghid ♀ 7,25% în normă", "din 22.02.2026 ♀ −1 521 · ♂ −1 048"}},
		{"feedCycle", "156.4", "-", "159.6", "-2.0", "in_norma", []string{"ghid 159,6 g · −2,0% în normă", "kg ÷ zile-găină hrănite"}},
	}
	if got := statLines(res); !cmp.Equal(got, want) {
		t.Errorf("stats differ (-got +want):\n%s", cmp.Diff(got, want))
	}
}

// TestProductionViewerSeeded: the viewer gets the owner's body (the report has
// no lei) with no price key anywhere.
func TestProductionViewerSeeded(t *testing.T) {
	s := newSeeded(t)
	owner := encode(t, s.production(t, s.owner, reports.ProductionQuery{}))
	viewer := encode(t, s.production(t, s.viewer, reports.ProductionQuery{}))
	if owner != viewer {
		t.Errorf("the viewer's body differs from the owner's")
	}
	var doc any
	if err := json.Unmarshal([]byte(viewer), &doc); err != nil {
		t.Fatal(err)
	}
	walkNoPrices(t, "$", doc)
}

// TestProductionSeria2025Seeded: a past cycle without a flock count (Seria
// 2025): the leaves dropped, the eggs per week as the readout and no lay,
// mortality or feed stat.
func TestProductionSeria2025Seeded(t *testing.T) {
	s := newSeeded(t)
	cycles, err := calc.FarmCycles(t.Context(), s.d.App, s.hirbovat)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cycles, func(c calc.CycleInfo) bool { return c.SeriesName == "Seria 2025" })
	if i < 0 {
		t.Fatal("no Seria 2025 at Hîrbovăț")
	}
	res := s.production(t, s.owner, reports.ProductionQuery{CycleID: &cycles[i].ID})
	if !strings.HasPrefix(res.Title, "Producție · Hîrbovăț · Seria 2025 · SAPT ") || !strings.Contains(res.Title, ", ultimele 4 din SAPT ") {
		t.Errorf("title = %q", res.Title)
	}
	if r := res.Readout; r == nil || r.Kind != reports.ReadoutKindEggs || r.Label != "SAPT 65" || r.Value.Decimal().StringFixed(0) != "5974" ||
		len(r.Series) != 43 || r.Series[0].Sapt != 23 || r.Series[0].Guide != nil {
		t.Errorf("readout = %+v, want the eggs of SAPT 23–65", r)
	}
	want := []statLine{
		{"eggsCycle", "4606935", "-", "-", "-", "-", []string{
			"04.04.2025–28.01.2026 · Cat. 1–3 + incubabile", "primele ouă 04.04.2025 · SAPT 23"}},
		{"incubableCycle", "94.9", "-", "-", "-", "-", []string{"4\u202f371\u202f341 din 4\u202f606\u202f935 ouă", "ghid: – fără date în ghid"}},
		{"eggWeightCycle", "62.0", "-", "-", "-", "-", []string{"medie pe ouă · din 09.04 fără 9\u202f314 ouă fără masă"}},
	}
	if got := statLines(res); !cmp.Equal(got, want) {
		t.Errorf("stats differ (-got +want):\n%s", cmp.Diff(got, want))
	}
	cur := s.production(t, s.owner, reports.ProductionQuery{})
	if leaves(res) >= leaves(cur) {
		t.Errorf("Seria 2025 table has %d leaves, the open cycle's %d: the dropped leaves are missing", leaves(res), leaves(cur))
	}
}

// TestProductionNoLayingSeeded: a manager of Telița alone has no laying farm:
// {filters, empty, asOf} with the board's text, and farmId = Telița is a 400.
func TestProductionNoLayingSeeded(t *testing.T) {
	s := newSeeded(t)
	telitaOnly := auth.Principal{UserID: uuid.New(), Role: auth.Manager, FarmIDs: []uuid.UUID{s.telita}}
	res := s.production(t, telitaOnly, reports.ProductionQuery{})
	if res.Empty == nil || res.Empty.Title != "fără ouat" || res.Empty.Link.Label != "Deschide raportul Hrană" ||
		res.Empty.Link.To != "/rapoarte/hrana" || !strings.HasPrefix(res.Empty.Text, "Producția (ouă, ouat, incubabile) se raportează pe fermele de ouat; ferma ta, Telița, e de creștere.") ||
		!strings.HasSuffix(res.Empty.Text, "Consumul și stocul de hrană sunt în Rapoarte › Hrană.") {
		t.Errorf("empty = %+v", res.Empty)
	}
	t.Log(res.Empty.Text)
	if res.Title != "" || res.Table != nil || res.Readout != nil || res.Stats != nil || res.Filters.FarmID != nil {
		t.Errorf("a no-laying body carries more than {filters, empty, asOf}: %s", encode(t, res))
	}
	if want := []reports.ProductionFarm{{ID: s.telita, Name: "Telița", Note: "creștere, fără ouă"}}; !cmp.Equal(res.Filters.Farms, want) {
		t.Errorf("filters.farms = %+v", res.Filters.Farms)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encode(t, res)), &top); err != nil {
		t.Fatal(err)
	}
	if keys := slices.Sorted(maps.Keys(top)); !slices.Equal(keys, []string{"asOf", "empty", "filters"}) {
		t.Errorf("top-level keys = %v, want asOf, empty, filters", keys)
	}
}

// TestProductionErrorsSeeded: the route's answers: vet 403, a growth farm 400
// on farmId, an unknown parameter 400, a farm outside the caller's farms 403.
func TestProductionErrorsSeeded(t *testing.T) {
	s := newSeeded(t)
	vet := auth.Principal{UserID: uuid.New(), Role: auth.Vet, FarmIDs: []uuid.UUID{s.hirbovat}}
	mux := func(p auth.Principal) http.Handler {
		m := http.NewServeMux()
		with := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
			})
		}
		reports.NewHandler(reports.NewService(db.NewStore(s.d.App), s.d.Clock)).Routes(m, httpx.NewChain(with))
		return m
	}
	cases := []struct {
		name   string
		p      auth.Principal
		query  string
		status int
		code   string
		path   string
		msg    string
	}{
		{"vet", vet, "", 403, "FORBIDDEN", "", ""},
		{"growth farm", s.owner, "?farmId=" + s.telita.String(), 400, "VALIDATION", "farmId", "Telița e fermă de creștere, fără ouă."},
		{"unknown parameter", s.owner, "?farm=x", 400, "VALIDATION", "farm", ""},
		{"repeated farmId", s.owner, "?farmId=" + s.hirbovat.String() + "&farmId=" + s.hirbovat.String(), 400, "VALIDATION", "farmId", ""},
		{"all is not a farm", s.owner, "?farmId=all", 400, "VALIDATION", "farmId", ""},
		{"bad period", s.owner, "?period=weeks:x", 400, "VALIDATION", "period", ""},
		{"future interval", s.owner, "?period=interval:2026-11-01,2026-12-31", 400, "VALIDATION", "period", ""},
		{"another farm's cycle", s.owner, "?cycleId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"farm outside the caller's", s.managerHrb, "?farmId=" + s.telita.String(), 403, "FARM_FORBIDDEN", "", ""},
		{"unknown farm, owner", s.owner, "?farmId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"ok", s.managerHrb, "", 200, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux(tc.p).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/reports/production"+tc.query, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.code == "" {
				return
			}
			var body struct {
				Error struct {
					Code   string        `json:"code"`
					Issues []httpx.Issue `json:"issues"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Errorf("code = %q, want %q", body.Error.Code, tc.code)
			}
			if tc.path != "" {
				if len(body.Error.Issues) == 0 || body.Error.Issues[0].Path != tc.path {
					t.Errorf("issues = %+v, want one on %q", body.Error.Issues, tc.path)
				} else if tc.msg != "" && body.Error.Issues[0].Message != tc.msg {
					t.Errorf("message = %q, want %q", body.Error.Issues[0].Message, tc.msg)
				}
			}
		})
	}
}

// TestFeedExportSeeded: the feed export of Hîrbovăț, period=cycle: every
// delivery without paging (69), the S11 stock rows, the Consum table with
// every week and, for the owner, the Cost block; the viewer's data has no lei
// and no Cost.
func TestFeedExportSeeded(t *testing.T) {
	s := newSeeded(t)
	export := func(p auth.Principal) reports.FeedExportData {
		in := s.input(p)
		in.FarmID, in.Period = &s.hirbovat, calc.Period{Kind: calc.PeriodCycle}
		var out reports.FeedExportData
		err := db.NewStore(s.d.App).InReadTx(t.Context(), func(tx dbq.DBTX) (err error) {
			out, err = reports.FeedExport(t.Context(), tx, in)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	o := export(s.owner)
	if len(o.Deliveries) != 69 {
		t.Errorf("owner deliveries = %d, want 69", len(o.Deliveries))
	}
	priced := 0
	for _, d := range o.Deliveries {
		if d.Lei == nil {
			t.Fatalf("an owner delivery without a Lei block: %+v", d)
		}
		if d.Lei.TotalLei != nil {
			priced++
		}
	}
	if priced != 65 { // 4 of the 69 have no price (S11)
		t.Errorf("priced deliveries = %d, want 65", priced)
	}
	if o.Cost == nil || !o.Prices {
		t.Errorf("owner cost = %v, prices %v", o.Cost, o.Prices)
	}
	if len(o.Stock) == 0 {
		t.Errorf("no stock rows")
	}
	if len(o.Consum) != 1 || o.Consum[0].Farm != "Hîrbovăț" || o.Consum[0].Table.Loaded == nil ||
		len(o.Consum[0].Table.Weeks) != o.Consum[0].Table.Loaded.Weeks || o.Consum[0].Table.More != nil {
		t.Errorf("consum = %+v", o.Consum)
	}
	if w := o.Consum[0].Table.Weeks; len(w) != 40 {
		t.Errorf("consum has %d weeks, want SAPT 20–59", len(w))
	}

	v := export(s.viewer)
	if len(v.Deliveries) != 69 {
		t.Errorf("viewer deliveries = %d, want 69", len(v.Deliveries))
	}
	for _, d := range v.Deliveries {
		if d.Lei != nil {
			t.Fatalf("a viewer delivery with lei: %+v", d)
		}
	}
	if v.Cost != nil || v.Prices {
		t.Errorf("viewer cost = %v, prices %v", v.Cost, v.Prices)
	}
}

func leaves(res reports.ProductionResponse) int {
	n := 0
	for _, g := range res.Table.Groups {
		n += len(g.Leaves)
	}
	return n
}
