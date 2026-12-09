package ledger

import (
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The planner tests use no database. The seed's facts (plan Assumptions): Seria
// 2026 is placed 07.10.2025 at age 0, so 22.02.2026 → SAPT 20, 25.02.2026 → 21,
// 28.02.2026 → 21, 01.03.2026 → 21 and 18.11.2026 → 59. Seria 2027 is placed
// 07.10.2026, so 18.11.2026 → SAPT 7.
var (
	planFarm     = uuid.MustParse("11111111-1111-4111-8111-000000000001")
	planFarmName = "Hîrbovăț"
	planSeries26 = uuid.MustParse("22222222-2222-4222-8222-000000000026")
	planSeries27 = uuid.MustParse("22222222-2222-4222-8222-000000000027")
	cycA         = uuid.MustParse("33333333-3333-4333-8333-00000000000a")
	cycB         = uuid.MustParse("33333333-3333-4333-8333-00000000000b")
	planToday    = timex.MustDay(2026, time.November, 18)

	seria26Age = calc.SeriesAge{PlacementDate: timex.MustDay(2025, time.October, 7)}
	seria27Age = calc.SeriesAge{PlacementDate: timex.MustDay(2026, time.October, 7)}
	in26       = &Inflow{SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age}
	in27       = &Inflow{SeriesID: planSeries27, SeriesName: "Seria 2027", Age: seria27Age}
)

// pd is a day of 2026; pd25 a day of 2025.
func pd(m time.Month, d int) timex.Day   { return timex.MustDay(2026, m, d) }
func pd25(m time.Month, d int) timex.Day { return timex.MustDay(2025, m, d) }

func endOf(d timex.Day) *timex.Day { return &d }

func endedWith(k dbq.CycleEndKind) *dbq.CycleEndKind { return &k }

func ev(d timex.Day, alive int, in *Inflow) FarmDayTotal {
	return FarmDayTotal{Date: d, Alive: alive, Inflow: in}
}

// autoSeria26 is an auto Seria 2026 cycle of the test farm starting on start.
func autoSeria26(id uuid.UUID, start timex.Day, end *timex.Day, endedBy *dbq.CycleEndKind) CycleRow {
	return CycleRow{
		ID: id, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
		Start: start, End: end, StartedBy: dbq.CycleStartKindAuto, EndedBy: endedBy,
	}
}

// change is an expected change of the test farm: NewIndex −1 unless set.
func change(kind CycleChangeKind, id uuid.UUID, series uuid.UUID, seriesName string, date timex.Day, sapt int) CycleChange {
	return CycleChange{
		Kind: kind, FarmID: planFarm, FarmName: planFarmName, CycleID: id, NewIndex: -1,
		SeriesID: series, SeriesName: seriesName, Date: date, SAPT: sapt,
	}
}

func TestPlanCycles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cycles  []CycleRow
		opening int
		days    []FarmDayTotal
		from    timex.Day
		want    []CycleChange
		wantErr error
	}{
		{
			name:   "transfer out empties an open auto cycle: close on that day",
			cycles: []CycleRow{autoSeria26(cycA, pd(2, 22), nil, nil)},
			days:   []FarmDayTotal{ev(pd(2, 22), 100, in26), ev(pd(2, 25), 0, nil)},
			from:   pd(2, 22),
			want:   []CycleChange{change(CycleClose, cycA, planSeries26, "Seria 2026", pd(2, 25), 21)},
		},
		{
			name: "empty day moved later by a correction: move_end",
			cycles: []CycleRow{
				autoSeria26(cycA, pd(2, 22), endOf(pd(2, 25)), endedWith(dbq.CycleEndKindEmptied)),
			},
			days: []FarmDayTotal{
				ev(pd(2, 22), 100, in26), ev(pd(2, 25), 5, nil), ev(pd(2, 27), 0, nil),
			},
			from: pd(2, 22),
			want: func() []CycleChange {
				ch := change(CycleMoveEnd, cycA, planSeries26, "Seria 2026", pd(2, 27), 21)
				ch.OldEnd = endOf(pd(2, 25))
				return []CycleChange{ch}
			}(),
		},
		{
			name: "farm no longer reaches 0 and no later cycle: reopen on the old end",
			cycles: []CycleRow{
				autoSeria26(cycA, pd(2, 22), endOf(pd(2, 25)), endedWith(dbq.CycleEndKindEmptied)),
			},
			days: []FarmDayTotal{ev(pd(2, 22), 100, in26), ev(pd(2, 25), 5, nil)},
			from: pd(2, 22),
			want: func() []CycleChange {
				ch := change(CycleReopen, cycA, planSeries26, "Seria 2026", pd(2, 25), 21)
				ch.OldEnd = endOf(pd(2, 25))
				return []CycleChange{ch}
			}(),
		},
		{
			name: "migration-ended cycle never changes",
			cycles: []CycleRow{{
				ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2025", Age: seria26Age,
				Start: pd25(10, 7), End: endOf(pd(1, 28)),
				StartedBy: dbq.CycleStartKindMigration, EndedBy: endedWith(dbq.CycleEndKindMigration),
			}},
			days: []FarmDayTotal{ev(pd(2, 2), 0, nil), ev(pd(2, 5), 7, nil)},
			from: pd(2, 1),
		},
		{
			name: "manual-ended cycle never changes",
			cycles: []CycleRow{{
				ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
				Start: pd(2, 1), End: endOf(pd(2, 10)), StartedBy: dbq.CycleStartKindAuto,
				EndedBy: endedWith(dbq.CycleEndKindManual),
			}},
			days: []FarmDayTotal{ev(pd(2, 5), 0, nil)},
			from: pd(2, 1),
		},
		{
			name: "closed-series cycle never changes",
			cycles: []CycleRow{{
				ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
				Start: pd(2, 1), End: endOf(pd(2, 10)), SeriesClosed: true,
				StartedBy: dbq.CycleStartKindAuto, EndedBy: endedWith(dbq.CycleEndKindEmptied),
			}},
			days: []FarmDayTotal{ev(pd(2, 5), 0, nil)},
			from: pd(2, 1),
		},
		{
			name: "an open manual cycle that empties: close (Q2 a)",
			cycles: []CycleRow{{
				ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
				Start: pd(2, 22), StartedBy: dbq.CycleStartKindManual,
			}},
			days: []FarmDayTotal{ev(pd(2, 22), 100, in26), ev(pd(2, 25), 0, nil)},
			from: pd(2, 22),
			want: []CycleChange{change(CycleClose, cycA, planSeries26, "Seria 2026", pd(2, 25), 21)},
		},
		{
			name:   "an auto cycle that never held birds: remove on its start",
			cycles: []CycleRow{autoSeria26(cycA, pd(2, 22), nil, nil)},
			from:   pd(2, 22),
			want:   []CycleChange{change(CycleRemove, cycA, planSeries26, "Seria 2026", pd(2, 22), 20)},
		},
		{
			name: "no open cycle and an inflow with birds: open with its series, then close on a later zero day",
			days: []FarmDayTotal{ev(pd(2, 22), 50, in26), ev(pd(2, 28), 0, nil)},
			from: pd(2, 1),
			want: []CycleChange{
				{Kind: CycleOpen, FarmID: planFarm, FarmName: planFarmName, NewIndex: 0,
					SeriesID: planSeries26, SeriesName: "Seria 2026", Date: pd(2, 22), SAPT: 20},
				{Kind: CycleClose, FarmID: planFarm, FarmName: planFarmName, NewIndex: 0,
					SeriesID: planSeries26, SeriesName: "Seria 2026", Date: pd(2, 28), SAPT: 21},
			},
		},
		{
			name: "a day after the last end with an inflow: open an auto cycle there",
			cycles: []CycleRow{
				autoSeria26(cycA, pd(2, 22), endOf(pd(2, 25)), endedWith(dbq.CycleEndKindEmptied)),
			},
			days: []FarmDayTotal{
				ev(pd(2, 22), 100, in26), ev(pd(2, 25), 0, nil), ev(pd(3, 1), 50, in26),
			},
			from: pd(2, 22),
			want: []CycleChange{
				{Kind: CycleOpen, FarmID: planFarm, FarmName: planFarmName, NewIndex: 0,
					SeriesID: planSeries26, SeriesName: "Seria 2026", Date: pd(3, 1), SAPT: 21},
			},
		},
		{
			name:   "an inflow on a farm with an open cycle does nothing",
			cycles: []CycleRow{autoSeria26(cycA, pd(2, 22), nil, nil)},
			days:   []FarmDayTotal{ev(pd(2, 22), 100, in26), ev(pd(2, 23), 150, in27)},
			from:   pd(2, 22),
		},
		{
			name: "carried birds count as had for a manual cycle: reopen",
			cycles: []CycleRow{{
				ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
				Start: pd(2, 22), End: endOf(pd(2, 25)), StartedBy: dbq.CycleStartKindManual,
				EndedBy: endedWith(dbq.CycleEndKindEmptied),
			}},
			opening: 100,
			days:    []FarmDayTotal{ev(pd(2, 23), 100, nil)},
			from:    pd(2, 22),
			want: func() []CycleChange {
				ch := change(CycleReopen, cycA, planSeries26, "Seria 2026", pd(2, 25), 21)
				ch.OldEnd = endOf(pd(2, 25))
				return []CycleChange{ch}
			}(),
		},
		{
			name:    "carried birds and an open manual cycle with no events: stays open",
			cycles:  []CycleRow{{ID: cycA, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age, Start: pd(2, 22), StartedBy: dbq.CycleStartKindManual}},
			opening: 100,
			from:    pd(2, 22),
		},
		{
			name: "an inflow without a series (a migrated placement) opens nothing",
			days: []FarmDayTotal{ev(pd(2, 22), 50, nil)},
			from: pd(2, 1),
		},
		{
			name: "a new cycle that would run into a later cycle: ErrCycleOverlap",
			cycles: []CycleRow{{
				ID: cycB, SeriesID: planSeries26, SeriesName: "Seria 2026", Age: seria26Age,
				Start: pd(3, 1), StartedBy: dbq.CycleStartKindManual,
			}},
			days:    []FarmDayTotal{ev(pd(2, 22), 50, in26), ev(pd(3, 1), 40, nil)},
			from:    pd(2, 1),
			wantErr: ErrCycleOverlap,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanCycles(planFarm, planFarmName, tc.cycles, tc.opening, tc.days, tc.from, planToday)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if diff := cmp.Diff(tc.want, got, cmp.AllowUnexported(timex.Day{})); diff != "" {
				t.Errorf("changes (-want +got):\n%s", diff)
			}
			checkTimeOrder(t, got)
		})
	}
}

