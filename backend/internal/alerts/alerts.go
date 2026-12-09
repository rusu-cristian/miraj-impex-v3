// Package alerts owns the §5.11 / §5.12 alert set of one farm and day (D181).
// This file holds the plain types; the pure rules are in rules.go.
package alerts

import (
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// FarmRef names a farm (the same wire shape as farms.FarmRef; alerts never
// imports farms, M8-D1).
type FarmRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Form names the entry form a Missing row asks for.
const (
	FormDaily     = "daily"
	FormFeedDaily = "feed-daily"
)

// SectionSexDay is one bird-holding section × sex × day of the window, in
// hall and section tree order. G is the typed grams per bird, nil for a
// migrated kg-only row or no allocation.
type SectionSexDay struct {
	SectionID        uuid.UUID
	Code             string
	HallCode         string
	HallID           uuid.UUID
	Sex              dbq.Sex
	Day              timex.Day
	AliveStart       int
	AliveEnd         int
	MortalityEntered bool
	Fed              bool
	G                *decimal.Decimal
}

// HallDay is one hall on one day: the number of egg rows entered and the lay %.
type HallDay struct {
	HallID  uuid.UUID
	Code    string
	Day     timex.Day
	EggRows int
	Lay     *decimal.Decimal
}

// LayAlert is a hall below the lay guide today (§5.11).
type LayAlert struct {
	HallID  uuid.UUID
	Hall    string
	Day     timex.Day
	Sapt    int
	Pct     decimal.Decimal
	Guide   decimal.Decimal
	DiffPts decimal.Decimal
	Since   timex.Day // first day of the unbroken run below the guide
}

// FeedAlert is a typed g more than the tolerance off the guide today (§5.7).
type FeedAlert struct {
	SectionID uuid.UUID
	Section   string
	Sex       dbq.Sex
	Day       timex.Day
	Sapt      int
	G         decimal.Decimal
	Guide     decimal.Decimal
	DiffPct   decimal.Decimal
}

// Missing is a section × day (Zilnic) or section × sex × day (Hrană) without
// its entry (§5.11).
type Missing struct {
	SectionID uuid.UUID
	Section   string
	Form      string   // FormDaily | FormFeedDaily
	Sex       *dbq.Sex // Hrană only
	Day       timex.Day
	Sapt      int
	Alive     calc.PerSex[int] // Zilnic: both sexes; Hrană: that sex only
	LastG     *decimal.Decimal // the same section × sex the day before, nil without typed g
}

// StockAlert is a feed type below the minimum days or below 0 kg (§5.8).
type StockAlert struct {
	Type     string
	ForSex   *string
	Kg       decimal.Decimal
	DaysLeft *decimal.Decimal
	RunOut   *timex.Day
	Negative bool
}

// UnpricedType is the unpriced deliveries of one feed type.
type UnpricedType struct {
	Type   string
	ForSex *dbq.Sex
	Count  int
	Kg     decimal.Decimal
}

// Unpriced is the farm's deliveries without a price (M8-D8).
type Unpriced struct {
	Count  int
	Kg     decimal.Decimal
	From   timex.Day
	To     timex.Day
	ByType []UnpricedType
}

// Set is every alert of one farm as of Today (M8-D2).
type Set struct {
	Farm           FarmRef
	Today          timex.Day
	Sapt           *int
	Empty          *timex.Day // empty since: the farm has no open cycle
	Lay            []LayAlert
	Feed           []FeedAlert
	Missing        []Missing
	Stock          []StockAlert
	Unpriced       *Unpriced
	MissingTodayIn bool // today counts for Lipsesc date (clock past missing.from_hour)
}
