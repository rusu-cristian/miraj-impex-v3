package alerts

import (
	"slices"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
)

// View is where an alert list is shown: ViewHome (Acasă), ViewFarm (the farm
// summary, S4) or a ViewSection (a section summary).
type View interface{ isView() }

type viewKind int

const (
	// ViewHome is Acasă: the owner's unpriced deliveries have their own block there.
	ViewHome viewKind = iota
	// ViewFarm is the farm summary: every kind of the role, unpriced included.
	ViewFarm
)

func (viewKind) isView() {}

// ViewSection is a section summary (Q6): the lay item of the scope's hall,
// the feed and missing items of the scope's sections, no stock and no
// unpriced.
type ViewSection struct {
	HallID     uuid.UUID
	SectionIDs []uuid.UUID
}

func (ViewSection) isView() {}

// kindsOf is what a role is shown (§5.12 Roles). The vet has no De verificat
// list: its Lipsesc date rows come from MissingRows.
func kindsOf(role auth.Role) []string {
	switch role {
	case auth.Owner:
		return []string{KindLay, KindFeed, KindMissing, KindStock, KindUnpriced}
	case auth.Viewer:
		return []string{KindLay, KindFeed, KindMissing, KindStock}
	case auth.Manager:
		return []string{KindLay, KindFeed, KindStock}
	}
	return nil
}

// Items is the set's alert items for role in view: by kind (lay, feed,
// missing, stock, unpriced), each in the set's order. The slice is never nil.
func (s Set) Items(role auth.Role, v View) []Item {
	out := []Item{}
	sec, isSection := v.(ViewSection)
	for _, kind := range kindsOf(role) {
		switch {
		case kind == KindUnpriced && v != ViewFarm:
			continue // Acasă has its own block; a section has none (Q6)
		case kind == KindStock && isSection:
			continue
		}
		switch kind {
		case KindLay:
			for _, a := range s.Lay {
				if !isSection || a.HallID == sec.HallID {
					out = append(out, s.layItem(a))
				}
			}
		case KindFeed:
			for _, a := range s.Feed {
				if !isSection || slices.Contains(sec.SectionIDs, a.SectionID) {
					out = append(out, s.feedItem(a))
				}
			}
		case KindMissing:
			for _, m := range s.Missing {
				if !isSection || slices.Contains(sec.SectionIDs, m.SectionID) {
					out = append(out, s.missingItem(m))
				}
			}
		case KindStock:
			for _, a := range s.Stock {
				if it, ok := s.stockItem(a); ok {
					out = append(out, it)
				}
			}
		case KindUnpriced:
			if u := s.Unpriced; u != nil && u.Count > 0 {
				out = append(out, s.unpricedItem(*u))
			}
		}
	}
	return out
}

// HomeItems concatenates the sets' items kind by kind: every lay item of
// every farm first, in the sets' order, then every feed item, and so on (the
// S2 order).
func HomeItems(sets []Set, role auth.Role) []Item {
	per := make([][]Item, len(sets))
	for i, s := range sets {
		per[i] = s.Items(role, ViewHome)
	}
	out := []Item{}
	for _, kind := range []string{KindLay, KindFeed, KindMissing, KindStock, KindUnpriced} {
		for _, items := range per {
			for _, it := range items {
				if it.Kind == kind {
					out = append(out, it)
				}
			}
		}
	}
	return out
}

func (s Set) layItem(a LayAlert) Item {
	hall, farm := a.HallID, s.Farm.ID
	sapt, since := a.Sapt, a.Since
	value, guide, diff := num.Of(a.Pct), num.Of(a.Guide), num.Of(a.DiffPts)
	return Item{
		Kind: KindLay, Farm: s.Farm, Date: a.Day, Sapt: &sapt, Lamp: LampAbatere,
		Title:     messages.AlertLayTitle(a.Hall, a.Pct, a.Guide, a.DiffPts),
		Sub:       messages.AlertLaySub(a.Day, a.Sapt, a.Since),
		Link:      Link{Label: messages.LinkSeeProduction(), To: LinkToFarm, FarmID: &farm, Tab: tabProduction, SectionID: &hall},
		SectionID: &hall, Section: a.Hall, Value: &value, Guide: &guide, Diff: &diff, Since: &since,
	}
}

func (s Set) feedItem(a FeedAlert) Item {
	sec, farm := a.SectionID, s.Farm.ID
	sapt, sex := a.Sapt, a.Sex
	value, guide, diff := num.Of(a.G), num.Of(a.Guide), num.Of(a.DiffPct)
	return Item{
		Kind: KindFeed, Farm: s.Farm, Date: a.Day, Sapt: &sapt, Lamp: LampAbatere,
		Title:     messages.AlertFeedTitle(a.Section, a.Sex, a.G, a.Guide, a.DiffPct),
		Sub:       messages.AlertDaySub(a.Day, a.Sapt),
		Link:      Link{Label: messages.LinkSeeFeed(), To: LinkToFarm, FarmID: &farm, Tab: tabFeed, SectionID: &sec},
		SectionID: &sec, Section: a.Section, Sex: &sex, Value: &value, Guide: &guide, Diff: &diff,
	}
}

