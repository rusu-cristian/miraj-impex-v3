package reports

import (
	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/periodtable"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// ProductionQuery is a GET /api/reports/production request: ?farmId= (nil:
// the caller's first laying farm), ?cycleId= (nil: the open cycle, else the
// latest) and ?period= (zero: absent, read as cycle).
type ProductionQuery struct {
	FarmID  *uuid.UUID
	CycleID *uuid.UUID
	Period  calc.Period
}

// ProductionResponse is the body of GET /api/reports/production (§7.11). The
// no-laying-farm state is {filters, empty, asOf}: title, table, readout and
// stats are absent. The response never carries lei (the report has no price).
type ProductionResponse struct {
	Filters ProductionFilters          `json:"filters"`
	Title   string                     `json:"title,omitzero"`
	Table   *periodtable.TableResponse `json:"table,omitzero"`
	Readout *farms.Readout             `json:"readout,omitzero"`
	Stats   []ProductionStat           `json:"stats,omitzero"`
	Empty   *ProductionEmpty           `json:"empty"`
	AsOf    timex.LocalTime            `json:"asOf"`
}

// ProductionFilters are the farm select (the caller's farms in bootstrap
// order) and the filters in force. FarmID is null in the no-laying state.
type ProductionFilters struct {
	Farms   []ProductionFarm `json:"farms"`
	FarmID  *uuid.UUID       `json:"farmId"`
	CycleID *uuid.UUID       `json:"cycleId"`
	Period  ProductionPeriod `json:"period"`
}

// ProductionFarm is one option of the farm select: a growth farm has
// laying false and its note ("creștere, fără ouă").
type ProductionFarm struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Laying bool      `json:"laying"`
	Note   string    `json:"note"`
}

// ProductionPeriod is the period in force.
type ProductionPeriod struct {
	Kind string `json:"kind"`
}

// ProductionEmpty is the "no laying farm" state: a title, a text and a link.
type ProductionEmpty struct {
	Title string         `json:"title"`
	Text  string         `json:"text"`
	Link  ProductionLink `json:"link"`
}

// ProductionLink is a label and an app route.
type ProductionLink struct {
	Label string `json:"label"`
	To    string `json:"to"`
}

// Readout kind of a cycle without a flock count (no lay %): eggs per week.
const ReadoutKindEggs = "eggs"

// Stat ids of the Producție report, in display order.
const (
	StatEggsCycle     = "eggsCycle"
	StatPeakLay       = "peakLay"
	StatIncubable     = "incubableCycle"
	StatEggWeight     = "eggWeightCycle"
	StatCumMortality  = "cumMortality"
	StatFeedCycle     = "feedCycle"
	statUnitEggs      = "eggs"
	statUnitPct       = "pct"
	statUnitGrams     = "g"
	routeFeedReport   = "/rapoarte/hrana"
	viewReportProduct = "report-production"
	viewReportFeed    = "report-feed"
)

// ProductionStat is one of the six figures under the table. Unit is a key
// (eggs, pct, g) the client formats; Value is the figure (♀ for the
// cumulative mortality, whose ♂ is ValueM); Guide, Diff and Status compare it
// with the guide; Lines are the Mono lines under it, verbatim.
type ProductionStat struct {
	ID     string       `json:"id"`
	Label  string       `json:"label"`
	Value  *num.Num     `json:"value"`
	ValueM *num.Num     `json:"valueM,omitzero"`
	Unit   string       `json:"unit"`
	Guide  *num.Num     `json:"guide"`
	Diff   *num.Num     `json:"diff"`
	Status *calc.Status `json:"status,omitzero"`
	Lines  []string     `json:"lines"`
}
