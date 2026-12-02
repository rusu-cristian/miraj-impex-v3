package periodtable

import (
	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// The per-tab cell strategy (plan M6-D4, carry-forward ARC-2). Build
// resolves the view, its scope and period, pages, reads the leaf query once
// and rolls it up per shown scope (the view's scope, plus one per detail
// group); a tab only says which groups it shows, how it fills one row of one
// scope, and its notes. Each tab lives in its own file (tab_rezumat.go,
// tab_pasari.go, …) and registers itself with registerTab from an init
// function, so a new tab never edits this file or build.go.

// Tab names (§7.4 `tab`), in the order of the tab bar.
const (
	tabRezumat   = "rezumat"
	tabPasari    = "pasari"
	tabHrana     = "hrana"
	tabGreutate  = "greutate"
	tabProductie = "productie"
)

// tabNames are the tabs `tab` may name.
var tabNames = []string{tabRezumat, tabPasari, tabHrana, tabGreutate, tabProductie}

// layingTabs are the tabs a growth cycle doesn't have (§7.4 "productie
// (laying only)"): Build refuses them with ErrTabNotForCycle.
var layingTabs = []string{tabProductie}

// tab is one PeriodTable tab.
//   - groups are its column groups for one group set (the view's scope, or one
//     detail scope), with unsuffixed ids and leaf ids and Scope "farm": Build
//     suffixes a detail set's ids with "@{code}" and sets its Scope, Label and
//     EmptySince. A group whose figures are an egg unit's (a compartment shows
//     its hall's, Q5) has Record ChipEggs: that is how Build knows to mark
//     a compartment's rows "hall_eggs".
//   - cells writes one row of one scope through w, with unsuffixed keys
//     (w adds the suffix and drops the keys of groups not shown). A level
//     cell (alive, % cumulat, găini) goes through w.level, so that it is
//     null with "empty_since:…" once the scope is emptied (D7).
//   - notes are the tab's table notes for the view (c is the view's set).
type tab interface {
	groups(c tabCtx) []Group
	cells(w *cellWriter, a acc, r rowCtx)
	notes(c tabCtx) []string
}

// tabs are the registered tabs by name.
var tabs = map[string]tab{}

// registerTab makes t the tab called name. It is meant for init functions;
// a name registered twice is a programming error.
func registerTab(name string, t tab) {
	if _, ok := tabs[name]; ok {
		panic("periodtable: tab " + name + " registered twice")
	}
	tabs[name] = t
}

// tabCtx is what a tab knows of the page and of one group set.
type tabCtx struct {
	view    string // farm | section | series
	variant variant
	// scope is the group set's scope: the view's (KindFarm, KindHall,
	// KindCompartment, KindSection, KindSeries) or a detail group's.
	scope ScopeKind
	// detail is true for a detail group set (detail=halls|sections), false
	// for the view's own groups.
	detail bool
	// hall is the hall code of a compartment scope ("H5"), else "".
	hall  string
	chips []string // the period's record types (D45, Q19)
	types []string // the query's `types`; nil = every type of the period
	// noGuide is true when the guide leaves are left out: a cycle without a
	// guide, a past cycle without a flock count, or the series view (Q7).
	noGuide bool
	// prices is true for the owner and the manager (D5, D200): without it no
	// lei leaf, cell, note or stat exists.
	prices bool
	guide  guide
	// The D19 tolerances from app_setting (zero without a guide).
	tolLay, tolFeed, tolWeight decimal.Decimal
}

// rowCtx is one row of one scope.
type rowCtx struct {
	tabCtx
	kind rowKind
	// sapt is the row's SAPT (a day's or a week's); 0 for the totals.
	sapt int
	// lastSapt is the SAPT of the row's last day (to): a day's or a week's
	// own SAPT, the totals' newest loaded week. A level figure taken at the
	// row's end (Păsări % cumulat) compares with the guide of this week.
	lastSapt int
	from, to timex.Day // the row's days
}

// cellWriter collects a row's cells, status and reasons, keeping only the
// leaves of the groups shown. Keys are given unsuffixed: the writer adds
// suffix ("@H5" for a detail group set, "" for the view's own).
type cellWriter struct {
	leaves  map[string]bool
	c       Cells
	status  map[string]string
	reasons map[string]string
	suffix  string
	// emptied is the "empty_since:…" reason of a row that ends after its
	// scope emptied, "" otherwise: level cells are then null with it.
	emptied string
}

func newCellWriter(leaves map[string]bool) *cellWriter {
	return &cellWriter{leaves: leaves, c: Cells{}, status: map[string]string{}, reasons: map[string]string{}}
}

func (w *cellWriter) set(key string, v *num.Num) {
	if k := key + w.suffix; w.leaves[k] {
		w.c[k] = v
	}
}

// level writes a level cell: null with the scope's "empty_since:…" reason
// when the row ends after its scope emptied (D7), else v.
func (w *cellWriter) level(key string, v *num.Num) {
	if w.emptied != "" {
		w.set(key, nil)
		w.reason(key, w.emptied)
		return
	}
	w.set(key, v)
}

func (w *cellWriter) reason(key, r string) {
	if k := key + w.suffix; w.leaves[k] {
		w.reasons[k] = r
	}
}

// compare writes the status of key from its difference with the guide.
func (w *cellWriter) compare(key string, diff *decimal.Decimal, tolerance decimal.Decimal) {
	if st, ok := calc.StatusOf(diff, tolerance); ok {
		if k := key + w.suffix; w.leaves[k] {
			w.status[k] = string(st)
		}
	}
}

// done returns the row's cells, status and reasons; status and reasons are
// nil when empty, so they are left out of the JSON.
func (w *cellWriter) done() (Cells, map[string]string, map[string]string) {
	return w.c, nilIfEmpty(w.status), nilIfEmpty(w.reasons)
}

// eggGroups reports whether groups include an egg unit's figures (Record
// ChipEggs, see tab).
func eggGroups(groups []Group) bool {
	for _, g := range groups {
		if g.Record == ChipEggs {
			return true
		}
	}
	return false
}
