package home

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
)

// Input is what Build needs: the caller and the day and instant Acasă is
// stated at.
type Input struct {
	Principal auth.Principal
	Today     timex.Day
	Now       time.Time
}

// Build builds GET /api/home (§7.7, M8) on db for in.Principal. The caller's
// farms are the bootstrap farms (every farm for the owner, the user_farm farms
// for anyone else), by name. The alert set of each farm is read once and
// filtered by role (D181). Run it in one snapshot (InReadTx).
func Build(ctx context.Context, db dbq.DBTX, in Input) (Response, error) {
	p := in.Principal
	boot, err := farms.BuildBootstrap(ctx, db, farms.Input{Principal: p, Today: in.Today, Now: in.Now})
	if err != nil {
		return nil, err
	}
	asOf := timex.At(in.Now)
	if p.Role != auth.Owner && len(boot.Farms) == 0 {
		return NoFarmHome{
			Role: p.Role, Header: messages.HomeHeaderVet(in.Today, nil),
			Empty: alerts.Empty{Label: messages.NoFarmAccess(), Hint: messages.NoFarmAccessHint()}, AsOf: asOf,
		}, nil
	}
	settings, err := calc.ReadAppSettings(ctx, db)
	if err != nil {
		return nil, err
	}

	var unpriced map[uuid.UUID]*alerts.Unpriced
	if p.Role == auth.Owner {
		ids := make([]uuid.UUID, len(boot.Farms))
		for i, f := range boot.Farms {
			ids[i] = f.ID
		}
		if unpriced, err = alerts.ReadUnpriced(ctx, db, ids); err != nil {
			return nil, err
		}
	}
	sets := make([]alerts.Set, len(boot.Farms))
	for i, f := range boot.Farms {
		u := unpriced[f.ID]
		sets[i], err = alerts.ForFarm(ctx, db, alerts.Input{
			Farm: alerts.FarmRef{ID: f.ID, Name: f.Name}, Today: in.Today, Now: in.Now, Settings: &settings,
			WithUnpriced: u != nil, Unpriced: u, MissingOnly: p.Role == auth.Vet,
		})
		if err != nil {
			return nil, err
		}
	}

	b := builder{in: in, farms: boot.Farms, sets: sets, settings: settings, active: activeSeries(boot)}
	switch p.Role {
	case auth.Owner:
		return b.owner(ctx, db, asOf, unpriced)
	case auth.Viewer:
		return b.viewer(ctx, db, asOf)
	case auth.Manager:
		return b.manager(ctx, db, asOf)
	default:
		return b.vet(ctx, db, asOf)
	}
}

// builder holds what every role's blocks are made from.
type builder struct {
	in       Input
	farms    []farms.BootstrapFarm // by name
	sets     []alerts.Set          // one per farm, the same order
	settings calc.AppSettings
	active   *farms.SeriesItem
}

func (b builder) owner(ctx context.Context, db dbq.DBTX, asOf timex.LocalTime, unpriced map[uuid.UUID]*alerts.Unpriced) (Response, error) {
	track, stock, cards, err := b.shared(ctx, db)
	if err != nil {
		return nil, err
	}
	return OwnerHome{
		Role: auth.Owner, Header: b.headerOwner(), Track: track, Alerts: b.alertsBlock(),
		Unpriced: b.unpricedBlock(unpriced), Stock: stock, Farms: cards, AsOf: asOf,
	}, nil
}

func (b builder) viewer(ctx context.Context, db dbq.DBTX, asOf timex.LocalTime) (Response, error) {
	track, stock, cards, err := b.shared(ctx, db)
	if err != nil {
		return nil, err
	}
	return ViewerHome{
		Role: auth.Viewer, Header: b.headerOwner(), Track: track, Alerts: b.alertsBlock(), Stock: stock, Farms: cards, AsOf: asOf,
	}, nil
}

func (b builder) manager(ctx context.Context, db dbq.DBTX, asOf timex.LocalTime) (Response, error) {
	feedDays, err := b.stock(ctx, db)
	if err != nil {
		return nil, err
	}
	today, err := entries.BuildToday(ctx, db, b.in.Principal, b.in.Today)
	if err != nil {
		return nil, err
	}
	return ManagerHome{
		Role: auth.Manager, Header: b.headerManager(), Alerts: b.alertsBlock(), Missing: b.missingBlock(),
		FeedDays: feedDays, EntryKeys: b.entryKeys(true), Today: today, AsOf: asOf,
	}, nil
}

