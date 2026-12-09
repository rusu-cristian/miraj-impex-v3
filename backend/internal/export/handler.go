package export

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// Handler serves the .xlsx export routes (§7.14).
type Handler struct {
	svc *Service
}

// NewHandler builds the export handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// Routes registers GET /api/export, /api/export/production and /api/export/feed on mux behind authed for viewer, manager
// and owner; the vet gets 403 FORBIDDEN before anything is read (§3.3).
func (h *Handler) Routes(mux httpx.Router, authed httpx.Chain) {
	exports := authed.Append(auth.RequireRole(auth.Viewer, auth.Manager, auth.Owner))
	mux.Handle("GET /api/export", exports.ThenFunc(h.page))
	mux.Handle("GET /api/export/production", exports.ThenFunc(h.production))
	mux.Handle("GET /api/export/feed", exports.ThenFunc(h.feed))
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := parsePageQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.Page(r.Context(), p, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	sendFile(w, r, f)
}

func (h *Handler) production(w http.ResponseWriter, r *http.Request) {
	h.report(w, r, true, h.svc.Production)
}

func (h *Handler) feed(w http.ResponseWriter, r *http.Request) {
	h.report(w, r, false, h.svc.Feed)
}

// report is the shared body of the two report exports.
func (h *Handler) report(w http.ResponseWriter, r *http.Request, production bool,
	build func(context.Context, auth.Principal, reportQuery) (*File, error)) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	q, err := parseReportQuery(r.URL.Query(), production)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := build(r.Context(), p, q)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	sendFile(w, r, f)
}

// sendFile writes a finished workbook (M9-D9). The headers go first; an error
// after them can't become JSON, so it is logged (route and error only, never
// data) and the connection is aborted.
func sendFile(w http.ResponseWriter, r *http.Request, f *File) {
	defer func() { _ = f.Close() }()
	hd := w.Header()
	hd.Set("Content-Type", xlsxType)
	hd.Set("Content-Disposition", `attachment; filename="`+f.Name+`"`)
	hd.Set("Cache-Control", "no-store")
	if _, err := f.WriteTo(w); err != nil {
		slog.ErrorContext(r.Context(), "export: write failed", "route", r.URL.Path, "err", err)
		panic(http.ErrAbortHandler)
	}
}
