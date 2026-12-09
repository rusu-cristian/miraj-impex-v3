package entries

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/live"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// routeTransfer is the Transfer create (§7.8); a clientRequestId is never
// shared between routes.
const routeTransfer = "POST /api/entries/transfer"

// transferSaveRoutes registers the Transfer create behind authed (plan M7-D1:
// handler.go's Routes mounts it, T15).
func (h *Handler) transferSaveRoutes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle(routeTransfer, authed.ThenFunc(h.createTransfer))
}

// createTransfer is POST /api/entries/transfer (§6.5, §7.8, M7-D5): decode
// (64 KiB) → role (vet, viewer 403 FORBIDDEN) → the two sections (an unknown
// one is bad_type later) → both farms visible (FARM_FORBIDDEN) → Validate
// (level 1) → service. The answer is sent byte for byte as the runner encoded it.
func (h *Handler) createTransfer(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	req, err := httpx.Decode[TransferCreateRequest](w, r, httpx.MaxJSONBody)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := checkMover(p); err != nil { // the role, before any read
		httpx.WriteError(w, err)
		return
	}
	refs, err := h.svc.TransferRefs(r.Context(), req.FromSectionID, req.ToSectionID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := checkMover(p, refs.farmsOf(req.FromSectionID, req.ToSectionID)...); err != nil {
		httpx.WriteError(w, err)
		return
	}
	var v httpx.Validator
	req.Validate(&v, refs)
	if err := v.Err(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.CreateTransfer(r.Context(), p, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteRaw(w, res.Status, res.Body)
}

// TransferRefs reads the two sections a Transfer names (M7-D5, Q4): their
// farms, codes and state. An id that is not a section is absent from the
// result, and level 1 answers it.
func (s *Service) TransferRefs(ctx context.Context, from, to uuid.UUID) (TransferRefs, error) {
	return readTransferRefs(ctx, s.store.Q(), from, to)
}

// readTransferRefs is TransferRefs on a given query set (inside a transaction
// the plan reads the sections under the farm locks).
func readTransferRefs(ctx context.Context, q *dbq.Queries, from, to uuid.UUID) (TransferRefs, error) {
	refs := TransferRefs{Sections: map[uuid.UUID]TransferSection{}}
	rows, err := q.TransferSections(ctx, []uuid.UUID{from, to})
	if err != nil {
		return refs, err
	}
	for _, r := range rows {
		refs.Sections[r.ID] = TransferSection{
			ID: r.ID, FarmID: r.FarmID, FarmName: r.FarmName, Code: r.Code, Leaf: r.IsLeaf, Retired: r.Retired,
		}
	}
	return refs, nil
}

// CreateTransfer saves one Transfer (§6.5, M7-D5) on the save runner. It
// checks the farms of the two sections, validates the request again (level 1)
// and locks both farms (the runner, ascending). Inside the transaction, see
// planTransferSave. A save writes one audit row, the live events and the cycle
// audit and events of Reconcile.
func (s *Service) CreateTransfer(ctx context.Context, p auth.Principal, req TransferCreateRequest) (Result, error) {
	refs, err := s.TransferRefs(ctx, req.FromSectionID, req.ToSectionID)
	if err != nil {
		return Result{}, err
	}
	farms := refs.farmsOf(req.FromSectionID, req.ToSectionID)
	if err := checkMover(p, farms...); err != nil {
		return Result{}, err
	}
	var v httpx.Validator
	req.Validate(&v, refs)
	if err := v.Err(); err != nil {
		return Result{}, err
	}
	return s.runner.Create(ctx, p, Create{
		Route: routeTransfer, Kind: dbq.EntryKindTransfer, FarmIDs: farms, Meta: req.WriteMeta,
	}, func(ctx context.Context, tx *Tx) (Saved, error) {
		return planTransferSave(ctx, tx, req.TransferValues)
	})
}

// transferRow is one bird row of a Transfer, as TransferInsertBirdEvents reads
// it: the signed qty of one side, its peer the other side (§4.8).
type transferRow struct {
	FarmID        uuid.UUID `json:"farm_id"`
	SectionID     uuid.UUID `json:"section_id"`
	Sex           dbq.Sex   `json:"sex"`
	Qty           int       `json:"qty"`
	PeerSectionID uuid.UUID `json:"peer_section_id"`
}

// transferAuditValues is a Transfer's audit new_values (M7-D5): the values
// with the section codes and the farm names.
type transferAuditValues struct {
	Date timex.Day         `json:"date"`
	From transferAuditSide `json:"from"`
	To   transferAuditSide `json:"to"`
	F    int               `json:"F"`
	M    int               `json:"M"`
}

// transferAuditSide is one side of transferAuditValues.
type transferAuditSide struct {
	FarmID  uuid.UUID `json:"farmId"`
	Farm    string    `json:"farm"`
	Section string    `json:"section"`
}

// planTransferSave is the Transfer's part of the save (§6.5, §7.8, M7-D5),
// after the farm locks, in this order:
//   - a future date → 422 REFUSED (§3.2);
//   - a day inside a cycle of a closed series at either farm → 409 SERIES_CLOSED;
//   - C2 (Q10): between farms, the destination holds birds on the day in a
//     cycle of another series than the source's → 422 REFUSED (OtherSeriesAtFarm);
//   - the figures before the write (the sections at the end of the day);
//   - the bird rows: per sex with a count, one row out of Din (− count) and one
//     into În (+ count), each with the other side as its peer;
//   - §6.1 (M7-D4) on the Din section × sex → 422 REFUSED with the field bounds;
//   - Tx.Reconcile on the write's farms (M7-D3) → 422 REFUSED on a cycle refusal.
//
// A dry run answers 200 MoveDryRun with the effects, the sections and the
// refusals, rolled back. A save returns its 201 body: the entry, effects,
// sections (Din then În, before → after at the end of the day), the Toast, and
// the events (entry.created, transfer.created, counts.changed per farm).
func planTransferSave(ctx context.Context, tx *Tx, v TransferValues) (Saved, error) {
	refuse := func(refusals []httpx.Refusal, message string) (Saved, error) {
		if tx.DryRun {
			return Saved{}, tx.Preview(NewMoveDryRun(nil, nil, nil, refusals, nil))
		}
		return Saved{}, httpx.Refused(message, refusals, nil)
	}
	refs, err := readTransferRefs(ctx, tx.Q, v.FromSectionID, v.ToSectionID)
	if err != nil {
		return Saved{}, err
	}
	din, dinOK := refs.Sections[v.FromSectionID]
	to, toOK := refs.Sections[v.ToSectionID]
	if !dinOK || !toOK { // the sections went away after level 1
		return Saved{}, httpx.Validation(httpx.Issue{Path: "toSectionId", Code: httpx.IssueBadType, Message: messages.InvalidData()})
	}
	if v.Date.After(tx.Today) { // §3.2, every role
		msg := messages.FutureDate(v.Date, tx.Today)
		return refuse([]httpx.Refusal{{Field: "date", Message: msg}}, msg)
	}
	farms := refs.farmsOf(din.ID, to.ID)
	for _, farm := range farms {
		series, err := tx.Q.TransferClosedSeries(ctx, dbq.TransferClosedSeriesParams{FarmID: farm, Day: v.Date})
		if err != nil {
			return Saved{}, err
		}
		if series != "" {
			return Saved{}, httpx.SeriesClosed(series)
		}
	}
	if din.FarmID != to.FarmID {
		msg, err := transferOtherSeries(ctx, tx, din.FarmID, to, v.Date)
		if err != nil {
			return Saved{}, err
		}
		if msg != "" {
			return refuse([]httpx.Refusal{{Message: msg}}, msg)
		}
	}
	before, err := aliveAtEnd(ctx, tx, farms, v.Date)
	if err != nil {
		return Saved{}, err
	}

	ins, err := tx.InsertEntry(ctx, Header{FarmID: din.FarmID, PeerFarmID: &to.FarmID, Date: v.Date})
	if err != nil {
		return Saved{}, err
	}
	var rows []transferRow
	var pairs []ledger.SectionSex
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		n := v.count(sex)
		if n == 0 { // a sex with no count writes no row
			continue
		}
		rows = append(rows,
			transferRow{FarmID: din.FarmID, SectionID: din.ID, Sex: sex, Qty: -n, PeerSectionID: to.ID},
			transferRow{FarmID: to.FarmID, SectionID: to.ID, Sex: sex, Qty: n, PeerSectionID: din.ID})
		pairs = append(pairs, ledger.SectionSex{SectionID: din.ID, Sex: sex})
	}
	b, err := jsonRows(rows)
	if err != nil {
		return Saved{}, err
	}
	if err := tx.Q.TransferInsertBirdEvents(ctx, dbq.TransferInsertBirdEventsParams{EntryID: ins.ID, Date: v.Date, Rows: b}); err != nil {
		return Saved{}, err
	}

	bad, err := tx.CheckCounts(ctx, pairs, v.Date) // §6.1 on the removal pairs (M7-D4)
	if err != nil {
		return Saved{}, err
	}
	if len(bad) > 0 {
		refusals := make([]httpx.Refusal, 0, len(bad))
		for _, n := range bad {
			typed := v.count(n.Sex)
			alive := typed + n.MinAliveEnd
			maxAlive, minAlive := alive, n.MinAliveEnd
			firstDate, lastDate := n.FirstDate, n.LastDate
			refusals = append(refusals, httpx.Refusal{
				Field: string(n.Sex), SectionCode: n.Code, Sex: string(n.Sex), Max: &maxAlive,
				FirstNegativeDate: &firstDate, LastNegativeDate: &lastDate, MinAliveEnd: &minAlive,
				Message: messages.TransferOverAlive(n.Code, n.Sex, typed, alive, din.FarmName, n.MinDate),
			})
		}
		f := bad[0]
		return refuse(refusals, messages.TransferRefused(din.FarmName, f.Code, f.Sex, f.FirstAliveEnd, f.FirstDate))
	}

	changes, refusals, err := tx.Reconcile(ctx, farms, v.Date, messages.ActionSave) // M7-D3
	if err != nil {
		return Saved{}, err
	}
	if len(refusals) > 0 {
		return refuse(refusals, refusals[0].Message)
	}

	names := map[uuid.UUID]string{din.FarmID: din.FarmName, to.FarmID: to.FarmName}
	var moved []MoveFarm
	for _, farm := range farms {
		day, err := calc.ReadFarmDay(ctx, tx.Tx, farm, tx.Today) // the farm's birds at the end of today, after the write
		if err != nil {
			return Saved{}, err
		}
		sapt, err := farmSAPT(ctx, tx, farm, v.Date)
		if err != nil {
			return Saved{}, err
		}
		moved = append(moved, MoveFarm{
			ID: farm, Name: names[farm], Lost: farm == din.FarmID && din.FarmID != to.FarmID,
			After: day.AliveEnd, SAPT: sapt,
		})
	}
	effects := moveFarmEffects(moved, changes)

	nF, nM := v.count(dbq.SexF), v.count(dbq.SexM)
	sections := []MoveSection{
		moveSection(din.Code, din.FarmName, before[din.ID], -nF, -nM),
		moveSection(to.Code, to.FarmName, before[to.ID], nF, nM),
	}
	if tx.DryRun {
		return Saved{}, tx.Preview(NewMoveDryRun(effects, sections, nil, nil, nil))
	}

	fromLabel := din.FarmName + " " + din.Code
	toLabel := to.Code
	summary := messages.JournalTransfer([]string{din.Code}, []string{to.Code})
	if din.FarmID != to.FarmID {
		toLabel = to.FarmName + " " + to.Code
		summary = messages.JournalTransferFarms(din.FarmName, to.FarmName, 2)
	}
	closedFrom, openedTo := false, false
	for _, c := range changes {
		closedFrom = closedFrom || (c.FarmID == din.FarmID && din.FarmID != to.FarmID && c.Kind == ledger.CycleClose)
		openedTo = openedTo || (c.FarmID == to.FarmID && din.FarmID != to.FarmID && c.Kind == ledger.CycleOpen)
	}
	var notes []string
	if closedFrom {
		notes = append(notes, messages.TransferNoteClosed(din.FarmName))
	}
	if openedTo {
		notes = append(notes, messages.TransferNoteNew(to.FarmName))
	}
	toast := messages.TransferSaved(nF, nM, fromLabel, toLabel, joinNotes(notes))

	types := []string{"transfer"}
	at := timex.At(tx.Now)
	events := []live.Event{
		live.EntryCreated(live.EntryPayload{
			EntryID: ins.ID, Kind: ins.Kind, FarmIDs: farms, Dates: []timex.Day{v.Date},
			Sections: []string{din.Code, to.Code}, RecordTypes: types, Author: &tx.Principal.Name, At: at, Summary: summary,
		}),
		live.TransferCreated(live.TransferPayload{
			EntryID: ins.ID, Date: v.Date, F: nF, M: nM,
			From: live.TransferSide{FarmID: din.FarmID, Section: din.Code},
			To:   live.TransferSide{FarmID: to.FarmID, Section: to.Code},
		}),
	}
	for _, f := range moved { // one counts.changed per farm whose sections moved
		var codes []string
		if f.ID == din.FarmID {
			codes = append(codes, din.Code)
		}
		if f.ID == to.FarmID {
			codes = append(codes, to.Code)
		}
		events = append(events, live.CountsChanged(f.ID, v.Date, codes, httpx.SexPair[int]{F: f.After.F, M: f.After.M}))
	}
	return Saved{
		Response: MoveWriteResponse{
			Entry: ins.Ref(), Effects: effects, Sections: sections, Warnings: []httpx.Warning{}, Toast: toast, AsOf: at,
		},
		Audit: audit.Row{
			Action: dbq.AuditActionCreate, Entity: "entry", EntityID: ins.ID, EntryID: &ins.ID, EntryKind: &ins.Kind,
			RecordTypes: types, FarmIDs: farms, RecordDate: &v.Date, Summary: &summary,
			NewValues: transferAuditValues{
				Date: v.Date,
				From: transferAuditSide{FarmID: din.FarmID, Farm: din.FarmName, Section: din.Code},
				To:   transferAuditSide{FarmID: to.FarmID, Farm: to.FarmName, Section: to.Code},
				F:    nF, M: nM,
			},
		},
		Events: events,
	}, nil
}

// transferOtherSeries is the C2 check of a transfer between farms (§6.3, Q10,
// D5): when the destination holds birds at the end of the day in a cycle of
// another series than the source's cycle, it is the refusal sentence (proposed
// OtherSeriesAtFarm); otherwise "". A source with no cycle on the day has no
// series to compare, and §6.1 then decides.
func transferOtherSeries(ctx context.Context, tx *Tx, src uuid.UUID, dst TransferSection, day timex.Day) (string, error) {
	srcCycle, err := calc.CycleAt(ctx, tx.Tx, src, day)
	if errors.Is(err, calc.ErrNoCycle) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dstDay, err := calc.ReadFarmDay(ctx, tx.Tx, dst.FarmID, day)
	if err != nil {
		return "", err
	}
	birds := dstDay.AliveEnd.F + dstDay.AliveEnd.M
	if birds <= 0 {
		return "", nil
	}
	dstCycle, err := calc.CycleAt(ctx, tx.Tx, dst.FarmID, day)
	if errors.Is(err, calc.ErrNoCycle) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if dstCycle.SeriesID == srcCycle.SeriesID {
		return "", nil
	}
	series, err := tx.Q.SeriesGet(ctx, dstCycle.SeriesID)
	if err != nil {
		return "", err
	}
	return messages.OtherSeriesAtFarm(dst.FarmName, birds, series.Name), nil
}

// aliveAtEnd reads the birds of every section of farms at the end of day, by
// section id, before a write changes them (the "before" of a move).
func aliveAtEnd(ctx context.Context, tx *Tx, farms []uuid.UUID, day timex.Day) (map[uuid.UUID]calc.PerSex[int], error) {
	out := map[uuid.UUID]calc.PerSex[int]{}
	for _, farm := range farms {
		rows, err := calc.SectionsAliveEnd(ctx, tx.Tx, farm, day)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[r.SectionID] = r.AliveEnd
		}
	}
	return out, nil
}

// farmSAPT is the SAPT of the farm's cycle on day (calc.SAPT); 0 when the
// farm has no cycle on the day.
func farmSAPT(ctx context.Context, tx *Tx, farm uuid.UUID, day timex.Day) (int, error) {
	c, err := calc.CycleAt(ctx, tx.Tx, farm, day)
	if errors.Is(err, calc.ErrNoCycle) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return calc.SAPT(c.Age, day), nil
}

// moveSection is one section of a move's answer: its birds at the end of the
// day before the write and after it (before ± the counts moved).
func moveSection(code, farm string, before calc.PerSex[int], df, dm int) MoveSection {
	return MoveSection{
		Code: code, Farm: farm,
		Before: httpx.SexPair[int]{F: before.F, M: before.M},
		After:  httpx.SexPair[int]{F: before.F + df, M: before.M + dm},
	}
}

// joinNotes joins the SaveBar notes of a move with " · " (empty when none).
func joinNotes(notes []string) string { return strings.Join(notes, " · ") }
