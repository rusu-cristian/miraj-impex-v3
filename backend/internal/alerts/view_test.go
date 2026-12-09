package alerts_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

var (
	hall6 = uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
	sec3  = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	farmA = alerts.FarmRef{ID: uuid.MustParse("00000000-0000-0000-0000-00000000f001"), Name: "Hîrbovăț"}
	farmB = alerts.FarmRef{ID: uuid.MustParse("00000000-0000-0000-0000-00000000f002"), Name: "Telița"}
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// board is Hîrbovăț as of 18.11.2026 with one alert of every kind: the S4
// "De verificat" rows (H5, H6, H7.1 ♀, H7.2 ♀, unpriced) plus a feed and a
// stock alert.
func board() alerts.Set {
	f := dbq.SexF
	runOut := day(22)
	return alerts.Set{
		Farm: farmA, Today: day(18),
		Lay: []alerts.LayAlert{
			{HallID: hall, Hall: "H5", Day: day(18), Sapt: 59, Pct: d("45.3"), Guide: d("57.6"), DiffPts: d("-12.3"), Since: day(1)},
			{HallID: hall6, Hall: "H6", Day: day(18), Sapt: 59, Pct: d("34.9"), Guide: d("57.6"), DiffPts: d("-22.7"), Since: day(1)},
		},
		Feed: []alerts.FeedAlert{{SectionID: sec3, Section: "H5.2", Sex: dbq.SexM, Day: day(18), Sapt: 59, G: d("173"), Guide: d("156"), DiffPct: d("10.9")}},
		Missing: []alerts.Missing{
			{SectionID: sec1, Section: "H7.1", Form: alerts.FormFeedDaily, Sex: &f, Day: day(13), Sapt: 58, Alive: calc.PerSex[int]{F: 4224}, LastG: dec("155")},
			{SectionID: sec2, Section: "H7.2", Form: alerts.FormFeedDaily, Sex: &f, Day: day(13), Sapt: 58, Alive: calc.PerSex[int]{F: 2691}},
		},
		Stock:    []alerts.StockAlert{{Type: "Breeder 2", Kg: d("900"), DaysLeft: dec("3.8"), RunOut: &runOut}},
		Unpriced: &alerts.Unpriced{Count: 4, Kg: d("18160"), From: timex.MustDay(2026, time.February, 17), To: day(12)},
	}
}

func kinds(items []alerts.Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.Kind)
	}
	return out
}

// TestItemsByRoleAndView: the kinds each role sees in each view (§5.12, Q5,
// Q6), and nothing for the vet.
func TestItemsByRoleAndView(t *testing.T) {
	s := board()
	farm := []string{"lay", "lay", "feed", "missing", "missing", "stock", "unpriced"}
	home := []string{"lay", "lay", "feed", "missing", "missing", "stock"}
	section := alerts.ViewSection{HallID: hall, SectionIDs: []uuid.UUID{sec3}}
	for _, c := range []struct {
		role auth.Role
		view alerts.View
		want []string
	}{
		{auth.Owner, alerts.ViewFarm, farm},
		{auth.Owner, alerts.ViewHome, home},
		{auth.Owner, section, []string{"lay", "feed"}},
		{auth.Viewer, alerts.ViewFarm, home},
		{auth.Viewer, alerts.ViewHome, home},
		{auth.Manager, alerts.ViewFarm, []string{"lay", "lay", "feed", "stock"}},
		{auth.Manager, alerts.ViewHome, []string{"lay", "lay", "feed", "stock"}},
		{auth.Manager, section, []string{"lay", "feed"}},
		{auth.Vet, alerts.ViewFarm, []string{}},
		{auth.Vet, alerts.ViewHome, []string{}},
		{auth.Vet, section, []string{}},
	} {
		require.Equal(t, c.want, kinds(s.Items(c.role, c.view)), "%s %T %v", c.role, c.view, c.view)
	}
}

// TestSectionViewScope: a section's view keeps its hall's lay item and its
// own feed and missing items, whichever other halls and sections alert.
func TestSectionViewScope(t *testing.T) {
	s := board()
	items := s.Items(auth.Owner, alerts.ViewSection{HallID: hall6, SectionIDs: []uuid.UUID{sec1, sec2}})
	require.Equal(t, []string{"lay", "missing", "missing"}, kinds(items))
	require.Equal(t, "H6", items[0].Section)
	require.Equal(t, hall6, *items[0].SectionID)
}

// TestFarmItemsBoardStrings: the S4 "De verificat" rows of the owner, in order.
func TestFarmItemsBoardStrings(t *testing.T) {
	s := board()
	s.Feed, s.Stock = nil, nil
	var got [][3]string
	for _, it := range s.Items(auth.Owner, alerts.ViewFarm) {
		got = append(got, [3]string{it.Title, it.Sub, it.Link.Label})
	}
	require.Equal(t, [][3]string{
		{"H5 · ouat 45,3% · ghid 57,6% · −12,3 pct", "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026", "Vezi producția"},
		{"H6 · ouat 34,9% · ghid 57,6% · −22,7 pct", "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026", "Vezi producția"},
		{"H7.1 · hrană ♀ – lipsă", "13.11.2026 · SAPT 58", "Deschide secțiunea"},
		{"H7.2 · hrană ♀ – lipsă", "13.11.2026 · SAPT 58", "Deschide secțiunea"},
		{"Hrană · 4 livrări fără preț · 18\u202f160 kg", "17.02–12.11.2026 · așteaptă prețul", "Adaugă prețurile"},
	}, got)
}

