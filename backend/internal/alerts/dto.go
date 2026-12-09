package alerts

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The alert kinds of Item.Kind (§5.12), in display order.
const (
	KindLay      = "lay"
	KindFeed     = "feed"
	KindMissing  = "missing"
	KindStock    = "stock"
	KindUnpriced = "unpriced"
)

// The lamps of an item or a missing row. LampLipsa is the tile lamp
// farms.LampMissing; LampInfo is (proposed) for the unpriced item.
const (
	LampAbatere = string(calc.Abatere)
	LampLipsa   = "lipsa"
	LampInfo    = "informatie"
)

// Link kinds (Link.To) and the farm tabs a link opens.
const (
	LinkToFarm    = "farm"
	LinkToSection = "section"
	LinkToStock   = "stock"
	LinkToPrices  = "prices"

	tabProduction = "productie"
	tabFeed       = "hrana"
)

// Link is where an alert leads the client (all proposed): a farm tab, a
// section, the stock report or the prices page.
type Link struct {
	Label     string     `json:"label"`
	To        string     `json:"to"`
	FarmID    *uuid.UUID `json:"farmId,omitzero"`
	Tab       string     `json:"tab,omitzero"`
	SectionID *uuid.UUID `json:"sectionId,omitzero"`
}

// Item is one alert of De verificat, shared by Acasă and the farm and
// section summaries (D181). The title never holds the farm name: Acasă shows
// "farm · title". Keys after Link are kind-specific and omitted when they
// don't apply. Numbers are full precision; the client rounds (§5.15).
type Item struct {
	Kind  string    `json:"kind"`
	Farm  FarmRef   `json:"farm"`
	Date  timex.Day `json:"date"`
	Sapt  *int      `json:"sapt,omitzero"` // none for unpriced
	Lamp  string    `json:"lamp"`
	Title string    `json:"title"`
	Sub   string    `json:"sub"`
	Link  Link      `json:"link"`

	// lay (the hall), feed and missing (the section).
	SectionID *uuid.UUID `json:"sectionId,omitzero"`
	Section   string     `json:"section,omitzero"`
	// feed, and missing for a Hrană row.
	Sex *dbq.Sex `json:"sex,omitzero"`
	// missing: FormDaily | FormFeedDaily.
	Form string `json:"form,omitzero"`
	// lay (% and the guide %, diff in points, since), feed (g, guide g, diff
	// %) and stock (kg).
	Value *num.Num   `json:"value,omitzero"`
	Guide *num.Num   `json:"guide,omitzero"`
	Diff  *num.Num   `json:"diff,omitzero"`
	Since *timex.Day `json:"since,omitzero"`
	// stock.
	Type     string     `json:"type,omitzero"`
	ForSex   *string    `json:"forSex,omitzero"`
	DaysLeft *num.Num   `json:"daysLeft,omitzero"`
	RunOut   *timex.Day `json:"runOut,omitzero"`
	// unpriced: the count and kg, never lei.
	Count *int       `json:"count,omitzero"`
	Kg    *num.Num   `json:"kg,omitzero"`
	From  *timex.Day `json:"from,omitzero"`
	To    *timex.Day `json:"to,omitzero"`
}

// Alive is the birds of a missing row per sex (the other sex's is 0 on a
// Hrană row).
type Alive struct {
	F int `json:"F"`
	M int `json:"M"`
}

// MissingRow is one row of the Lipsesc date block. A vet's row for a past day
// is locked: a tag, no action, the manager completes it (§5.12).
type MissingRow struct {
	Farm      FarmRef   `json:"farm"`
	SectionID uuid.UUID `json:"sectionId"`
	Section   string    `json:"section"`
	Form      string    `json:"form"`
	Sex       *dbq.Sex  `json:"sex,omitzero"` // Hrană only
	Date      timex.Day `json:"date"`
	Sapt      int       `json:"sapt"`
	Alive     Alive     `json:"alive"`
	LastG     *num.Num  `json:"lastG,omitzero"` // the day before's typed g
	Lamp      string    `json:"lamp"`
	Locked    bool      `json:"locked"`
	Tag       string    `json:"tag,omitzero"`
	Title     string    `json:"title"`
	Sub       string    `json:"sub"`
	Action    string    `json:"action,omitzero"`
}

// Empty is the text of an empty block: a label and an optional hint.
type Empty struct {
	Label string `json:"label"`
	Hint  string `json:"hint,omitzero"`
}
