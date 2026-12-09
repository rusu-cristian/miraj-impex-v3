package home

import (
	"context"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Service is the home module's service.
type Service struct {
	store *db.Store
	clock timex.Clock
}

// NewService builds the home service on the app pool's store.
func NewService(store *db.Store, clock timex.Clock) *Service {
	return &Service{store: store, clock: clock}
}

// Home is Acasă of p (§7.7), every read in one snapshot (M8-D3).
func (s *Service) Home(ctx context.Context, p auth.Principal) (Response, error) {
	now := s.clock.Now()
	var res Response
	err := s.store.InReadTx(ctx, func(tx dbq.DBTX) (err error) {
		res, err = Build(ctx, tx, Input{Principal: p, Today: timex.DayOf(now), Now: now})
		return err
	})
	return res, err
}