func (b builder) vet(ctx context.Context, db dbq.DBTX, asOf timex.LocalTime) (Response, error) {
	today, err := entries.BuildToday(ctx, db, b.in.Principal, b.in.Today)
	if err != nil {
		return nil, err
	}
	return VetHome{
		Role: auth.Vet, Header: messages.HomeHeaderVet(b.in.Today, b.headerFarms(false)), Missing: b.missingBlock(),
		EntryKeys: b.entryKeys(false), Today: today, AsOf: asOf,
	}, nil
}

// shared reads the track, the stock rows and the farm cards of the owner's
// and the viewer's home.
func (b builder) shared(ctx context.Context, db dbq.DBTX) (*series.HomeTrack, []reports.StockRow, []farms.FarmCard, error) {
	var track *series.HomeTrack
	if b.active != nil {
		t, err := series.BuildTrack(ctx, db, series.Input{Principal: b.in.Principal, SeriesID: b.active.ID, Today: b.in.Today, Now: b.in.Now})
		if err != nil {
			return nil, nil, nil, err
		}
		track = &t
	}
	stock, err := b.stock(ctx, db)
	if err != nil {
		return nil, nil, nil, err
	}
	cards := make([]farms.FarmCard, 0, len(b.farms))
	for _, f := range b.farms {
		c, err := farms.BuildFarmCard(ctx, db, farms.Input{Principal: b.in.Principal, FarmID: f.ID, Today: b.in.Today, Now: b.in.Now})
		if err != nil {
			return nil, nil, nil, err
		}
		cards = append(cards, c)
	}
	return track, stock, cards, nil
}

func (b builder) stock(ctx context.Context, db dbq.DBTX) ([]reports.StockRow, error) {
	rows, err := reports.BuildStock(ctx, db, reports.Input{Principal: b.in.Principal, Today: b.in.Today, Now: b.in.Now})
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []reports.StockRow{}
	}
	return rows, nil
}

// activeSeries is the track's series (Q11): the active series with the most
// open cycles on the caller's farms; on a tie the first of the bootstrap list
// (newest first). nil when no series is active.
func activeSeries(boot farms.BootstrapResponse) *farms.SeriesItem {
	var best *farms.SeriesItem
	bestOpen := 0
	for i, s := range boot.Series {
		if s.Status != "active" {
			continue
		}
		open := 0
		for _, f := range boot.Farms {
			if f.OpenCycle != nil && f.OpenCycle.SeriesID == s.ID {
				open++
			}
		}
		if best == nil || open > bestOpen {
			best, bestOpen = &boot.Series[i], open
		}
	}
	return best
}

// scope is the sub lines' scope: "toate fermele" for the owner, else the farm
// name when there is one farm, else "fermele tale".
func (b builder) scope() string {
	switch {
	case b.in.Principal.Role == auth.Owner:
		return messages.ScopeAllFarms()
	case len(b.farms) == 1:
		return b.farms[0].Name
	}
	return messages.ScopeYourFarms()
}

func (b builder) seriesName() string {
	if b.active == nil {
		return ""
	}
	return b.active.Name
}

// headerFarms are the farms of a header with their week; openOnly keeps the
// farms with an open cycle.
func (b builder) headerFarms(openOnly bool) []messages.HeaderFarm {
	out := []messages.HeaderFarm{}
	for _, f := range b.farms {
		hf := messages.HeaderFarm{Name: f.Name}
		if f.OpenCycle != nil {
			sapt := f.OpenCycle.SaptToday
			hf.Sapt = &sapt
		} else if openOnly {
			continue
		}
		out = append(out, hf)
	}
	return out
}

func (b builder) headerOwner() string {
	return messages.HomeHeaderOwner(b.seriesName(), b.in.Today, len(b.farms))
}

// headerManager: the farms with an open cycle after the series; when none has
// one, the farm's name and the day (one farm) or the day alone.
func (b builder) headerManager() string {
	open := b.headerFarms(true)
	switch {
	case len(open) > 0 && b.seriesName() != "":
		return messages.HomeHeaderManager(b.seriesName(), b.in.Today, open)
	case len(open) > 0:
		return messages.HomeHeaderVet(b.in.Today, open)
	case len(b.farms) == 1:
		return messages.HomeHeaderEmpty(b.farms[0].Name, b.in.Today)
	}
	return messages.HomeHeaderVet(b.in.Today, nil)
}

