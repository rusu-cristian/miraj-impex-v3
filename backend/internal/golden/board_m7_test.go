package golden_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
)

// The M7 board-figure suite (plan M7 T16 criterion 1): the Vânzare (S10)
// and Transfer (S9) figures of the plan's Assumptions that reproduce on the
// dev seed, read and written through the real M7 handlers. Every write runs
// on its own seeded database (testdb.NewSeeded), so the shared seed that the
// other golden tests read is never changed. A figure that does not reproduce
// is reported with the computed value, never changed here.

// m7Pair is a ♀ / ♂ pair as the M7 responses write it.
type m7Pair struct {
	F int `json:"F"`
	M int `json:"M"`
}

// m7Error is the error body of a refused or confirmable write (§7.0).
type m7Error struct {
	Error struct {
		Code     string      `json:"code"`
		Message  string      `json:"message"`
		Refusals []m7Refusal `json:"refusals"`
		Dialog   *struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		} `json:"dialog"`
	} `json:"error"`
}

type m7Refusal struct {
	Field       string `json:"field"`
	SectionCode string `json:"sectionCode"`
	Sex         string `json:"sex"`
	Max         int    `json:"max"`
	MinAliveEnd int    `json:"minAliveEnd"`
	Message     string `json:"message"`
}

// m7Effects is the effects and toast of a 201 write.
type m7Effects struct {
	Effects []struct {
		Farm  string `json:"farm"`
		Line  string `json:"line"`
		Sub   string `json:"sub"`
		Cycle string `json:"cycle"`
	} `json:"effects"`
	Toast string `json:"toast"`
	Alive m7Pair `json:"alive"`
}

// m7Form is the part of the Vânzare form the figures read.
type m7Form struct {
	Summary  string `json:"summary"`
	Sections []struct {
		Code  string `json:"code"`
		Alive m7Pair `json:"alive"`
	} `json:"sections"`
	EmptyHalls []bLabel `json:"emptyHalls"`
}

// m7Pairs writes the sections of a Vânzare form as "♀ F · ♂ M" per code.
func m7Pairs(f m7Form) map[string]string {
	got := map[string]string{}
	for _, s := range f.Sections {
		got[s.Code] = "♀ " + fmtx.Int(int64(s.Alive.F)) + " · ♂ " + fmtx.Int(int64(s.Alive.M))
	}
	return got
}

// decode unmarshals body into out, failing the test on an error.
func decode(t *testing.T, body []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
}

// saleForm is GET /api/forms/sale of Hîrbovăț on 18.11.2026 as p.
func (b *board) saleForm(t *testing.T, p auth.Principal) m7Form {
	t.Helper()
	c := b.do(t, p, http.MethodGet, "/api/forms/sale?farmId="+b.hirbovat.String()+"&date=2026-11-18", "")
	if c.status != http.StatusOK {
		t.Fatalf("GET sale form: %d %s", c.status, c.body)
	}
	var f m7Form
	decode(t, c.body, &f)
	return f
}

// saleBody is a POST /api/entries/sale of Hîrbovăț on 18.11.2026 with rows
// (section code, ♀, ♂) and extra JSON fields appended to the object.
func (b *board) saleBody(t *testing.T, rows [][3]any, extra string) string {
	t.Helper()
	s := `{"farmId":"` + b.hirbovat.String() + `","date":"2026-11-18","rows":[`
	for i, r := range rows {
		if i > 0 {
			s += ","
		}
		s += `{"sectionId":"` + b.sectionOf(t, "hirbovat", r[0].(string)).String() + `","F":` +
			strconv.Itoa(r[1].(int)) + `,"M":` + strconv.Itoa(r[2].(int)) + `}`
	}
	return s + `]` + extra + `}`
}

// deleteSaleOfEighteenth deletes the seeded 18.11.2026 sale of Hîrbovăț with
// a Motiv, as the owner does (the S10 replay).
func (b *board) deleteSaleOfEighteenth(t *testing.T) {
	t.Helper()
	var id uuid.UUID
	if err := b.d.App.QueryRow(t.Context(),
		`select id from entry where kind = 'sale' and date = '2026-11-18' and farm_id = $1`, b.hirbovat).Scan(&id); err != nil {
		t.Fatalf("the 18.11 sale: %v", err)
	}
	c := b.do(t, b.owner, http.MethodDelete, "/api/entries/"+id.String(), `{"reason":"Vânzare greșită.","dryRun":false}`)
	if c.status != http.StatusOK {
		t.Fatalf("delete the 18.11 sale: %d %s", c.status, c.body)
	}
}

