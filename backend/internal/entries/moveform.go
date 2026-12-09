package entries

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Routes of the Transfer and Vânzare form states (§7.8, plan M7-D7).
const (
	routeTransferForm = "GET /api/forms/transfer"
	routeSaleForm     = "GET /api/forms/sale"
)

// moveFormRoutes mounts GET /api/forms/transfer and GET /api/forms/sale
// behind authed (Routes calls it, plan M7-D1).
func (h *Handler) moveFormRoutes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle(routeTransferForm, authed.ThenFunc(h.transferForm))
	mux.Handle(routeSaleForm, authed.ThenFunc(h.saleForm))
}

// transferForm is GET /api/forms/transfer?date (§7.8, M7-D7). date is
// required; any other parameter is a 400 VALIDATION issue.
func (h *Handler) transferForm(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	date, err := parseTransferFormQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.TransferForm(r.Context(), p, date)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// saleForm is GET /api/forms/sale?farmId&date (§7.8, M7-D7). Both
// parameters are required; any other parameter is a 400 VALIDATION issue.
func (h *Handler) saleForm(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	farmID, date, err := parseSaleFormQuery(r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.SaleForm(r.Context(), p, farmID, date)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// parseTransferFormQuery reads ?date: a missing or malformed day is bad_date,
// a repeated one bad_type; any other parameter is unknown_field (in name
// order).
func parseTransferFormQuery(values url.Values) (timex.Day, error) {
	var v httpx.Validator
	date := moveDateParam(&v, values)
	unknownParams(&v, values, paramDate)
	return date, v.Err()
}

// parseSaleFormQuery reads ?farmId&date: farmId with parseFormQuery's codes
// (missing → required, repeated or malformed → bad_type), date as
// parseTransferFormQuery, any other parameter → unknown_field.
func parseSaleFormQuery(values url.Values) (uuid.UUID, timex.Day, error) {
	var v httpx.Validator
	var farmID uuid.UUID
	if s, ok := requiredParam(&v, values, paramFarmID); ok {
		id, err := uuid.Parse(s)
		if v.Check(err == nil, paramFarmID, httpx.IssueBadType, messages.InvalidData()) {
			farmID = id
		}
	}
	date := moveDateParam(&v, values)
	unknownParams(&v, values, paramFarmID, paramDate)
	return farmID, date, v.Err()
}

// moveDateParam is the one value of ?date: missing or malformed is bad_date
// (the form's date is never just "required"), repeated is bad_type.
func moveDateParam(v *httpx.Validator, values url.Values) timex.Day {
	vals := values[paramDate]
	if len(vals) == 0 {
		v.Add(paramDate, httpx.IssueBadDate, messages.InvalidData())
		return timex.Day{}
	}
	if !v.Check(len(vals) == 1, paramDate, httpx.IssueBadType, messages.InvalidData()) {
		return timex.Day{}
	}
	d, err := timex.ParseDay(vals[0])
	if !v.Check(err == nil, paramDate, httpx.IssueBadDate, messages.InvalidData()) {
		return timex.Day{}
	}
	return d
}

// unknownParams adds an unknown_field issue for every parameter not in known,
// in name order.
func unknownParams(v *httpx.Validator, values url.Values, known ...string) {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		v.Check(slices.Contains(known, name), name, httpx.IssueUnknownField, messages.InvalidData())
	}
}

// TransferForm is the Transfer form state for p on date (§7.8, M7-D7), read
// in one snapshot (InReadTx, M5-D10). Errors are envelope errors: 403
// FORBIDDEN for a vet or a viewer, 400 VALIDATION on `date` for a day after
// today (the §3.2 sentence). A closed series is not an error: the farm comes
// back with its lockedReason.
func (s *Service) TransferForm(ctx context.Context, p auth.Principal, date timex.Day) (TransferFormResponse, error) {
	if err := checkDeliveryWriter(p, uuid.Nil); err != nil {
		return TransferFormResponse{}, err
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	if date.After(today) {
		return TransferFormResponse{}, futureFormDate(date, today)
	}
	var res TransferFormResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = BuildTransferForm(ctx, tx, MoveFormInput{Principal: p, Date: date, Today: today, Now: now})
		return err
	})
	return res, err
}

// SaleForm is the Vânzare form state of farmID on date for p (§7.8, M7-D7),
// read in one snapshot (InReadTx, M5-D10). Errors are envelope errors: 403
// FORBIDDEN for a vet or a viewer, 403 FARM_FORBIDDEN for a farm outside the
// caller's farms, 400 VALIDATION on `date` for a day after today, 404
// NOT_FOUND for an owner's unknown farm.
func (s *Service) SaleForm(ctx context.Context, p auth.Principal, farmID uuid.UUID, date timex.Day) (SaleFormResponse, error) {
	if err := checkDeliveryWriter(p, farmID); err != nil {
		return SaleFormResponse{}, err
	}
	if !p.CanSeeFarm(farmID) { // checkDeliveryWriter leaves the nil farm id to a create's level 1
		return SaleFormResponse{}, httpx.FarmForbidden()
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	if date.After(today) {
		return SaleFormResponse{}, futureFormDate(date, today)
	}
	var res SaleFormResponse
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = BuildSaleForm(ctx, tx, MoveFormInput{Principal: p, FarmID: farmID, Date: date, Today: today, Now: now})
		return err
	})
	if errors.Is(err, ErrFormFarmNotFound) {
		return SaleFormResponse{}, httpx.NotFound()
	}
	return res, err
}

