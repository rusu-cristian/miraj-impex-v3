package farms

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// statements is a pgx QueryTracer that records every statement a pool runs,
// by its "-- name: X" header ("?" without one), like periodtable's; a day
// query that carries the chips CTE is "PeriodTableDays+chips".
type statements struct {
	mu    sync.Mutex
	names []string
}

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	name := "?"
	if rest, ok := strings.CutPrefix(d.SQL, "-- name: "); ok {
		name = strings.Fields(rest)[0]
	}
	if strings.Contains(d.SQL, "c(ord, chip, typ)") {
		name += "+chips"
	}
	s.mu.Lock()
	s.names = append(s.names, name)
	s.mu.Unlock()
	return ctx
}

func (s *statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (s *statements) take() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.names
	s.names = nil
	return out
}

// tracedPool is a second il_app pool on f's database whose statements are recorded.
func tracedPool(t *testing.T, f *fixture) (*pgxpool.Pool, *statements) {
	t.Helper()
	var st statements
	pc, err := db.PoolConfig(testdb.DSN(f.d.Name), 1, &testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	prepare := pc.AfterConnect
	pc.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		if _, err := conn.Exec(ctx, "set role "+testdb.RoleApp); err != nil {
			return err
		}
		return prepare(ctx, conn)
	}
	pc.ConnConfig.Tracer = &st
	pool, err := pgxpool.NewWithConfig(context.Background(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(context.Background()); err != nil { // connect before counting
		t.Fatal(err)
	}
	st.take()
	return pool, &st
}

// TestBuildSummaryStatements: the summary reads each figure once (ARC-3):
// one guide read for the weighings and the readout series, one farm day
// query whose last row is the stats' day, one hall day query, one removals
// read for the deaths and the sales, no chips CTE (Build's only), and one
// Jurnal read for the latest records (M6 Q10).
func TestBuildSummaryStatements(t *testing.T) {
	f := newFixture(t)
	f.summaryData()
	pool, st := tracedPool(t, f)
	run := func(t *testing.T, in Input, want ...string) {
		t.Helper()
		if _, err := BuildSummary(t.Context(), pool, in); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q,\nwant %q", got, want)
		}
	}
	reads := []string{
		"CalcSettings", "CalcGuideWeeks", "PeriodTableDays", "PeriodTableDays",
		"CalcFarmBase", "CalcFarmRemovals", "CalcLatestWeighings",
		"CalcSectionFeedDay", "CalcSectionRemovals", "CalcEmptySince",
	}
	head := []string{"FarmsGetFarm", "CalcFarmCycles"}
	// The open cycle up to today adds the stock and days left (M3 D10).
	stock := []string{"CalcStockEnd", "CalcFeedDayComplete", "CalcConsumption"}
	// The owner's alert set of an open cycle today (M8): its own reads.
	alerts := []string{
		"AlertsUnpriced", "CalcFarmCycles", "AlertsSectionWindow", "CalcGuideWeeks", "PeriodTableDays",
		"CalcStockEnd", "CalcFeedDayComplete", "CalcConsumption",
	}
	latest := []string{"JournalPage"}
	// One EntryBirdRows per transfer among the latest rows (T13, M9-D2): the
	// Jurnal row's actions ask whether the routes serve the entry.
	servable := func(n int) []string { return slices.Repeat([]string{"EntryBirdRows"}, n) }
	t.Run("laying, whole cycle", func(t *testing.T) {
		run(t, f.input(owner(), f.hirbovat, nil), slices.Concat(head, reads, stock, alerts, latest, servable(5))...)
	})
	t.Run("laying, weeks:4", func(t *testing.T) {
		in := f.input(owner(), f.hirbovat, nil)
		in.Period = calc.Period{Kind: calc.PeriodWeeks, Weeks: 4}
		run(t, in, slices.Concat(head, reads, stock, alerts, latest, servable(5))...)
	})
	t.Run("laying, interval ending yesterday", func(t *testing.T) {
		in := f.input(owner(), f.hirbovat, nil)
		in.Period = calc.Period{Kind: calc.PeriodInterval, From: day(2026, time.November, 1), To: day(2026, time.November, 17)}
		run(t, in, slices.Concat(head, reads, latest, servable(5))...)
	})
	t.Run("growth", func(t *testing.T) {
		run(t, f.input(owner(), f.telita, nil), slices.Concat(head, reads, latest, servable(3))...)
	})
	t.Run("past cycle without a flock count", func(t *testing.T) {
		// Its first register day moves the period's start (M2 Q7); no guide.
		withoutGuide := slices.DeleteFunc(slices.Clone(reads), func(n string) bool { return n == "CalcGuideWeeks" })
		run(t, f.input(owner(), f.hirbovat, &f.cycleH25), slices.Concat(head, []string{"PeriodTableRegisterStart"}, withoutGuide, latest)...)
	})
	t.Run("empty period", func(t *testing.T) {
		in := f.input(owner(), f.hirbovat, nil)
		in.Period = calc.Period{Kind: calc.PeriodInterval, From: day(2025, time.January, 1), To: day(2025, time.January, 31)}
		run(t, in, head...)
	})
}

// TestBuildSectionSummaryStatements: the section summary reads the section
// once, the farm summary's head, one leaf day query rolled up to the scope,
// the scope readers (base, removals, latest weighings), empty_since and the
// Jurnal's latest rows; no tile, stock or chips read (plan M6-D6, D10).
func TestBuildSectionSummaryStatements(t *testing.T) {
	f := newFixture(t)
	f.summaryData()
	pool, st := tracedPool(t, f)
	run := func(t *testing.T, in SectionInput, want ...string) {
		t.Helper()
		if _, err := BuildSectionSummary(t.Context(), pool, in); err != nil {
			t.Fatal(err)
		}
		if got := st.take(); !slices.Equal(got, want) {
			t.Errorf("statements %q,\nwant %q", got, want)
		}
	}
	head := []string{"SectionsGet", "FarmsGetFarm", "CalcFarmCycles"}
	reads := []string{
		"CalcSettings", "CalcGuideWeeks", "PeriodTableDays",
		"SectionsScopeBase", "SectionsScopeRemovals", "SectionsScopeLatestWeighings", "CalcEmptySince",
	}
	// The farm's alert set without the unpriced read (a section shows none, Q6).
	alerts := []string{
		"CalcFarmCycles", "AlertsSectionWindow", "CalcGuideWeeks", "PeriodTableDays",
		"CalcStockEnd", "CalcFeedDayComplete", "CalcConsumption",
	}
	latest := []string{"JournalPage"}
	servable := func(n int) []string { return slices.Repeat([]string{"EntryBirdRows"}, n) } // T13
	t.Run("hall", func(t *testing.T) {
		run(t, f.sectionInput(owner(), "H5", nil), slices.Concat(head, reads, []string{"SectionsCompartments"}, alerts, latest, servable(4))...)
	})
	t.Run("compartment", func(t *testing.T) {
		run(t, f.sectionInput(owner(), "H5.1", nil), slices.Concat(head, reads, alerts, latest, servable(3))...)
	})
	t.Run("unknown section", func(t *testing.T) {
		in := f.sectionInput(owner(), "H5", nil)
		in.SectionID = f.cycT
		if _, err := BuildSectionSummary(t.Context(), pool, in); err == nil {
			t.Fatal("no error")
		}
		if got := st.take(); !slices.Equal(got, []string{"SectionsGet"}) {
			t.Errorf("statements %q, want SectionsGet only", got)
		}
	})
}