// TestBoardM7SaleReplay is the S10 Vânzare board after the owner deletes the
// seeded 18.11 sale: the form's figures, the refusal of H6.2 ♂ 98 (the field
// message, the Max and the banner) and the saved sale with its effects and
// Toast.
func TestBoardM7SaleReplay(t *testing.T) {
	b := newBoard(t)
	b.deleteSaleOfEighteenth(t)

	f := b.saleForm(t, b.owner)
	if len(f.EmptyHalls) != 1 {
		t.Fatalf("the sale form's empty halls %+v, want H7", f.EmptyHalls)
	}
	pairs := m7Pairs(f)
	checkBoard(t,
		map[string]string{
			"hint":       "ouat · 6 secțiuni · 4 cu păsări · în viață ♀ 14\u202f392 · ♂ 1\u202f083",
			"H5.1":       "♀ 4\u202f263 · ♂ 342",
			"H5.2":       "♀ 4\u202f281 · ♂ 323",
			"H6.1":       "♀ 4\u202f218 · ♂ 325",
			"H6.2":       "♀ 1\u202f630 · ♂ 93",
			"emptyHalls": "goală din 14.11.2026 · H7.1, H7.2",
		},
		map[string]string{
			"hint":       f.Summary,
			"H5.1":       pairs["H5.1"],
			"H5.2":       pairs["H5.2"],
			"H6.1":       pairs["H6.1"],
			"H6.2":       pairs["H6.2"],
			"emptyHalls": f.EmptyHalls[0].Label,
		})

	// The refusal: H6.2 ♂ 98 against the 93 cocoși alive on 18.11.2026.
	c := b.do(t, b.owner, http.MethodPost, "/api/entries/sale", b.saleBody(t, [][3]any{{"H6.2", 1155, 98}}, ""))
	if c.status != http.StatusUnprocessableEntity {
		t.Fatalf("refused sale: %d %s, want 422", c.status, c.body)
	}
	var refused m7Error
	decode(t, c.body, &refused)
	if len(refused.Error.Refusals) != 1 {
		t.Fatalf("refused sale: refusals %+v, want the H6.2 ♂ one", refused.Error.Refusals)
	}
	checkBoard(t,
		map[string]string{
			"banner":      "Vânzare refuzată: Hîrbovăț › H6.2 ar ajunge la ♂ −5 pe 18.11.2026. Nicio secțiune nu poate scădea sub 0.",
			"field":       "H6.2: 98 depășește cei 93 cocoși în viață pe 18.11.2026. Introdu cel mult 93.",
			"max":         "93",
			"minAliveEnd": "-5",
		},
		map[string]string{
			"banner":      refused.Error.Message,
			"field":       refused.Error.Refusals[0].Message,
			"max":         strconv.Itoa(refused.Error.Refusals[0].Max),
			"minAliveEnd": strconv.Itoa(refused.Error.Refusals[0].MinAliveEnd),
		})

	// The sale that fits: H6.1\u202f676 · 201 and H6.2 1\u202f155 · 88.
	c = b.do(t, b.owner, http.MethodPost, "/api/entries/sale",
		b.saleBody(t, [][3]any{{"H6.1", 676, 201}, {"H6.2", 1155, 88}}, `,"clientRequestId":"`+uuid.NewString()+`"`))
	if c.status != http.StatusCreated {
		t.Fatalf("sale: %d %s, want 201", c.status, c.body)
	}
	var saved m7Effects
	decode(t, c.body, &saved)
	if len(saved.Effects) != 1 {
		t.Fatalf("effects %+v, want one line", saved.Effects)
	}
	checkBoard(t,
		map[string]string{
			"effect line": "Ciclul la Hîrbovăț continuă, sapt. 59",
			"effect sub":  "rămân ♀ 12\u202f561 · ♂ 794",
			"toast":       "Vânzare înregistrată · ♀ 1\u202f831 · ♂ 289 · Hîrbovăț · ciclul continuă",
		},
		map[string]string{
			"effect line": saved.Effects[0].Line,
			"effect sub":  saved.Effects[0].Sub,
			"toast":       saved.Toast,
		})
}