// TestItemWire: the JSON of a lay item and an unpriced item: full-precision
// numbers, optional keys left out, no lei key on the unpriced one.
func TestItemWire(t *testing.T) {
	items := board().Items(auth.Owner, alerts.ViewFarm)
	lay, unpriced := items[0], items[len(items)-1]
	b, err := json.Marshal(lay)
	require.NoError(t, err)
	require.JSONEq(t, `{"kind":"lay","farm":{"id":"`+farmA.ID.String()+`","name":"Hîrbovăț"},"date":"2026-11-18","sapt":59,"lamp":"abatere",
		"title":"H5 · ouat 45,3% · ghid 57,6% · −12,3 pct","sub":"18.11.2026 · SAPT 59 · sub ghid din 01.11.2026",
		"link":{"label":"Vezi producția","to":"farm","farmId":"`+farmA.ID.String()+`","tab":"productie","sectionId":"`+hall.String()+`"},
		"sectionId":"`+hall.String()+`","section":"H5","value":45.3,"guide":57.6,"diff":-12.3,"since":"2026-11-01"}`, string(b))
	b, err = json.Marshal(unpriced)
	require.NoError(t, err)
	require.JSONEq(t, `{"kind":"unpriced","farm":{"id":"`+farmA.ID.String()+`","name":"Hîrbovăț"},"date":"2026-11-18","lamp":"informatie",
		"title":"Hrană · 4 livrări fără preț · 18\u202f160 kg","sub":"17.02–12.11.2026 · așteaptă prețul","link":{"label":"Adaugă prețurile","to":"prices"},
		"count":4,"kg":18160,"from":"2026-02-17","to":"2026-11-12"}`, string(b))
}

// TestHomeItemsKindMajor: the S2 order, all lay items of every farm first,
// then the other kinds, farms in the caller's order.
func TestHomeItemsKindMajor(t *testing.T) {
	a, b := board(), board()
	b.Farm = farmB
	b.Feed, b.Stock = nil, nil
	var got []string
	for _, it := range alerts.HomeItems([]alerts.Set{a, b}, auth.Owner) {
		got = append(got, it.Kind+" "+it.Farm.Name)
	}
	require.Equal(t, []string{
		"lay Hîrbovăț", "lay Hîrbovăț", "lay Telița", "lay Telița",
		"feed Hîrbovăț",
		"missing Hîrbovăț", "missing Hîrbovăț", "missing Telița", "missing Telița",
		"stock Hîrbovăț",
	}, got, "the unpriced items are not on Acasă")
}

// TestMissingRowsByRole: a vet's past day is locked, today's is not; the manager's
// rows are never locked; the sub carries "ieri g" only when the day before has one.
func TestMissingRowsByRole(t *testing.T) {
	s := board()
	f := dbq.SexF
	s.Missing = append(s.Missing,
		alerts.Missing{SectionID: sec1, Section: "H7.1", Form: alerts.FormFeedDaily, Sex: &f, Day: day(18), Sapt: 59, Alive: calc.PerSex[int]{F: 4200}},
		alerts.Missing{SectionID: sec3, Section: "H5.2", Form: alerts.FormDaily, Day: day(18), Sapt: 59, Alive: calc.PerSex[int]{F: 4224, M: 120}},
	)

	vet := s.MissingRows(auth.Vet)
	require.Len(t, vet, 4)
	require.Equal(t, alerts.MissingRow{
		Farm: farmA, SectionID: sec1, Section: "H7.1", Form: "feed-daily", Sex: &f, Date: day(13), Sapt: 58,
		Alive: alerts.Alive{F: 4224}, LastG: vet[0].LastG, Lamp: "lipsa", Locked: true, Tag: "blocat",
		Title: "H7.1 · Hrană zilnică ♀ găini", Sub: "13.11.2026 · SAPT 58 · zi trecută · o completează managerul",
	}, vet[0])
	require.False(t, vet[2].Locked)
	require.Equal(t, "Completează", vet[2].Action)
	require.Empty(t, vet[2].Tag)
	require.Equal(t, "13.11.2026 · SAPT 58 · zi trecută · o completează managerul", vet[1].Sub, "a locked row names no alive count")

	mgr := s.MissingRows(auth.Manager)
	require.Len(t, mgr, 4)
	for _, r := range mgr {
		require.False(t, r.Locked)
		require.Equal(t, "Completează", r.Action)
	}
	require.Equal(t, "13.11.2026 · SAPT 58 · ♀ 4\u202f224 în viață · ieri 155 g", mgr[0].Sub)
	require.Equal(t, "13.11.2026 · SAPT 58 · ♀ 2\u202f691 în viață", mgr[1].Sub, "no typed g the day before")
	require.Equal(t, "H5.2 · Zilnic", mgr[3].Title)
	require.Equal(t, "18.11.2026 · SAPT 59 · ♀ 4\u202f224 · ♂ 120 în viață", mgr[3].Sub)
	require.Nil(t, mgr[3].Sex)
}

// TestViewsNeverNil: every list is a JSON array, also for an empty set or a
// role without any.
func TestViewsNeverNil(t *testing.T) {
	empty := alerts.Set{Farm: farmB, Today: day(18)}
	for _, role := range []auth.Role{auth.Owner, auth.Manager, auth.Vet, auth.Viewer} {
		require.NotNil(t, empty.Items(role, alerts.ViewFarm), role)
		require.NotNil(t, empty.MissingRows(role), role)
		require.NotNil(t, alerts.HomeItems(nil, role), role)
	}
	require.NotNil(t, board().MissingRows(auth.Owner), "an owner has no Lipsesc date rows")
	require.Empty(t, board().MissingRows(auth.Viewer))
}
