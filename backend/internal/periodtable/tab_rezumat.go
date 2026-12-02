package periodtable

import (
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// rezumatTab is the Rezumat tab (§7.4, M2): vii · morti · ouat (laying) or
// g/pasăre and Greutate ♀ (growth, growth.go) · hranaKg · vanzare, and the
// past cycle without a flock count (legacy.go). It has no detail groups and
// no series view.
type rezumatTab struct{}

func init() { registerTab(tabRezumat, rezumatTab{}) }

func (rezumatTab) groups(c tabCtx) []Group {
	switch c.variant {
	case variantLegacy:
		return legacyRezumatGroups(c.chips, c.types)
	case variantGrowth:
		return growthRezumatGroups(c.chips, c.types, c.noGuide)
	default:
		return layingRezumatGroups(c.chips, c.types, c.noGuide)
	}
}

func (rezumatTab) notes(c tabCtx) []string {
	if c.variant == variantLegacy {
		return []string{}
	}
	return []string{messages.NoteDeathsIncludeCulls()}
}

// cells writes the Rezumat cells of a row (§5.14): counts are sums, alive is
// the level at the row's last day, rates are Σ ÷ Σ. A count with no entry in
// the row is null, "missing" when the row had birds.
func (rezumatTab) cells(w *cellWriter, a acc, r rowCtx) {
	missing := func(key string) {
		if a.birdDays > 0 {
			w.reason(key, ReasonMissing)
		}
	}
	if alive, ok := a.r.AliveEnd(); ok {
		w.level(KeyAliveF, numInt(alive.F))
		w.level(KeyAliveM, numInt(alive.M))
	}
	switch {
	case r.variant == variantLegacy:
		legacyDeathCells(w, a, KeyDeathsF, KeyDeathsM)
	case a.mortalityRows > 0:
		deaths := a.r.Deaths()
		w.set(KeyDeathsF, numInt(deaths.F))
		w.set(KeyDeathsM, numInt(deaths.M))
	default:
		w.set(KeyDeathsF, nil)
		w.set(KeyDeathsM, nil)
		missing(KeyDeathsF)
		missing(KeyDeathsM)
	}

	k := r.sapt
	lay, guidePct, gap := r.guide.layFigures(a, k, r.kind)
	if a.eggRows > 0 {
		w.set(KeyEggs, numInt(a.r.Eggs))
		w.set(KeyInc, numInt(a.r.Hatching))
		w.set(KeyJos, numInt(a.r.Floor))
		w.set(KeyIncPct, numDec(a.r.HatchingPct()))
		w.set(KeyJosPct, numDec(a.r.FloorPct()))
	} else {
		for _, key := range []string{KeyEggs, KeyInc, KeyJos, KeyIncPct, KeyJosPct} {
			w.set(key, nil)
		}
	}
	w.set(KeyLayPct, numDec(lay))
	if r.guide.weeks != nil {
		w.set(KeyLayGuide, numDec(guidePct))
		if gap {
			w.reason(KeyLayGuide, ReasonNoGuide)
		}
		w.compare(KeyLayPct, calc.DiffPts(lay, guidePct), r.tolLay)
	}

	if a.feedRows > 0 {
		w.set(KeyFeedKgF, numDecV(a.r.FeedKg.F))
		w.set(KeyFeedKgM, numDecV(a.r.FeedKg.M))
	} else {
		w.set(KeyFeedKgF, nil)
		w.set(KeyFeedKgM, nil)
		missing(KeyFeedKgF)
		missing(KeyFeedKgM)
	}
	if r.variant == variantGrowth {
		r.growthCells(w, a, k, r.kind)
	}
	w.set(KeySoldF, numInt(a.r.Sold.F))
	w.set(KeySoldM, numInt(a.r.Sold.M))
}
