package periodtable

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
)

// The Greutate tab (§7.4, §5.10, M6 Q4): one group "Cântărire" with, per
// sex, medie g · ghid (SAPT − 1) · față de ghid % · CV % · unif. %. It rides
// with the cantarire chip.

// GroupWeighing is the Greutate group id (M6 Q4, proposed).
const GroupWeighing = "cantarire"

// Cell keys of the Greutate tab (M6 Q4, proposed); the ♀ mean, guide and
// difference are Rezumat's KeyWeightF, KeyWeightGuideF and KeyWeightDiffF.
const (
	KeyWeightM      = "weight.M"
	KeyWeightGuideM = "weight.guide.M"
	KeyWeightDiffM  = "weight.diffPct.M"
	KeyWeightCVF    = "weight.cv.F"
	KeyWeightCVM    = "weight.cv.M"
	KeyWeightUnifF  = "weight.unif.F"
	KeyWeightUnifM  = "weight.unif.M"
)

// weightKeys are one sex's Greutate leaves, in column order.
type weightKeys struct {
	sex                         dbq.Sex
	mean, guide, diff, cv, unif string
}

// weightSexes are the Greutate leaves, ♀ then ♂.
var weightSexes = []weightKeys{
	{dbq.SexF, KeyWeightF, KeyWeightGuideF, KeyWeightDiffF, KeyWeightCVF, KeyWeightUnifF},
	{dbq.SexM, KeyWeightM, KeyWeightGuideM, KeyWeightDiffM, KeyWeightCVM, KeyWeightUnifM},
}

// greutateTab is the Greutate tab.
type greutateTab struct{}

func init() { registerTab(tabGreutate, greutateTab{}) }

// groups is the "Cântărire" group when the period has a weighing and the
// query's types allow it (D45; GroupWeight rides with the same cantarire
// chip). Without a guide (no guide, a past cycle without a flock count, the
// series view) the ghid and față de ghid leaves are left out.
func (greutateTab) groups(c tabCtx) []Group {
	if !showGroup(GroupWeight, c.chips, c.types) {
		return []Group{}
	}
	var leaves []Leaf
	for _, k := range weightSexes {
		leaves = append(leaves, Leaf{ID: k.mean, Label: messages.SexLeaf(k.sex, messages.LeafWeightMean()), Kind: KindLevel})
		if !c.noGuide {
			leaves = append(leaves,
				Leaf{ID: k.guide, Label: messages.SexLeaf(k.sex, messages.LeafGuide()), Kind: KindGuide},
				Leaf{ID: k.diff, Label: messages.SexLeaf(k.sex, messages.LeafVsGuide()), Kind: KindRate})
		}
		leaves = append(leaves,
			Leaf{ID: k.cv, Label: messages.SexLeaf(k.sex, messages.LeafCV()), Kind: KindRate},
			Leaf{ID: k.unif, Label: messages.SexLeaf(k.sex, messages.LeafUniformity()), Kind: KindRate})
	}
	return []Group{{ID: GroupWeighing, Record: ChipWeighing, Label: messages.GroupWeighing(), Scope: scopeFarm, Leaves: leaves}}
}

// showDay reports whether a day of the view's scope gets a day row: a week
// lists its weighing days only (§5.14 "weighing of that day", Q4).
func (greutateTab) showDay(d ScopeDay) bool { return d.Weighings.F+d.Weighings.M > 0 }

// noDayReasons are the reasons of the one day row of a week without a
// weighing, dated the week's last day with no cells (§7.4, D167: "fără
// cântărire în această săptămână").
func (greutateTab) noDayReasons() map[string]string {
	return map[string]string{ReasonAllCells: ReasonNoWeighing}
}

// notes: the Greutate tab has none of its own (the S4 board's foot line is
// about the illustrative seed).
func (greutateTab) notes(tabCtx) []string { return []string{} }

// cells writes one row's weighings per sex (§5.10, §5.14):
//   - the mean, CV and uniformity are bird-weighted over the row's weighings
//     of that sex (Σ value × birds alive at the end of the weighing day ÷ Σ
//     those birds; §5.10 assumption, CV and uniformity proposed), each over
//     the weighings that have it;
//   - the guide is the weight at the end of SAPT − 1 (D157), null with
//     "no_guide" (ghid and față de ghid) when the guide has no row for it;
//     status[weight.diffPct.*] compares the difference with
//     tolerance.weight_pct;
//   - a row without a weighing of that sex has its leaves null with
//     "no_weighing";
//   - the totals are "–" (§5.14), null without a reason.
func (greutateTab) cells(w *cellWriter, a acc, r rowCtx) {
	for _, k := range weightSexes {
		keys := []string{k.mean, k.guide, k.diff, k.cv, k.unif}
		if r.kind == rowTotals {
			for _, key := range keys {
				w.set(key, nil)
			}
			continue
		}
		f := weighFigures(a.sum, k.sex)
		if f.rows == 0 {
			for _, key := range keys {
				w.set(key, nil)
				w.reason(key, ReasonNoWeighing)
			}
			continue
		}
		w.set(k.mean, numDec(f.mean))
		w.set(k.cv, numDec(f.cv))
		w.set(k.unif, numDec(f.unif))
		if r.guide.weeks == nil {
			continue
		}
		guideG := r.guide.weeks.BodyWeightG(r.sapt-1, k.sex)
		diff := calc.DeviationPct(f.mean, guideG)
		w.set(k.guide, numDec(guideG))
		w.set(k.diff, numDec(diff))
		if guideG == nil {
			w.reason(k.guide, ReasonNoGuide)
			w.reason(k.diff, ReasonNoGuide)
		}
		w.compare(k.diff, diff, r.tolWeight)
	}
}

// weighing is one sex's weighings over a row: their count and the
// bird-weighted mean, CV and uniformity (nil without birds to weight by).
type weighing struct {
	rows           int
	mean, cv, unif *decimal.Decimal
}

// weighFigures reads one sex's weighings off a row's sums.
func weighFigures(s ScopeDay, sex dbq.Sex) weighing {
	pick := func(v calc.PerSex[int]) int {
		if sex == dbq.SexF {
			return v.F
		}
		return v.M
	}
	pickD := func(v calc.PerSex[decimal.Decimal]) decimal.Decimal {
		if sex == dbq.SexF {
			return v.F
		}
		return v.M
	}
	ratio := func(sum calc.PerSex[decimal.Decimal], birds calc.PerSex[int]) *decimal.Decimal {
		return calc.Ratio{Num: pickD(sum), Den: decimal.NewFromInt(int64(pick(birds)))}.Value()
	}
	return weighing{
		rows: pick(s.Weighings),
		mean: ratio(s.WeightGrams, s.WeighedBirds),
		cv:   ratio(s.WeighCV, s.WeighCVBirds),
		unif: ratio(s.WeighUnif, s.WeighUnifBirds),
	}
}
