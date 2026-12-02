package farms

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// sectionInput is a section builder input for p on the fixture's section
// code at the frozen clock.
func (f *fixture) sectionInput(p auth.Principal, code string, cycle *uuid.UUID) SectionInput {
	id, ok := f.sec[code]
	if !ok {
		f.t.Fatalf("no section %q", code)
	}
	return SectionInput{Principal: p, SectionID: id, CycleID: cycle, Today: today, Now: testdb.Now()}
}

// sectionServer serves the section routes alone (sectionRoutes; Routes
// mounts them too), the caller being p (nil: no session middleware ran).
func (f *fixture) sectionServer(p *auth.Principal) http.Handler {
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).sectionRoutes(mux, httpx.NewChain(withCaller))
	return mux
}

func (f *fixture) sectionPageJSON(t *testing.T, in SectionInput) string {
	t.Helper()
	res, err := BuildSectionPage(t.Context(), f.d.App, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBuildSectionPage (criterion 1, Q12): the header of a hall (its
// compartments summed), a compartment, an emptied section and a retired one,
// with the farm's cycles and the caller's actions. At the end of 18.11:
// H5.1 ♀ 53 · ♂ 10, H5.2 ♀ 35 (H5 ♀ 88 · ♂ 10); H7 never had birds.
func TestBuildSectionPage(t *testing.T) {
	f := newFixture(t)
	own := owner()
	hirbovatHead := `{"farm":{"id":"` + f.hirbovat.String() + `","name":"Hîrbovăț","type":"laying","guide":{"id":"` + f.guideLay.String() + `","name":"Ross 308 ouat"}},`
	cycleH26 := `"cycle":{"id":"` + f.cycleH26.String() + `","series":"Seria 2026","startDate":"2026-02-22","endDate":null,`

	got := f.sectionPageJSON(t, f.sectionInput(own, "H5", nil))
	expectJSON(t, got,
		hirbovatHead,
		`"section":{"id":"`+f.sec["H5"].String()+`","code":"H5","kind":"hall","hall":null,"compartments":[`+
			`{"id":"`+f.sec["H5.1"].String()+`","code":"H5.1"},{"id":"`+f.sec["H5.2"].String()+`","code":"H5.2"}],"retired":false}`,
		cycleH26,
		`"alive":{"F":88,"M":10},"cycles":[{"id":"`+f.cycleH26.String()+`","series":"Seria 2026","label":"22.02.2026–azi · SAPT 20–59","open":true},`,
		`"actions":{"move":true,"sell":true,"newCycle":false,"changeGuide":false},"tabs":["rezumat","pasari","hrana","greutate","productie"],"asOf":`,
	)
	if strings.Contains(got, `"emptySince"`) || strings.Contains(got, `"track"`) {
		t.Errorf("H5 has birds and the section page has no track: %s", got)
	}

	got = f.sectionPageJSON(t, f.sectionInput(own, "H5.1", nil))
	expectJSON(t, got,
		`"section":{"id":"`+f.sec["H5.1"].String()+`","code":"H5.1","kind":"compartment","hall":{"id":"`+f.sec["H5"].String()+`","code":"H5"},"compartments":[],"retired":false}`,
		`"alive":{"F":53,"M":10}`,
	)

	// A section that never had birds: 0 · 0, no emptySince, nothing to sell.
	got = f.sectionPageJSON(t, f.sectionInput(own, "H7", nil))
	expectJSON(t, got,
		`"kind":"section","hall":null,"compartments":[],"retired":false}`,
		`"alive":{"F":0,"M":0},"cycles":`,
		`"actions":{"move":true,"sell":false,"newCycle":false,"changeGuide":false}`,
	)
	if strings.Contains(got, `"emptySince"`) {
		t.Errorf("H7 never had birds: %s", got)
	}

	// Telița's latest (closed) cycle: T1 emptied on 28.02.2026; growth tabs.
	got = f.sectionPageJSON(t, f.sectionInput(own, "T1", nil))
	expectJSON(t, got,
		`"name":"Telița","type":"growth","guide":{"id":"`+f.guideGrow.String()+`","name":"Ross 308 creștere"}}`,
		`"cycle":{"id":"`+f.cycT.String()+`","series":"Seria 2026","startDate":"2025-10-07","endDate":"2026-02-28",`,
		`"alive":{"F":0,"M":0},"emptySince":"2026-02-28","cycles":`,
		`"actions":{"move":true,"sell":false,"newCycle":false,"changeGuide":false},"tabs":["rezumat","pasari","hrana","greutate"],`,
	)
	// A retired section is still served.
	expectJSON(t, f.sectionPageJSON(t, f.sectionInput(own, "T9", nil)), `"code":"T9","kind":"section","hall":null,"compartments":[],"retired":true}`)

	// A viewer gets no action; a past cycle without a flock count has no count.
	expectJSON(t, f.sectionPageJSON(t, f.sectionInput(principal(auth.Viewer, f.hirbovat), "H5", nil)),
		`"actions":{"move":false,"sell":false,"newCycle":false,"changeGuide":false}`)
	got = f.sectionPageJSON(t, f.sectionInput(own, "H5", &f.cycleH25))
	expectJSON(t, got, `"cycle":{"id":"`+f.cycleH25.String()+`"`, `"alive":null,`, `"actions":{"move":true,"sell":true,`)

	// A farm that never had a cycle.
	expectJSON(t, f.sectionPageJSON(t, f.sectionInput(own, "N1", nil)),
		`"cycle":null,"alive":null,"cycles":[],"actions":{"move":true,"sell":false,"newCycle":false,"changeGuide":false},"tabs":[],`)

	for _, tc := range []struct {
		name string
		in   SectionInput
		want error
	}{
		{"unknown section", SectionInput{Principal: own, SectionID: uuid.New(), Today: today, Now: testdb.Now()}, ErrSectionNotFound},
		{"another farm's cycle", f.sectionInput(own, "H5", &f.cycT), ErrCycleNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := BuildSectionPage(t.Context(), f.d.App, tc.in); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestBuildSectionPageEmptied: a section emptied in the cycle shows since
// when (H7: ♀ 3 moved in on 01.11, sold on 14.11).
func TestBuildSectionPageEmptied(t *testing.T) {
	f := newFixture(t)
	f.summaryData()
	got := f.sectionPageJSON(t, f.sectionInput(owner(), "H7", nil))
	expectJSON(t, got, `"alive":{"F":0,"M":0},"emptySince":"2026-11-14","cycles":`, `"sell":false`)
}

// TestSectionHandlers (criteria 1, 2): access per Q12 (the section's farm,
// M2 D4) and the parameters of both routes.
func TestSectionHandlers(t *testing.T) {
	f := newFixture(t)
	h5 := f.sec["H5"].String()
	vet := principal(auth.Vet, f.hirbovat)
	viewer := principal(auth.Viewer, f.telita)
	manager := principal(auth.Manager, f.hirbovat)
	own := owner()

	for _, tc := range []struct {
		name      string
		caller    *auth.Principal
		path      string
		status    int
		code      string
		issuePath string
		issueCode string
	}{
		{"no session", nil, "/api/sections/" + h5 + "/page", 401, "UNAUTHENTICATED", "", ""},
		{"vet", &vet, "/api/sections/" + h5 + "/page", 403, "FORBIDDEN", "", ""},
		{"vet summary", &vet, "/api/sections/" + h5 + "/summary", 403, "FORBIDDEN", "", ""},
		{"viewer on another farm", &viewer, "/api/sections/" + h5 + "/page", 403, "FARM_FORBIDDEN", "", ""},
		{"viewer on another farm, summary", &viewer, "/api/sections/" + h5 + "/summary", 403, "FARM_FORBIDDEN", "", ""},
		{"viewer on an unknown section", &viewer, "/api/sections/" + uuid.NewString() + "/page", 403, "FARM_FORBIDDEN", "", ""},
		{"owner on an unknown section", &own, "/api/sections/" + uuid.NewString() + "/page", 404, "NOT_FOUND", "", ""},
		{"owner on an unknown section, summary", &own, "/api/sections/" + uuid.NewString() + "/summary", 404, "NOT_FOUND", "", ""},
		{"another farm's cycle", &manager, "/api/sections/" + h5 + "/page?cycleId=" + f.cycT.String(), 404, "NOT_FOUND", "", ""},
		{"another farm's cycle, summary", &manager, "/api/sections/" + h5 + "/summary?cycleId=" + f.cycT.String(), 404, "NOT_FOUND", "", ""},
		{"malformed id", &own, "/api/sections/h5/page", 400, "VALIDATION", "id", "bad_type"},
		{"malformed cycle id", &manager, "/api/sections/" + h5 + "/page?cycleId=x", 400, "VALIDATION", "cycleId", "bad_type"},
		{"unknown parameter", &manager, "/api/sections/" + h5 + "/page?period=cycle", 400, "VALIDATION", "period", "unknown_field"},
		{"unknown parameter, summary", &manager, "/api/sections/" + h5 + "/summary?tab=rezumat", 400, "VALIDATION", "tab", "unknown_field"},
		{"repeated period", &manager, "/api/sections/" + h5 + "/summary?period=cycle&period=cycle", 400, "VALIDATION", "period", "bad_type"},
		{"interval in the future", &manager, "/api/sections/" + h5 + "/summary?period=interval:2026-11-01,2026-11-20", 400, "VALIDATION", "period", "out_of_range"},
		{"manager", &manager, "/api/sections/" + h5 + "/page?cycleId=" + f.cycleH26.String(), 200, "", "", ""},
		{"manager summary", &manager, "/api/sections/" + h5 + "/summary?period=weeks:4", 200, "", "", ""},
		{"owner on a retired section of another farm", &own, "/api/sections/" + f.sec["T9"].String() + "/page", 200, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(t, f.sectionServer(tc.caller), tc.path)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == http.StatusOK {
				want := `"stats":[{"id":"alive"`
				if strings.Contains(tc.path, "/page") {
					want = `"section":{"id":`
				}
				if !strings.Contains(rec.Body.String(), want) {
					t.Errorf("body lacks %s: %s", want, rec.Body)
				}
				return
			}
			var body errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Errorf("code = %s, want %s", body.Error.Code, tc.code)
			}
			if tc.issuePath != "" && (len(body.Error.Issues) != 1 || body.Error.Issues[0].Path != tc.issuePath ||
				body.Error.Issues[0].Code != tc.issueCode) {
				t.Errorf("issues = %+v, want one %s %s", body.Error.Issues, tc.issuePath, tc.issueCode)
			}
		})
	}
}
