package periodtable

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// chartsServer serves GET /api/charts (chartsRoutes alone; Routes mounts
// it too), the caller being p (nil: no session middleware ran).
func (f *farmL) chartsServer(p *auth.Principal) http.Handler {
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).chartsRoutes(mux, httpx.NewChain(withCaller))
	return mux
}

func getCharts(t *testing.T, h http.Handler, query string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/charts?"+query, nil))
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("%s: Cache-Control = %q, want no-store", query, cc)
	}
	return rec
}

// TestChartsHandler (criterion 1): parameters, refusals and access as the
// table's.
func TestChartsHandler(t *testing.T) {
	f := newFarmL(t)
	of := func(farm uuid.UUID) string { return "view=farm&tab=pasari&farmId=" + farm.String() }
	q := of(f.farm)
	sec := "view=section&tab=pasari&sectionId=" + f.h1.String()
	ser := "view=series&seriesId=" + f.series.String()
	invalid := "Datele trimise nu sunt valide."
	for _, tc := range []struct {
		name      string
		caller    *auth.Principal
		query     string
		status    int
		code      string
		issuePath string
		issueCode string
	}{
		{"no session", nil, q, 401, "UNAUTHENTICATED", "", ""},
		{"vet", caller(auth.Vet, f.farm), q, 403, "FORBIDDEN", "", ""},
		{"viewer on another farm", caller(auth.Viewer, f.other), q, 403, "FARM_FORBIDDEN", "", ""},
		{"manager on an unknown farm", caller(auth.Manager, f.farm), of(uuid.New()), 403, "FARM_FORBIDDEN", "", ""},
		{"owner on an unknown farm", caller(auth.Owner), of(uuid.New()), 404, "NOT_FOUND", "", ""},
		{"another farm's cycle", caller(auth.Manager, f.farm, f.other), q + "&cycleId=" + f.otherCycle.String(), 404, "NOT_FOUND", "", ""},
		{"section of another farm", caller(auth.Viewer, f.other), sec, 403, "FARM_FORBIDDEN", "", ""},
		{"owner, unknown section", caller(auth.Owner), "view=section&tab=pasari&sectionId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"series without the caller's cycle", caller(auth.Viewer, f.noCycle), ser, 404, "NOT_FOUND", "", ""},
		{"unknown parameter", caller(auth.Owner), q + "&page=2", 400, "VALIDATION", "page", "unknown_field"},
		{"before", caller(auth.Owner), q + "&before=50", 400, "VALIDATION", "before", "unknown_field"},
		{"count", caller(auth.Owner), q + "&count=4", 400, "VALIDATION", "count", "unknown_field"},
		{"sapt", caller(auth.Owner), q + "&sapt=50", 400, "VALIDATION", "sapt", "unknown_field"},
		{"fromSapt", caller(auth.Owner), q + "&fromSapt=50", 400, "VALIDATION", "fromSapt", "unknown_field"},
		{"grain", caller(auth.Owner), q + "&grain=week", 400, "VALIDATION", "grain", "unknown_field"},
		{"types", caller(auth.Owner), q + "&types=mortalitate", 400, "VALIDATION", "types", "unknown_field"},
		{"repeated tab", caller(auth.Owner), q + "&tab=pasari", 400, "VALIDATION", "tab", "bad_type"},
		{"tab=rezumat", caller(auth.Owner), "view=farm&tab=rezumat&farmId=" + f.farm.String(), 400, "VALIDATION", "tab", "out_of_range"},
		{"no tab on the farm view", caller(auth.Owner), "view=farm&farmId=" + f.farm.String(), 400, "VALIDATION", "tab", "required"},
		{"report-feed", caller(auth.Owner), "view=report-feed&farmId=" + f.farm.String(), 400, "VALIDATION", "view", "out_of_range"},
		{"report-production", caller(auth.Owner), "view=report-production&farmId=" + f.farm.String(), 400, "VALIDATION", "view", "out_of_range"},
		{"detail on the section view", caller(auth.Owner), sec + "&detail=halls", 400, "VALIDATION", "detail", "out_of_range"},
		{"period on the series view", caller(auth.Owner), ser + "&period=weeks:4", 400, "VALIDATION", "period", "out_of_range"},
		{"interval in the future", caller(auth.Viewer, f.farm), q + "&period=interval:2026-11-01,2026-11-20", 400, "VALIDATION", "period", "out_of_range"},
		{"viewer, detail ignored", caller(auth.Viewer, f.farm), q + "&detail=halls&period=weeks:4", 200, "", "", ""},
		{"manager, greutate", caller(auth.Manager, f.farm), "view=farm&tab=greutate&farmId=" + f.farm.String(), 200, "", "", ""},
		{"section", caller(auth.Viewer, f.farm), sec, 200, "", "", ""},
		{"series, default tab", caller(auth.Viewer, f.farm), ser, 200, "", "", ""},
		{"owner, a farm with no cycle", caller(auth.Owner), of(f.noCycle), 200, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := getCharts(t, f.chartsServer(tc.caller), tc.query)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == 200 {
				var res ChartsResponse
				var raw map[string]json.RawMessage
				if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
					t.Fatal(err)
				}
				for _, k := range []string{"scope", "period", "noGuide", "asOf", "charts", "stats"} {
					if _, ok := raw[k]; !ok {
						t.Errorf("no %q in %s", k, rec.Body)
					}
				}
				if strings.Contains(rec.Body.String(), ":null,") && strings.Contains(rec.Body.String(), `"points":null`) {
					t.Errorf("a null list: %s", rec.Body)
				}
				if err := json.Unmarshal(raw["charts"], &res.Charts); err != nil || res.Charts == nil {
					t.Errorf("charts %s: %v", raw["charts"], err)
				}
				return
			}
			var body tableError
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Errorf("error = %s, want %s", body.Error.Code, tc.code)
			}
			if tc.issuePath != "" {
				if len(body.Error.Issues) == 0 || body.Error.Issues[0].Path != tc.issuePath || body.Error.Issues[0].Code != tc.issueCode {
					t.Errorf("issues = %+v, want first %s %s", body.Error.Issues, tc.issuePath, tc.issueCode)
				}
				if tc.issueCode != "out_of_range" || tc.issuePath != "period" {
					if body.Error.Message != invalid {
						t.Errorf("message = %q", body.Error.Message)
					}
				}
			}
		})
	}

	// The farm L's Păsări charts as its viewer sees them (a cycle without a
	// guide): the three charts, no guide key anywhere, noGuide set.
	rec := getCharts(t, f.chartsServer(caller(auth.Viewer, f.farm)), q)
	body := rec.Body.String()
	for _, want := range []string{`"noGuide":true`, `"id":"alive","axis":"date","unit":"count","band":null`, `"id":"cumMortality","axis":"sapt"`,
		`{"sapt":48,"value":0}`, `"table":[{"sapt":48,"cells":{"F":0,"M":0}}`, `{"id":"sold","F":0,"M":0}`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
	if strings.Contains(body, `"guide"`) || strings.Contains(body, "null]") {
		t.Errorf("a guide key or a null list in %s", body)
	}
}
