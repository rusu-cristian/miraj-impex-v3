package history

import (
	"net/http"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// Handler serves GET /api/audit.
type Handler struct {
	svc *Service
}

// NewHandler builds the Istoric handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers GET /api/audit on mux behind authed (the session chain).
// The role check is the service's: a vet or a viewer gets 403 "Nu ai acces la
// Istoric modificări." before any parameter is read or any query runs.
func (h *Handler) Routes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle("GET /api/audit", authed.ThenFunc(h.list))
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	if p.Role != auth.Owner && p.Role != auth.Manager {
		httpx.WriteError(w, forbidden())
		return
	}
	q, err := parseQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.List(r.Context(), p, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}
