package periodtable

import (
	"context"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
)

// pageReader is a tab that needs more than the leaf query for a page (the
// Hrană tab's deliveries and stock, plan M6-D6). Build calls forPage once per
// page, after the leaf query and the guide reads and before any group or row
// is laid out, and lays the page out with the tab forPage returns. A tab that
// doesn't implement it costs no statement.
type pageReader interface {
	forPage(ctx context.Context, db dbq.DBTX, pg tabPage) (tab, error)
}

// tabPage is what Build knows of a page when it calls forPage.
type tabPage struct {
	c      tabCtx    // the view's group set (chips, types, prices, guide, tolerances)
	farmID uuid.UUID // the farm of the farm and section views; uuid.Nil on the series view
	scope  LeafScope // the view's scope
	period calc.ResolvedPeriod
	loaded calc.PageLoaded // the loaded weeks and their days
	leaves LeafDays        // the page's leaf query
}