// TestBoardM7SaleEmptiesFarm is the S10 confirmare board on the seed as it
// is: selling every bird of Hîrbovăț needs the confirmation (409 with the
// Dialog), and the confirmed sale closes the cycle.
func TestBoardM7SaleEmptiesFarm(t *testing.T) {
	b := newBoard(t)
	all := [][3]any{{"H5.1", 4263, 342}, {"H5.2", 4281, 323}, {"H6.1", 3542, 124}, {"H6.2", 475, 5}}

	f := b.saleForm(t, b.owner)
	checkBoard(t,
		map[string]string{"hint": "ouat · 6 secțiuni · 4 cu păsări · în viață ♀ 12\u202f561 · ♂ 794"},
		map[string]string{"hint": f.Summary})

	c := b.do(t, b.owner, http.MethodPost, "/api/entries/sale", b.saleBody(t, all, ""))
	if c.status != http.StatusConflict {
		t.Fatalf("sale of every bird without confirm: %d %s, want 409", c.status, c.body)
	}
	var refusal m7Error
	decode(t, c.body, &refusal)
	if refusal.Error.Code != "CONFIRM_REQUIRED" || refusal.Error.Dialog == nil {
		t.Fatalf("sale of every bird without confirm: %s, want CONFIRM_REQUIRED with a dialog", c.body)
	}
	checkBoard(t,
		map[string]string{
			"dialog title": "Înregistrează vânzarea și închide ciclul la Hîrbovăț",
			"dialog body":  "Vinzi toate păsările din Hîrbovăț pe 18.11.2026: ♀ 12\u202f561 · ♂ 794. Ferma ajunge la 0 păsări și ciclul ei se închide.",
		},
		map[string]string{
			"dialog title": refusal.Error.Dialog.Title,
			"dialog body":  refusal.Error.Dialog.Body,
		})

	c = b.do(t, b.owner, http.MethodPost, "/api/entries/sale", b.saleBody(t, all, `,"confirmEmptiesFarm":true`))
	if c.status != http.StatusCreated {
		t.Fatalf("confirmed sale: %d %s, want 201", c.status, c.body)
	}
	var saved m7Effects
	decode(t, c.body, &saved)
	if len(saved.Effects) != 1 {
		t.Fatalf("confirmed sale effects %+v, want the cycle close", saved.Effects)
	}
	checkBoard(t,
		map[string]string{
			"effect line": "Ciclu închis la Hîrbovăț, sapt. 59",
			"effect sub":  "ferma ajunge la 0 păsări",
		},
		map[string]string{
			"effect line": saved.Effects[0].Line,
			"effect sub":  saved.Effects[0].Sub,
		})
	var end, endedBy string
	if err := b.d.App.QueryRow(t.Context(), `select c.end_date::text, c.ended_by::text from cycle c
		join farm f on f.id = c.farm_id where f.name_key = 'hirbovat' and c.end_date is not null
		order by c.end_date desc limit 1`).Scan(&end, &endedBy); err != nil {
		t.Fatal(err)
	}
	checkBoard(t, map[string]string{"cycle end": "2026-11-18 emptied"}, map[string]string{"cycle end": end + " " + endedBy})
}

