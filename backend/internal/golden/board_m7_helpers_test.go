package golden_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/history"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
)

// m7Call is one HTTP call through the M7 routes.
type m7Call struct {
	status int
	body   []byte
}

// do serves method path (with body, a JSON string or "") as p through the
// entries, farms, history, periodtable, reports and series handlers (the
// cmd/api wiring of the M6 to M9 routes), without the session chain, and returns the status
// and body as sent.
func (b *board) do(t *testing.T, p auth.Principal, method, path, body string) m7Call {
	t.Helper()
	mux := http.NewServeMux()
	asCaller := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
		})
	}
	chain := httpx.NewChain(asCaller)
	store := db.NewStore(b.d.App)
	periodtable.NewHandler(periodtable.NewService(store, b.d.Clock)).Routes(mux, chain)
	farms.NewHandler(farms.NewService(store, b.d.Clock)).Routes(mux, chain)
	series.NewHandler(series.NewService(store, b.d.Clock)).Routes(mux, chain)
	entries.NewHandler(entries.NewService(store, b.d.Clock)).Routes(mux, chain)
	history.NewHandler(history.NewService(store, b.d.Clock)).Routes(mux, chain)
	reports.NewHandler(reports.NewService(store, b.d.Clock)).Routes(mux, chain)
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	return m7Call{status: rec.Code, body: rec.Body.Bytes()}
}
