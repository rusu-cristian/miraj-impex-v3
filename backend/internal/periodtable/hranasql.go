package periodtable

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The Hrană tab's farm reads (plan M6-D6: "+ (Hrană farm) deliveries and
// stock"): TablesFeedDeliveries (db/queries/tables.sql) and calc.StockSeries,
// two statements per farm page.

// feedTypeCol is a feed type with a Livrări or a Stoc column.
type feedTypeCol struct {
	id     uuid.UUID
	name   string
	forSex *dbq.Sex // nil = ambele sexe
}

// deliveryDay is one type's live deliveries on one day.
type deliveryDay struct {
	kg         decimal.Decimal // Σ kg
	lei        decimal.Decimal // Σ total_lei of the priced ones
	unpriced   int             // deliveries without a price
	unpricedKg decimal.Decimal // their Σ kg
}

// farmFeed is a farm page's deliveries and stock.
type farmFeed struct {
	// delivered are the types with a live delivery in the period (one
	// Livrări column each), stocked those with a movement up to the period's
	// end (one Stoc column each); both ordered by name.
	delivered, stocked []feedTypeCol
	// days are the deliveries of the loaded days by day, then type.
	days map[timex.Day]map[uuid.UUID]deliveryDay
	// stock is each stocked type's stock at the end of the first loaded day,
	// then at the end of every later loaded day with a movement (calc.StockSeries).
	stock map[uuid.UUID][]calc.StockPoint
}

// readFarmFeed reads the farm's Hrană figures for the period and its loaded
// days: the deliveries (one statement) and, when a type has a movement up to
// the period's end, the stock series over the loaded days (one more).
func readFarmFeed(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, period calc.ResolvedPeriod, loaded calc.PageLoaded) (farmFeed, error) {
	rows, err := dbq.New(db).TablesFeedDeliveries(ctx, dbq.TablesFeedDeliveriesParams{
		FarmID: farmID, PeriodFrom: period.From, PeriodTo: period.To, FromDay: loaded.From, ToDay: loaded.To,
	})
	if err != nil {
		return farmFeed{}, fmt.Errorf("periodtable: feed deliveries %s–%s: %w", loaded.From, loaded.To, err)
	}
	out := farmFeed{days: map[timex.Day]map[uuid.UUID]deliveryDay{}}
	var ids []uuid.UUID
	for _, r := range rows {
		if n := len(out.stocked); n == 0 || out.stocked[n-1].id != r.FeedTypeID {
			col := feedTypeCol{id: r.FeedTypeID, name: r.Name, forSex: r.ForSex}
			out.stocked = append(out.stocked, col)
			ids = append(ids, r.FeedTypeID)
			if r.DeliveredInPeriod {
				out.delivered = append(out.delivered, col)
			}
		}
		if r.Date == nil {
			continue
		}
		if out.days[*r.Date] == nil {
			out.days[*r.Date] = map[uuid.UUID]deliveryDay{}
		}
		out.days[*r.Date][r.FeedTypeID] = deliveryDay{kg: r.Kg, lei: r.Lei, unpriced: int(r.Unpriced), unpricedKg: r.UnpricedKg}
	}
	if len(ids) == 0 {
		return out, nil
	}
	if out.stock, err = calc.StockSeries(ctx, db, farmID, ids, loaded.From, loaded.To); err != nil {
		return farmFeed{}, err
	}
	return out, nil
}

// deliveriesIn adds up the deliveries of [from, to]: per type, and over every
// type the priced lei, the deliveries' Σ kg and the unpriced ones.
func (f farmFeed) deliveriesIn(from, to timex.Day) (byType map[uuid.UUID]decimal.Decimal, all deliveryDay) {
	byType = map[uuid.UUID]decimal.Decimal{}
	for d := from; !d.After(to); d = d.AddDays(1) {
		for id, x := range f.days[d] {
			byType[id] = byType[id].Add(x.kg)
			all.kg = all.kg.Add(x.kg)
			all.lei = all.lei.Add(x.lei)
			all.unpriced += x.unpriced
			all.unpricedKg = all.unpricedKg.Add(x.unpricedKg)
		}
	}
	return byType, all
}

// stockAt is a type's stock at the end of day: its last point on or before
// it; ok is false before the first point (a day before the loaded days).
func (f farmFeed) stockAt(id uuid.UUID, day timex.Day) (kg decimal.Decimal, ok bool) {
	for _, p := range f.stock[id] {
		if p.Day.After(day) {
			break
		}
		kg, ok = p.Kg, true
	}
	return kg, ok
}

// unpricedSpan is the loaded days' unpriced deliveries: their count, Σ kg and
// the day of the first one (the lei note names it when it is the only one).
func (f farmFeed) unpricedSpan(from, to timex.Day) (count int, kg decimal.Decimal, first timex.Day) {
	for d := from; !d.After(to); d = d.AddDays(1) {
		for _, x := range f.days[d] {
			if x.unpriced == 0 {
				continue
			}
			if count == 0 {
				first = d
			}
			count += x.unpriced
			kg = kg.Add(x.unpricedKg)
		}
	}
	return count, kg, first
}