// m7Transfer is the part of the Transfer form the figures read: the farms'
// sections with their birds, and Telița's empty readout.
type m7Transfer struct {
	Farms []struct {
		Farm struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"farm"`
		Empty *struct {
			Since string `json:"since"`
		} `json:"empty"`
		Sections []struct {
			Code  string `json:"code"`
			Alive m7Pair `json:"alive"`
		} `json:"sections"`
	} `json:"farms"`
}

// TestBoardM7TransferNewCycle is the S9 Transfer board on the seed as it is:
// the În picker's counts (Alege secțiunea), then the 18.11.2026 transfer of
// H6.2 ♀ 475 · ♂ 5 to Telița H1, which closes nothing at Hîrbovăț and opens
// Telița's cycle with the farm's guide.
func TestBoardM7TransferNewCycle(t *testing.T) {
	b := newBoard(t)

	c := b.do(t, b.owner, http.MethodGet, "/api/forms/transfer?date=2026-11-18", "")
	if c.status != http.StatusOK {
		t.Fatalf("GET transfer form: %d %s", c.status, c.body)
	}
	var form m7Transfer
	decode(t, c.body, &form)
	if len(form.Farms) != 2 {
		t.Fatalf("transfer form has %d farms, want Hîrbovăț and Telița", len(form.Farms))
	}
	got := map[string]string{}
	for _, f := range form.Farms {
		for _, s := range f.Sections {
			got[f.Farm.Name+" "+s.Code] = "♀ " + fmtx.Int(int64(s.Alive.F)) + " · ♂ " + fmtx.Int(int64(s.Alive.M))
		}
		if f.Empty != nil {
			got[f.Farm.Name+" empty"] = f.Empty.Since
		}
	}
	checkBoard(t,
		map[string]string{
			"Hîrbovăț H5.1": "♀ 4 263 · ♂ 342",
			"Hîrbovăț H5.2": "♀ 4 281 · ♂ 323",
			"Hîrbovăț H6.1": "♀ 3 542 · ♂ 124",
			"Hîrbovăț H6.2": "♀ 475 · ♂ 5",
			"Hîrbovăț H7.1": "♀ 0 · ♂ 0",
			"Hîrbovăț H7.2": "♀ 0 · ♂ 0",
			"Telița H1":     "♀ 0 · ♂ 0",
			"Telița H2":     "♀ 0 · ♂ 0",
			"Telița H3":     "♀ 0 · ♂ 0",
			"Telița H6":     "♀ 0 · ♂ 0",
			"Telița H5-1":   "♀ 0 · ♂ 0",
			"Telița H5-2":   "♀ 0 · ♂ 0",
			"Telița empty":  "2026-02-28",
		},
		got)

	transfer := `{"date":"2026-11-18","fromSectionId":"` + b.sectionOf(t, "hirbovat", "H6.2").String() +
		`","toSectionId":"` + b.sectionOf(t, "telita", "H1").String() + `","F":475,"M":5`
	c = b.do(t, b.owner, http.MethodPost, "/api/entries/transfer", transfer+`,"dryRun":true}`)
	if c.status != http.StatusOK {
		t.Fatalf("transfer dry run: %d %s, want 200", c.status, c.body)
	}
	var dry struct {
		Effects []struct {
			Farm string `json:"farm"`
			Line string `json:"line"`
			Sub  string `json:"sub"`
		} `json:"effects"`
		Sections []struct {
			Code   string `json:"code"`
			Farm   string `json:"farm"`
			Before m7Pair `json:"before"`
			After  m7Pair `json:"after"`
		} `json:"sections"`
	}
	decode(t, c.body, &dry)
	if len(dry.Effects) != 2 || len(dry.Sections) != 2 {
		t.Fatalf("transfer dry run: %s, want two effects and two sections", c.body)
	}
	checkBoard(t,
		map[string]string{
			"effect 1 line": "Ciclul la Hîrbovăț continuă, sapt. 59",
			"effect 1 sub":  "rămân ♀ 12 086 · ♂ 789",
			"effect 2 line": "Ciclu nou la Telița, sapt. 59",
			"effect 2 sub":  "ferma e goală",
			"H6.2 before":   "♀ 475 · ♂ 5",
			"H6.2 after":    "♀ 0 · ♂ 0",
			"H1 before":     "♀ 0 · ♂ 0",
			"H1 after":      "♀ 475 · ♂ 5",
		},
		map[string]string{
			"effect 1 line": dry.Effects[0].Line,
			"effect 1 sub":  dry.Effects[0].Sub,
			"effect 2 line": dry.Effects[1].Line,
			"effect 2 sub":  dry.Effects[1].Sub,
			"H6.2 before":   "♀ " + fmtx.Int(int64(dry.Sections[0].Before.F)) + " · ♂ " + fmtx.Int(int64(dry.Sections[0].Before.M)),
			"H6.2 after":    "♀ " + fmtx.Int(int64(dry.Sections[0].After.F)) + " · ♂ " + fmtx.Int(int64(dry.Sections[0].After.M)),
			"H1 before":     "♀ " + fmtx.Int(int64(dry.Sections[1].Before.F)) + " · ♂ " + fmtx.Int(int64(dry.Sections[1].Before.M)),
			"H1 after":      "♀ " + fmtx.Int(int64(dry.Sections[1].After.F)) + " · ♂ " + fmtx.Int(int64(dry.Sections[1].After.M)),
		})

	c = b.do(t, b.owner, http.MethodPost, "/api/entries/transfer", transfer+`,"clientRequestId":"`+uuid.NewString()+`"}`)
	if c.status != http.StatusCreated {
		t.Fatalf("transfer: %d %s, want 201", c.status, c.body)
	}
	// The new Telița cycle: Seria 2026, opened on 18.11.2026 by the system
	// with the farm's guide (§6.4, D39).
	var started, series string
	var guideMatches bool
	if err := b.d.App.QueryRow(t.Context(), `select c.started_by::text, s.name,
			c.guide_id is not null and c.guide_id = f.guide_id
		from cycle c join farm f on f.id = c.farm_id join series s on s.id = c.series_id
		where f.name_key = 'telita' and c.start_date = '2026-11-18' and c.end_date is null`).
		Scan(&started, &series, &guideMatches); err != nil {
		t.Fatalf("the new Telița cycle: %v", err)
	}
	checkBoard(t,
		map[string]string{"started by": "auto", "series": "Seria 2026", "guide": "farm guide"},
		map[string]string{
			"started by": started,
			"series":     series,
			"guide":      map[bool]string{true: "farm guide", false: "not the farm guide"}[guideMatches],
		})
}
