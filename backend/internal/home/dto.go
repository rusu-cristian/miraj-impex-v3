// Package home serves GET /api/home, Acasă (SPEC §7.7, M8): the blocks of
// each role in the §7.7 order. Build takes a dbq.DBTX and the day and instant
// explicitly (ARC-6); Service runs it in one read-only snapshot. Everything
// beyond the §7.7 block names is (proposed), see the M8 plan.
package home

import (
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/farms"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/reports"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/series"
)

// Response is a body of GET /api/home: OwnerHome, ManagerHome, VetHome,
// ViewerHome or NoFarmHome (M8-D4). The interface is sealed (its method is
// unexported), as reports.FeedBody; each body encodes as its own type. Only
// OwnerHome has an unpriced field: the others cannot hold a price.
type Response interface{ homeResponse() }

func (OwnerHome) homeResponse()   {}
func (ManagerHome) homeResponse() {}
func (VetHome) homeResponse()     {}
func (ViewerHome) homeResponse()  {}
func (NoFarmHome) homeResponse()  {}

// OwnerHome is Acasă for the owner: header, track, De verificat, Livrări fără
// preț, Stoc and the farms.
type OwnerHome struct {
	Role     auth.Role          `json:"role"`
	Header   string             `json:"header"`
	Track    *series.HomeTrack  `json:"track"` // null without an active series
	Alerts   AlertsBlock        `json:"alerts"`
	Unpriced UnpricedBlock      `json:"unpriced"`
	Stock    []reports.StockRow `json:"stock"`
	Farms    []farms.FarmCard   `json:"farms"`
	AsOf     timex.LocalTime    `json:"asOf"`
}

// ManagerHome is Acasă for a manager: header, De verificat, Lipsesc date,
// Hrană (zile rămase), the entry keys and Introdus azi.
type ManagerHome struct {
	Role      auth.Role            `json:"role"`
	Header    string               `json:"header"`
	Alerts    AlertsBlock          `json:"alerts"`
	Missing   MissingBlock         `json:"missing"`
	FeedDays  []reports.StockRow   `json:"feedDays"`
	EntryKeys []EntryKey           `json:"entryKeys"`
	Today     []entries.TodayGroup `json:"today"`
	AsOf      timex.LocalTime      `json:"asOf"`
}

// VetHome is Acasă for a vet: header, Lipsesc date, the entry keys and
// Introdus azi. No alerts, stock, unpriced or farms (D200).
type VetHome struct {
	Role      auth.Role            `json:"role"`
	Header    string               `json:"header"`
	Missing   MissingBlock         `json:"missing"`
	EntryKeys []EntryKey           `json:"entryKeys"`
	Today     []entries.TodayGroup `json:"today"`
	AsOf      timex.LocalTime      `json:"asOf"`
}

// ViewerHome is Acasă for a viewer: the owner's layout without Livrări fără
// preț (D89).
type ViewerHome struct {
	Role   auth.Role          `json:"role"`
	Header string             `json:"header"`
	Track  *series.HomeTrack  `json:"track"` // null without an active series
	Alerts AlertsBlock        `json:"alerts"`
	Stock  []reports.StockRow `json:"stock"`
	Farms  []farms.FarmCard   `json:"farms"`
	AsOf   timex.LocalTime    `json:"asOf"`
}

// NoFarmHome is Acasă of a non-owner without a farm (D88): the date and the
// no-access text.
type NoFarmHome struct {
	Role   auth.Role       `json:"role"`
	Header string          `json:"header"`
	Empty  alerts.Empty    `json:"empty"`
	AsOf   timex.LocalTime `json:"asOf"`
}

// AlertsBlock is De verificat: the sub line, the items and, when there are
// none, the empty text.
type AlertsBlock struct {
	Sub   string        `json:"sub"`
	Items []alerts.Item `json:"items"`
	Empty *alerts.Empty `json:"empty,omitzero"`
}

// MissingBlock is Lipsesc date: the sub line, the rows and, when there are
// none, the empty text.
type MissingBlock struct {
	Sub   string              `json:"sub"`
	Rows  []alerts.MissingRow `json:"rows"`
	Empty *alerts.Empty       `json:"empty,omitzero"`
}

// UnpricedBlock is the owner's Livrări fără preț: counts and kg, never lei.
// With no unpriced delivery the count and kg are 0, From is null and Note is
// "Toate livrările au preț.".
type UnpricedBlock struct {
	Count  int            `json:"count"`
	Kg     num.Num        `json:"kg"`
	From   *timex.Day     `json:"from"`
	Note   string         `json:"note"`
	ByType []UnpricedType `json:"byType"` // by farm, then feed type
}

// UnpricedType is the unpriced deliveries of one feed type of one farm.
type UnpricedType struct {
	Farm   string   `json:"farm"`
	Type   string   `json:"type"`
	ForSex *dbq.Sex `json:"forSex"` // null = ambele sexe
	Count  int      `json:"count"`
	Kg     num.Num  `json:"kg"`
}

// The entry keys of Intrări (D65, Q14).
const (
	KeyDaily     = "daily"
	KeyFeedDaily = "feed-daily"
	KeyWeighing  = "weighing"
	KeyTransfer  = "transfer"
	KeySale      = "sale"
	KeyDelivery  = "delivery"
)

// EntryKey is one key of the Intrări block. A disabled key carries the reason
// (the empty farm's note).
type EntryKey struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Hint    string `json:"hint"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitzero"`
}
