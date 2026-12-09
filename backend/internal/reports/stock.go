package reports

import (
	"context"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
)

// BuildStock builds the Stoc rows of GET /api/reports/feed alone (§7.12) for
// in.Principal's farms (every farm for the owner): readScope and buildStock,
// the rows BuildFeed returns. The rows hold no price. Run it in the caller's
// snapshot.
func BuildStock(ctx context.Context, db dbq.DBTX, in Input) ([]StockRow, error) {
	in.FarmID = nil
	sc, err := readScope(ctx, db, in)
	if err != nil {
		return nil, err
	}
	return buildStock(ctx, db, sc, in.Today)
}
