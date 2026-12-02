package periodtable

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Wire types of GET /api/charts (§7.4b, plan M6-D8, Q8 and Q9, proposed).
// Numbers are at full precision (the client rounds, §5.15); lists are never
// null.

// ChartsResponse is a tab's charts and Stats over the whole period (not
// paged). NoGuide is the page's "fără ghid" tag, as the table's.
type ChartsResponse struct {
	Scope   Scope           `json:"scope"`
	Period  PeriodInfo      `json:"period"`
	NoGuide bool            `json:"noGuide"`
	AsOf    timex.LocalTime `json:"asOf"`
	Charts  []Chart         `json:"charts"`
	Stats   []ChartStat     `json:"stats"`
}

// Chart axes and units.
const (
	AxisSapt = "sapt" // one point per age week of the period
	AxisDate = "date" // one point per day

	UnitCount = "count"
	UnitPct   = "pct"
	UnitG     = "g"
	UnitKg    = "kg"
)

// Chart ids (Q8).
const (
	ChartAlive        = "alive"
	ChartDeaths       = "deaths"
	ChartCumMortality = "cumMortality"
	ChartWeight       = "weight"
	ChartCV           = "cv"
	ChartUniformity   = "uniformity"
)

// Chart series ids of the two sexes; a per-feed-type series takes the type's
// id (T8).
const (
	SeriesF = "F"
	SeriesM = "M"
)

// guideSuffix makes a table cell key of a series' guide: "F.guide".
const guideSuffix = ".guide"

// Chart is one chart of a tab.
//   - Band is the tolerance band around the guide line (±10 % feed, ±5 %
//     weight, ±3 pts lay, from app_setting), null without a guide line.
//   - Status is the kg/zi caption lamp (D58, T8), absent elsewhere.
//   - NoGuide: the cycle has no guide (the guide lines are dropped);
//     PartialGuide: the guide line has null points (the guide lacks those
//     weeks). Both false for a chart without a guide line by nature.
//   - Table is the screen-reader table, one row per x value (the alive chart:
//     one per SAPT, at the week's end).
type Chart struct {
	ID           string        `json:"id"`
	Axis         string        `json:"axis"`
	Unit         string        `json:"unit"`
	Band         *Band         `json:"band"`
	Series       []ChartSeries `json:"series"`
	Status       *calc.Status  `json:"status,omitzero"`
	NoGuide      bool          `json:"noGuide"`
	PartialGuide bool          `json:"partialGuide"`
	Table        []ChartRow    `json:"table"`
}

// Band kinds.
const (
	BandPct = "pct" // ± value % of the guide
	BandPts = "pts" // ± value points from the guide
)

// Band is a chart's tolerance band around its guide line.
type Band struct {
	Kind  string  `json:"kind"`
	Value num.Num `json:"value"`
}

// ChartSeries is one line of a chart: a sex ("F", "M") or a feed type (its id,
// with Label and Sex, T8).
type ChartSeries struct {
	ID     string  `json:"id"`
	Label  string  `json:"label,omitzero"`
	Sex    dbq.Sex `json:"sex,omitzero"`
	Points []Point `json:"points"`
}

// Point is one point of a series: a week (Sapt) or a day (Date). Guide is
// absent on a series without a guide line and null where the guide has no
// figure ("– fără date în ghid").
type Point struct {
	Sapt  int        `json:"sapt,omitzero"`
	Date  *timex.Day `json:"date,omitzero"`
	Value *num.Num   `json:"value"`
	Guide **num.Num  `json:"guide,omitzero"`
}

// ChartRow is one row of a chart's screen-reader table: its x value, the
// series view's farm column (Q7), the cells by series id ("F", "M",
// "F.guide") and the reasons of null cells ("F.guide": "no_guide").
type ChartRow struct {
	Sapt    int               `json:"sapt,omitzero"`
	Date    *timex.Day        `json:"date,omitzero"`
	Farm    string            `json:"farm,omitzero"`
	Cells   Cells             `json:"cells"`
	Reasons map[string]string `json:"reasons,omitzero"`
}

// guideOf is a point's guide value on a series with a guide line: null when
// d is nil.
func guideOf(d *decimal.Decimal) **num.Num {
	g := numDec(d)
	return &g
}

// ChartStat is one item of ChartsResponse.Stats (Q9): the Păsări stats
// (CountStat, CumMortalityStat, CullsStat, TransfersStat), the Greutate
// WeighingsStat, and T8's. The interface is sealed; each item encodes as its
// own type.
type ChartStat interface{ chartStat() }

