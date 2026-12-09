package periodtable

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ScopeKind is what a LeafScope covers (plan M6-D3).
type ScopeKind string

const (
	// KindFarm is every leaf and egg unit of one farm. Transfers count at
	// its edge by the query's farm set (TransferInXSet): read the farm alone.
	KindFarm ScopeKind = "farm"
	// KindHall is a hall: its compartments and the hall's egg unit.
	KindHall ScopeKind = "hall"
	// KindCompartment is one compartment; its eggs are its hall's (Q5).
	KindCompartment ScopeKind = "compartment"
	// KindSection is a section without parent and children: one leaf that is
	// its own egg unit.
	KindSection ScopeKind = "section"
	// KindSeries is every leaf and unit of the query (the farms of a series,
	// each inside its own window).
	KindSeries ScopeKind = "series"
)

// LeafScope is a set of leaf sections plus its egg units, for Rollup.
type LeafScope struct {
	Kind ScopeKind
	// ID is the farm (KindFarm), the section (hall, compartment, section) or
	// the series (KindSeries); it becomes ScopeDay.ScopeID.
	ID   uuid.UUID
	Code string // ScopeDay.Code: "" for the farm and the series, else the section's code
	// EmptiedBefore is the scope's empty_since at the end of the day before
	// its first row (calc.EmptySince), nil when it had birds then or never
	// had any. Rollup carries it while the scope stays empty.
	EmptiedBefore *timex.Day
}

// leafIn reports whether r is one of s's leaves.
func (s LeafScope) leafIn(r LeafRow) bool {
	switch s.Kind {
	case KindFarm:
		return r.FarmID == s.ID
	case KindHall, KindSection:
		return r.UnitID == s.ID
	case KindCompartment:
		return r.SectionID == s.ID
	case KindSeries:
		return true
	}
	return false
}

// transfers are a leaf row's moves in and out across s's edge (§5.4 "on the
// farm scope internal moves net to 0", §5.5 "entered from outside"): the
// query's farm set for the farm and the series, the leaf's egg unit for a
// hall or section, any peer for a compartment.
func (s LeafScope) transfers(r LeafRow) (in, out calc.PerSex[int]) {
	switch s.Kind {
	case KindFarm, KindSeries:
		return r.TransferInXSet, r.TransferOutXSet
	case KindHall, KindSection:
		return r.TransferInXHall, r.TransferOutXHall
	default:
		return r.TransferIn, r.TransferOut
	}
}

// Rollup adds d's rows up to scope s: one ScopeDay per day of the scope's
// window, every day present, in date order. The window is the farm's (the
// farm of the scope's leaves) or, for a series, from the earliest From to the
// latest To of the query's non-empty windows. A hall, compartment or section
// without a leaf in d gives no days.
//
// Bird, feed, weighing and legacy figures add up the scope's leaf rows; the
// egg figures, hens and hen-days add up its egg units (a compartment takes
// its hall's, Q5). Base and CumDeaths start from the scope's seed rows (the
// cycle before the window) and run through the days; EmptySince starts from
// s.EmptiedBefore.
func Rollup(d LeafDays, s LeafScope) []ScopeDay {
	from, to, ok := s.window(d)
	if !ok {
		return []ScopeDay{}
	}
	n := to.DaysSince(from) + 1
	out := make([]ScopeDay, n)
	for i := range out {
		out[i] = ScopeDay{ScopeID: s.ID, Code: s.Code}
		out[i].Date = from.AddDays(i)
	}
	index := func(day timex.Day) (int, bool) {
		i := day.DaysSince(from)
		return i, i >= 0 && i < n
	}

	var base, deaths calc.PerSex[int]
	for _, r := range d.Seeds {
		if s.leafIn(r) {
			in, _ := s.transfers(r)
			base = addPS(base, r.Opening)
			base = addPS(base, addPS(r.Placed, in))
			deaths = addPS(deaths, addPS(r.Mortality, r.Culls))
		}
	}

	units := map[uuid.UUID]bool{}
	for _, r := range d.Leaves {
		if !s.leafIn(r) {
			continue
		}
		units[r.UnitID] = true
		i, ok := index(r.Date)
		if !ok {
			continue
		}
		out[i].addLeaf(r, s)
	}
	for _, u := range d.Units {
		if !units[u.UnitID] {
			continue
		}
		if i, ok := index(u.Date); ok {
			out[i].addUnit(u)
		}
	}

	emptied := s.EmptiedBefore
	for i := range out {
		r := &out[i]
		base = addPS(base, addPS(r.Placed, r.TransferIn))
		deaths = addPS(deaths, addPS(r.Mortality, r.Culls))
		r.Base, r.CumDeaths = base, deaths
		switch {
		case r.AliveEnd.F+r.AliveEnd.M > 0:
			emptied = nil
		case r.AliveStart.F+r.AliveStart.M > 0:
			day := r.Date
			emptied = &day
		}
		if r.AliveEnd.F+r.AliveEnd.M == 0 && emptied != nil {
			day := *emptied
			r.EmptySince = &day
		}
	}
	return out
}

