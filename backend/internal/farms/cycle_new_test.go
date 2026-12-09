package farms

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// cycleServer serves POST /api/farms/{id}/cycles, the caller being p (nil: no
// session middleware ran). It mounts the route's own method: Routes gets it
// in M7 T15.
func (f *fixture) cycleServer(p *auth.Principal) http.Handler {
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).cycleRoutes(mux, httpx.NewChain(withCaller))
	return mux
}

// postCycle sends body as a JSON POST to farm's cycles route.
func postCycle(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

// cycleBody is a request body: the date, the guide id (or "null") and the
// Motiv as JSON text, plus extra members.
func cycleBody(date, guide, reason string, extra ...string) string {
	members := []string{fmt.Sprintf(`"date":%q`, date), fmt.Sprintf(`"guideId":%s`, guide), fmt.Sprintf(`"reason":%q`, reason)}
	members = append(members, extra...)
	return "{" + strings.Join(members, ",") + "}"
}

func TestCycleNewRoleAndFarmAccess(t *testing.T) {
	f := newFixture(t)
	hirbovat := f.hirbovat.String()
	path := "/api/farms/" + hirbovat + "/cycles"
	body := cycleBody("2026-11-18", "null", "Test")
	// The caller is a real user (created_by references app_user).
	own := auth.Principal{UserID: f.user, Role: auth.Owner}
	vet := auth.Principal{UserID: f.user, Role: auth.Vet, FarmIDs: []uuid.UUID{f.hirbovat}}
	viewer := auth.Principal{UserID: f.user, Role: auth.Viewer, FarmIDs: []uuid.UUID{f.hirbovat}}
	manager := auth.Principal{UserID: f.user, Role: auth.Manager, FarmIDs: []uuid.UUID{f.hirbovat}}
	otherManager := auth.Principal{UserID: f.user, Role: auth.Manager, FarmIDs: []uuid.UUID{f.telita}}

	dryRun := cycleBody("2026-11-18", "null", "Test", `"dryRun":true`)
	for _, tc := range []struct {
		name   string
		caller *auth.Principal
		path   string
		body   string
		status int
		code   string
	}{
		{"vet is refused by role", &vet, path, body, http.StatusForbidden, httpx.CodeForbidden},
		{"viewer is refused by role", &viewer, path, body, http.StatusForbidden, httpx.CodeForbidden},
		{"manager of another farm", &otherManager, path, body, http.StatusForbidden, httpx.CodeFarmForbidden},
		{"owner's unknown farm", &own, "/api/farms/" + uuid.NewString() + "/cycles", body, http.StatusNotFound, httpx.CodeNotFound},
		{"no session", nil, path, body, http.StatusUnauthorized, httpx.CodeUnauthenticated},
		{"malformed farm id", &own, "/api/farms/not-a-uuid/cycles", body, http.StatusBadRequest, httpx.CodeValidation},
		{"manager dry run", &manager, path, dryRun, http.StatusOK, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := postCycle(t, f.cycleServer(tc.caller), tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.code != "" {
				var e errorBody
				if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
					t.Fatal(err)
				}
				if e.Error.Code != tc.code {
					t.Fatalf("code %s, want %s", e.Error.Code, tc.code)
				}
			}
		})
	}
}

