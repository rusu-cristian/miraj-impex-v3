package ledger_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// cycleRowsText is every cycle row of the farm as Postgres prints it, in id order: byte-equal before and after
// a no-op means no cycle row was written.
func cycleRowsText(t *testing.T, d *testdb.DB, farm uuid.UUID) []string {
	t.Helper()
	rows, err := d.App.Query(t.Context(), `select c::text from cycle c where c.farm_id = $1 order by c.id`, farm)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestReconcileCyclesSeededNoOp (M7-D2 rule 7, verify item 2): on the seed,
// ReconcileCycles for Hîrbovăț and Telița from every cycle start and from
// 18.11.2026 plans no change and writes no cycle row.
func TestReconcileCyclesSeededNoOp(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx := t.Context()
	for _, key := range []string{"hirbovat", "telita"} {
		var farm uuid.UUID
		if err := d.App.QueryRow(ctx, `select id from farm where name_key = $1`, key).Scan(&farm); err != nil {
			t.Fatal(err)
		}
		rows, err := d.App.Query(ctx, `select start_date from cycle where farm_id = $1 order by start_date`, farm)
		if err != nil {
			t.Fatal(err)
		}
		var froms []timex.Day
		for rows.Next() {
			var day timex.Day
			if err := rows.Scan(&day); err != nil {
				t.Fatal(err)
			}
			froms = append(froms, day)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if len(froms) == 0 {
			t.Fatalf("%s has no cycle in the seed", key)
		}
		froms = append(froms, nov(18))

		before := cycleRowsText(t, d, farm)
		for _, from := range froms {
			tx, err := d.App.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			changes, err := ledger.ReconcileCycles(ctx, tx, farm, from, testdb.Today)
			if err != nil {
				_ = tx.Rollback(ctx)
				t.Fatalf("%s from %s: %v", key, from, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if len(changes) != 0 {
				t.Errorf("%s from %s: planned %+v on the seed, want no change", key, from, changes)
			}
		}
		after := cycleRowsText(t, d, farm)
		if len(before) != len(after) {
			t.Fatalf("%s: %d cycle rows before, %d after", key, len(before), len(after))
		}
		for i := range before {
			if before[i] != after[i] {
				t.Errorf("%s: cycle row changed:\nbefore %s\nafter  %s", key, before[i], after[i])
			}
		}
	}
}
