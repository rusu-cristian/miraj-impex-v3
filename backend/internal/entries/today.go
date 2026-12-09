package entries

import (
	"context"
	"net/http"
	"slices"
	"sort"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// routeToday is Introdus azi (§7.8, M9-D6).
const routeToday = "GET /api/entries/today"

// todayRoutes mounts GET /api/entries/today behind authed. The literal path
// wins over GET /api/entries/{id} in the ServeMux.
func (h *Handler) todayRoutes(mux httpx.Router, authed httpx.Chain) {
	mux.Handle(routeToday, authed.ThenFunc(h.today))
}

// today is GET /api/entries/today: no parameter is accepted (400
// unknown_field), then the service.
func (h *Handler) today(w http.ResponseWriter, r *http.Request) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httpx.WriteError(w, httpx.Unauthenticated())
		return
	}
	var v httpx.Validator
	unknownParams(&v, r.URL.Query())
	if err := v.Err(); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Today(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, res)
}

// Today is Introdus azi of p (§7.8, M9-D6): what the caller saved on today's
// local day, in one read snapshot. Vet, manager and owner; a viewer is 403.
func (s *Service) Today(ctx context.Context, p auth.Principal) (TodayResponse, error) {
	if err := checkWriter(p, uuid.Nil); err != nil {
		return TodayResponse{}, err
	}
	now := s.clock.Now()
	today := timex.DayOf(now)
	var groups []TodayGroup
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		groups, err = BuildToday(ctx, tx, p, today)
		return err
	})
	if err != nil {
		return TodayResponse{}, err
	}
	res := TodayResponse{Note: messages.TodayNote(), Until: messages.TodayUntil(), Groups: groups, AsOf: timex.At(now)}
	if len(groups) == 0 {
		empty := messages.TodayEmpty()
		res.Empty = &empty
		return res, nil
	}
	saves, records := 0, 0
	for _, g := range groups {
		saves += len(g.Saves)
		for _, sv := range g.Saves {
			records += len(sv.Rows)
		}
	}
	sub := messages.TodaySub(p.Name, saves, records)
	res.Sub = &sub
	return res, nil
}

// BuildToday is the groups of Introdus azi for p on today (M9-D6): the
// caller's live entries created on today's local day, any record date, by
// farm × record type in the order Mortalitate, Ouă, Hrană zilnică, Cântărire,
// Transfer, Vânzare, Livrare hrană (farms by name), each with its saves
// newest first. Run it in a read snapshot (InReadTx); Acasă calls it for a
// vet and a manager. It never returns nil.
func BuildToday(ctx context.Context, db dbq.DBTX, p auth.Principal, today timex.Day) ([]TodayGroup, error) {
	q := dbq.New(db)
	heads, err := q.TodayEntries(ctx, dbq.TodayEntriesParams{
		Author: p.UserID, DayStart: today.Start(), DayEnd: today.AddDays(1).Start(),
	})
	if err != nil {
		return nil, wrapToday("entries", err)
	}
	if p.Role != auth.Owner { // a farm the caller no longer serves is not listed
		heads = slices.DeleteFunc(heads, func(e dbq.TodayEntriesRow) bool { return !slices.Contains(p.FarmIDs, e.FarmID) })
	}
	if len(heads) == 0 {
		return []TodayGroup{}, nil
	}
	b, err := newTodayBuilder(ctx, db, p, today, heads)
	if err != nil {
		return nil, err
	}
	for _, e := range heads {
		if err := b.entry(ctx, e); err != nil {
			return nil, err
		}
	}
	return b.groups(), nil
}

// todayKey is a group: a record type at a farm.
type todayKey struct {
	typ  string
	farm uuid.UUID
}

// groups are the built groups in display order: type, then farm name.
func (b *todayBuilder) groups() []TodayGroup {
	out := make([]TodayGroup, 0, len(b.byKey))
	for _, g := range b.byKey {
		out = append(out, *g)
	}
	rank := map[string]int{}
	for i, t := range todayTypeOrder {
		rank[t] = i
	}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].Type] != rank[out[j].Type] {
			return rank[out[i].Type] < rank[out[j].Type]
		}
		return out[i].Farm.Name < out[j].Farm.Name
	})
	return out
}

// add appends save to the group of typ at farm (created on first use).
func (b *todayBuilder) add(typ string, farm uuid.UUID, farmName string, save TodaySave) {
	title := messages.RecordTypeLabel(typ)
	k := todayKey{typ, farm}
	g, ok := b.byKey[k]
	if !ok {
		if b.manyFarms {
			title = messages.TodayGroupTitle(farmName, title)
		}
		g = &TodayGroup{Type: typ, Farm: TodayFarm{ID: farm, Name: farmName}, Title: title, Saves: []TodaySave{}}
		b.byKey[k] = g
	}
	g.Saves = append(g.Saves, save)
}
