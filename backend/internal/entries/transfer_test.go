package entries

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb"
)

var (
	trFeb1  = timex.MustDay(2026, time.February, 1)
	trFeb28 = timex.MustDay(2026, time.February, 28)
	trOct1  = timex.MustDay(2026, time.October, 1)
	trNov1  = timex.MustDay(2026, time.November, 1)
	trNov5  = timex.MustDay(2026, time.November, 5)
	trNov17 = timex.MustDay(2026, time.November, 17)
	trNov18 = timex.MustDay(2026, time.November, 18)
	trNov19 = timex.MustDay(2026, time.November, 19)
)

// transferFixture is the Transfer fixture (M7-D5). Hîrbovăț (farmA) is on
// Seria 2026, placed 01.11.2026 at age 0, so 17.11 and 18.11 are SAPT 3; its
// hall H5 holds H5.1 ♀ 1 000 · ♂ 100 and H5.2 ♀ 500 · ♂ 50. Telița (farmB)
// has the leaves H1 and H2, and no birds and no cycle.
type transferFixture struct {
	*saveFixture
	svc    *Service
	sec    map[string]uuid.UUID
	series uuid.UUID // Seria 2026
	vet    auth.Principal
	viewer auth.Principal
	mgrA   auth.Principal // a manager of Hîrbovăț only
}