// emptyHints joins the note of every farm without an open cycle (that had one).
func (b builder) emptyHints(note func(farm string, since timex.Day) string) string {
	var hints []string
	for i, f := range b.farms {
		if f.OpenCycle == nil && b.sets[i].Empty != nil {
			hints = append(hints, note(f.Name, *b.sets[i].Empty))
		}
	}
	return strings.Join(hints, " ")
}

func (b builder) alertsBlock() AlertsBlock {
	items := alerts.HomeItems(b.sets, b.in.Principal.Role)
	blk := AlertsBlock{Sub: messages.AlertsSub(len(items), b.scope(), b.in.Today), Items: items}
	if len(items) == 0 {
		blk.Empty = &alerts.Empty{Label: messages.AlertsNone(), Hint: b.emptyHints(messages.AlertsEmptyFarm)}
	}
	return blk
}

// missingBlock merges every farm's rows, newest day first, then farm order.
func (b builder) missingBlock() MissingBlock {
	rows := []alerts.MissingRow{}
	for _, s := range b.sets {
		rows = append(rows, s.MissingRows(b.in.Principal.Role)...)
	}
	slices.SortStableFunc(rows, func(x, y alerts.MissingRow) int { return y.Date.Compare(x.Date) })
	todayIn := b.sets[0].MissingTodayIn
	blk := MissingBlock{
		Sub:  messages.MissingSub(b.scope(), b.in.Now, b.settings.MissingFromHour, todayIn, b.settings.MissingDaysBack),
		Rows: rows,
	}
	if len(rows) == 0 {
		blk.Empty = &alerts.Empty{Label: messages.MissingNone(), Hint: b.emptyHints(messages.MissingEmptyFarm)}
	}
	return blk
}

// unpricedBlock sums the farms' unpriced deliveries (counts and kg only).
func (b builder) unpricedBlock(m map[uuid.UUID]*alerts.Unpriced) UnpricedBlock {
	blk := UnpricedBlock{ByType: []UnpricedType{}}
	var kg decimal.Decimal
	for _, f := range b.farms {
		u := m[f.ID]
		if u == nil {
			continue
		}
		blk.Count += u.Count
		kg = kg.Add(u.Kg)
		if blk.From == nil || u.From.Before(*blk.From) {
			from := u.From
			blk.From = &from
		}
		for _, t := range u.ByType {
			blk.ByType = append(blk.ByType, UnpricedType{Farm: f.Name, Type: t.Type, ForSex: t.ForSex, Count: t.Count, Kg: num.Of(t.Kg)})
		}
	}
	blk.Kg = num.Of(kg)
	if blk.From != nil {
		blk.Note = messages.UnpricedOldest(*blk.From)
	} else {
		blk.Note = messages.UnpricedAllPriced()
	}
	return blk
}

// entryKeys are the Intrări keys: the vet's three, and the manager's with
// Transfer, Vânzare and Livrare hrană (Q14). All but Livrare hrană are
// disabled while no farm has an open cycle, with the first empty farm's note.
func (b builder) entryKeys(manager bool) []EntryKey {
	open := slices.ContainsFunc(b.farms, func(f farms.BootstrapFarm) bool { return f.OpenCycle != nil })
	reason := ""
	for i, f := range b.farms {
		if f.OpenCycle == nil && b.sets[i].Empty != nil {
			reason = messages.EntryKeysEmptyFarm(f.Name, *b.sets[i].Empty)
			break
		}
	}
	key := func(k, label, hint string, always bool) EntryKey {
		e := EntryKey{Key: k, Label: label, Hint: hint, Enabled: always || open}
		if !e.Enabled {
			e.Reason = reason
		}
		return e
	}
	keys := []EntryKey{
		key(KeyDaily, messages.EntryKeyDaily(), messages.EntryHintDaily(), false),
		key(KeyFeedDaily, messages.EntryKeyFeedDaily(), messages.EntryHintFeedDaily(), false),
		key(KeyWeighing, messages.EntryKeyWeighing(), messages.EntryHintWeighing(), false),
	}
	if manager {
		keys = append(keys,
			key(KeyTransfer, messages.EntryKeyTransfer(), messages.EntryHintTransfer(), false),
			key(KeySale, messages.EntryKeySale(), messages.EntryHintSale(), false),
			key(KeyDelivery, messages.EntryKeyDelivery(), messages.EntryHintDelivery(), true),
		)
	}
	return keys
}
