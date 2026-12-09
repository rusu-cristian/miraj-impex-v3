package alerts

import (
	"sort"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// HasBirds reports birds at the start and the end of the day (§5.11): the
// arrival day (start 0) and the emptying day (end 0) are not missing.
func HasBirds(start, end int) bool { return start > 0 && end > 0 }

type secDay struct {
	day timex.Day
	sec uuid.UUID
}

// MissingRows lists the §5.11 gaps of days (input order is hall and section
// tree order; it must include the day before from, for LastG). Days before
// from and after today are never rows; today only when todayIn. Order: day
// descending, section in input order, Zilnic before Hrană, ♀ before ♂.
func MissingRows(days []SectionSexDay, from, today timex.Day, todayIn bool, sapt func(timex.Day) int) []Missing {
	type cell struct{ f, m *SectionSexDay }
	cells := map[secDay]*cell{}
	order := map[uuid.UUID]int{}
	var keys []secDay
	for i := range days {
		d := &days[i]
		if _, ok := order[d.SectionID]; !ok {
			order[d.SectionID] = len(order)
		}
		k := secDay{d.Day, d.SectionID}
		c := cells[k]
		if c == nil {
			c = &cell{}
			cells[k] = c
			keys = append(keys, k)
		}
		if d.Sex == dbq.SexF {
			c.f = d
		} else {
			c.m = d
		}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if c := keys[i].day.Compare(keys[j].day); c != 0 {
			return c > 0
		}
		return order[keys[i].sec] < order[keys[j].sec]
	})

	var out []Missing
	for _, k := range keys {
		if k.day.Before(from) || k.day.After(today) || (k.day == today && !todayIn) {
			continue
		}
		c := cells[k]
		first := c.f
		if first == nil {
			first = c.m
		}
		daily := false
		for _, s := range []*SectionSexDay{c.f, c.m} {
			if s != nil && HasBirds(s.AliveStart, s.AliveEnd) && !s.MortalityEntered {
				daily = true
			}
		}
		if daily {
			var alive calc.PerSex[int]
			if c.f != nil {
				alive.F = c.f.AliveEnd
			}
			if c.m != nil {
				alive.M = c.m.AliveEnd
			}
			out = append(out, Missing{SectionID: k.sec, Section: first.Code, Form: FormDaily, Day: k.day, Sapt: sapt(k.day), Alive: alive})
		}
		for _, s := range []*SectionSexDay{c.f, c.m} {
			if s == nil || !HasBirds(s.AliveStart, s.AliveEnd) || s.Fed {
				continue
			}
			sex := s.Sex
			m := Missing{SectionID: k.sec, Section: s.Code, Form: FormFeedDaily, Sex: &sex, Day: k.day, Sapt: sapt(k.day)}
			if sex == dbq.SexF {
				m.Alive.F = s.AliveEnd
			} else {
				m.Alive.M = s.AliveEnd
			}
			if p := cells[secDay{k.day.AddDays(-1), k.sec}]; p != nil {
				prev := p.f
				if sex != dbq.SexF {
					prev = p.m
				}
				if prev != nil && prev.G != nil {
					g := *prev.G
					m.LastG = &g
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// layBelow is the strict "lay − guide < −tol" of the tile lamp.
func layBelow(lay, guide *decimal.Decimal, tolPts decimal.Decimal) bool {
	diff := calc.DiffPts(lay, guide)
	return diff != nil && diff.LessThan(tolPts.Neg())
}

// LaySince walks one hall's days, newest first, from today back (M8-D7): a
// day continues the run only with egg rows, a guide figure and a lay below
// the guide by more than tolPts. since is the oldest day of the run, nil
// when today itself is not in it. needMore is true when the run reaches the
// oldest supplied day, so the caller reads an older chunk.
func LaySince(days []HallDay, guide func(timex.Day) *decimal.Decimal, tolPts decimal.Decimal) (since *timex.Day, needMore bool) {
	for i, d := range days {
		if d.EggRows <= 0 || !layBelow(d.Lay, guide(d.Day), tolPts) {
			return since, false
		}
		day := d.Day
		since = &day
		if i == len(days)-1 {
			needMore = true
		}
	}
	return since, needMore
}

// LayAlerts is every hall of today with egg rows and a lay below the guide by
// more than tolPts, in the input (hall tree) order. A hall without a since
// entry starts today.
func LayAlerts(today timex.Day, sapt int, halls []HallDay, guideToday *decimal.Decimal, tolPts decimal.Decimal, since map[uuid.UUID]timex.Day) []LayAlert {
	var out []LayAlert
	for _, h := range halls {
		if h.EggRows <= 0 || !layBelow(h.Lay, guideToday, tolPts) {
			continue
		}
		s, ok := since[h.HallID]
		if !ok {
			s = today
		}
		out = append(out, LayAlert{
			HallID: h.HallID, Hall: h.Code, Day: today, Sapt: sapt,
			Pct: *h.Lay, Guide: *guideToday, DiffPts: *calc.DiffPts(h.Lay, guideToday), Since: s,
		})
	}
	return out
}

// FeedAlerts is every section × sex of today with birds and a typed g more
// than tolPct off the guide, exactly as the tile lamp (feedOff). Order: input
// (tree), ♀ before ♂.
func FeedAlerts(today timex.Day, sapt int, secs []SectionSexDay, guide calc.PerSex[*decimal.Decimal], tolPct decimal.Decimal) []FeedAlert {
	var out []FeedAlert
	for _, sex := range []dbq.Sex{dbq.SexF, dbq.SexM} {
		g := guide.F
		if sex == dbq.SexM {
			g = guide.M
		}
		if g == nil {
			continue
		}
		for _, s := range secs {
			if s.Sex != sex || !HasBirds(s.AliveStart, s.AliveEnd) || s.G == nil {
				continue
			}
			dev := calc.DeviationPct(s.G, g)
			if st, ok := calc.StatusOf(dev, tolPct); !ok || st != calc.Abatere {
				continue
			}
			out = append(out, FeedAlert{SectionID: s.SectionID, Section: s.Code, Sex: sex, Day: today, Sapt: sapt, G: *s.G, Guide: *g, DiffPct: *dev})
		}
	}
	// Tree order first, then ♀ before ♂ within a section: restore the input order.
	pos := map[uuid.UUID]int{}
	for _, s := range secs {
		if _, ok := pos[s.SectionID]; !ok {
			pos[s.SectionID] = len(pos)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return pos[out[i].SectionID] < pos[out[j].SectionID] })
	return out
}

// StockAlerts is every item whose days-left lamp is Abatere (§5.8), in the
// input order. names gives a feed type's name and for_sex text; nil uses the
// item's own.
func StockAlerts(items []calc.StockItem, names func(uuid.UUID) (string, *string)) []StockAlert {
	var out []StockAlert
	for _, it := range items {
		if it.Left.Lamp != calc.Abatere {
			continue
		}
		name, forSex := it.Name, it.ForSexText()
		if names != nil {
			name, forSex = names(it.FeedTypeID)
		}
		out = append(out, StockAlert{
			Type: name, ForSex: forSex, Kg: it.Kg, DaysLeft: it.Left.Days, RunOut: it.Left.RunOut,
			Negative: it.Kg.IsNegative(),
		})
	}
	return out
}
