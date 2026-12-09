package entries_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// Two saves of one weighing key at the same time (the farm lock, then W5):
// one answers 201, the other 409 ALREADY_ENTERED, and one live row remains.
func TestConcurrentWeighingSavesOfOneKey(t *testing.T) {
	d := testdb.NewSeeded(t)
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	farm := seededFarm(t, d.App, "hirbovat")
	vet := seededUser(t, d.App, "dr.ceban")
	var h51 uuid.UUID
	if err := d.App.QueryRow(t.Context(), `select id from section where farm_id = $1 and code = 'H5.1'`, farm).Scan(&h51); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), concurrentTimeout)
	defer cancel()

	avg := num.FromInt(4010)
	var (
		wg    sync.WaitGroup
		outs  [2]saveOutcome
		start = make(chan struct{})
	)
	for i := range outs {
		key := uuid.New()
		req := entries.WeighingCreateRequest{
			WriteMeta: httpx.WriteMeta{ClientRequestID: &key},
			WeighingValues: entries.WeighingValues{
				FarmID: farm, Date: testdb.Today, SectionID: h51, Sex: "F", AvgWeightG: &avg,
			},
		}
		wg.Go(func() {
			<-start
			res, err := svc.CreateWeighing(ctx, vet, req)
			outs[i] = saveOutcome{res, err}
		})
	}
	close(start)
	wg.Wait()

	created, conflicts := 0, 0
	for _, o := range outs {
		var he *httpx.Error
		switch {
		case o.err == nil && o.res.Status == http.StatusCreated:
			created++
		case errors.As(o.err, &he) && he.Status == http.StatusConflict && he.Code == "ALREADY_ENTERED":
			conflicts++
		default:
			t.Errorf("outcome = %d %v", o.res.Status, o.err)
		}
	}
	if created != 1 || conflicts != 1 {
		t.Errorf("created %d, conflicts %d, want 1 and 1", created, conflicts)
	}
	var n int
	if err := d.App.QueryRow(ctx, `select count(*) from weighing where section_id = $1 and date = $2 and deleted_at is null`,
		h51, testdb.Today).Scan(&n); err != nil || n != 1 {
		t.Errorf("live weighings = %d (%v), want 1", n, err)
	}
}
