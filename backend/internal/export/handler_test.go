package export_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// TestExportErrors: who may export and which queries are refused. The refusal
// is the JSON envelope, never a file, and the vet is refused before any read.
func TestExportErrors(t *testing.T) {
	d := testdb.NewSeeded(t)
	hirbovat, telita := farmID(t, d, "hirbovat"), farmID(t, d, "telita")
	page := pageQuery(t, d)
	owner := &auth.Principal{UserID: uuid.New(), Name: "Proprietar", Role: auth.Owner}
	for _, tc := range []struct {
		name   string
		caller *auth.Principal
		query  string
		status int
		code   string
		path   string // the first issue's path, "" for none
		issue  string
	}{
		{"no session", nil, page, 401, "UNAUTHENTICATED", "", ""},
		{"vet", &auth.Principal{UserID: uuid.New(), Role: auth.Vet, FarmIDs: []uuid.UUID{hirbovat}}, page, 403, "FORBIDDEN", "", ""},
		{"another farm", &auth.Principal{UserID: uuid.New(), Role: auth.Viewer, FarmIDs: []uuid.UUID{telita}}, page, 403, "FARM_FORBIDDEN", "", ""},
		{"owner, unknown farm", owner, "format=xlsx&view=farm&farmId=" + uuid.NewString(), 404, "NOT_FOUND", "", ""},
		{"format csv", owner, "format=csv&view=farm&farmId=" + hirbovat.String(), 400, "VALIDATION", "format", httpx.IssueOutOfRange},
		{"no format", owner, "view=farm&farmId=" + hirbovat.String(), 400, "VALIDATION", "format", httpx.IssueOutOfRange},
		{"count", owner, page + "&count=4", 400, "VALIDATION", "count", httpx.IssueUnknownField},
		{"before", owner, page + "&before=40", 400, "VALIDATION", "before", httpx.IssueUnknownField},
		{"a view that is not a page", owner, "format=xlsx&view=report-feed&farmId=" + hirbovat.String(), 400, "VALIDATION", "view", httpx.IssueOutOfRange},
		{"bad period", owner, page + "&period=weeks:0", 400, "VALIDATION", "period", httpx.IssueBadType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(serve(t, d, tc.caller), tc.query)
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
			if tc.path != "" && (len(body.Error.Issues) == 0 || body.Error.Issues[0].Path != tc.path || body.Error.Issues[0].Code != tc.issue) {
				t.Errorf("issues %+v, want %s %s", body.Error.Issues, tc.path, tc.issue)
			}
			if ct := rec.Header().Get("Content-Disposition"); ct != "" {
				t.Errorf("an error carries Content-Disposition %q", ct)
			}
		})
	}
}