// window is s's days in d (see Rollup).
func (s LeafScope) window(d LeafDays) (from, to timex.Day, ok bool) {
	farm := uuid.Nil
	switch s.Kind {
	case KindSeries:
		for _, f := range d.Farms {
			if f.From.After(f.To) {
				continue
			}
			if !ok || f.From.Before(from) {
				from = f.From
			}
			if !ok || f.To.After(to) {
				to = f.To
			}
			ok = true
		}
		return from, to, ok
	case KindFarm:
		farm = s.ID
	default:
		for _, r := range d.Leaves {
			if s.leafIn(r) {
				farm = r.FarmID
				break
			}
		}
	}
	for _, f := range d.Farms {
		if f.FarmID == farm && !f.From.After(f.To) {
			return f.From, f.To, true
		}
	}
	return from, to, false
}

// addLeaf adds a leaf row of scope s to the day.
func (d *ScopeDay) addLeaf(r LeafRow, s LeafScope) {
	d.AliveStart = addPS(d.AliveStart, r.AliveStart)
	d.AliveEnd = addPS(d.AliveEnd, r.AliveEnd)
	d.Mortality = addPS(d.Mortality, r.Mortality)
	d.Culls = addPS(d.Culls, r.Culls)
	d.Sold = addPS(d.Sold, r.Sold)
	d.Sexing = addPS(d.Sexing, r.Sexing)
	d.Placed = addPS(d.Placed, r.Placed)
	in, out := s.transfers(r)
	d.TransferIn = addPS(d.TransferIn, in)
	d.TransferOut = addPS(d.TransferOut, out)
	d.MortalityRows += r.MortalityEntered.F + r.MortalityEntered.M

	d.FeedKg = addPD(d.FeedKg, r.FeedKg)
	d.FedBirdDays = addPS(d.FedBirdDays, r.FedBirds)
	d.RegisterBirds = addPD(d.RegisterBirds, r.RegisterBirds)
	d.FeedRows += r.FeedRows

	d.Weighings = addPS(d.Weighings, r.WeighRows)
	d.WeightGrams = addPD(d.WeightGrams, r.WeighGrams)
	d.WeighedBirds = addPS(d.WeighedBirds, r.WeighBirds)
	d.WeighCV = addPD(d.WeighCV, r.WeighCV)
	d.WeighCVBirds = addPS(d.WeighCVBirds, r.WeighCVBirds)
	d.WeighUnif = addPD(d.WeighUnif, r.WeighUnif)
	d.WeighUnifBirds = addPS(d.WeighUnifBirds, r.WeighUnifBirds)
	d.WeighSample = addPS(d.WeighSample, r.WeighSample)
	d.WeighSampleBirds = addPS(d.WeighSampleBirds, r.WeighSampleBirds)

	d.LegacyDeaths = addPS(d.LegacyDeaths, r.LegacyDeaths)
	d.LegacyRows = addPS(d.LegacyRows, r.LegacyRows)
	d.EmptyingRows = addPS(d.EmptyingRows, r.EmptyingRows)
}

// addUnit adds an egg unit row of the scope to the day.
func (d *ScopeDay) addUnit(u UnitRow) {
	d.Eggs += u.Eggs
	d.EggRows += u.EggRows
	d.Hatching += u.Hatching
	d.Floor += u.Floor
	d.Cat1 += u.Cat1
	d.Cat2 += u.Cat2
	d.Cat3 += u.Cat3
	d.EggGrams = d.EggGrams.Add(u.EggGrams)
	d.WeighedEggs += u.WeighedEggs
	d.HensStart += u.HensStart
	d.HenDays += u.HenDays
}

func addPS(a, b calc.PerSex[int]) calc.PerSex[int] {
	return calc.PerSex[int]{F: a.F + b.F, M: a.M + b.M}
}

func addPD(a, b calc.PerSex[decimal.Decimal]) calc.PerSex[decimal.Decimal] {
	return calc.PerSex[decimal.Decimal]{F: a.F.Add(b.F), M: a.M.Add(b.M)}
}

// UnitScope is the scope of an egg unit of d: KindHall when it has
// compartments, else KindSection. ok is false when d has no leaf of it.
func (d LeafDays) UnitScope(unitID uuid.UUID) (s LeafScope, ok bool) {
	kind := KindSection
	for _, r := range d.Leaves {
		if r.UnitID != unitID {
			continue
		}
		ok = true
		if r.SectionID != unitID {
			kind = KindHall
			break
		}
	}
	if !ok {
		return LeafScope{}, false
	}
	for _, u := range d.Units {
		if u.UnitID == unitID {
			return LeafScope{Kind: kind, ID: unitID, Code: u.Code}, true
		}
	}
	return LeafScope{Kind: kind, ID: unitID}, true
}
