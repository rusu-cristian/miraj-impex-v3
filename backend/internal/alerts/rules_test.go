package alerts_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/alerts"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

func dec(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }
func day(d int) timex.Day           { return timex.MustDay(2026, 11, d) }
func sapt(timex.Day) int            { return 59 }

var (
	sec1 = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	sec2 = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	hall = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
)

func row(sec uuid.UUID, code string, sex dbq.Sex, d, start, end int, mort, fed bool, g string) alerts.SectionSexDay {
	r := alerts.SectionSexDay{SectionID: sec, Code: code, Sex: sex, Day: day(d), AliveStart: start, AliveEnd: end, MortalityEntered: mort, Fed: fed}
	if g != "" {
		r.G = dec(g)
	}
	return r
}

func TestHasBirds(t *testing.T) {
	require.True(t, alerts.HasBirds(1, 1))
	require.False(t, alerts.HasBirds(0, 5), "arrival day")
	require.False(t, alerts.HasBirds(5, 0), "emptying day")
}

func keyOf(m alerts.Missing) string {
	s := m.Day.String() + " " + m.Section + " " + m.Form
	if m.Sex != nil {
		s += " " + string(*m.Sex)
	}
	return s
}

func TestMissingRows(t *testing.T) {
	F, M := dbq.SexF, dbq.SexM
	cases := []struct {
		name    string
		days    []alerts.SectionSexDay
		from    int
		today   int
		todayIn bool
		want    []string
	}{
		{"emptying and arrival days are not missing", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 14, 100, 0, false, false, ""),
			row(sec1, "H7.1", M, 14, 10, 0, false, false, ""),
			row(sec2, "H7.2", F, 14, 0, 100, false, false, ""),
		}, 11, 18, true, nil},
		{"zilnic missing on one sex is one row", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 13, 10, 10, false, true, "1"),
			row(sec1, "H7.1", M, 13, 5, 5, false, true, "1"),
		}, 11, 18, true, []string{"2026-11-13 H7.1 daily"}},
		{"zilnic one sex entered one without", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 13, 10, 10, true, true, "1"),
			row(sec1, "H7.1", M, 13, 5, 5, false, true, "1"),
		}, 11, 18, true, []string{"2026-11-13 H7.1 daily"}},
		{"today excluded before the hour", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 18, 10, 10, false, false, ""),
		}, 11, 18, false, nil},
		{"today included after the hour", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 18, 10, 10, true, false, ""),
		}, 11, 18, true, []string{"2026-11-18 H7.1 feed-daily F"}},
		{"days before from are never rows", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 10, 10, 10, false, false, ""),
		}, 11, 18, true, nil},
		{"mixed order: day desc, section, zilnic, hrana, F before M", []alerts.SectionSexDay{
			row(sec1, "H7.1", F, 12, 10, 10, true, false, ""),
			row(sec1, "H7.1", M, 12, 10, 10, true, false, ""),
			row(sec2, "H7.2", F, 12, 10, 10, false, true, ""),
			row(sec1, "H7.1", F, 13, 10, 10, false, false, ""),
			row(sec1, "H7.1", M, 13, 10, 10, true, false, ""),
			row(sec2, "H7.2", M, 13, 10, 10, true, false, ""),
		}, 11, 18, true, []string{
			"2026-11-13 H7.1 daily",
			"2026-11-13 H7.1 feed-daily F",
			"2026-11-13 H7.1 feed-daily M",
			"2026-11-13 H7.2 feed-daily M",
			"2026-11-12 H7.1 feed-daily F",
			"2026-11-12 H7.1 feed-daily M",
			"2026-11-12 H7.2 daily",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, m := range alerts.MissingRows(c.days, day(c.from), day(c.today), c.todayIn, sapt) {
				got = append(got, keyOf(m))
			}
			require.Equal(t, c.want, got)
		})
	}
}

func TestMissingRowsFigures(t *testing.T) {
	F := dbq.SexF
	days := []alerts.SectionSexDay{
		row(sec1, "H7.1", F, 12, 4300, 4300, true, true, "155"),
		row(sec1, "H7.1", F, 13, 4224, 4224, true, false, ""),
		row(sec2, "H7.2", F, 12, 2700, 2700, true, true, ""), // migrated kg-only: no typed g
		row(sec2, "H7.2", F, 13, 2691, 2691, true, false, ""),
	}
	got := alerts.MissingRows(days, day(11), day(18), true, sapt)
	require.Len(t, got, 2)
	require.Equal(t, 4224, got[0].Alive.F)
	require.Zero(t, got[0].Alive.M)
	require.Equal(t, "155", got[0].LastG.String())
	require.Equal(t, 59, got[0].Sapt)
	require.Nil(t, got[1].LastG, "no typed g the day before")
}