// futureFormDate is the 400 on `date` for a day after today (the §3.2
// sentence, as the other form states).
func futureFormDate(date, today timex.Day) error {
	return httpx.Validation(httpx.Issue{
		Path: paramDate, Code: httpx.IssueOutOfRange, Message: messages.FutureDate(date, today),
	})
}

// MoveFormInput is what the Transfer and Vânzare form builders read: the
// caller (the Transfer farms are the caller's), the farm (Vânzare only), the
// day of the form, the clock's day and instant (ARC-6: never app_today()).
type MoveFormInput struct {
	Principal auth.Principal
	FarmID    uuid.UUID
	Date      timex.Day
	Today     timex.Day
	Now       time.Time
}

// BuildTransferForm builds GET /api/forms/transfer (§7.8, M7-D7) on db: the
// caller's farms in the bootstrap order (every farm for the owner), each
// with its state on in.Date (readMoveFarm). It doesn't check the caller's
// role (the service does).
func BuildTransferForm(ctx context.Context, db dbq.DBTX, in MoveFormInput) (TransferFormResponse, error) {
	ids := in.Principal.FarmIDs
	if ids == nil {
		ids = []uuid.UUID{}
	}
	list, err := dbq.New(db).FarmsListFarms(ctx, dbq.FarmsListFarmsParams{AllFarms: in.Principal.Role == auth.Owner, FarmIds: ids})
	if err != nil {
		return TransferFormResponse{}, fmt.Errorf("entries: transfer form farms: %w", err)
	}
	res := TransferFormResponse{Date: in.Date, Farms: make([]TransferFormFarm, 0, len(list)), AsOf: timex.At(in.Now)}
	for _, f := range list {
		read, err := readMoveFarm(ctx, db, f.ID, in.Date)
		if err != nil {
			return TransferFormResponse{}, err
		}
		sections, alive, err := moveSections(read)
		if err != nil {
			return TransferFormResponse{}, err
		}
		farm := TransferFormFarm{
			Farm:         FormFarm{ID: read.head.ID, Name: read.head.Name, Type: read.head.Type},
			LockedReason: closedSeriesReason(read.head.ClosedSeries),
			Alive:        alive, Sections: sections,
		}
		if read.head.CycleID != nil {
			farm.Cycle = &MoveFormCycle{
				ID: *read.head.CycleID, Series: *read.head.SeriesName, StartDate: *read.head.CycleStart,
				SAPT: calc.SAPT(headSeries(read.head), in.Date),
			}
		} else {
			farm.Empty = dailyEmpty(read.head)
		}
		res.Farms = append(res.Farms, farm)
	}
	return res, nil
}