func TestCycleNewLevelOneValidation(t *testing.T) {
	f := newFixture(t)
	path := "/api/farms/" + f.hirbovat.String() + "/cycles"
	own := auth.Principal{UserID: f.user, Role: auth.Owner}
	srv := f.cycleServer(&own)

	for _, tc := range []struct {
		name  string
		body  string
		issue string // path of the first issue
		code  string
		msg   string
	}{
		{"missing reason", `{"date":"2026-11-18","guideId":null}`, "reason", httpx.IssueRequired, messages.CycleReasonMissing()},
		{"blank reason", cycleBody("2026-11-18", "null", "   "), "reason", httpx.IssueRequired, messages.CycleReasonMissing()},
		{"reason over 200 characters", cycleBody("2026-11-18", "null", strings.Repeat("ș", 201)), "reason", httpx.IssueTooLong,
			messages.ReasonTooLong(201, 200)},
		{"missing date", `{"guideId":null,"reason":"Test"}`, "date", httpx.IssueRequired, messages.InvalidData()},
		{"unknown member", cycleBody("2026-11-18", "null", "Test", `"colour":"red"`), "", "", ""},
		{"malformed json", `{"date":`, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := postCycle(t, srv, path, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", rec.Code, rec.Body)
			}
			if tc.issue == "" {
				return
			}
			var e errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
				t.Fatal(err)
			}
			if len(e.Error.Issues) == 0 || e.Error.Issues[0].Path != tc.issue ||
				e.Error.Issues[0].Code != tc.code || e.Error.Issues[0].Message != tc.msg {
				t.Fatalf("issues %+v, want %s %s %q", e.Error.Issues, tc.issue, tc.code, tc.msg)
			}
		})
	}
}

// TestCycleNewSaveAndRefusalOnHand: the manual start on the fixture's
// Hîrbovăț (open cycle from 22.02.2026, last record 12.11.2026). A start on
// 11.11 is refused as too early (earliest 12.11); a start on 18.11 closes the
// open cycle on 17.11 and opens the new one, with its audit row and events.
func TestCycleNewSaveAndRefusalOnHand(t *testing.T) {
	f := newFixture(t)
	own := auth.Principal{UserID: f.user, Role: auth.Owner}
	srv := f.cycleServer(&own)
	path := "/api/farms/" + f.hirbovat.String() + "/cycles"

	rec := postCycle(t, srv, path, cycleBody("2026-11-11", "null", "Test"))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too early: status %d: %s", rec.Code, rec.Body)
	}
	var e errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatal(err)
	}
	if e.Error.Code != httpx.CodeRefused || e.Error.Message != messages.CycleStartTooEarly(day(2026, time.November, 12)) {
		t.Fatalf("too early: %s %q", e.Error.Code, e.Error.Message)
	}

	var before int
	if err := f.d.App.QueryRow(t.Context(), `select count(*) from cycle where farm_id = $1`, f.hirbovat).Scan(&before); err != nil {
		t.Fatal(err)
	}
	rec = postCycle(t, srv, path, cycleBody("2026-11-18", fmt.Sprintf("%q", f.guideLay.String()), "Ciclu nou la ouat"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("save: status %d: %s", rec.Code, rec.Body)
	}
	var out CycleNewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Cycle.Series.Name != "Seria 2026" || out.Cycle.StartDate != day(2026, time.November, 18) || out.Closed == nil ||
		out.Closed.EndDate != day(2026, time.November, 17) || out.Cycle.Guide == nil || out.Cycle.Guide.Name != "Ross 308 ouat" {
		t.Fatalf("answer %+v closed %+v", out.Cycle, out.Closed)
	}

	var rows int
	var endedBy string
	if err := f.d.App.QueryRow(t.Context(), `select count(*) from cycle where farm_id = $1`, f.hirbovat).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != before+1 {
		t.Fatalf("cycle rows %d, want %d", rows, before+1)
	}
	if err := f.d.App.QueryRow(t.Context(), `select ended_by::text from cycle where id = $1`, f.cycleH26).Scan(&endedBy); err != nil {
		t.Fatal(err)
	}
	if endedBy != "manual" {
		t.Fatalf("closed cycle ended_by %q, want manual", endedBy)
	}
	var action, reason string
	if err := f.d.App.QueryRow(t.Context(),
		`select action::text, reason from audit_log where entity_id = $1`, out.Cycle.ID).Scan(&action, &reason); err != nil {
		t.Fatal(err)
	}
	if action != "cycle_start" || reason != "Ciclu nou la ouat" {
		t.Fatalf("audit %q %q", action, reason)
	}
}
