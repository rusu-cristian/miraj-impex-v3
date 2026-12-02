package periodtable

import (
	"context"
	"net/http"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// Charts is the tab's charts and Stats of q for p (§7.4b), q having passed
// ParseChartsQuery and Validate, with the table's access and errors
// (Service.Table): the route lets in viewers, managers and the owner; the
// farm view checks the farm first; a section of another farm is 403
// FARM_FORBIDDEN (404 for the owner's unknown section); an unknown series or
// one without a cycle on the caller's farms is 404; a cycleId of another farm
// is 404; a future interval end is 400 on period; a tab without charts or
// not of the cycle is 400 on tab. One read-only snapshot.
func (s *Service) Charts(ctx context.Context, p auth.Principal, q ChartsQuery) (ChartsResponse, error) {
	var res ChartsResponse
	err := s.read(ctx, p, q.table(), func(tx dbq.DBTX, in Input) error {
		built, err := BuildCharts(ctx, tx, in)
		res = built
		return err
	})
	if err != nil {
		return ChartsResponse{}, err
	}
	return res, nil
}

// chartsRoutes registers GET /api/charts on mux behind authed for viewer,
// manager and owner, as /api/table: vets never reach the scope pages (§3.3).
// Routes mounts it.
func (h *Handler) chartsRoutes(mux httpx.Router, authed httpx.Chain) {
	charts := authed.Append(auth.RequireRole(auth.Viewer, auth.Manager, auth.Owner))
	mux.Handle("GET /api/charts", charts.ThenFunc(h.charts))
}

func (h *Handler) charts(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := ParseChartsQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := httpx.Validate(q); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Charts(r.Context(), p, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
