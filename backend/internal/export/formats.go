package export

import (
	"strings"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
)

// Cell formats (M9-D9, SPEC §10.1). Values are always numbers or dates; only
// the number format differs. The names are the keys of Workbook.styles.
const (
	FormatText  = ""
	FormatCount = "count" // #,##0
	FormatKg    = "kg"    // #,##0.0
	FormatDec1  = "dec1"  // 0.0: grams and percentages (the unit is in the header)
	FormatLei   = "lei"   // #,##0.00
	FormatDate  = "date"  // dd.mm.yyyy
)

// formatCodes are the Excel number format codes of the formats above.
var formatCodes = map[string]string{
	FormatCount: "#,##0",
	FormatKg:    "#,##0.0",
	FormatDec1:  "0.0",
	FormatLei:   "#,##0.00",
	FormatDate:  "dd.mm.yyyy",
}

// formatByID is the format of each leaf id the periodtable builders emit.
var formatByID = map[string]string{
	// counts and levels
	"alive.F": FormatCount, "alive.M": FormatCount,
	"deaths.F": FormatCount, "deaths.M": FormatCount,
	"mortality.F": FormatCount, "mortality.M": FormatCount,
	"cull.F": FormatCount, "cull.M": FormatCount,
	"sexing.F": FormatCount, "sexing.M": FormatCount,
	"transfer.F": FormatCount, "transfer.M": FormatCount,
	"placed.F": FormatCount, "placed.M": FormatCount,
	"sold.F": FormatCount, "sold.M": FormatCount,
	"hens":      FormatCount,
	"egg.total": FormatCount, "egg.inc": FormatCount, "egg.jos": FormatCount,
	// kg
	"feed.kg.F": FormatKg, "feed.kg.M": FormatKg,
	// lei
	"delivery.lei": FormatLei,
	// grams, percentages and points: 0.0
	"cumPct.F": FormatDec1, "cumPct.M": FormatDec1,
	"egg.layPct": FormatDec1, "egg.guide": FormatDec1, "egg.diffPts": FormatDec1,
	"egg.cat1Pct": FormatDec1, "egg.cat2Pct": FormatDec1, "egg.cat3Pct": FormatDec1,
	"egg.incPct": FormatDec1, "egg.josPct": FormatDec1, "egg.weightG": FormatDec1,
	"feed.g.F": FormatDec1, "feed.g.M": FormatDec1,
	"feed.g.guide.F": FormatDec1, "feed.g.guide.M": FormatDec1,
	"feed.g.diffPct.F": FormatDec1, "feed.g.diffPct.M": FormatDec1,
	"weight.F": FormatDec1, "weight.M": FormatDec1,
	"weight.guide.F": FormatDec1, "weight.guide.M": FormatDec1,
	"weight.diffPct.F": FormatDec1, "weight.diffPct.M": FormatDec1,
	"weight.cv.F": FormatDec1, "weight.cv.M": FormatDec1,
	"weight.unif.F": FormatDec1, "weight.unif.M": FormatDec1,
	// lamps: written as words
	"egg.state": FormatText, "feed.state": FormatText,
}

// formatByPrefix covers the per feed type leaves ("stock.kg.<type id>").
var formatByPrefix = map[string]string{
	periodtable.KeyDeliveryKgPrefix: FormatKg,
	periodtable.KeyStockKgPrefix:    FormatKg,
}

// formatOf is the number format of a leaf, and false for a leaf id the
// builders do not emit (the unit test walks every one). A detail group's
// leaf id carries an "@scope" suffix, which does not change the format.
func formatOf(leaf periodtable.Leaf) (string, bool) {
	id, _, _ := strings.Cut(leaf.ID, "@")
	if f, ok := formatByID[id]; ok {
		return f, true
	}
	for prefix, f := range formatByPrefix {
		if strings.HasPrefix(id, prefix) {
			return f, true
		}
	}
	return FormatText, false
}
