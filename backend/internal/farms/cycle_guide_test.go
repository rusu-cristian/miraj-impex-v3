package farms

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

// guideServer serves PATCH /api/cycles/{id}/guide, the caller being p (nil:
// no session middleware ran). Routes does not mount it yet (T15 wires it).
func (f *fixture) guideServer(p *auth.Principal) http.Handler {
	mux := http.NewServeMux()
	withCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
			}
			next.ServeHTTP(w, r)
		})
	}
	NewHandler(NewService(db.NewStore(f.d.App), f.d.Clock)).guideRoutes(mux, httpx.NewChain(withCaller))
	return mux
}

// patchGuide sends a PATCH with a JSON body.
func patchGuide(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// guideReply is the 200 body of a guide change.
type guideReply struct {
	Cycle struct {
		ID    string `json:"id"`
		Guide *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"guide"`
	} `json:"cycle"`
	Toast string `json:"toast"`
	AsOf  string `json:"asOf"`
}

// guideRows counts the audit rows of action cycle_guide_change and the
// cycle.guide_changed live events of the fixture.
func (f *fixture) guideRows(t *testing.T) (audits, events int) {
	t.Helper()
	if err := f.d.App.QueryRow(t.Context(), `select
		(select count(*) from audit_log where action = 'cycle_guide_change'),
		(select count(*) from live_event where type = 'cycle.guide_changed')`).Scan(&audits, &events); err != nil {
		t.Fatal(err)
	}
	return audits, events
}

func TestGuideChangeRefusals(t *testing.T) {
	f := newFixture(t)
	owner := auth.Principal{UserID: f.user, Role: auth.Owner}
	vet := principal(auth.Vet, f.hirbovat)
	viewer := principal(auth.Viewer, f.hirbovat)
	otherManager := principal(auth.Manager, f.telita)
	h := "/api/cycles/" + f.cycleH26.String() + "/guide"
	for _, tc := range []struct {
		name   string
		caller *auth.Principal
		path   string
		body   string
		status int
		code   string
		issue  string // the issue path, "" for none
		msg    string // error.message, "" for any
	}{
		{"no session", nil, h, `{"guideId":null}`, 401, "UNAUTHENTICATED", "", ""},
		{"vet", &vet, h, `{"guideId":null}`, 403, "FORBIDDEN", "", ""},
		{"viewer", &viewer, h, `{"guideId":null}`, 403, "FORBIDDEN", "", ""},
		{"manager on another farm", &otherManager, h, `{"guideId":null}`, 403, "FARM_FORBIDDEN", "", ""},
		{"unknown cycle", &owner, "/api/cycles/" + uuid.NewString() + "/guide", `{"guideId":null}`, 404, "NOT_FOUND", "", ""},
		{"malformed cycle id", &owner, "/api/cycles/hirbovat/guide", `{"guideId":null}`, 400, "VALIDATION", "id", ""},
		{"guideId absent", &owner, h, `{}`, 400, "VALIDATION", "guideId", ""},
		{"unknown field", &owner, h, `{"guideId":null,"reason":"x"}`, 400, "VALIDATION", "reason", ""},
		{"malformed guideId", &owner, h, `{"guideId":"ross"}`, 400, "VALIDATION", "guideId", ""},
		{"unknown guide", &owner, h, `{"guideId":"` + uuid.NewString() + `"}`, 400, "VALIDATION", "guideId", ""},
		{"wrong type", &owner, h, `{"guideId":"` + f.guideGrow.String() + `"}`, 422, "REFUSED", "",
			"Ghidul „Ross 308 creștere” este pentru creștere. Ferma Hîrbovăț este de ouat. Alege un ghid de ouat sau schimbă tipul."},
		{"closed cycle of an active series", &owner, "/api/cycles/" + f.cycT.String() + "/guide", `{"guideId":null}`, 422, "REFUSED", "",
			"Ghidul se schimbă doar pentru ciclul deschis."},
		{"closed series", &owner, "/api/cycles/" + f.cycleH25.String() + "/guide", `{"guideId":null}`, 409, "SERIES_CLOSED", "",
			"Seria 2025 e închisă: nu mai primește înregistrări sau corecții."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, beforeEv := f.guideRows(t)
			rec := patchGuide(t, f.guideServer(tc.caller), tc.path, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			var body errorBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Error.Code != tc.code {
				t.Errorf("code %q, want %q", body.Error.Code, tc.code)
			}
			if tc.msg != "" && body.Error.Message != tc.msg {
				t.Errorf("message %q, want %q", body.Error.Message, tc.msg)
			}
			if tc.issue != "" && (len(body.Error.Issues) == 0 || body.Error.Issues[0].Path != tc.issue) {
				t.Errorf("issues %+v, want path %q", body.Error.Issues, tc.issue)
			}
			if after, afterEv := f.guideRows(t); after != before || afterEv != beforeEv {
				t.Errorf("a refused change wrote audit %d→%d, events %d→%d", before, after, beforeEv, afterEv)
			}
		})
	}
}

func TestGuideChangeAppliesAndNoOps(t *testing.T) {
	f := newFixture(t)
	owner := auth.Principal{UserID: f.user, Role: auth.Owner}
	manager := principal(auth.Manager, f.hirbovat)
	manager.UserID = f.user // the audit row needs an existing user
	path := "/api/cycles/" + f.cycleH26.String() + "/guide"

	// The manager on her own farm clears the guide: a change.
	rec := patchGuide(t, f.guideServer(&manager), path, `{"guideId":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear: status %d: %s", rec.Code, rec.Body)
	}
	var got guideReply
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Cycle.ID != f.cycleH26.String() || got.Cycle.Guide != nil {
		t.Errorf("cycle %+v, want %s with no guide", got.Cycle, f.cycleH26)
	}
	if got.Toast != "Ghid schimbat · Hîrbovăț · Seria 2026 · fără ghid" {
		t.Errorf("toast %q", got.Toast)
	}
	var guide *uuid.UUID
	if err := f.d.App.QueryRow(t.Context(), `select guide_id from cycle where id = $1`, f.cycleH26).Scan(&guide); err != nil {
		t.Fatal(err)
	}
	if guide != nil {
		t.Errorf("cycle guide %v, want null", guide)
	}
	audits, events := f.guideRows(t)
	if audits != 1 || events != 1 {
		t.Fatalf("after the change: %d audit rows, %d events; want 1 and 1", audits, events)
	}
	var user, recordDate, changes, recordTypes string
	if err := f.d.App.QueryRow(t.Context(), `select user_id::text, record_date::text, changes::text, record_types::text from audit_log
		where action = 'cycle_guide_change'`).Scan(&user, &recordDate, &changes, &recordTypes); err != nil {
		t.Fatal(err)
	}
	if user != f.user.String() || recordDate != "2026-02-22" || recordTypes != "{ciclu}" {
		t.Errorf("audit user %s date %s types %s", user, recordDate, recordTypes)
	}
	wantChanges := `[{"key": "ghidul ciclului", "field": "guide", "old": "Ross 308 ouat", "new": null}]`
	if !jsonEqual(t, changes, wantChanges) {
		t.Errorf("audit changes %s, want %s", changes, wantChanges)
	}
	var payload string
	if err := f.d.App.QueryRow(t.Context(), `select payload::text from live_event where type = 'cycle.guide_changed'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, payload, `{"sapt": 59, "date": "2026-02-22", "farmId": "`+f.hirbovat.String()+`", "cycleId": "`+
		f.cycleH26.String()+`", "seriesId": "`+f.series26.String()+`"}`) {
		t.Errorf("event payload %s", payload)
	}

	// The same guide again (null on null) is a 200 with no audit row and no event.
	rec = patchGuide(t, f.guideServer(&owner), path, `{"guideId":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("same: status %d: %s", rec.Code, rec.Body)
	}
	if a, e := f.guideRows(t); a != 1 || e != 1 {
		t.Errorf("a same-guide answer wrote rows: %d audit, %d events", a, e)
	}

	// Back to "Ross 308 ouat": a change again, with the guide in the answer.
	rec = patchGuide(t, f.guideServer(&owner), path, `{"guideId":"`+f.guideLay.String()+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set: status %d: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Cycle.Guide == nil || got.Cycle.Guide.ID != f.guideLay.String() || got.Cycle.Guide.Name != "Ross 308 ouat" {
		t.Errorf("guide %+v, want Ross 308 ouat", got.Cycle.Guide)
	}
	if got.Toast != "Ghid schimbat · Hîrbovăț · Seria 2026 · Ross 308 ouat" {
		t.Errorf("toast %q", got.Toast)
	}
	if a, e := f.guideRows(t); a != 2 || e != 2 {
		t.Errorf("after the second change: %d audit rows, %d events; want 2 and 2", a, e)
	}
}

// jsonEqual reports whether two JSON texts decode to the same value.
func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatalf("%s: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	ax, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(ax) == string(by)
}
