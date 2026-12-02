package periodtable

import (
	"slices"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// Păsări group ids (§7.4, M6 Q2, proposed), beside GroupAlive ("vii") and
// GroupSale ("vanzare"). Each record group rides with the chip of the same
// name; cumPct rides with mortalitate.
const (
	GroupMortality   = "mortalitate"   // mortality only (Rezumat's morti adds the culls)
	GroupCumPct      = "cumPct"        // % cumulat (§5.5)
	GroupCull        = "sacrificare"   // culls
	GroupSexingError = "eroare_sexare" // sexing errors, signed
	GroupTransfer    = "transfer"      // transfers across the scope's edge, signed
	GroupPlacement   = "populare"      // placements
)

// Cell keys of the Păsări groups (M6 Q2, proposed). alive.* and sold.* are
// Rezumat's (KeyAliveF, KeySoldF, …).
const (
	KeyMortalityF = "mortality.F"
	KeyMortalityM = "mortality.M"
	KeyCumPctF    = "cumPct.F"
	KeyCumPctM    = "cumPct.M"
	KeyCullF      = "cull.F"
	KeyCullM      = "cull.M"
	KeySexingF    = "sexing.F"
	KeySexingM    = "sexing.M"
	KeyTransferF  = "transfer.F"
	KeyTransferM  = "transfer.M"
	KeyPlacedF    = "placed.F"
	KeyPlacedM    = "placed.M"
)

// ReasonNoFlockCount: a past cycle without a flock count has no base, so its
// % cumulat is "–" (§5.5, D54).
const ReasonNoFlockCount = "no_flock_count"

// pasariTab is the Păsări tab (§5.3–§5.5, §7.4, M6 Q2): vii · mortalitate +
// % cumulat · sacrificare · eroare_sexare · transfer · populare · vanzare
// (D167). It serves the farm view with its detail groups, the section view
// and the series view (no transfer group, no guide, Q7). A past cycle
// without a flock count (Seria 2025) has no vii, its Mortalitate from the
// register and its % cumulat "–".
type pasariTab struct{}

func init() { registerTab(tabPasari, pasariTab{}) }

// pasariGroups are the Păsări record groups in their order, each with the
// chip that shows it (D45).
var pasariGroups = []struct {
	id, chip string
	label    func() string
	leaf     string // the leaves' prefix: "{leaf}.F", "{leaf}.M"
	kind     string
}{
	{GroupMortality, ChipMortality, messages.GroupMortality, "mortality", KindCount},
	{GroupCumPct, ChipMortality, messages.GroupCumPct, "cumPct", KindRate},
	{GroupCull, ChipCull, messages.GroupCull, "cull", KindCount},
	{GroupSexingError, ChipSexingError, messages.GroupSexingError, "sexing", KindCount},
	{GroupTransfer, ChipTransfer, messages.GroupTransfer, "transfer", KindCount},
	{GroupPlacement, ChipPlacement, messages.GroupPlacement, "placed", KindCount},
	{GroupSale, ChipSale, messages.GroupSale, "sold", KindCount},
}

// groups: vii always (but on a cycle without a flock count), then each
// record group whose chip has records in the period and, when the query
// names types, is among them (D45). The series view has no transfer group:
// moves between the series' farms net to 0 (Q7).
func (pasariTab) groups(c tabCtx) []Group {
	groups := []Group{}
	if c.variant != variantLegacy {
		groups = append(groups, Group{ID: GroupAlive, Record: GroupAlive, Label: messages.GroupAlive(), Scope: scopeFarm, Leaves: sexed("alive", KindLevel)})
	}
	for _, g := range pasariGroups {
		if !slices.Contains(c.chips, g.chip) || (c.types != nil && !slices.Contains(c.types, g.chip)) {
			continue
		}
		if g.id == GroupTransfer && c.view == viewSeries {
			continue
		}
		groups = append(groups, Group{ID: g.id, Record: g.chip, Label: g.label(), Scope: scopeFarm, Leaves: sexed(g.leaf, g.kind)})
	}
	return groups
}

// notes: the definition note of the view ("% cumulat = morți din sosire ÷
// păsări sosite", the series' "din populare ÷ păsări populate"), then
// "Sacrificările sunt separate de mortalitate." when the period has culls.
func (pasariTab) notes(c tabCtx) []string {
	notes := []string{messages.NotePasari()}
	if c.view == viewSeries {
		notes[0] = messages.NotePasariSeries()
	}
	if slices.Contains(c.chips, ChipCull) {
		notes = append(notes, messages.NoteCullsSeparate())
	}
	return notes
}

// cells writes the Păsări cells of a row (§5.3–§5.5, §5.14):
//   - alive is the level at the row's last day;
//   - Mortalitate is mortality only, null and "missing" when the row had
//     birds and no mortality row (a past cycle: legacyDeathCells);
//   - % cumulat is 100 × the deaths (mortality + culls) since the cycle's
//     start (the series' start on the series view) ÷ the base, at the row's
//     last day, null when the base is 0; its status compares ♀ with the
//     guide's mortality_cum_pct of the SAPT of that day (the totals: of the
//     newest loaded week, §5.14 "stare from the total"; the series view has
//     no guide);
//   - Sacrificare, Eroare sexare (signed), Populare and Vânzare are sums;
//     Transfer is in − out across the scope's edge (internal moves net to 0).
func (pasariTab) cells(w *cellWriter, a acc, r rowCtx) {
	if r.variant == variantLegacy {
		legacyDeathCells(w, a, KeyMortalityF, KeyMortalityM)
		for _, key := range []string{KeyCumPctF, KeyCumPctM} {
			w.set(key, nil)
			w.reason(key, ReasonNoFlockCount)
		}
		pasariCounts(w, a)
		return
	}
	if alive, ok := a.r.AliveEnd(); ok {
		w.level(KeyAliveF, numInt(alive.F))
		w.level(KeyAliveM, numInt(alive.M))
	}
	if a.mortalityRows > 0 {
		w.set(KeyMortalityF, numInt(a.r.Mortality.F))
		w.set(KeyMortalityM, numInt(a.r.Mortality.M))
	} else {
		for _, key := range []string{KeyMortalityF, KeyMortalityM} {
			w.set(key, nil)
			if a.birdDays > 0 {
				w.reason(key, ReasonMissing)
			}
		}
	}

	if a.days > 0 {
		pctF := calc.CumMortalityPct(a.last.CumDeaths.F, a.last.Base.F)
		w.level(KeyCumPctF, numDec(pctF))
		w.level(KeyCumPctM, numDec(calc.CumMortalityPct(a.last.CumDeaths.M, a.last.Base.M)))
		if w.emptied == "" && r.guide.weeks != nil {
			if g := r.guide.weeks[r.lastSapt].F; g != nil {
				if st, ok := calc.CumMortalityStatus(pctF, g.MortalityCumPct); ok {
					if k := KeyCumPctF + w.suffix; w.leaves[k] {
						w.status[k] = string(st)
					}
				}
			}
		}
	}
	pasariCounts(w, a)
}

// pasariCounts writes the summed count groups of a row.
func pasariCounts(w *cellWriter, a acc) {
	w.set(KeyCullF, numInt(a.r.Culls.F))
	w.set(KeyCullM, numInt(a.r.Culls.M))
	w.set(KeySexingF, numInt(a.sum.Sexing.F))
	w.set(KeySexingM, numInt(a.sum.Sexing.M))
	w.set(KeyTransferF, numInt(a.sum.TransferIn.F-a.sum.TransferOut.F))
	w.set(KeyTransferM, numInt(a.sum.TransferIn.M-a.sum.TransferOut.M))
	w.set(KeyPlacedF, numInt(a.sum.Placed.F))
	w.set(KeyPlacedM, numInt(a.sum.Placed.M))
	w.set(KeySoldF, numInt(a.r.Sold.F))
	w.set(KeySoldM, numInt(a.r.Sold.M))
}