func TestLaySince(t *testing.T) {
	guide := func(d timex.Day) *decimal.Decimal {
		if d == day(5) {
			return nil
		}
		return dec("57.6")
	}
	hd := func(d, eggs int, lay string) alerts.HallDay {
		h := alerts.HallDay{HallID: hall, Code: "H5", Day: day(d), EggRows: eggs}
		if lay != "" {
			h.Lay = dec(lay)
		}
		return h
	}
	tol := decimal.NewFromInt(3)
	cases := []struct {
		name     string
		days     []alerts.HallDay
		since    int // 0 = nil
		needMore bool
	}{
		{"broken by a day without eggs", []alerts.HallDay{hd(18, 1, "45"), hd(17, 1, "46"), hd(16, 0, ""), hd(15, 1, "40")}, 17, false},
		{"broken by an in-band day", []alerts.HallDay{hd(18, 1, "45"), hd(17, 1, "55"), hd(16, 1, "40")}, 18, false},
		{"exactly at the tolerance is in band", []alerts.HallDay{hd(18, 1, "54.6"), hd(17, 1, "40")}, 0, false},
		{"broken by a missing guide", []alerts.HallDay{hd(7, 1, "45"), hd(6, 1, "45"), hd(5, 1, "45"), hd(4, 1, "45")}, 6, false},
		{"run reaches the chunk edge", []alerts.HallDay{hd(18, 1, "45"), hd(17, 1, "45")}, 17, true},
		{"today not below", []alerts.HallDay{hd(18, 1, "57"), hd(17, 1, "40")}, 0, false},
		{"no days", nil, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			since, more := alerts.LaySince(c.days, guide, tol)
			if c.since == 0 {
				require.Nil(t, since)
			} else {
				require.NotNil(t, since)
				require.Equal(t, day(c.since), *since)
			}
			require.Equal(t, c.needMore, more)
		})
	}
}

func TestLayAlerts(t *testing.T) {
	h6 := uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
	h7 := uuid.MustParse("00000000-0000-0000-0000-0000000000a3")
	halls := []alerts.HallDay{
		{HallID: hall, Code: "H5", Day: day(18), EggRows: 2, Lay: dec("45.3")},
		{HallID: h6, Code: "H6", Day: day(18), EggRows: 2, Lay: dec("34.9")},
		{HallID: h7, Code: "H7", Day: day(18), EggRows: 0, Lay: dec("10")},
	}
	since := map[uuid.UUID]timex.Day{hall: day(1), h6: day(1)}
	tol := decimal.NewFromInt(3)

	got := alerts.LayAlerts(day(18), 59, halls, dec("57.6"), tol, since)
	require.Len(t, got, 2, "H7 has no egg rows")
	require.Equal(t, "H5", got[0].Hall)
	require.Equal(t, "-12.3", got[0].DiffPts.String())
	require.Equal(t, day(1), got[0].Since)
	require.Equal(t, "H6", got[1].Hall)

	require.Empty(t, alerts.LayAlerts(day(18), 59, halls, nil, tol, since), "no guide figure")
	require.Empty(t, alerts.LayAlerts(day(18), 59, halls[:1], dec("48.3"), tol, since), "exactly at the tolerance is no alert")
}

func TestFeedAlerts(t *testing.T) {
	F, M := dbq.SexF, dbq.SexM
	guide := calc.PerSex[*decimal.Decimal]{F: dec("100"), M: dec("100")}
	tol := decimal.NewFromInt(10)
	secs := []alerts.SectionSexDay{
		row(sec1, "H1.1", F, 18, 10, 10, true, true, "110"),   // +10,0%: no alert
		row(sec1, "H1.1", M, 18, 10, 10, true, true, "110.1"), // +10,1%: alert
		row(sec2, "H1.2", F, 18, 10, 10, true, true, "85"),    // alert
		row(sec2, "H1.2", M, 18, 10, 10, true, true, ""),      // kg-only: skipped
	}
	got := alerts.FeedAlerts(day(18), 59, secs, guide, tol)
	require.Len(t, got, 2)
	require.Equal(t, "H1.1", got[0].Section)
	require.Equal(t, M, got[0].Sex)
	require.Equal(t, "H1.2", got[1].Section)
	require.Equal(t, "-15", got[1].DiffPct.String())

	// Same section, both sexes off: ♀ before ♂ in tree order.
	both := []alerts.SectionSexDay{
		row(sec1, "H1.1", M, 18, 10, 10, true, true, "50"),
		row(sec1, "H1.1", F, 18, 10, 10, true, true, "50"),
	}
	got = alerts.FeedAlerts(day(18), 59, both, guide, tol)
	require.Equal(t, []dbq.Sex{F, M}, []dbq.Sex{got[0].Sex, got[1].Sex})

	// Emptying day and missing guide.
	require.Empty(t, alerts.FeedAlerts(day(18), 59, []alerts.SectionSexDay{row(sec1, "H1.1", F, 18, 10, 0, true, true, "50")}, guide, tol))
	require.Empty(t, alerts.FeedAlerts(day(18), 59, secs, calc.PerSex[*decimal.Decimal]{}, tol))
}

func TestStockAlerts(t *testing.T) {
	min := decimal.NewFromInt(5)
	item := func(name, kg, avg string) calc.StockItem {
		k, a := decimal.RequireFromString(kg), decimal.RequireFromString(avg)
		return calc.StockItem{
			Stock:    calc.Stock{FeedTypeID: uuid.New(), Name: name, Kg: k},
			AvgDaily: a,
			Left:     calc.DaysLeft(k, a, day(18), min),
		}
	}
	items := []calc.StockItem{
		item("A exact", "500", "100"),      // 5,0 days
		item("B low", "490", "100"),        // 4,9 days
		item("C negative", "-1240", "100"), // below 0
		item("D idle", "10", "0"),          // no consumption: Oprit
	}
	got := alerts.StockAlerts(items, nil)
	require.Len(t, got, 2)
	require.Equal(t, "B low", got[0].Type)
	require.False(t, got[0].Negative)
	require.Equal(t, "4.9", got[0].DaysLeft.String())
	require.Equal(t, "C negative", got[1].Type)
	require.True(t, got[1].Negative)
	require.Equal(t, day(18), *got[1].RunOut)

	named := alerts.StockAlerts(items[1:2], func(uuid.UUID) (string, *string) { s := "F"; return "Breeder 2", &s })
	require.Equal(t, "Breeder 2", named[0].Type)
	require.Equal(t, "F", *named[0].ForSex)
}
