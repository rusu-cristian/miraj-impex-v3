package farms

import (
	"net/http"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// sectionRoutes registers the section page and summary (§7.3, §7.6, plan
// M6-D10, Q12) behind authed: viewer, manager, owner (vets never reach the
// scope pages, §3.3); the farm check is the service's, on the section's farm
// (M2 D4). Routes mounts it (plan M6-D1).
//   - GET /api/sections/{id}/page?cycleId=
//   - GET /api/sections/{id}/summary?cycleId=&period=
func (h *Handler) sectionRoutes(mux httpx.Router, authed httpx.Chain) {
	pages := authed.Append(auth.RequireRole(auth.Viewer, auth.Manager, auth.Owner))
	mux.Handle("GET /api/sections/{id}/page", pages.ThenFunc(h.sectionPage))
	mux.Handle("GET /api/sections/{id}/summary", pages.ThenFunc(h.sectionSummary))
}

// The path id of a section route is read as the farm routes' (parsePageQuery):
// pageQuery.farmID holds the section id.

func (h *Handler) sectionPage(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := parsePageQuery(r.PathValue("id"), r.URL.Query(), paramCycleID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.SectionPage(r.Context(), p, q.farmID, q.cycleID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

func (h *Handler) sectionSummary(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := parsePageQuery(r.PathValue("id"), r.URL.Query(), paramCycleID, paramPeriod)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.SectionSummary(r.Context(), p, q.farmID, q.cycleID, q.period)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
