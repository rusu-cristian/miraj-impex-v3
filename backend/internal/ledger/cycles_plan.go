package ledger

import (
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// CycleRow is one cycle of a farm with what the planner reads (§6.4).
type CycleRow struct {
	ID, SeriesID uuid.UUID
	SeriesName   string
	Age          calc.SeriesAge
	SeriesClosed bool
	Start        timex.Day
	End          *timex.Day
	StartedBy    dbq.CycleStartKind
	EndedBy      *dbq.CycleEndKind
}

// Inflow is the series of a bird arrival from outside the farm: a placement,
// or a transfer in whose source is another farm (§6.4 step 5).
type Inflow struct {
	SeriesID   uuid.UUID
	SeriesName string
	Age        calc.SeriesAge
}

// FarmDayTotal is one event day of a farm with the total at the end of it.
// The total holds between event days.
type FarmDayTotal struct {
	Date   timex.Day
	Alive  int     // F+M at the end of Date
	Inflow *Inflow // the day's inflow from outside the farm, nil when none
}

// CycleChangeKind is what one planned change does to a cycle.
type CycleChangeKind string

const (
	CycleOpen    CycleChangeKind = "open"
	CycleClose   CycleChangeKind = "close"
	CycleMoveEnd CycleChangeKind = "move_end"
	CycleReopen  CycleChangeKind = "reopen"
	CycleRemove  CycleChangeKind = "remove"
)

// CycleChange is one change ReconcileCycles writes and reports (§6.4 step 6).
type CycleChange struct {
	Kind     CycleChangeKind
	FarmID   uuid.UUID
	FarmName string
	// CycleID is uuid.Nil for a cycle this plan opens; NewIndex then names it.
	CycleID uuid.UUID
	// NewIndex is the open change's index in the result, for a close of a
	// cycle opened in the same plan (−1 otherwise; an open names itself).
	NewIndex   int
	SeriesID   uuid.UUID
	SeriesName string
	// Date is the start for open and remove, the new end for close and
	// move_end, and the old end for reopen.
	Date   timex.Day
	OldEnd *timex.Day
	SAPT   int // calc.SAPT(series age, Date)
}

// ReopenBlockedError refuses a reopen that would run into a later cycle
// (§6.4 step 4). The write is refused before any row changes.
type ReopenBlockedError struct {
	FarmName, SeriesName string
	NextStart            timex.Day
}

func (e *ReopenBlockedError) Error() string {
	return fmt.Sprintf("ledger: %s at %s cannot reopen: a later cycle starts %s", e.SeriesName, e.FarmName, e.NextStart)
}

// ErrCycleOverlap is returned when a new cycle would run into a later cycle.
var ErrCycleOverlap = errors.New("ledger: a new cycle would overlap a later cycle")

// maxOpens caps how many cycles one plan opens (§6.4 step 5).
const maxOpens = 10

// PlanCycles is the pure planner of §6.4 (M7-D2). It reads the farm's cycles,
// the opening balance (the farm total at the end of the day before the walk's
// first day: the latest cycle's start, or from), the event days in ascending
// order, and returns the changes in time order. It does no database access
// and changes nothing. from is the day of the write and today the business day
// (the walk runs to the last event day or today, whichever is later).
//
// It returns ErrCycleOverlap or a *ReopenBlockedError and no changes when the
// changes would break the cycle rules.
func PlanCycles(farmID uuid.UUID, farmName string, cycles []CycleRow, opening int, days []FarmDayTotal, from, today timex.Day) ([]CycleChange, error) {
	cs := slices.Clone(cycles)
	slices.SortStableFunc(cs, func(a, b CycleRow) int { return a.Start.Compare(b.Start) })
	p := &cyclePlan{farmID: farmID, farmName: farmName, days: days, today: today}

	// Step 1: C is the latest cycle that starts on or before from.
	ci := -1
	for i := range cs {
		if cs[i].Start.Compare(from) <= 0 {
			ci = i
		}
	}
	scanFrom := from
	if ci >= 0 {
		c := cs[ci]
		var next *CycleRow
		if ci+1 < len(cs) {
			next = &cs[ci+1]
		}
		// Step 2: a fixed cycle never changes.
		if isFixedCycle(c) {
			if c.End == nil {
				return nil, nil
			}
			scanFrom = c.End.AddDays(1)
		} else {
			// Steps 3 and 4.
			from2, scan, err := p.walk(c, next, opening)
			if err != nil {
				return nil, err
			}
			if !scan {
				return p.out, nil
			}
			scanFrom = from2
		}
	}
	// Step 5.
	if err := p.openScan(cs, ci, scanFrom); err != nil {
		return nil, err
	}
	return p.out, nil
}

// isFixedCycle is §6.4 step 2: a migration start, a closed series, or an end
// that is not "emptied" (manual or migration) never changes.
func isFixedCycle(c CycleRow) bool {
	return c.StartedBy == dbq.CycleStartKindMigration || c.SeriesClosed ||
		(c.EndedBy != nil && *c.EndedBy != dbq.CycleEndKindEmptied)
}

type cyclePlan struct {
	farmID   uuid.UUID
	farmName string
	days     []FarmDayTotal
	today    timex.Day
	out      []CycleChange
}

// add appends ch with the farm and its SAPT on ch.Date, and returns its index.
func (p *cyclePlan) add(ch CycleChange, age calc.SeriesAge) int {
	ch.FarmID = p.farmID
	ch.FarmName = p.farmName
	ch.SAPT = calc.SAPT(age, ch.Date)
	p.out = append(p.out, ch)
	return len(p.out) - 1
}

// walk is §6.4 steps 3 and 4 for the cycle c that is not fixed. It returns
// the day the open scan starts from and whether the scan runs.
func (p *cyclePlan) walk(c CycleRow, next *CycleRow, opening int) (timex.Day, bool, error) {
	limit := p.today
	if n := len(p.days); n > 0 && p.days[n-1].Date.After(limit) {
		limit = p.days[n-1].Date
	}
	if next != nil {
		limit = next.Start.AddDays(-1)
	}
	had := opening > 0
	var empty *timex.Day
	for _, d := range p.days {
		if d.Date.Before(c.Start) {
			continue
		}
		if d.Date.After(limit) {
			break
		}
		if d.Alive > 0 {
			had = true
		} else if had {
			e := d.Date
			empty = &e
			break
		}
	}

	ident := func(kind CycleChangeKind, date timex.Day) CycleChange {
		return CycleChange{Kind: kind, CycleID: c.ID, NewIndex: -1, SeriesID: c.SeriesID, SeriesName: c.SeriesName, Date: date}
	}
	switch {
	case empty != nil:
		switch {
		case c.End == nil:
			p.add(ident(CycleClose, *empty), c.Age)
		case *c.End != *empty:
			ch := ident(CycleMoveEnd, *empty)
			ch.OldEnd = c.End
			p.add(ch, c.Age)
		}
		return empty.AddDays(1), true, nil
	case !had && c.StartedBy == dbq.CycleStartKindAuto:
		ch := ident(CycleRemove, c.Start)
		ch.OldEnd = c.End
		p.add(ch, c.Age)
		return c.Start, true, nil
	case c.End == nil:
		// Still holds birds: it stays open. Nothing else to plan.
		return timex.Day{}, false, nil
	case had:
		if next != nil {
			return timex.Day{}, false, &ReopenBlockedError{FarmName: p.farmName, SeriesName: c.SeriesName, NextStart: next.Start}
		}
		ch := ident(CycleReopen, *c.End)
		ch.OldEnd = c.End
		p.add(ch, c.Age)
		return timex.Day{}, false, nil
	default:
		// Never held birds, not auto (a manual start, ended): its end stands.
		return c.End.AddDays(1), true, nil
	}
}

// openScan is §6.4 step 5: from scanFrom, open an auto cycle on the first
// inflow day with birds, close it on the first empty day, and repeat up to
// maxOpens times. The scan stops before the next cycle that starts on or
// after scanFrom and before any open cycle other than C (ci, −1 for none).
func (p *cyclePlan) openScan(cs []CycleRow, ci int, scanFrom timex.Day) error {
	var limit *timex.Day
	for i, c := range cs {
		if i == ci || (c.End != nil && c.Start.Before(scanFrom)) {
			continue
		}
		l := c.Start.AddDays(-1)
		if limit == nil || l.Before(*limit) {
			limit = &l
		}
	}

	open := -1 // index in p.out of the cycle this scan opened and has not closed
	var openAge calc.SeriesAge
	opens := 0
	for _, d := range p.days {
		if d.Date.Before(scanFrom) {
			continue
		}
		if limit != nil && d.Date.After(*limit) {
			break
		}
		if open < 0 {
			if d.Inflow == nil || d.Alive <= 0 {
				continue
			}
			if opens == maxOpens {
				break
			}
			opens++
			in := d.Inflow
			open = p.add(CycleChange{
				Kind: CycleOpen, NewIndex: len(p.out), SeriesID: in.SeriesID, SeriesName: in.SeriesName, Date: d.Date,
			}, in.Age)
			openAge = in.Age
			continue
		}
		if d.Alive == 0 {
			o := p.out[open]
			p.add(CycleChange{
				Kind: CycleClose, NewIndex: open, SeriesID: o.SeriesID, SeriesName: o.SeriesName, Date: d.Date,
			}, openAge)
			open = -1
		}
	}
	if open >= 0 && limit != nil {
		return ErrCycleOverlap
	}
	return nil
}