func (s Set) missingItem(m Missing) Item {
	sec, sapt := m.SectionID, m.Sapt
	it := Item{
		Kind: KindMissing, Farm: s.Farm, Date: m.Day, Sapt: &sapt, Lamp: LampLipsa,
		Sub:       messages.AlertDaySub(m.Day, m.Sapt),
		Link:      Link{Label: messages.LinkOpenSection(), To: LinkToSection, SectionID: &sec},
		SectionID: &sec, Section: m.Section, Form: m.Form, Sex: m.Sex,
	}
	if m.Form == FormFeedDaily && m.Sex != nil {
		it.Title = messages.AlertMissingFeedTitle(m.Section, *m.Sex)
	} else {
		it.Title = messages.AlertMissingDailyTitle(m.Section)
	}
	return it
}

// stockItem is false for an alert that has neither a negative stock nor a
// days-left figure with its run-out day: there is nothing to say.
func (s Set) stockItem(a StockAlert) (Item, bool) {
	farm := s.Farm.ID
	kg := num.Of(a.Kg)
	it := Item{
		Kind: KindStock, Farm: s.Farm, Date: s.Today, Lamp: LampAbatere,
		Link: Link{Label: messages.LinkOpenStock(), To: LinkToStock, FarmID: &farm},
		Type: a.Type, ForSex: a.ForSex, Value: &kg, RunOut: a.RunOut,
	}
	if a.DaysLeft != nil {
		d := num.Of(*a.DaysLeft)
		it.DaysLeft = &d
	}
	switch {
	case a.Negative:
		it.Title, it.Sub = messages.AlertStockNegativeTitle(a.Type, a.Kg), messages.AlertStockNegativeSub(s.Today)
	case a.DaysLeft != nil && a.RunOut != nil:
		it.Title, it.Sub = messages.AlertStockDaysTitle(a.Type, *a.DaysLeft), messages.AlertStockDaysSub(s.Today, *a.RunOut)
	default:
		return Item{}, false
	}
	return it, true
}

func (s Set) unpricedItem(u Unpriced) Item {
	count, kg, from, to := u.Count, num.Of(u.Kg), u.From, u.To
	return Item{
		Kind: KindUnpriced, Farm: s.Farm, Date: s.Today, Lamp: LampInfo,
		Title: messages.AlertUnpricedTitle(u.Count, u.Kg),
		Sub:   messages.AlertUnpricedSub(u.From, u.To),
		Link:  Link{Label: messages.LinkAddPrices(), To: LinkToPrices},
		Count: &count, Kg: &kg, From: &from, To: &to,
	}
}

// MissingRows is the Lipsesc date block's rows for role (the vet and the
// manager; others get none), in the set's order. A vet's row for a day
// before today is locked: the tag "blocat", no action, the manager completes
// it. Every other row has the action "Completează".
func (s Set) MissingRows(role auth.Role) []MissingRow {
	out := []MissingRow{}
	if role != auth.Vet && role != auth.Manager {
		return out
	}
	for _, m := range s.Missing {
		r := MissingRow{
			Farm: s.Farm, SectionID: m.SectionID, Section: m.Section, Form: m.Form, Sex: m.Sex,
			Date: m.Day, Sapt: m.Sapt, Alive: Alive{F: m.Alive.F, M: m.Alive.M}, Lamp: LampLipsa,
		}
		if m.LastG != nil {
			g := num.Of(*m.LastG)
			r.LastG = &g
		}
		feed := m.Form == FormFeedDaily && m.Sex != nil
		switch {
		case role == auth.Vet && m.Day.Before(s.Today):
			r.Locked, r.Tag = true, messages.MissingLockedTag()
			r.Sub = messages.MissingLockedSub(m.Day, m.Sapt)
		case feed:
			r.Action = messages.MissingAction()
			r.Sub = messages.MissingFeedSub(m.Day, m.Sapt, *m.Sex, aliveOf(m, *m.Sex), m.LastG)
		default:
			r.Action = messages.MissingAction()
			r.Sub = messages.MissingDailySub(m.Day, m.Sapt, m.Alive.F, m.Alive.M)
		}
		if feed {
			r.Title = messages.MissingFeedTitle(m.Section, *m.Sex)
		} else {
			r.Title = messages.MissingDailyTitle(m.Section)
		}
		out = append(out, r)
	}
	return out
}

func aliveOf(m Missing, sex dbq.Sex) int {
	if sex == dbq.SexF {
		return m.Alive.F
	}
	return m.Alive.M
}
