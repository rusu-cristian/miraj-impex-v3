package periodtable

import (
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// The Producție tab (§7.4 laying only, §5.6, M6 Q5): găini (start) · Ouat
// (ouă · % ouat · ghid · față de ghid · stare · % Cat. 1–3) · Incubabile
// (ouă · %) · Jos (ouă · %) · Masă ou g. Every figure is an egg unit's, so
// every group has Record ChipEggs: a compartment shows its hall's figures,
// găini included, and Build marks its rows "hall_eggs".

// Producție group ids (M6 Q5, proposed); the Ouat group is Rezumat's GroupLay.
const (
	GroupHens      = "gaini"
	GroupHatching  = "incubabile"
	GroupFloor     = "jos"
	GroupEggWeight = "masaOu"
)

// Cell keys of the Producție tab (M6 Q5, proposed), beside Rezumat's egg keys
// (KeyEggs, KeyLayPct, KeyLayGuide, KeyInc, KeyIncPct, KeyJos, KeyJosPct).
const (
	KeyHens      = "hens"
	KeyLayDiff   = "egg.diffPts"
	KeyLayState  = "egg.state" // the "stare" lamp: no cell, status["egg.layPct"]
	KeyCat1Pct   = "egg.cat1Pct"
	KeyCat2Pct   = "egg.cat2Pct"
	KeyCat3Pct   = "egg.cat3Pct"
	KeyEggWeight = "egg.weightG"
)

// productieTab is the Producție tab.
type productieTab struct{}

func init() { registerTab(tabProductie, productieTab{}) }

// groups: găini is always shown, as vii on Rezumat (§7.4 phone rule: a
// single types chip still returns găini); the egg groups ride with the oua
// chip. Without a guide (no guide, a past cycle without a flock count, the
// series view) ghid, față de ghid and stare are left out.
func (productieTab) groups(c tabCtx) []Group {
	groups := []Group{{ID: GroupHens, Record: ChipEggs, Label: messages.GroupHens(), Scope: scopeFarm,
		Leaves: []Leaf{{ID: KeyHens, Kind: KindLevel}}}}
	if !showGroup(GroupLay, c.chips, c.types) {
		return groups
	}
	lay := []Leaf{
		{ID: KeyEggs, Label: messages.LeafEggs(), Kind: KindCount},
		{ID: KeyLayPct, Label: messages.LeafLayPct(), Kind: KindRate},
	}
	if !c.noGuide {
		lay = append(lay,
			Leaf{ID: KeyLayGuide, Label: messages.LeafGuide(), Kind: KindGuide},
			Leaf{ID: KeyLayDiff, Label: messages.LeafVsGuide(), Kind: KindRate},
			Leaf{ID: KeyLayState, Label: messages.LeafState(), Kind: KindStatus})
	}
	lay = append(lay,
		Leaf{ID: KeyCat1Pct, Label: messages.LeafCatPct(1), Kind: KindRate},
		Leaf{ID: KeyCat2Pct, Label: messages.LeafCatPct(2), Kind: KindRate},
		Leaf{ID: KeyCat3Pct, Label: messages.LeafCatPct(3), Kind: KindRate})
	return append(groups,
		Group{ID: GroupLay, Record: ChipEggs, Label: messages.GroupLay(), Scope: scopeFarm, Leaves: lay},
		Group{ID: GroupHatching, Record: ChipEggs, Label: messages.GroupHatching(), Scope: scopeFarm, Leaves: []Leaf{
			{ID: KeyInc, Label: messages.LeafEggs(), Kind: KindCount},
			{ID: KeyIncPct, Label: messages.LeafPct(), Kind: KindRate},
		}},
		Group{ID: GroupFloor, Record: ChipEggs, Label: messages.GroupFloor(), Scope: scopeFarm, Leaves: []Leaf{
			{ID: KeyJos, Label: messages.LeafEggs(), Kind: KindCount},
			{ID: KeyJosPct, Label: messages.LeafPct(), Kind: KindRate},
		}},
		Group{ID: GroupEggWeight, Record: ChipEggs, Label: messages.GroupEggWeight(), Scope: scopeFarm,
			Leaves: []Leaf{{ID: KeyEggWeight, Kind: KindRate}}},
	)
}

// notes is the board's definition note with tolerance.lay_pts (Q5). It
// names the "stare" lamp, so a table without a guide has no note.
func (productieTab) notes(c tabCtx) []string {
	if c.noGuide {
		return []string{}
	}
	return []string{messages.NoteProductie(c.tolLay)}
}

// cells writes one row of Producție (§5.6, §5.14):
//   - găini = ♀ at the start of the row's first day (a day: its start; a
//     week: the start of the week; the totals: the start of the oldest
//     loaded week), a level (null with "empty_since:…" once the scope
//     emptied, D7);
//   - counts are sums, rates Σ ÷ Σ (% Cat., % incub., % jos over the eggs);
//     the egg weight is egg-weighted (D176); a row without an egg entry has
//     them null;
//   - % ouat = Σ eggs ÷ Σ hen-days (M2 Q1), the guide weighted by hen-days
//     (layFigures), față de ghid in points; status["egg.layPct"] compares it
//     with tolerance.lay_pts;
//   - a past cycle without a flock count has găini and % ouat null with
//     "no_flock_count".
func (productieTab) cells(w *cellWriter, a acc, r rowCtx) {
	legacy := r.variant == variantLegacy
	if legacy {
		w.set(KeyHens, nil)
		w.reason(KeyHens, ReasonNoFlockCount)
	} else {
		w.level(KeyHens, numInt(a.first.HensStart))
	}

	if a.eggRows > 0 {
		cat := a.r.CatPct()
		w.set(KeyEggs, numInt(a.r.Eggs))
		w.set(KeyCat1Pct, numDec(cat[0]))
		w.set(KeyCat2Pct, numDec(cat[1]))
		w.set(KeyCat3Pct, numDec(cat[2]))
		w.set(KeyInc, numInt(a.r.Hatching))
		w.set(KeyIncPct, numDec(a.r.HatchingPct()))
		w.set(KeyJos, numInt(a.r.Floor))
		w.set(KeyJosPct, numDec(a.r.FloorPct()))
		w.set(KeyEggWeight, numDec(a.r.EggWeight()))
	} else {
		for _, key := range []string{KeyEggs, KeyCat1Pct, KeyCat2Pct, KeyCat3Pct, KeyInc, KeyIncPct, KeyJos, KeyJosPct, KeyEggWeight} {
			w.set(key, nil)
		}
	}

	if legacy {
		w.set(KeyLayPct, nil)
		w.reason(KeyLayPct, ReasonNoFlockCount)
		return
	}
	lay, guidePct, gap := r.guide.layFigures(a, r.sapt, r.kind)
	w.set(KeyLayPct, numDec(lay))
	if r.guide.weeks == nil {
		return
	}
	diff := calc.DiffPts(lay, guidePct)
	w.set(KeyLayGuide, numDec(guidePct))
	w.set(KeyLayDiff, numDec(diff))
	if gap {
		w.reason(KeyLayGuide, ReasonNoGuide)
		w.reason(KeyLayDiff, ReasonNoGuide)
	}
	w.compare(KeyLayPct, diff, r.tolLay)
}
