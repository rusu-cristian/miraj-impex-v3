package reports

import (
	"context"
	"fmt"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// exportRowLimit is the page size FeedExport reads the deliveries with: one
// page that holds every delivery of the period (the export never pages).
const exportRowLimit = 1_000_000

// ExportDelivery is one delivery of the feed export. Lei is nil unless the
// export was built with prices (manager, owner): a viewer's rows never carry
// a price.
type ExportDelivery struct {
	DeliveryRow
	Lei *ExportLei
}

// ExportLei is the price of an export delivery; nil fields for an unpriced one.
type ExportLei struct {
	PricePerKg *num.Num
	TotalLei   *num.Num
}

// FarmConsum is one farm's Consum table of the feed export, every week of the
// period.
type FarmConsum struct {
	Farm  string
	Table periodtable.TableResponse
}

// FeedExportData is what the Hrană workbook is made of (T11): the Stoc rows,
// every delivery of the period, the Consum table of each farm with a cycle in
// the period and, for a manager or the owner, the Cost block.
type FeedExportData struct {
	Stock      []StockRow
	Deliveries []ExportDelivery
	Consum     []FarmConsum
	Cost       *Cost // nil for a viewer
	Prices     bool
	AsOf       timex.LocalTime
}

// FeedExport reads the feed export of in (the farm check is the caller's, as
// for Feed): the Stoc rows (buildStock), every delivery of the period without
// paging (lei only when the caller sees prices), the report-feed table of each
// farm from the period's first week to the newest (periodtable.Build with
// FromSapt = the period's SaptFrom and no Before) and, with prices, the Cost
// block. Call it inside one read transaction.
func FeedExport(ctx context.Context, db dbq.DBTX, in Input) (FeedExportData, error) {
	prices := seesPrices(in.Principal)
	out := FeedExportData{
		Stock: []StockRow{}, Deliveries: []ExportDelivery{}, Consum: []FarmConsum{},
		Prices: prices, AsOf: timex.At(in.Now),
	}
	sc, err := readScope(ctx, db, in)
	if err != nil {
		return out, err
	}
	ranges, err := sc.ranges(in.period(), in.Today)
	if err != nil {
		return out, err
	}
	if out.Stock, err = buildStock(ctx, db, sc, in.Today); err != nil {
		return out, err
	}
	dels, err := calc.ReadDeliveries(ctx, db, ranges)
	if err != nil {
		return out, err
	}
	pg, err := readRows(ctx, db, ranges, nil, exportRowLimit)
	if err != nil {
		return out, err
	}
	for _, r := range pg.rows {
		d := ExportDelivery{DeliveryRow: deliveryRow(r)}
		if prices && r.TotalLei.Valid && r.PricePerKg.Valid {
			perKg, total := num.Of(r.PricePerKg.Decimal), num.Of(r.TotalLei.Decimal)
			d.Lei = &ExportLei{PricePerKg: &perKg, TotalLei: &total}
		} else if prices {
			d.Lei = &ExportLei{}
		}
		out.Deliveries = append(out.Deliveries, d)
	}
	for _, f := range sc.farms {
		shown := f.shown()
		if shown == nil {
			continue
		}
		tc, _, err := periodtable.TableCycle(ctx, db, *shown)
		if err != nil {
			return out, fmt.Errorf("reports: %s cycle: %w", f.Name, err)
		}
		rp, err := calc.ResolvePeriod(tc, in.period(), in.Today)
		if err != nil {
			return out, fmt.Errorf("reports: %s period: %w", f.Name, err)
		}
		if rp.Empty {
			continue
		}
		from, id, farmID := rp.SaptFrom, shown.ID, f.ID
		t, err := periodtable.Build(ctx, db, periodtable.Input{
			Query: periodtable.TableQuery{
				View: viewReportFeed, FarmID: &farmID, CycleID: &id,
				Period: periodtable.Period(in.period()), FromSapt: &from,
			},
			Today: in.Today, Now: in.Now, Farms: calc.AllFarms,
		})
		if err != nil {
			return out, fmt.Errorf("reports: %s consum: %w", f.Name, err)
		}
		out.Consum = append(out.Consum, FarmConsum{Farm: f.Name, Table: t})
	}
	if prices {
		cost, err := buildCost(ctx, db, sc, dels, in.Today)
		if err != nil {
			return out, err
		}
		out.Cost = &cost
	}
	return out, nil
}