// BuildSaleForm builds GET /api/forms/sale (§7.8, M7-D7) on db for in.FarmID
// on in.Date. Its sections are the active leaf sections with birds at the end
// of the day, in tree order; its summary is the farm hint (S10) over every
// active leaf section. An unknown farm is ErrFormFarmNotFound. It doesn't
// check the caller (the service does).
func BuildSaleForm(ctx context.Context, db dbq.DBTX, in MoveFormInput) (SaleFormResponse, error) {
	read, err := readMoveFarm(ctx, db, in.FarmID, in.Date)
	if err != nil {
		return SaleFormResponse{}, err
	}
	active, alive, err := moveSections(read)
	if err != nil {
		return SaleFormResponse{}, err
	}
	withBirds := []MoveFormSection{}
	for _, s := range active {
		if s.Alive.F > 0 || s.Alive.M > 0 {
			withBirds = append(withBirds, s)
		}
	}
	head := read.head
	res := SaleFormResponse{
		Farm: FormFarm{ID: head.ID, Name: head.Name, Type: head.Type}, Date: in.Date,
		LockedReason: closedSeriesReason(head.ClosedSeries),
		Summary:      messages.SaleFarmHint(head.Type, len(active), len(withBirds), alive.F, alive.M),
		Alive:        alive, Sections: withBirds,
		AsOf: timex.At(in.Now),
	}
	if head.CycleID != nil {
		sapt := calc.SAPT(headSeries(head), in.Date)
		res.SAPT = &sapt
		res.Cycle = &FormCycle{ID: *head.CycleID, Series: *head.SeriesName, StartDate: *head.CycleStart}
	} else {
		res.Empty = dailyEmpty(head)
	}
	res.EmptyHalls = dailyEmptyHalls(read.rows, res.Cycle) // [] without a cycle
	return res, nil
}

// moveFarmRead is one farm's state on a day: the head (farm, cycle, closed
// series, last ended cycle), the leaf sections × sex with their hall and
// retired flag (DailyFormSections), and every leaf section's count at the
// end of the day in tree order (calc.SectionsAliveEnd).
type moveFarmRead struct {
	head  dbq.DailyFormHeadRow
	rows  []dbq.DailyFormSectionsRow
	alive []calc.SectionAlive
}

// readMoveFarm reads a farm's state on date with the Zilnic form's readers
// (no new query): an unknown farm is ErrFormFarmNotFound.
func readMoveFarm(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, date timex.Day) (moveFarmRead, error) {
	q := dbq.New(db)
	head, err := q.DailyFormHead(ctx, dbq.DailyFormHeadParams{FarmID: farmID, Day: date})
	if errors.Is(err, pgx.ErrNoRows) {
		return moveFarmRead{}, ErrFormFarmNotFound
	}
	if err != nil {
		return moveFarmRead{}, fmt.Errorf("entries: move form head: %w", err)
	}
	rows, err := q.DailyFormSections(ctx, dbq.DailyFormSectionsParams{FarmID: farmID, Day: date})
	if err != nil {
		return moveFarmRead{}, fmt.Errorf("entries: move form sections: %w", err)
	}
	alive, err := calc.SectionsAliveEnd(ctx, db, farmID, date)
	if err != nil {
		return moveFarmRead{}, err
	}
	return moveFarmRead{head: head, rows: rows, alive: alive}, nil
}

// moveSections are the farm's active (not retired) leaf sections in tree
// order with their hall and their count at the end of the day, and the
// farm's total over every leaf section (retired ones included).
func moveSections(read moveFarmRead) ([]MoveFormSection, httpx.SexPair[int], error) {
	meta := map[uuid.UUID]dbq.DailyFormSectionsRow{}
	for _, r := range read.rows {
		if _, ok := meta[r.SectionID]; !ok { // rows come per section × sex
			meta[r.SectionID] = r
		}
	}
	out := []MoveFormSection{}
	var total httpx.SexPair[int]
	for _, a := range read.alive {
		m, ok := meta[a.SectionID]
		if !ok {
			return nil, total, fmt.Errorf("entries: move form: section %s has no form row", a.SectionID)
		}
		total.F += a.AliveEnd.F
		total.M += a.AliveEnd.M
		if m.Retired {
			continue
		}
		out = append(out, MoveFormSection{
			SectionID: a.SectionID, Code: a.Code, HallCode: m.HallCode,
			Alive: httpx.SexPair[int]{F: a.AliveEnd.F, M: a.AliveEnd.M},
		})
	}
	return out, total, nil
}

// headSeries is the head's series age parameters (the cycle's series; the
// head has a cycle).
func headSeries(head dbq.DailyFormHeadRow) calc.SeriesAge {
	return calc.SeriesAge{PlacementDate: *head.PlacementDate, AgeAtPlacementDays: int(*head.AgeAtPlacementDays)}
}

// closedSeriesReason is the lockedReason of a day in a closed series (§3.1),
// nil when the series is open.
func closedSeriesReason(closed string) *string {
	if closed == "" {
		return nil
	}
	msg := messages.SeriesClosed(closed)
	return &msg
}