// checkTimeOrder asserts the changes come back in time order (§6.4 step 6).
func checkTimeOrder(t *testing.T, got []CycleChange) {
	t.Helper()
	for i := 1; i < len(got); i++ {
		if got[i].Date.Before(got[i-1].Date) {
			t.Errorf("change %d (%s) comes before change %d (%s)", i, got[i].Date, i-1, got[i-1].Date)
		}
	}
}

func TestPlanCyclesReopenBlocked(t *testing.T) {
	cycles := []CycleRow{
		autoSeria26(cycA, pd(2, 22), endOf(pd(2, 25)), endedWith(dbq.CycleEndKindEmptied)),
		{ID: cycB, SeriesID: planSeries27, SeriesName: "Seria 2027", Age: seria27Age,
			Start: pd(3, 1), StartedBy: dbq.CycleStartKindManual},
	}
	days := []FarmDayTotal{ev(pd(2, 22), 100, in26), ev(pd(2, 25), 5, nil)}

	got, err := PlanCycles(planFarm, planFarmName, cycles, 0, days, pd(2, 22), planToday)
	var blocked *ReopenBlockedError
	if !errors.As(err, &blocked) {
		t.Fatalf("err = %v, want a *ReopenBlockedError", err)
	}
	want := &ReopenBlockedError{FarmName: planFarmName, SeriesName: "Seria 2026", NextStart: pd(3, 1)}
	if diff := cmp.Diff(want, blocked, cmp.AllowUnexported(timex.Day{})); diff != "" {
		t.Errorf("error (-want +got):\n%s", diff)
	}
	if got != nil {
		t.Errorf("changes = %v, want none when the write is refused", got)
	}
}

func TestPlanCyclesOpensAtMostTen(t *testing.T) {
	// Eleven inflow days, each followed by an empty day: only ten cycles open.
	base := pd(3, 1)
	var days []FarmDayTotal
	for i := range 11 {
		days = append(days, ev(base.AddDays(2*i), 10, in26), ev(base.AddDays(2*i+1), 0, nil))
	}
	got, err := PlanCycles(planFarm, planFarmName, nil, 0, days, pd(2, 1), planToday)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 2*maxOpens {
		t.Fatalf("changes = %d, want %d (ten opens and their closes)", len(got), 2*maxOpens)
	}
	// Each cycle is two changes: its open at an even index, its close after it.
	last := got[len(got)-1]
	if last.Kind != CycleClose || last.NewIndex != 2*(maxOpens-1) || last.Date != base.AddDays(19) {
		t.Errorf("last change = %+v, want the close of the tenth cycle on %s", last, base.AddDays(19))
	}
	checkTimeOrder(t, got)
}