func (CountStat) chartStat()        {}
func (CumMortalityStat) chartStat() {}
func (CullsStat) chartStat()        {}
func (TransfersStat) chartStat()    {}
func (WeighingsStat) chartStat()    {}

// Stat ids (Q9).
const (
	StatDeaths       = "deaths"
	StatCumMortality = "cumMortality"
	StatCulls        = "culls"
	StatSexingErrors = "sexingErrors"
	StatSold         = "sold"
	StatTransfers    = "transfers"
	StatWeighings    = "weighings"
)

// CountStat is a count per sex over the period: deaths (mortality + culls,
// "Morți · ciclu"), sexing errors (signed), sold. A past cycle without a flock
// count has null deaths per sex without a register row, and null sexing
// errors and sales (it has no bird event, as the summary's, M3 Q10).
type CountStat struct {
	ID string `json:"id"`
	F  *int   `json:"F"`
	M  *int   `json:"M"`
}

// CumMortalityStat is the §7.6 "Mortalitate cumulată" at the period's last
// day (§5.5): % per sex (null without a base, and for a cycle without a
// flock count), the ♀ guide of that day's SAPT, its status, and the deaths
// since the cycle's start (the series' on the series view).
type CumMortalityStat struct {
	ID     string              `json:"id"`
	F      *num.Num            `json:"F"`
	M      *num.Num            `json:"M"`
	GuideF *num.Num            `json:"guideF"`
	Status *calc.Status        `json:"status,omitzero"`
	Reason string              `json:"reason,omitzero"`
	Note   string              `json:"note,omitzero"` // laying: "(ghid din intrarea în ouat)"
	Deaths httpx.SexPair[*int] `json:"deaths"`
}

// CullsStat is the culls of the period per sex, and by reason (the reasons
// with a cull, in the cull_reason order boala · schiopatare · altul). F and
// M are null for a cycle without a flock count.
type CullsStat struct {
	ID       string       `json:"id"`
	F        *int         `json:"F"`
	M        *int         `json:"M"`
	ByReason []CullReason `json:"byReason"`
}

// CullReason is one cull reason's count per sex.
type CullReason struct {
	Reason string `json:"reason"` // boala | schiopatare | altul
	F      int    `json:"F"`
	M      int    `json:"M"`
}

// TransfersStat is the birds moved into and out of the scope from outside
// it over the period (§5.4: internal moves net to 0); null per sex for a
// cycle without a flock count.
type TransfersStat struct {
	ID  string              `json:"id"`
	In  httpx.SexPair[*int] `json:"in"`
	Out httpx.SexPair[*int] `json:"out"`
}

// WeighingsStat is "Cântăriri · ciclu": the weighing days of the period and
// the latest of them, with its CV, uniformity, sample and the sample's share
// of the weighed sections' birds (100 × sample ÷ birds at the end of the
// day, %). Without a weighing Latest is null and Reason "no_weighing".
type WeighingsStat struct {
	ID          string                  `json:"id"`
	Days        int                     `json:"days"`
	Latest      *LatestWeighing         `json:"latest"`
	CV          httpx.SexPair[*num.Num] `json:"cv"`
	Unif        httpx.SexPair[*num.Num] `json:"unif"`
	Sample      httpx.SexPair[*int]     `json:"sample"`
	SampleShare httpx.SexPair[*num.Num] `json:"sampleShare"`
	Reason      string                  `json:"reason,omitzero"`
}

// LatestWeighing is the latest weighing day: the scope's bird-weighted weight
// per sex (null for a sex not weighed that day) vs the guide of SAPT − 1
// (§5.10). Status is abatere when either sex is off by more than
// tolerance.weight_pct, absent when nothing was compared; Reason is
// "no_guide" when a weighed sex has no guide figure.
type LatestWeighing struct {
	Date     timex.Day    `json:"date"`
	Sapt     int          `json:"sapt"`
	F        *num.Num     `json:"F"`
	M        *num.Num     `json:"M"`
	GuideF   *num.Num     `json:"guideF"`
	GuideM   *num.Num     `json:"guideM"`
	DiffPctF *num.Num     `json:"diffPctF"`
	DiffPctM *num.Num     `json:"diffPctM"`
	Status   *calc.Status `json:"status,omitzero"`
	Reason   string       `json:"reason,omitzero"`
}
