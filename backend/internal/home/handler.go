package home

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// Handler serves GET /api/home.
type Handler struct {
	svc *Service
}

// NewHandler builds the home handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers GET /api/home on mux behind authed (the session chain,
// SPEC §12.3): every role; what each sees is the builder's (§7.7).
func (h *Handler) Routes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle("GET /api/home", authed.ThenFunc(h.home))
}

func (h *Handler) home(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	if err := checkParams(r.URL.Query()); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Home(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// checkParams refuses any query parameter: GET /api/home takes none (Q15).
// One unknown_field issue per parameter, in name order.
func checkParams(values url.Values) error {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	var v httpx.Validator
	for _, name := range names {
		v.Check(false, name, httpx.IssueUnknownField, messages.InvalidData())
	}
	return v.Err()
}
