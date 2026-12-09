package reports

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// TestCostOpeningBalance (M7-D11): the cost divisor of a cycle that carried 100 ♀ in is the opening balance too.
// Hand-built farm R: a manual cycle from 10.01.2026 with 100 ♀ placed on 05.01 (before it) and 5 deaths after it.
// ReportsCostInputs (the batch buildCost divides by) gives 100 ♀ and equals calc.FarmBase over the cycle.
func TestCostOpeningBalance(t *testing.T) {
	d := testdb.New(t)
	ctx := t.Context()
	day := func(m time.Month, dd int) timex.Day { return timex.MustDay(2026, m, dd) }
	id := func(sql string, args ...any) uuid.UUID {
		t.Helper()
		var out uuid.UUID
		if err := d.App.QueryRow(ctx, sql+" returning id", args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := d.App.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	series := id(`insert into series (name, name_key, year, placement_date) values ('Seria R', 'seria r', 2026, $1)`, day(time.January, 5))
	farm := id(`insert into farm (name, name_key, type) values ('Ferma R', 'ferma r', 'laying')`)
	section := id(`insert into section (farm_id, code, parent_id, sort_order) values ($1, 'R1', null, 1)`, farm)
	placement := id(`insert into entry (kind, farm_id, date, series_id, source) values ('placement', $1, $2, $3, 'manual')`,
		farm, day(time.January, 5), series)
	exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'placement', 100)`,
		placement, farm, section, day(time.January, 5))
	exec(`insert into cycle (series_id, farm_id, start_date, started_by, start_reason)
		values ($1, $2, $3, 'manual', 'Ross 308 creștere')`, series, farm, day(time.January, 10))
	for _, x := range []struct {
		on  timex.Day
		qty int
	}{{day(time.January, 11), -2}, {day(time.January, 12), -3}} {
		e := id(`insert into entry (kind, farm_id, date, source) values ('daily', $1, $2, 'manual')`, farm, x.on)
		exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, 'F', 'mortality', $5)`,
			e, farm, section, x.on, x.qty)
	}

	from, to := day(time.January, 10), day(time.January, 12)
	rows, err := dbq.New(d.App).ReportsCostInputs(ctx, dbq.ReportsCostInputsParams{
		FarmIds:     []uuid.UUID{farm},
		CycleStarts: []timex.Day{from},
		BaseTos:     []timex.Day{to},
		HasEggFrom:  []bool{false},
		EggFroms:    []timex.Day{from},
		EggTos:      []timex.Day{to},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].BaseF != 100 || rows[0].BaseM != 0 {
		t.Fatalf("cost inputs = %+v, want one row with the divisor ♀ 100 ♂ 0", rows)
	}
	base, err := calc.FarmBase(ctx, d.App, farm, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if int(rows[0].BaseF) != base.F || int(rows[0].BaseM) != base.M {
		t.Errorf("cost divisor %d·%d != calc.FarmBase %+v", rows[0].BaseF, rows[0].BaseM, base)
	}
}
