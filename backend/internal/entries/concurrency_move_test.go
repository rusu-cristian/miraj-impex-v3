package entries_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/entries"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/ledger"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

// The §11.8 concurrency tests of the Vânzare and the Transfer (M7 T14 2–3),
// next to the Zilnic ones in concurrency_test.go. The names start with
// TestConcurrent, so the nightly job runs them with -count=20 under the race
// detector.

// moveOutcome is one answer of a save started at the same time as another.
type moveOutcome struct {
	res entries.Result
	err error
}

// startTogether runs both calls behind a start barrier, one pool connection
// each, and waits for both answers.
func startTogether(ctx context.Context, calls [2]func(context.Context) (entries.Result, error)) [2]moveOutcome {
	var (
		wg    sync.WaitGroup
		outs  [2]moveOutcome
		start = make(chan struct{})
	)
	for i, call := range calls {
		wg.Go(func() {
			<-start
			res, err := call(ctx)
			outs[i] = moveOutcome{res, err}
		})
	}
	close(start)
	wg.Wait()
	return outs
}

// refusalOf is the status and envelope of an answer that is a refusal: the
// error of a service call, or the body of a 422 answer.
func refusalOf(t *testing.T, o moveOutcome) (int, httpx.APIError) {
	t.Helper()
	if o.err != nil {
		return seededErr(t, o.err)
	}
	var body httpx.APIError
	if err := json.Unmarshal(o.res.Body, &body); err != nil {
		t.Fatalf("%d %s: %v", o.res.Status, o.res.Body, err)
	}
	return o.res.Status, body
}

// saleReq is a Vânzare of ♂ 4 from H6.2 on 18.11 with its own clientRequestId,
// checked at level 1 as the handler does.
func (f h62Fixture) saleReq(t *testing.T) entries.SaleCreateRequest {
	t.Helper()
	four := num.FromInt(4)
	key := uuid.New()
	req := entries.SaleCreateRequest{
		WriteMeta: httpx.WriteMeta{ClientRequestID: &key},
		SaleValues: entries.SaleValues{FarmID: f.farm, Date: testdb.Today,
			Rows: []entries.SaleRow{{SectionID: f.h62, M: &four}}},
	}
	refs, err := f.svc.SaleRefs(t.Context(), f.farm)
	if err != nil {
		t.Fatal(err)
	}
	var v httpx.Validator
	req.Validate(&v, refs)
	if err := v.Err(); err != nil {
		t.Fatalf("sale request: %v", err)
	}
	return req
}

// checkAllPairs is ledger.CheckCounts over every section × sex of Hîrbovăț
// from 22.02.2026 to 18.11.2026: no count is below 0 anywhere.
func (f h62Fixture) checkAllPairs(t *testing.T) {
	t.Helper()
	rows, err := f.d.App.Query(t.Context(), `select id from section where farm_id = $1`, f.farm)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var affected []ledger.SectionSex
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		affected = append(affected, ledger.SectionSex{SectionID: id, Sex: dbq.SexF}, ledger.SectionSex{SectionID: id, Sex: dbq.SexM})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	neg, err := ledger.CheckCounts(t.Context(), f.d.App, affected, timex.MustDay(2026, time.February, 22), testdb.Today)
	if err != nil || len(neg) != 0 {
		t.Errorf("Hîrbovăț counts below 0 from 22.02 (%v): %+v", err, neg)
	}
}