func newTransferFixture(t *testing.T) *transferFixture {
	t.Helper()
	f := &transferFixture{saveFixture: newSaveFixture(t), sec: map[string]uuid.UUID{}}
	f.svc = NewService(db.NewStore(f.d.App), f.d.Clock)
	f.series = f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2026', 'seria 2026', 2026, $1) returning id`, trNov1)
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto')`, f.series, f.farmA, trNov1)

	hall := f.id(`insert into section (farm_id, code, sort_order) values ($1, 'H5', 1) returning id`, f.farmA)
	f.sec["H5"] = hall
	for _, code := range []string{"H5.1", "H5.2"} {
		f.sec[code] = f.id(`insert into section (farm_id, code, parent_id) values ($1, $2, $3) returning id`, f.farmA, code, hall)
	}
	for _, code := range []string{"H1", "H2"} {
		f.sec[code] = f.id(`insert into section (farm_id, code) values ($1, $2) returning id`, f.farmB, code)
	}

	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`, f.farmA, trNov1, f.series)
	f.bird(placement, f.farmA, "H5.1", trNov1, "F", "placement", 1000)
	f.bird(placement, f.farmA, "H5.1", trNov1, "M", "placement", 100)
	f.bird(placement, f.farmA, "H5.2", trNov1, "F", "placement", 500)
	f.bird(placement, f.farmA, "H5.2", trNov1, "M", "placement", 50)

	f.vet = f.user("Dr. Ceban", "ceban", "vet", f.farmA, f.farmB)
	f.viewer = f.user("Ana", "ana", "viewer", f.farmA, f.farmB)
	f.mgrA = f.user("Vasile", "vasile", "manager", f.farmA)
	return f
}

func (f *transferFixture) user(name, login, role string, farms ...uuid.UUID) auth.Principal {
	f.t.Helper()
	id := f.id(`insert into app_user (name, login, password_hash, role) values ($1, $2, 'x', $3) returning id`, name, login, role)
	return auth.Principal{UserID: id, Name: name, Role: auth.Role(role), FarmIDs: farms}
}

func (f *transferFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.d.App.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// bird inserts one bird row of an entry (farm, section code, sex, type, qty).
func (f *transferFixture) bird(entry, farm uuid.UUID, code string, d timex.Day, sex, typ string, qty int) {
	f.t.Helper()
	f.exec(`insert into bird_event (entry_id, farm_id, section_id, date, sex, type, qty) values ($1, $2, $3, $4, $5, $6, $7)`,
		entry, farm, f.sec[code], d, sex, typ, qty)
}

// column reads one text column of a query, one value per row.
func (f *transferFixture) column(sql string, args ...any) []string {
	f.t.Helper()
	rows, err := f.d.App.Query(context.Background(), sql, args...)
	if err != nil {
		f.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// move saves (or dry-runs) a Transfer of fN ♀ and mN ♂ from one section code
// to another on day as p.
func (f *transferFixture) move(p auth.Principal, day timex.Day, from, to string, fN, mN int64, dry bool) (Result, error) {
	f.t.Helper()
	v := TransferValues{Date: day, FromSectionID: f.sec[from], ToSectionID: f.sec[to]}
	if fN != 0 {
		v.F = dnum(fN)
	}
	if mN != 0 {
		v.M = dnum(mN)
	}
	return f.svc.CreateTransfer(context.Background(), p, TransferCreateRequest{WriteMeta: httpx.WriteMeta{DryRun: dry}, TransferValues: v})
}

// save runs a move that must be saved (201): its decoded answer and its bytes.
func (f *transferFixture) save(p auth.Principal, day timex.Day, from, to string, fN, mN int64) (MoveWriteResponse, []byte) {
	f.t.Helper()
	res, err := f.move(p, day, from, to, fN, mN, false)
	if err != nil || res.Status != http.StatusCreated {
		f.t.Fatalf("save %s → %s on %s: %v %s", from, to, day, err, res.Body)
	}
	var resp MoveWriteResponse
	if err := json.Unmarshal(res.Body, &resp); err != nil {
		f.t.Fatal(err)
	}
	return resp, res.Body
}

// trDecode decodes a JSON answer of a test.
func trDecode(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
}

// TestTransferValidate is the level-1 check (T1 criterion 1) without a database:
// every issue with its path, code and sentence, in document order.
func TestTransferValidate(t *testing.T) {
	farmA, farmB := uuid.New(), uuid.New()
	din, in, hall, retired := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	refs := TransferRefs{Sections: map[uuid.UUID]TransferSection{
		din:     {ID: din, FarmID: farmA, FarmName: "Hîrbovăț", Code: "H5.1", Leaf: true},
		in:      {ID: in, FarmID: farmB, FarmName: "Telița", Code: "H1", Leaf: true},
		hall:    {ID: hall, FarmID: farmA, FarmName: "Hîrbovăț", Code: "H5", Leaf: false},
		retired: {ID: retired, FarmID: farmB, FarmName: "Telița", Code: "H8", Leaf: true, Retired: true},
	}}
	day := trNov18
	base := func(from, to uuid.UUID, f, m *int64) TransferCreateRequest {
		req := TransferCreateRequest{TransferValues: TransferValues{Date: day, FromSectionID: from, ToSectionID: to}}
		if f != nil {
			req.F = dnum(*f)
		}
		if m != nil {
			req.M = dnum(*m)
		}
		return req
	}
	n := func(v int64) *int64 { return &v }
	pick := messages.TransferPickHint()
	for _, tc := range []struct {
		name string
		req  TransferCreateRequest
		want []httpx.Issue
	}{
		{"valid", base(din, in, n(10), nil), nil},
		{"valid roosters only", base(din, in, nil, n(5)), nil},
		{"missing date and sections, no count", TransferCreateRequest{}, []httpx.Issue{
			{Path: "date", Code: "required", Message: messages.InvalidData()},
			{Path: "fromSectionId", Code: "required", Message: messages.InvalidData()},
			{Path: "toSectionId", Code: "required", Message: messages.InvalidData()},
			{Path: "F", Code: "out_of_range", Message: pick},
		}},
		{"unknown Din", base(uuid.New(), in, n(10), nil), []httpx.Issue{
			{Path: "fromSectionId", Code: "bad_type", Message: messages.InvalidData()},
		}},
		{"Din equals În", base(din, din, n(10), nil), []httpx.Issue{
			{Path: "toSectionId", Code: "out_of_range", Message: pick},
		}},
		{"Din is a hall", base(hall, in, n(10), nil), []httpx.Issue{
			{Path: "fromSectionId", Code: "out_of_range", Message: pick},
		}},
		{"În is retired", base(din, retired, n(10), nil), []httpx.Issue{
			{Path: "toSectionId", Code: "out_of_range", Message: pick},
		}},
		{"no birds", base(din, in, n(0), n(0)), []httpx.Issue{
			{Path: "F", Code: "out_of_range", Message: pick},
		}},
		{"fractional hens", func() TransferCreateRequest {
			r := base(din, in, nil, nil)
			r.F = &[]num.Num{num.MustParse("1.5")}[0]
			return r
		}(), []httpx.Issue{
			{Path: "F", Code: "not_integer", Message: "H5.1 ♀: scrie un număr întreg."},
		}},
		{"fractional roosters", func() TransferCreateRequest {
			r := base(din, in, n(10), nil)
			r.M = &[]num.Num{num.MustParse("2.5")}[0]
			return r
		}(), []httpx.Issue{
			{Path: "M", Code: "not_integer", Message: "H5.1 ♂: scrie un număr întreg."},
		}},
		{"negative and too large", base(din, in, n(-1), n(3_000_000_000)), []httpx.Issue{
			{Path: "F", Code: "out_of_range", Message: "H5.1 ♀: scrie un număr întreg."},
			{Path: "M", Code: "out_of_range", Message: messages.InvalidData()},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v httpx.Validator
			tc.req.Validate(&v, refs)
			got := v.Issues()
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("issues = %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// TestTransferInternalMove: a move between two sections of one farm keeps its
// cycle (no cycle change), writes one effect line and one counts.changed, and
// a dry run writes nothing.
func TestTransferInternalMove(t *testing.T) {
	f := newTransferFixture(t)
	before := f.rows()

	res, err := f.move(f.ion, trNov18, "H5.1", "H5.2", 10, 0, true)
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("dry run: %d %v %s", res.Status, err, res.Body)
	}
	var dry MoveDryRun
	trDecode(t, res.Body, &dry)
	wantEffects := []Effect{{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 3", Cycle: "continue"}}
	wantSections := []MoveSection{
		{Code: "H5.1", Farm: "Hîrbovăț", Before: httpx.SexPair[int]{F: 1000, M: 100}, After: httpx.SexPair[int]{F: 990, M: 100}},
		{Code: "H5.2", Farm: "Hîrbovăț", Before: httpx.SexPair[int]{F: 500, M: 50}, After: httpx.SexPair[int]{F: 510, M: 50}},
	}
	if !slices.Equal(dry.Effects, wantEffects) || !slices.Equal(dry.Sections, wantSections) || len(dry.Refusals) != 0 {
		t.Errorf("dry run = %s", res.Body)
	}
	if f.rows() != before {
		t.Errorf("a dry run wrote rows: %v → %v", before, f.rows())
	}

	resp, body := f.save(f.ion, trNov18, "H5.1", "H5.2", 10, 0)
	if !slices.Equal(resp.Effects, wantEffects) || !slices.Equal(resp.Sections, wantSections) ||
		resp.Toast != "Transfer salvat · ♀ 10 · Hîrbovăț H5.1 → H5.2" || resp.Entry.Kind != "transfer" ||
		!bytes.Contains(body, []byte(`"warnings":[]`)) {
		t.Errorf("save = %s", body)
	}
	if got := f.column(`select concat_ws(' ', s.code, b.sex::text, b.qty::text, 'peer', p.code, b.type::text)
		from bird_event b join section s on s.id = b.section_id join section p on p.id = b.peer_section_id
		where b.entry_id = $1 order by s.code, b.sex`, resp.Entry.ID); !slices.Equal(got, []string{
		"H5.1 F -10 peer H5.2 transfer", "H5.2 F 10 peer H5.1 transfer"}) {
		t.Errorf("bird rows = %v", got)
	}
	if n := f.column(`select id::text from cycle where farm_id = $1`, f.farmA); len(n) != 1 {
		t.Errorf("cycles of Hîrbovăț = %d, want the one open cycle", len(n))
	}
	if got := f.column(`select summary from audit_log where entity = 'entry' and entry_id = $1 and action = 'create'`, resp.Entry.ID); !slices.Equal(got, []string{
		messages.JournalTransfer([]string{"H5.1"}, []string{"H5.2"})}) {
		t.Errorf("audit summary = %v", got)
	}
	if got := f.column(`select type from live_event order by id`); !slices.Equal(got, []string{"entry.created", "transfer.created", "counts.changed"}) {
		t.Errorf("live events = %v", got)
	}
	if n := f.column(`select id::text from audit_log where entity = 'cycle'`); len(n) != 0 {
		t.Errorf("an internal move wrote %d cycle audit rows", len(n))
	}
}

// TestTransferOpensAndClosesCycle: 200 ♀ from Hîrbovăț into the empty Telița
// H1 on 17.11 opens Telița's cycle on that day (the source's series, SAPT 3,
// started_by auto); moving them back on 18.11 empties Telița and closes it.
func TestTransferOpensAndClosesCycle(t *testing.T) {
	f := newTransferFixture(t)

	resp, _ := f.save(f.ion, trNov17, "H5.1", "H1", 200, 0)
	wantOpen := []Effect{
		{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 3", Sub: "rămân ♀ 1 300 · ♂ 150", Cycle: "continue"},
		{Farm: "Telița", Line: "Ciclu nou la Telița, sapt. 3", Sub: "ferma e goală", Cycle: "open"},
	}
	if !slices.Equal(resp.Effects, wantOpen) || resp.Toast != "Transfer salvat · ♀ 200 · Hîrbovăț H5.1 → Telița H1 · ciclu nou la Telița" {
		t.Errorf("open: effects %+v, toast %q", resp.Effects, resp.Toast)
	}
	if got := f.column(`select concat_ws(' ', start_date::text, started_by::text, coalesce(end_date::text, '-'), (series_id = $2)::text)
		from cycle where farm_id = $1`, f.farmB, f.series); !slices.Equal(got, []string{"2026-11-17 auto - true"}) {
		t.Errorf("Telița cycle = %v", got)
	}
	if got := f.column(`select action::text || ' ' || coalesce(user_id::text, 'system') from audit_log where entity = 'cycle' order by id`); !slices.Equal(got, []string{"cycle_auto_open system"}) {
		t.Errorf("cycle audit after the open = %v", got)
	}
	if got := f.column(`select type from live_event order by id`); !slices.Equal(got, []string{
		"entry.created", "transfer.created", "counts.changed", "counts.changed", "cycle.opened"}) {
		t.Errorf("live events after the open = %v", got)
	}

	resp, body := f.save(f.ion, trNov18, "H1", "H5.1", 200, 0)
	wantClose := []Effect{
		{Farm: "Telița", Line: "Ciclu închis la Telița, sapt. 3", Sub: "ferma ajunge la 0 păsări", Cycle: "close"},
		{Farm: "Hîrbovăț", Line: "Ciclul la Hîrbovăț continuă, sapt. 3", Cycle: "continue"},
	}
	if !slices.Equal(resp.Effects, wantClose) || resp.Toast != "Transfer salvat · ♀ 200 · Telița H1 → Hîrbovăț H5.1 · ciclul Telița închis" {
		t.Errorf("close: effects %s", body)
	}
	if got := f.column(`select concat_ws(' ', start_date::text, started_by::text, end_date::text, ended_by::text)
		from cycle where farm_id = $1`, f.farmB); !slices.Equal(got, []string{"2026-11-17 auto 2026-11-18 emptied"}) {
		t.Errorf("Telița cycle after the close = %v", got)
	}
	if got := f.column(`select action::text || ' ' || coalesce(user_id::text, 'system') from audit_log where entity = 'cycle' order by id`); !slices.Equal(got, []string{
		"cycle_auto_open system", "cycle_auto_close system"}) {
		t.Errorf("cycle audit after the close = %v", got)
	}
	if got := f.column(`select type from live_event order by id desc limit 1`); !slices.Equal(got, []string{"cycle.closed"}) {
		t.Errorf("last live event = %v", got)
	}
}

// TestTransferOverAliveRefusal is the S9 refusal of §6.1 on the 28.02.2026
// replay, hand-built: Telița's H2 holds ♀ 4 383 on 28.02.2026, and a move of
// ♀ 4 500 takes it to ♀ −117. The field, the banner and Max are the board's.
func TestTransferOverAliveRefusal(t *testing.T) {
	f := newTransferFixture(t)
	series := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2025', 'seria 2025', 2025, $1) returning id`, trFeb1)
	f.exec(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto')`, series, f.farmB, trFeb1)
	placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`, f.farmB, trFeb1, series)
	f.bird(placement, f.farmB, "H2", trFeb1, "F", "placement", 4383)
	before := f.rows()

	banner := "Transfer refuzat: Telița › H2 ar ajunge la ♀ −117 pe 28.02.2026. Nicio secțiune nu poate scădea sub 0."
	field := "H2: 4 500 depășește cele 4 383 găini în viață la Telița pe 28.02.2026. Introdu cel mult 4 383."
	res, err := f.move(f.ion, trFeb28, "H2", "H5.1", 4500, 0, false)
	var e *httpx.Error
	if !errors.As(err, &e) || e.Status != http.StatusUnprocessableEntity || e.Code != httpx.CodeRefused || e.Message != banner {
		t.Fatalf("save: %v %s", err, res.Body)
	}
	if len(e.Refusals) != 1 || e.Refusals[0].Message != field || e.Refusals[0].Field != "F" || e.Refusals[0].SectionCode != "H2" ||
		e.Refusals[0].Max == nil || *e.Refusals[0].Max != 4383 || e.Refusals[0].MinAliveEnd == nil || *e.Refusals[0].MinAliveEnd != -117 {
		t.Errorf("refusals = %+v", e.Refusals)
	}
	if f.rows() != before {
		t.Errorf("a refused save wrote rows: %v → %v", before, f.rows())
	}

	dry, err := f.move(f.ion, trFeb28, "H2", "H5.1", 4500, 0, true)
	var d MoveDryRun
	trDecode(t, dry.Body, &d)
	if err != nil || dry.Status != http.StatusOK || len(d.Refusals) != 1 || d.Refusals[0].Message != field {
		t.Errorf("dry run = %d %v %s", dry.Status, err, dry.Body)
	}
}

// TestTransferOtherSeries is C2 (Q10): a move into a farm that holds birds of
// another series on the day is refused, and a move into an empty farm passes.
func TestTransferOtherSeries(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		f := newTransferFixture(t)
		other := f.id(`insert into series (name, name_key, year, placement_date) values ('Seria 2027', 'seria 2027', 2027, $1) returning id`, trNov1)
		f.exec(`insert into cycle (series_id, farm_id, start_date, started_by) values ($1, $2, $3, 'auto')`, other, f.farmB, trNov1)
		placement := f.id(`insert into entry (kind, farm_id, date, series_id) values ('placement', $1, $2, $3) returning id`, f.farmB, trNov1, other)
		f.bird(placement, f.farmB, "H1", trNov1, "F", "placement", 300)

		msg := messages.OtherSeriesAtFarm("Telița", 300, "Seria 2027")
		dry, err := f.move(f.ion, trNov18, "H5.1", "H1", 10, 0, true)
		var d MoveDryRun
		trDecode(t, dry.Body, &d)
		if err != nil || dry.Status != http.StatusOK || len(d.Refusals) != 1 || d.Refusals[0].Message != msg {
			t.Errorf("dry run = %d %v %s", dry.Status, err, dry.Body)
		}
		_, err = f.move(f.ion, trNov18, "H5.1", "H1", 10, 0, false)
		var e *httpx.Error
		if !errors.As(err, &e) || e.Code != httpx.CodeRefused || e.Message != msg {
			t.Errorf("save = %v", err)
		}
	})
	t.Run("passes into an empty farm", func(t *testing.T) {
		f := newTransferFixture(t)
		resp, _ := f.save(f.ion, trNov18, "H5.1", "H1", 10, 0)
		if len(resp.Effects) != 2 || resp.Effects[1].Cycle != "open" {
			t.Errorf("effects = %+v", resp.Effects)
		}
	})
}

// TestTransferClosedSeries: a move on a day inside a closed series' cycle at
// either farm is 409 SERIES_CLOSED and writes nothing.
func TestTransferClosedSeries(t *testing.T) {
	f := newTransferFixture(t)
	closed := f.id(`insert into series (name, name_key, year, placement_date, status, closed_at)
		values ('Seria 2025', 'seria 2025', 2025, $1, 'closed', $2) returning id`, trOct1, testdb.Now())
	f.exec(`insert into cycle (series_id, farm_id, start_date, end_date, started_by, ended_by) values ($1, $2, $3, $4, 'auto', 'emptied')`,
		closed, f.farmB, trOct1, timex.MustDay(2026, time.November, 10))
	before := f.rows()
	_, err := f.move(f.ion, trNov5, "H5.1", "H1", 10, 0, false)
	var e *httpx.Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != httpx.CodeSeriesClosed {
		t.Errorf("save = %v", err)
	}
	if f.rows() != before {
		t.Errorf("a refused save wrote rows")
	}
}

// TestTransferFutureDate is the §3.2 refusal of a day after today: 422 on the
// date field, the same sentence as the banner.
func TestTransferFutureDate(t *testing.T) {
	f := newTransferFixture(t)
	res, err := f.move(f.ion, trNov19, "H5.1", "H5.2", 10, 0, false)
	var e *httpx.Error
	msg := messages.FutureDate(trNov19, trNov18)
	if !errors.As(err, &e) || e.Code != httpx.CodeRefused || e.Message != msg || len(e.Refusals) != 1 || e.Refusals[0].Field != "date" {
		t.Errorf("save = %v %s", err, res.Body)
	}
}

// TestTransferReplay: the same clientRequestId again answers the stored bytes
// (200) and writes no second entry.
func TestTransferReplay(t *testing.T) {
	f := newTransferFixture(t)
	key := uuid.New()
	req := TransferCreateRequest{
		WriteMeta:      httpx.WriteMeta{ClientRequestID: &key},
		TransferValues: TransferValues{Date: trNov18, FromSectionID: f.sec["H5.1"], ToSectionID: f.sec["H5.2"], F: dnum(10)},
	}
	first, err := f.svc.CreateTransfer(context.Background(), f.ion, req)
	if err != nil || first.Status != http.StatusCreated {
		t.Fatalf("first: %d %v", first.Status, err)
	}
	again, err := f.svc.CreateTransfer(context.Background(), f.ion, req)
	if err != nil || again.Status != http.StatusOK || !bytes.Equal(first.Body, again.Body) {
		t.Errorf("replay: %d %v\n%s\n%s", again.Status, err, first.Body, again.Body)
	}
	if n := f.column(`select id::text from entry where kind = 'transfer'`); len(n) != 1 {
		t.Errorf("transfer entries = %d, want 1", len(n))
	}
}

// post sends body to POST /api/entries/transfer as p, through transferSaveRoutes.
func (f *transferFixture) post(p auth.Principal, body map[string]any) *httptest.ResponseRecorder {
	f.t.Helper()
	mux := http.NewServeMux()
	NewHandler(f.svc).transferSaveRoutes(mux, httpx.NewChain())
	b, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(auth.WithPrincipal(context.Background(), p), http.MethodPost,
		"/api/entries/transfer", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

// TestTransferHandler: the handler's order and its envelopes (M5 D13): the
// role (vet and viewer 403 FORBIDDEN), the farm (FARM_FORBIDDEN), level 1
// (400 with the issue), level 2 (422 REFUSED), and the save (201).
func TestTransferHandler(t *testing.T) {
	f := newTransferFixture(t)
	body := func(from, to uuid.UUID, fN int) map[string]any {
		return map[string]any{"date": "2026-11-18", "fromSectionId": from, "toSectionId": to, "F": fN}
	}
	h51, h52, h1, h5 := f.sec["H5.1"], f.sec["H5.2"], f.sec["H1"], f.sec["H5"]
	for _, tc := range []struct {
		name   string
		p      auth.Principal
		body   map[string]any
		status int
		code   string
		issue  httpx.Issue
	}{
		{"vet", f.vet, body(h51, h52, 10), http.StatusForbidden, httpx.CodeForbidden, httpx.Issue{}},
		{"viewer", f.viewer, body(h51, h52, 10), http.StatusForbidden, httpx.CodeForbidden, httpx.Issue{}},
		{"manager without Telița", f.mgrA, body(h51, h1, 10), http.StatusForbidden, httpx.CodeFarmForbidden, httpx.Issue{}},
		{"unknown Din", f.ion, body(uuid.New(), h1, 10), http.StatusBadRequest, httpx.CodeValidation,
			httpx.Issue{Path: "fromSectionId", Code: "bad_type", Message: messages.InvalidData()}},
		{"Din equals În", f.ion, body(h51, h51, 10), http.StatusBadRequest, httpx.CodeValidation,
			httpx.Issue{Path: "toSectionId", Code: "out_of_range", Message: messages.TransferPickHint()}},
		{"Din is a hall", f.ion, body(h5, h1, 10), http.StatusBadRequest, httpx.CodeValidation,
			httpx.Issue{Path: "fromSectionId", Code: "out_of_range", Message: messages.TransferPickHint()}},
		{"future date", f.ion, map[string]any{"date": "2026-11-19", "fromSectionId": h51, "toSectionId": h52, "F": 10},
			http.StatusUnprocessableEntity, httpx.CodeRefused, httpx.Issue{}},
		{"saved", f.ion, body(h51, h52, 10), http.StatusCreated, "", httpx.Issue{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := f.post(tc.p, tc.body)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body)
			}
			if tc.code == "" {
				if !strings.Contains(w.Body.String(), `"toast":"Transfer salvat · ♀ 10 · Hîrbovăț H5.1 → H5.2"`) {
					t.Errorf("body = %s", w.Body)
				}
				return
			}
			var b httpx.ErrorBody
			trDecode(t, w.Body.Bytes(), &b)
			if b.Error.Code != tc.code {
				t.Errorf("code %s, want %s: %s", b.Error.Code, tc.code, w.Body)
			}
			if tc.issue.Path != "" && (len(b.Error.Issues) == 0 || b.Error.Issues[0] != tc.issue) {
				t.Errorf("issues = %+v, want first %+v", b.Error.Issues, tc.issue)
			}
		})
	}
}
