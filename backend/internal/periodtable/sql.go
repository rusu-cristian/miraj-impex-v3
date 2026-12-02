package periodtable

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Scopes ReadDays can sum over (a whitelist). ReadDays keeps the M2 API: it
// is a rollup (scope.go) over the leaf-first day query (leafsql.go), which
// also serves the compartment, section and series scopes of M6.
const (
	ScopeFarm = "farm" // one row per day for the whole farm (all its units)
	ScopeHall = "hall" // one row per egg unit and day: a hall, or a section without parent and children
)

// DaysQuery asks for the day sums of a farm.
type DaysQuery struct {
	FarmID   uuid.UUID
	Scope    string    // ScopeFarm | ScopeHall
	From, To timex.Day // the days to return, both included
	// WithChips asks for Days.Chips, the record types of the period (D45).
	// Off by default: only Build shows chips, so only it pays for their CTE.
	WithChips bool
	// PeriodFrom and PeriodTo bound the record types of Days.Chips (D45: the
	// whole period, not only the returned days). Zero = From and To. Unused
	// without WithChips.
	PeriodFrom, PeriodTo timex.Day
}

// Days is the result of ReadDays.
type Days struct {
	FarmType string   // growth | laying
	Chips    []string // with WithChips, the record types with a live record in the period, in §7.4 order; else []
	Rows     []ScopeDay
}

// ScopeDay is one scope's sums for one day (Rollup). The guide fields of
// DayFigures are left nil: the caller fills them from the cycle's guide.
type ScopeDay struct {
	ScopeID uuid.UUID // the farm, the section (hall, compartment, section), the series; the egg unit for ScopeHall
	Code    string    // "" for the farm and the series, else the section's code
	calc.DayFigures
	// MortalityRows counts the section × sex with a live mortality row that
	// day (a 0 row counts: "entered 0"). EggRows counts the egg units with a
	// filled total. FeedRows counts the live allocations.
	MortalityRows, EggRows, FeedRows int
	// Weighings (§5.10): WeightGrams is Σ avg weight × birds at the end of the
	// weighing day and WeighedBirds Σ those birds, over the day's weighings
	// (Weighings of them), so a row's mean is bird-weighted (A8).
	WeightGrams  calc.PerSex[decimal.Decimal]
	WeighedBirds calc.PerSex[int]
	Weighings    calc.PerSex[int]
	// Legacy mortality of a cycle without a flock count (D52, D54): deaths
	// and rows that are not emptying, and the emptying rows (never deaths).
	LegacyDeaths calc.PerSex[int]
	LegacyRows   calc.PerSex[int]
	EmptyingRows calc.PerSex[int]

	// The M6 figures (plan M6-D2, D3).
	Sexing calc.PerSex[int] // Σ qty of sexing_error, signed (§5.4)
	Placed calc.PerSex[int] // Σ qty of placement
	// TransferIn and TransferOut (both ≥ 0) are the moves across the scope's
	// edge: internal moves net to 0 (§5.4). Transfer column = In − Out.
	TransferIn, TransferOut calc.PerSex[int]
	// HensStart is Σ ♀ at the start of the day over the scope's egg units,
	// whether or not they have eggs that day (Producție "găini").
	HensStart int
	// RegisterBirds is Σ the birds the fed rows' kg was rationed for (§5.7
	// M3 T7): the day's g "din registru" = 1000 × FeedKg ÷ RegisterBirds.
	RegisterBirds calc.PerSex[decimal.Decimal]
	// Weighing CV, uniformity and sample (§5.10), each Σ value × birds at
	// the end of the day over its own birds (the rows that have one).
	WeighCV, WeighUnif            calc.PerSex[decimal.Decimal]
	WeighCVBirds, WeighUnifBirds  calc.PerSex[int]
	WeighSample, WeighSampleBirds calc.PerSex[int]
	// Base and CumDeaths are §5.5 at the end of the day, from the window's
	// origin (the cycle's start): the birds that entered the scope from
	// outside it (placement + TransferIn) and its mortality + culls.
	Base, CumDeaths calc.PerSex[int]
	// EmptySince is the scope's empty_since at the end of the day (§5.3: the
	// last day its count went from > 0 to 0, while it stays 0); nil while it
	// has birds or when it never had any.
	EmptySince *timex.Day
}

// ErrScope is returned for a scope outside the whitelist.
var ErrScope = errors.New("periodtable: unknown scope")

// ReadDays runs the day query: one statement, one row per scope and day of
// [From, To], every day present (zeros when nothing happened), and the
// period's chips when q.WithChips. ScopeHall rows come by unit code, then
// date. An unknown farm gives no rows.
func ReadDays(ctx context.Context, db dbq.DBTX, q DaysQuery) (Days, error) {
	if q.Scope != ScopeFarm && q.Scope != ScopeHall {
		return Days{}, fmt.Errorf("%w: %q", ErrScope, q.Scope)
	}
	if q.From.After(q.To) {
		return Days{}, fmt.Errorf("periodtable: days %s–%s start after they end", q.From, q.To)
	}
	w := FarmWindow{FarmID: q.FarmID, From: q.From, To: q.To}
	if q.WithChips {
		w.ChipFrom, w.ChipTo = q.PeriodFrom, q.PeriodTo
	}
	ld, err := ReadLeafDays(ctx, db, LeafQuery{Windows: []FarmWindow{w}, WithChips: q.WithChips})
	if err != nil {
		return Days{}, err
	}
	out := Days{Chips: ld.Chips, Rows: []ScopeDay{}}
	if len(ld.Farms) == 0 {
		return out, nil
	}
	out.FarmType = ld.Farms[0].FarmType
	if q.Scope == ScopeFarm {
		out.Rows = Rollup(ld, LeafScope{Kind: KindFarm, ID: q.FarmID})
		return out, nil
	}
	seen := map[uuid.UUID]bool{}
	for _, u := range ld.Units {
		if seen[u.UnitID] {
			continue
		}
		seen[u.UnitID] = true
		if s, ok := ld.UnitScope(u.UnitID); ok {
			out.Rows = append(out.Rows, Rollup(ld, s)...)
		}
	}
	return out, nil
}

// registerStartSQL is the first day with a register record (legacy mortality
// or eggs) of a farm in [$2, $3]: where a cycle without a flock count starts
// its table (M2 Q7: Seria 2025's register starts 04.04.2025, SAPT 23).
const registerStartSQL = `-- name: PeriodTableRegisterStart
select least(
  (select min(lm.date) from legacy_mortality lm join entry n on n.id = lm.entry_id and n.deleted_at is null
   where lm.farm_id = $1 and lm.date between $2::date and $3::date),
  (select min(ep.date) from egg_production ep join entry n on n.id = ep.entry_id and n.deleted_at is null
   where ep.farm_id = $1 and ep.deleted_at is null and ep.date between $2::date and $3::date))`

// registerStart returns the first register day of the farm in [from, to],
// or nil when it has none.
func registerStart(ctx context.Context, db dbq.DBTX, farmID uuid.UUID, from, to timex.Day) (*timex.Day, error) {
	var d *timex.Day
	if err := db.QueryRow(ctx, registerStartSQL, farmID, from, to).Scan(&d); err != nil {
		return nil, fmt.Errorf("periodtable: register start: %w", err)
	}
	return d, nil
}