// TestConcurrentSalesHoldTheCount is §11.8 (1) for the Vânzare: two sales of
// H6.2 ♂ 4 on 18.11 at once. The first to get the farm lock is held at its §6.1
// check until the other one waits on the lock. Exactly one saves (201), the
// other is refused 422 "… Introdu cel mult 1." with max 1, H6.2 ♂ ends 18.11
// at 1, and no count of Hîrbovăț is below 0.
func TestConcurrentSalesHoldTheCount(t *testing.T) {
	f := newH62Fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), concurrentTimeout)
	defer cancel()

	var (
		calls   atomic.Int32
		waitErr = make(chan error, 1)
	)
	f.svc.Runner().SetBeforeCheck(func() {
		if calls.Add(1) == 1 { // the first save, holding the farm lock after its insert
			waitErr <- f.waitForLockWaiter(ctx)
		}
	})
	reqs := [2]entries.SaleCreateRequest{f.saleReq(t), f.saleReq(t)}
	outs := startTogether(ctx, [2]func(context.Context) (entries.Result, error){
		func(ctx context.Context) (entries.Result, error) { return f.svc.CreateSale(ctx, f.ion, reqs[0]) },
		func(ctx context.Context) (entries.Result, error) { return f.svc.CreateSale(ctx, f.ion, reqs[1]) },
	})
	select { // both saves have answered: the hook, if it ran, has sent
	case err := <-waitErr:
		if err != nil {
			t.Fatalf("the sales did not overlap: %v", err)
		}
	default:
		t.Fatalf("no sale reached the §6.1 check: %+v", outs)
	}

	var created, refused int
	for i, o := range outs {
		status, body := refusalOf(t, o)
		switch {
		case status == http.StatusCreated && o.err == nil:
			created++
		case status == http.StatusUnprocessableEntity && body.Code == "REFUSED" && len(body.Refusals) == 1:
			r := body.Refusals[0]
			if r.Message != "H6.2: 4 depășește cel 1 cocoș în viață pe 18.11.2026. Introdu cel mult 1." ||
				r.Max == nil || *r.Max != 1 || r.SectionCode != "H6.2" || r.Sex != "M" {
				t.Errorf("sale %c refusal %+v, want H6.2 ♂ \"… Introdu cel mult 1.\" with max 1", 'A'+i, r)
			}
			refused++
		default:
			t.Fatalf("sale %c: %d %+v", 'A'+i, status, body)
		}
	}
	if created != 1 || refused != 1 {
		t.Fatalf("%d saved and %d refused, want one of each", created, refused)
	}
	if got := f.aliveM(t, testdb.Today); got != 1 {
		t.Errorf("H6.2 ♂ at the end of 18.11 = %d, want 1 (5 − 4)", got)
	}
	f.checkAllPairs(t)
}

// TestConcurrentSalesWithoutTheLockBreakTheCount is §11.8 (3) for the
// Vânzare: with the farm lock stubbed out and both sales held at the barrier
// before their §6.1 check, both pass and H6.2 ♂ ends 18.11 at 5 − 4 − 4 = −3.
// It proves the test above can fail: the lock is what holds the count.
func TestConcurrentSalesWithoutTheLockBreakTheCount(t *testing.T) {
	f := newH62Fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), concurrentTimeout)
	defer cancel()

	f.svc.Runner().SetLock(func(context.Context, *dbq.Queries, ...uuid.UUID) error { return nil })
	var (
		arrived  sync.WaitGroup
		released = make(chan struct{})
		late     atomic.Bool
	)
	arrived.Add(2)
	go func() { arrived.Wait(); close(released) }()
	f.svc.Runner().SetBeforeCheck(func() {
		arrived.Done()
		select {
		case <-released:
		case <-ctx.Done():
			late.Store(true)
		}
	})
	reqs := [2]entries.SaleCreateRequest{f.saleReq(t), f.saleReq(t)}
	outs := startTogether(ctx, [2]func(context.Context) (entries.Result, error){
		func(ctx context.Context) (entries.Result, error) { return f.svc.CreateSale(ctx, f.ion, reqs[0]) },
		func(ctx context.Context) (entries.Result, error) { return f.svc.CreateSale(ctx, f.ion, reqs[1]) },
	})
	if late.Load() {
		t.Fatal("the two sales never stood at the §6.1 check together")
	}
	for i, o := range outs {
		if o.err != nil || o.res.Status != http.StatusCreated {
			t.Fatalf("sale %c: %d %s %v, want 201 (no lock, nothing to see)", 'A'+i, o.res.Status, o.res.Body, o.err)
		}
	}
	if got := f.aliveM(t, testdb.Today); got != -3 {
		t.Errorf("H6.2 ♂ at the end of 18.11 = %d, want −3 (5 − 4 − 4)", got)
	}
}

