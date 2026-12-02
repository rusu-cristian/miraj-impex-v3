package farms

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// Query parameters of the Jurnal (§7.5, Q10; cycleId proposed).
const (
	paramSectionID = "sectionId"
	paramTypes     = "types"
	paramCursor    = "cursor"
	paramLimit     = "limit"
)

// journalRoutes registers GET /api/farms/{id}/journal behind authed:
// viewer, manager, owner (vets never reach the scope pages, §3.3); the farm
// check is the service's (M2 D4). Routes mounts it (plan M6-D1).
func (h *Handler) journalRoutes(mux httpx.Router, authed httpx.Chain) {
	pages := authed.Append(auth.RequireRole(auth.Viewer, auth.Manager, auth.Owner))
	mux.Handle("GET /api/farms/{id}/journal", pages.ThenFunc(h.journal))
}

func (h *Handler) journal(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	in, err := parseJournalQuery(r.PathValue("id"), r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	in.Principal = p
	res, err := h.svc.Journal(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// parseJournalQuery reads the path id and the Jurnal's parameters. Every
// problem is a 400 VALIDATION issue (§7.0a): an unknown parameter →
// unknown_field; a repeated one, a malformed uuid, cursor or limit →
// bad_type; a limit outside 1–50 or a type that is not a §7.4 chip →
// out_of_range.
func parseJournalQuery(id string, values url.Values) (JournalInput, error) {
	var v httpx.Validator
	var in JournalInput
	farmID, err := uuid.Parse(id)
	if v.Check(err == nil, "id", httpx.IssueBadType, messages.InvalidData()) {
		in.FarmID = farmID
	}
	checkKnown(&v, values, paramSectionID, paramTypes, paramCursor, paramLimit, paramCycleID)
	in.SectionID = parseUUIDParam(&v, values, paramSectionID)
	in.CycleID = parseUUIDParam(&v, values, paramCycleID)
	if s, ok := single(&v, values, paramTypes); ok {
		in.Types = []string{}
		for chip := range strings.SplitSeq(s, ",") {
			if !v.Check(slices.Contains(periodtable.Chips, chip), paramTypes, httpx.IssueOutOfRange, messages.InvalidData()) {
				in.Types = nil
				break
			}
			if !slices.Contains(in.Types, chip) {
				in.Types = append(in.Types, chip)
			}
		}
	}
	if s, ok := single(&v, values, paramCursor); ok {
		c, err := ParseJournalCursor(s)
		if v.Check(err == nil, paramCursor, httpx.IssueBadType, messages.InvalidData()) {
			in.Cursor = &c
		}
	}
	if s, ok := single(&v, values, paramLimit); ok {
		n, err := strconv.Atoi(s)
		if v.Check(err == nil, paramLimit, httpx.IssueBadType, messages.InvalidData()) &&
			v.Check(n >= 1 && n <= JournalMaxLimit, paramLimit, httpx.IssueOutOfRange, messages.InvalidData()) {
			in.Limit = n
		}
	}
	return in, v.Err()
}

// parseUUIDParam is the uuid of parameter name, nil when absent or invalid
// (a bad_type issue).
func parseUUIDParam(v *httpx.Validator, values url.Values, name string) *uuid.UUID {
	s, ok := single(v, values, name)
	if !ok {
		return nil
	}
	id, err := uuid.Parse(s)
	if !v.Check(err == nil, name, httpx.IssueBadType, messages.InvalidData()) {
		return nil
	}
	return &id
}
