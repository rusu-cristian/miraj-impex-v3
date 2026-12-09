package ledger

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ReconcileCycles is §6.4 (M7-D2): after a write that moved birds, it brings
// the farm's auto cycles in line with the counts from from on. Run it inside
// the write's transaction, after LockFarms and after the §6.1 check. It reads
// the cycles, the opening balance and the event days, plans the changes with
// PlanCycles and applies them in time order (a close before an open, for
// cycle_one_open_per_farm). It returns the changes with their cycle ids.
//
// A planner refusal (ErrCycleOverlap, *ReopenBlockedError) comes back wrapped,
// before any row changed; errors.Is and errors.As see through the wrapping.
func ReconcileCycles(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, from, today timex.Day) ([]CycleChange, error) {
	q := dbq.New(db)
	rows, err := q.LedgerFarmCycles(ctx, farmID)
	if err != nil {
		return nil, fmt.Errorf("ledger: reconcile %s: read cycles: %w", farmID, err)
	}
	cycles := make([]CycleRow, 0, len(rows))
	farmName := ""
	lo := from // the walk starts at the latest cycle that starts on or before from
	for _, r := range rows {
		farmName = r.FarmName
		if r.StartDate.Compare(from) <= 0 {
			lo = r.StartDate
		}
		cycles = append(cycles, CycleRow{
			ID: r.ID, SeriesID: r.SeriesID, SeriesName: r.SeriesName, SeriesClosed: r.SeriesClosed,
			Age:   calc.SeriesAge{PlacementDate: r.PlacementDate, AgeAtPlacementDays: int(r.AgeAtPlacementDays)},
			Start: r.StartDate, End: r.EndDate, StartedBy: r.StartedBy, EndedBy: r.EndedBy,
		})
	}
	if len(rows) == 0 {
		if farmName, err = q.LedgerFarmName(ctx, farmID); err != nil {
			return nil, fmt.Errorf("ledger: reconcile %s: read farm: %w", farmID, err)
		}
	}
	opening, err := q.LedgerFarmAliveBefore(ctx, dbq.LedgerFarmAliveBeforeParams{FarmID: farmID, Day: lo})
	if err != nil {
		return nil, fmt.Errorf("ledger: reconcile %s: opening balance: %w", farmID, err)
	}
	days, err := q.LedgerFarmDays(ctx, dbq.LedgerFarmDaysParams{FarmID: farmID, FromDay: lo})
	if err != nil {
		return nil, fmt.Errorf("ledger: reconcile %s: event days: %w", farmID, err)
	}
	totals := make([]FarmDayTotal, 0, len(days))
	for _, d := range days {
		totals = append(totals, FarmDayTotal{Date: d.Date, Alive: int(d.Alive), Inflow: inflowOf(d)})
	}

	changes, err := PlanCycles(farmID, farmName, cycles, int(opening), totals, from, today)
	if err != nil {
		return nil, fmt.Errorf("ledger: reconcile %s: %w", farmID, err)
	}
	if err := applyCycles(ctx, q, changes); err != nil {
		return nil, fmt.Errorf("ledger: reconcile %s: %w", farmID, err)
	}
	return changes, nil
}

// inflowOf is the day's inflow of the day row: nil when it has no series (a
// migrated placement) or no inflow at all.
func inflowOf(d dbq.LedgerFarmDaysRow) *Inflow {
	if d.SeriesID == nil || d.SeriesName == nil || d.PlacementDate == nil || d.AgeAtPlacementDays == nil {
		return nil
	}
	return &Inflow{
		SeriesID:   *d.SeriesID,
		SeriesName: *d.SeriesName,
		Age:        calc.SeriesAge{PlacementDate: *d.PlacementDate, AgeAtPlacementDays: int(*d.AgeAtPlacementDays)},
	}
}

// applyCycles writes the planned changes in order and fills the cycle id of
// each. A change that closes a cycle this plan opened (NewIndex) names it by
// the open's index, whose id the insert returned.
func applyCycles(ctx context.Context, q *dbq.Queries, changes []CycleChange) error {
	for i := range changes {
		ch := &changes[i]
		var err error
		switch ch.Kind {
		case CycleOpen:
			ch.CycleID, err = q.LedgerInsertAutoCycle(ctx, dbq.LedgerInsertAutoCycleParams{
				SeriesID: ch.SeriesID, FarmID: ch.FarmID, StartDate: ch.Date,
			})
		case CycleClose, CycleMoveEnd:
			if ch.CycleID == uuid.Nil {
				ch.CycleID = changes[ch.NewIndex].CycleID
			}
			emptied := dbq.CycleEndKindEmptied
			err = q.LedgerSetCycleEnd(ctx, dbq.LedgerSetCycleEndParams{
				ID: ch.CycleID, EndDate: &ch.Date, EndedBy: &emptied,
			})
		case CycleReopen:
			err = q.LedgerSetCycleEnd(ctx, dbq.LedgerSetCycleEndParams{ID: ch.CycleID})
		case CycleRemove:
			err = q.LedgerDeleteCycle(ctx, ch.CycleID)
		default:
			err = fmt.Errorf("unknown cycle change %q", ch.Kind)
		}
		if err != nil {
			return fmt.Errorf("%s of %s: %w", ch.Kind, ch.SeriesName, err)
		}
	}
	return nil
}