// moveReq is a Transfer of ♀ n from section from to section to on 18.11 with
// its own clientRequestId, checked at level 1 as the handler does.
func moveReq(t *testing.T, svc *entries.Service, from, to uuid.UUID, n int64) entries.TransferCreateRequest {
	t.Helper()
	count := num.FromInt(n)
	key := uuid.New()
	req := entries.TransferCreateRequest{
		WriteMeta:      httpx.WriteMeta{ClientRequestID: &key},
		TransferValues: entries.TransferValues{Date: testdb.Today, FromSectionID: from, ToSectionID: to, F: &count},
	}
	refs, err := svc.TransferRefs(t.Context(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	var v httpx.Validator
	req.Validate(&v, refs)
	if err := v.Err(); err != nil {
		t.Fatalf("transfer request: %v", err)
	}
	return req
}

// TestConcurrentOppositeTransfers is §11.8 (2): on 18.11 Ion Rusu moves ♀ 100
// from Hîrbovăț H5.1 to Telița H1, then two transfers start together:
// Hîrbovăț H5.2 → Telița H2 ♀ 50 and Telița H1 → Hîrbovăț H5.1 ♀ 30. Both
// are saved (201) within the timeout, and the counts add up: Telița ♀ 120,
// H5.1 ♀ 4 193, H5.2 ♀ 4 231.
func TestConcurrentOppositeTransfers(t *testing.T) {
	d := testdb.NewSeeded(t)
	ctx, cancel := context.WithTimeout(t.Context(), concurrentTimeout)
	defer cancel()
	svc := entries.NewService(db.NewStore(d.App), d.Clock)
	ion := seededUser(t, d.App, "ion.rusu")
	hirbovat := seededFarm(t, d.App, "hirbovat")
	telita := seededFarm(t, d.App, "telita")
	hSec := seededSectionIDs(t, d, hirbovat)
	tSec := seededSectionIDs(t, d, telita)

	setup, err := svc.CreateTransfer(ctx, ion, moveReq(t, svc, hSec["H5.1"], tSec["H1"], 100))
	if err != nil || setup.Status != http.StatusCreated {
		t.Fatalf("setup transfer: %d %v %s", setup.Status, err, setup.Body)
	}

	reqA := moveReq(t, svc, hSec["H5.2"], tSec["H2"], 50)
	reqB := moveReq(t, svc, tSec["H1"], hSec["H5.1"], 30)
	outs := startTogether(ctx, [2]func(context.Context) (entries.Result, error){
		func(ctx context.Context) (entries.Result, error) { return svc.CreateTransfer(ctx, ion, reqA) },
		func(ctx context.Context) (entries.Result, error) { return svc.CreateTransfer(ctx, ion, reqB) },
	})
	for i, o := range outs {
		if o.err != nil || o.res.Status != http.StatusCreated {
			t.Fatalf("transfer %c: %d %s %v, want 201", 'A'+i, o.res.Status, o.res.Body, o.err)
		}
	}

	alive := func(farm uuid.UUID, code string, day timex.Day) int {
		t.Helper()
		rows, err := calc.SectionsAliveEnd(ctx, d.App, farm, day)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Code == code {
				return r.AliveEnd.F
			}
		}
		t.Fatalf("no section %s alive on %s", code, day)
		return 0
	}
	telitaF := 0
	rows, err := calc.SectionsAliveEnd(ctx, d.App, telita, testdb.Today)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		telitaF += r.AliveEnd.F
	}
	if telitaF != 120 {
		t.Errorf("Telița ♀ at the end of 18.11 = %d, want 120", telitaF)
	}
	if got := alive(hirbovat, "H5.1", testdb.Today); got != 4193 {
		t.Errorf("H5.1 ♀ at the end of 18.11 = %d, want 4 193", got)
	}
	if got := alive(hirbovat, "H5.2", testdb.Today); got != 4231 {
		t.Errorf("H5.2 ♀ at the end of 18.11 = %d, want 4 231", got)
	}
}
