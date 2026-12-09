package home_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/home"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// TestHomeHandler: no session is 401, any query parameter is 400
// unknown_field, and an owner reads the home.
func TestHomeHandler(t *testing.T) {
	d := testdb.NewSeeded(t)
	server := func(p *auth.Principal) http.Handler {
		mux := http.NewServeMux()
		withCaller := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if p != nil {
					r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
				}
				next.ServeHTTP(w, r)
			})
		}
		home.NewHandler(home.NewService(db.NewStore(d.App), d.Clock)).Routes(mux, httpx.NewChain(withCaller))
		return mux
	}
	owner := auth.Principal{Role: auth.Owner, Name: "Proprietar"}
	for _, tc := range []struct {
		name   string
		caller *auth.Principal
		path   string
		status int
		code   string
		issue  string
	}{
		{"no session", nil, "/api/home", 401, "UNAUTHENTICATED", ""},
		{"unknown parameter", &owner, "/api/home?x=1", 400, "VALIDATION", "x"},
		{"owner", &owner, "/api/home", 200, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			server(tc.caller).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == 200 {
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
			if tc.issue != "" && (len(body.Error.Issues) != 1 || body.Error.Issues[0].Path != tc.issue || body.Error.Issues[0].Code != httpx.IssueUnknownField) {
				t.Errorf("issues = %+v, want unknown_field at %q", body.Error.Issues, tc.issue)
			}
		})
	}
}
