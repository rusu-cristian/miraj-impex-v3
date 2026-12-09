// Package messages holds every Romanian string the server returns, as typed
// functions (SPEC §7.0b). Strings are verbatim from SPEC §6–§8, with ș and ț
// in their comma-below forms (U+0219, U+021B), never the cedilla forms.
//
// A string marked "(proposed)" has no board yet; SPEC.md marks it the same way.
package messages

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/fmtx"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/num"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// Sign-in (SPEC §6.16).

// LoginRequired is the 400 for an empty login.
func LoginRequired() string { return "Scrie loginul." }

// PasswordRequired is the 400 for an empty password.
func PasswordRequired() string { return "Scrie parola." }

// LoginFailed is the 401 for an unknown login or a wrong password (the same
// sentence for both, so logins can't be probed).
func LoginFailed() string { return "Login sau parolă greșită." }

// LoginRateLimited is the 429 after too many failed attempts.
func LoginRateLimited() string { return "Prea multe încercări. Încearcă din nou peste 5 minute." }

// AccountDisabled is the 403 for a deactivated account (after a correct password).
func AccountDisabled() string { return "Contul tău este dezactivat. Vorbește cu administratorul." }

// Envelope codes (SPEC §7.0, §7.0a).

// PageForbidden is the 403 FORBIDDEN of a route the caller's role may not use
// (auth.RequireRole). A screen's own sentence (e.g. "Nu ai acces la Serii.")
// wins where SPEC gives one. (proposed)
func PageForbidden() string { return "Nu ai acces la această pagină." }

// FarmForbidden is the 403 FARM_FORBIDDEN for a farm outside the caller's farms.
func FarmForbidden() string { return "Nu ai acces la această fermă." }

// NotFound is the 404 NOT_FOUND of an /api path no route serves. (proposed)
func NotFound() string { return "Adresa cerută nu există." }

// MethodNotAllowed is the 405 METHOD_NOT_ALLOWED of an /api route called with
// a method it doesn't serve. (proposed)
func MethodNotAllowed() string { return "Operația nu este permisă la această adresă." }

// Internal is the 500 INTERNAL for anything unexpected. (proposed)
func Internal() string { return "A apărut o eroare. Încearcă din nou." }

// PayloadTooLarge is the 413 PAYLOAD_TOO_LARGE for a body over the route's limit. (proposed)
func PayloadTooLarge() string { return "Datele trimise sunt prea mari." }

// Unauthenticated is the 401 UNAUTHENTICATED for a missing, expired or revoked session. (proposed)
func Unauthenticated() string { return "Sesiunea a expirat. Intră din nou în cont." }

// Forbidden is the 403 FORBIDDEN for an Origin/CSRF/Content-Type refusal (§11.4). (proposed)
func Forbidden() string {
	return "Cererea a fost refuzată. Reîncarcă pagina și încearcă din nou."
}

// InvalidData is the generic VALIDATION issue message (malformed JSON, unknown
// field, wrong type, required) where §6 has no specific sentence. (proposed)
func InvalidData() string { return "Datele trimise nu sunt valide." }

// Unavailable is the 503 UNAVAILABLE when a deadline runs out. (proposed)
func Unavailable() string { return "Serviciul nu răspunde acum. Încearcă din nou." }

// History migration (SPEC §10.3). These texts are stored in the migrated rows.

// RegisterDifference is the note of every migrated `adjustment` row (glossary
// "diferență registru", D63).
func RegisterDifference() string { return "diferență registru" }

// FeedStockMove is the note of both rows of a migrated feed stock move
// between the ♀ and the ♂ stock (feed_stock_adjustment). (proposed)
func FeedStockMove() string { return "mutare ♀ → ♂" }

// TransferDeparture is the note of a migrated transfer entry whose birds left
// the source on an earlier day than they arrived; day is dd.mm.yyyy.
func TransferDeparture(day string) string { return "plecare " + day }

// Audit (SPEC §4.10).

// AuditKeyHensDead is the `changes[].key` of a corrected ♀ mortality value of
// a section ("H5.2 · găini moarte", the §4.10 example).
func AuditKeyHensDead(section string) string { return section + " · găini moarte" }

// Periods (SPEC §5.2, D52).

// PeriodCurrentCycle is the label of period `cycle` on the open cycle.
func PeriodCurrentCycle() string { return "Ciclul curent" }

// PeriodWholeCycle is the label of period `cycle` on a past cycle (D52).
func PeriodWholeCycle() string { return "Tot ciclul" }

// PeriodWeeks is the label of period `weeks:n`: "4 săpt.".
func PeriodWeeks(n int) string { return strconv.Itoa(n) + " săpt." }

// PeriodInterval is the label of period `interval:from,to`, the §11.3 range:
// "01.11–15.11.2026". (proposed)
func PeriodInterval(from, to timex.Day) string { return fmtx.Range(from, to) }

// IntervalInFuture is the 400 for an interval that ends after today:
// "Până la 20.11.2026 e în viitor. Alege o dată până la 18.11.2026."
func IntervalInFuture(to, today timex.Day) string {
	return "Până la " + fmtx.Day(to) + " e în viitor. Alege o dată până la " + fmtx.Day(today) + "."
}

// PeriodTable (SPEC §7.4).

// ScopeFarmTotal is the scope label of the farm view: "Total fermă".
func ScopeFarmTotal() string { return "Total fermă" }

// WeekRow is a week row's label: "SAPT 58 · 10.11–16.11" for a whole week,
// "SAPT 59 · 17.11–18.11 · 2 din 7 zile" for a partial one, and
// "SAPT 59 · 17.11 · 1 din 7 zile" for a one-day row (proposed).
func WeekRow(sapt int, from, to timex.Day) string {
	days := to.DaysSince(from) + 1
	span := fmtx.RangeNoYear(from, to)
	if days == 1 {
		span = fmtx.DayMonth(from)
	}
	label := fmtx.WeekLabel(sapt) + " · " + span
	if days < 7 {
		label += " · " + strconv.Itoa(days) + " din 7 zile"
	}
	return label
}

// TotalsLabel is the foot row's label over the loaded weeks: "Total SAPT 56–59"
// ("Total SAPT 58" for one week, proposed).
func TotalsLabel(saptFrom, saptTo int) string { return "Total " + fmtx.WeekRange(saptFrom, saptTo) }

// LoadMore is the load-more row (D190, D192): next = the weeks the next press
// loads, then the loaded span and how many of the cycle's weeks are loaded:
// "Încarcă încă 4 săptămâni · SAPT 56–59 · 4 din 40". One week: "Încarcă încă
// o săptămână · …" (proposed); 20 or more: "Încarcă încă 20 de săptămâni · …"
// (proposed).
func LoadMore(next, loadedFrom, loadedTo, loadedWeeks, totalWeeks int) string {
	return "Încarcă încă " + weeksWord(next) + " · " + fmtx.WeekRange(loadedFrom, loadedTo) + " · " +
		strconv.Itoa(loadedWeeks) + " din " + strconv.Itoa(totalWeeks)
}

// weeksWord is n weeks in Romanian: "o săptămână", "4 săptămâni", and "de"
// before the noun when the number ends in 00 or 20–99 ("20 de săptămâni",
// "101 săptămâni").
func weeksWord(n int) string { return countNoun(n, "o săptămână", "săptămâni") }

// countNoun is n with its plural noun, or one for n = 1, with "de" before the
// noun when the number ends in 00 or 20–99: countNoun(8, "1 rând", "rânduri")
// = "8 rânduri", countNoun(20, …) = "20 de rânduri", countNoun(101, …) =
// "101 rânduri".
func countNoun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	if r := n % 100; n >= 20 && (r == 0 || r >= 20) {
		return strconv.Itoa(n) + " de " + many
	}
	return strconv.Itoa(n) + " " + many
}

// CycleStartNote replaces the load-more row once the cycle's first week is
// loaded: "Începutul ciclului · SAPT 20".
func CycleStartNote(sapt int) string { return "Începutul ciclului · " + fmtx.WeekLabel(sapt) }

// EmptyNext is the next step of a period with no data: "Alege ciclul curent".
func EmptyNext() string { return "Alege ciclul curent" }

// NoteDeathsIncludeCulls is the Rezumat table note (§7.4; M2 Q6 d).
func NoteDeathsIncludeCulls() string { return "Morți include sacrificările, ca în registru." }

// weekdays are the day-row weekday labels of §5.1, Sunday first like time.Weekday.
var weekdays = [7]string{"Du", "Lu", "Ma", "Mi", "Jo", "Vi", "Sâ"}

// Weekday is a day row's weekday label: Lu Ma Mi Jo Vi Sâ Du.
func Weekday(d time.Weekday) string { return weekdays[d] }

// PeriodTable group and leaf labels (§7.4). Growth Rezumat labels are
// (proposed): §7.4 names the groups but gives no example.

// GroupAlive is the "vii" group: "În viață".
func GroupAlive() string { return "În viață" }

// GroupDeaths is the "morti" group (mortality + culls): "Morți".
func GroupDeaths() string { return "Morți" }

// GroupLay is the "ouat" group: "Ouat".
func GroupLay() string { return "Ouat" }

// GroupFeedKg is the "hranaKg" group: "Hrană kg".
func GroupFeedKg() string { return "Hrană kg" }

// GroupSale is the "vanzare" group: "Vânzare".
func GroupSale() string { return "Vânzare" }

// GroupFeedG is the growth Rezumat group g/pasăre ♀ · ♂ (efectiv · ghid). (proposed)
func GroupFeedG() string { return "g/pasăre" }

// GroupWeightF is the growth Rezumat group of the ♀ weighings. (proposed)
func GroupWeightF() string { return "Greutate ♀" }

// LeafHens is the ♀ leaf.
func LeafHens() string { return "♀" }

// LeafRoosters is the ♂ leaf.
func LeafRoosters() string { return "♂" }

// LeafEggs is the egg count leaf: "ouă".
func LeafEggs() string { return "ouă" }

// LeafLayPct is the lay % leaf: "% ouat".
func LeafLayPct() string { return "% ouat" }

// LeafGuide is a guide leaf: "ghid".
func LeafGuide() string { return "ghid" }

// LeafHatching is the hatching-egg count leaf: "incub.".
func LeafHatching() string { return "incub." }

// LeafHatchingPct is the hatching-egg % leaf: "% incub.".
func LeafHatchingPct() string { return "% incub." }

// LeafFloor is the floor-egg count leaf: "jos".
func LeafFloor() string { return "jos" }

// LeafFloorPct is the floor-egg % leaf: "% jos".
func LeafFloorPct() string { return "% jos" }

// LeafActual is an actual-value leaf next to its guide: "efectiv". (proposed)
func LeafActual() string { return "efectiv" }

// LeafWeightMean is the mean weighing leaf: "medie g". (proposed)
func LeafWeightMean() string { return "medie g" }

// LeafVsGuide is a difference-from-guide leaf: "față de ghid". (proposed)
func LeafVsGuide() string { return "față de ghid" }

// SexLeaf prefixes a leaf word with the sex sign: SexLeaf("F", LeafActual())
// = "♀ efectiv". It panics on another sex value (a programming error). (proposed)
func SexLeaf[S ~string](sex S, word string) string { return sexSign(sex) + " " + word }

// sexSign is the sex sign "♀" or "♂"; it panics on another sex value.
func sexSign[S ~string](sex S) string {
	switch sex {
	case "F":
		return LeafHens()
	case "M":
		return LeafRoosters()
	default:
		panic("messages: unknown sex " + string(sex))
	}
}

// Farm page (SPEC §7.3, M2 D5, Q4).

// CycleLabel is a CycleSelector line: "22.02.2026–azi · SAPT 20–59" for the
// open cycle (end nil), "07.03.2025–28.01.2026 · SAPT 19–65" for a closed one
// (the §11.3 range).
func CycleLabel(start timex.Day, end *timex.Day, saptFrom, saptTo int) string {
	dates := fmtx.Day(start) + fmtx.EnDash + "azi"
	if end != nil {
		dates = fmtx.Range(start, *end)
	}
	return dates + " · " + fmtx.WeekRange(saptFrom, saptTo)
}

// FarmEmpty is the empty-farm state: "Ferma e goală din 28.02.2026. Ultimul
// ciclu: Seria 2026, SAPT 1–21."
func FarmEmpty(since timex.Day, series string, saptFrom, saptTo int) string {
	return "Ferma e goală din " + fmtx.Day(since) + ". Ultimul ciclu: " + series + ", " +
		fmtx.WeekRange(saptFrom, saptTo) + "."
}

// FarmNoCycle is the state of a farm that never had a cycle. (proposed, M2 Q4 c)
func FarmNoCycle() string { return "Ferma nu are încă niciun ciclu." }

// CycleStartsHint is the line under an empty farm's state (S4 board).
func CycleStartsHint() string { return "Ciclul pornește la prima populare sau transfer." }

// Rezumat summary (SPEC §5.13, §7.6, M2 D6, Q6 c).

// ReadoutLay is the laying readout: "SAPT 59 · efectiv 40,4% · ghid 57,6% · −17,2 pct".
func ReadoutLay(sapt int, value, guide, diffPts decimal.Decimal) string {
	return fmtx.WeekLabel(sapt) + " · efectiv " + fmtx.Percent(value) + " · ghid " + fmtx.Percent(guide) +
		" · " + fmtx.Points(diffPts)
}

// ReadoutLayNoGuide is the laying readout without a guide figure: "SAPT 59 ·
// efectiv 40,4% · ghid – fără ghid" for a cycle without a guide (S4 board),
// "… · ghid – fără date în ghid" when the guide has no row (proposed).
func ReadoutLayNoGuide(sapt int, value decimal.Decimal, cycleHasGuide bool) string {
	return fmtx.WeekLabel(sapt) + " · efectiv " + fmtx.Percent(value) + " · ghid " + noGuide(cycleHasGuide)
}

// ReadoutGrowth is the growth readout, the latest ♀ weight vs the guide of
// SAPT − 1: "SAPT 21 · efectiv 2 553 g · ghid 2 370 g · +7,7%". (proposed, M2 Q6 c)
func ReadoutGrowth(sapt int, value, guide, diffPct decimal.Decimal) string {
	return fmtx.WeekLabel(sapt) + " · efectiv " + grams(value) + " · ghid " + grams(guide) + " · " +
		fmtx.PercentDiff(diffPct)
}

// ReadoutGrowthNoGuide is ReadoutGrowth without a guide figure: "SAPT 21 ·
// efectiv 2 553 g · ghid – fără ghid" / "… · ghid – fără date în ghid". (proposed)
func ReadoutGrowthNoGuide(sapt int, value decimal.Decimal, cycleHasGuide bool) string {
	return fmtx.WeekLabel(sapt) + " · efectiv " + grams(value) + " · ghid " + noGuide(cycleHasGuide)
}

func grams(g decimal.Decimal) string { return fmtx.Dec(g, 0) + " g" }

// noGuide is the "–" text of a missing guide figure (§11.3).
func noGuide(cycleHasGuide bool) string {
	if cycleHasGuide {
		return "– fără date în ghid"
	}
	return "– fără ghid"
}

// CumMortalityGuideNote is the note of the cumulative-mortality stat (§5.5).
func CumMortalityGuideNote() string { return "(ghid din intrarea în ouat)" }

// HallEmptySince names an empty hall in a stat note: "H7 goală din 14.11".
func HallEmptySince(hall string, since timex.Day) string {
	return hall + " goală din " + fmtx.DayMonth(since)
}

// EmptyHallTile is the one muted line of an empty hall among the section
// tiles: "goală din 14.11.2026 · H7.1, H7.2".
func EmptyHallTile(since timex.Day, sections []string) string {
	return "goală din " + fmtx.Day(since) + " · " + strings.Join(sections, ", ")
}

// Writes (SPEC §3.1, §3.2, §7.0; M3).

// FutureDate refuses a date after today, for every role (§3.2): "20.11.2026 e
// în viitor. Alege o dată până la 18.11.2026." A write answers it as 422
// REFUSED, a form-state GET as 400 VALIDATION on `date` (M3 D5, D8).
func FutureDate(date, today timex.Day) string {
	return fmtx.Day(date) + " e în viitor. Alege o dată până la " + fmtx.Day(today) + "."
}

// PastDayVet is the 403 PAST_DAY_VET of a vet writing a day other than today
// (Z1, H6), and the form state's lockedReason on a past day (§3.2).
func PastDayVet() string { return "Pentru zilele trecute cere managerului." }

// SeriesClosed is the 409 SERIES_CLOSED of a write dated inside a cycle of a
// closed series, and the form state's lockedReason there (§3.1): "Seria 2025
// e închisă: nu mai primește înregistrări sau corecții." (proposed)
func SeriesClosed(series string) string {
	return series + " e închisă: nu mai primește înregistrări sau corecții."
}

// Stale is the 409 STALE of a version mismatch or a clientRequestId reused by
// another user or on another route (§7.0). (proposed)
func Stale() string {
	return "Înregistrarea s-a schimbat între timp. Reîncarcă și încearcă din nou."
}

// EntryAlreadySaved is the 409 ALREADY_ENTERED of a clientRequestId whose
// stored reply was purged (§7.0): no value collides, the key's entry exists.
// (proposed: the Q3 alternative sentence)
func EntryAlreadySaved() string {
	return "Valorile acestei zile sunt deja introduse. Deschide înregistrarea ca să le modifici."
}

// Hrană zilnică (SPEC §6.3, M3 D5, D6).

// FeedAlreadyEntered is the 409 ALREADY_ENTERED of a Hrană zilnică row whose
// (section, day, sex) is live in another entry, named by the first colliding
// row; at is the owning entry's creation time: "H5.1 ♀ are deja hrana
// introdusă pe 18.11.2026 la 08:44. Apasă Editează ca să schimbi valorile."
// (proposed, M3 Q3)
func FeedAlreadyEntered[S ~string](section string, sex S, date timex.Day, at time.Time) string {
	return section + " " + sexSign(sex) + " are deja hrana introdusă pe " + fmtx.Day(date) + " la " +
		fmtx.TimeOfDay(at) + ". Apasă Editează ca să schimbi valorile."
}

// FeedGOutOfRange is H1, g outside 1–300: "H1.1 ♀: 350 g e peste limită.
// Scrie o valoare între 1 și 300 g." Below 1 it says "e sub limită"
// (proposed). g is shown as sent (up to 4 decimals).
func FeedGOutOfRange[S ~string](section string, sex S, g decimal.Decimal) string {
	side := "peste"
	if g.LessThan(decimal.NewFromInt(1)) {
		side = "sub"
	}
	return section + " " + sexSign(sex) + ": " + fmtx.DecUpTo(g, 4) + " g e " + side +
		" limită. Scrie o valoare între 1 și 300 g."
}

// FeedTypeWrongSex is H2 for a type whose for_sex is not the row's sex:
// "Cocoși nu e pentru găini. Alege alt tip." (proposed)
func FeedTypeWrongSex[S ~string](feedType string, sex S) string {
	return feedType + " nu e pentru " + fmtx.SexWord(sex) + ". Alege alt tip."
}

// FeedTypeRetired is H2 for an inactive type: "Breeder 1 e retras. Alege alt
// tip." (proposed, M3 Q4)
func FeedTypeRetired(feedType string) string { return feedType + " e retras. Alege alt tip." }

// NoBirdsAtDayStart is H3, a row for a section × sex without birds at the
// start of the day (also a hall or a retired section): "H7.1 nu are găini la
// începutul zilei 18.11.2026." (proposed)
func NoBirdsAtDayStart[S ~string](section string, sex S, date timex.Day) string {
	return section + " nu are " + fmtx.SexWord(sex) + " la începutul zilei " + fmtx.Day(date) + "."
}

// FeedGuideDeviation is the H4 warning: "H5.2 ♂: 173 g, cu 11% peste ghidul
// de 156 g. Verifică gramajul; se poate salva." ("sub ghidul" when below).
// diffPct = 100 × (g / guide − 1) at full precision; the text shows its
// absolute value as a whole percent, rounded half away from zero.
func FeedGuideDeviation[S ~string](section string, sex S, g, guide, diffPct decimal.Decimal) string {
	side := "peste"
	if diffPct.Sign() < 0 {
		side = "sub"
	}
	return section + " " + sexSign(sex) + ": " + fmtx.DecUpTo(g, 1) + " g, cu " + fmtx.Dec(diffPct.Abs(), 0) +
		"% " + side + " ghidul de " + fmtx.DecUpTo(guide, 1) + " g. Verifică gramajul; se poate salva."
}

// StockWouldGoNegative is the H5 STOCK_NEGATIVE warning with the lowest stock
// in whole kg: "Stocul de Breeder 2 la Hîrbovăț ar ajunge la −1 240 kg.
// Verifică livrările." A stock below 0 never reads as 0 (COR-4, M4 D9): when
// whole kg round to 0 it shows one decimal ("−0,3 kg"), and at least −0,1.
func StockWouldGoNegative(feedType, farm string, kg decimal.Decimal) string {
	return "Stocul de " + feedType + " la " + farm + " ar ajunge la " + negativeKg(kg) + " kg. Verifică livrările."
}

// negativeKg is kg in whole kg, or with one decimal (at least −0,1) for a
// negative kg that whole-kg rounding would show as 0.
func negativeKg(kg decimal.Decimal) string {
	if kg.Sign() >= 0 || num.Round(kg, 0).Sign() != 0 {
		return fmtx.Dec(kg, 0)
	}
	if tenth := decimal.New(-1, -1); num.Round(kg, 1).GreaterThan(tenth) {
		kg = tenth
	}
	return fmtx.Dec(kg, 1)
}

// FeedDailySaved is the save Toast: "Hrană zilnică salvată · 8 rânduri ·
// 2 457,9 kg · stoc Breeder 2: 31 665 kg" (kg 1 decimal, stock whole kg;
// "1 rând" and "20 de rânduri" proposed).
func FeedDailySaved(rows int, kg decimal.Decimal, stockType string, stock decimal.Decimal) string {
	return "Hrană zilnică salvată · " + rowsWord(rows) + " · " + fmtx.Dec(kg, 1) + " kg · stoc " + stockType + ": " +
		fmtx.Dec(stock, 0) + " kg"
}

// FeedDailySummary is the audit summary and journal name of a save: rows of
// the save out of the section × sex rows with birds that day: "Hrană zilnică ·
// 8 din 8 rânduri · 2 457,9 kg" (S4 board).
func FeedDailySummary(rows, of int, kg decimal.Decimal) string {
	return "Hrană zilnică · " + strconv.Itoa(rows) + " din " + rowsWord(of) + " · " + fmtx.Dec(kg, 1) + " kg"
}

func rowsWord(n int) string { return countNoun(n, "1 rând", "rânduri") }

// Stock and days left (SPEC §5.8, §7.12; M3 D7).

// StockBelowZero is the `abatere` reason of a stock below 0.
func StockBelowZero() string { return "stoc sub 0 · verifică livrările" }

// StockBelowDays is the `abatere` reason of days left under
// alert.stock_days_min: "sub pragul de 5 zile" ("1 zi", "20 de zile" proposed).
func StockBelowDays(minDays decimal.Decimal) string { return "sub pragul de " + daysWord(minDays) }

// StockNoConsumption is the `oprit` reason of a type with no consumption over
// the alert.stock_avg_days window: "– fără consum în ultimele 3 zile"
// ("… în ultima zi" for a 1-day window, proposed).
func StockNoConsumption(days int) string {
	if days == 1 {
		return "– fără consum în ultima zi"
	}
	return "– fără consum în ultimele " + countNoun(days, "1 zi", "zile")
}

// NoOpenCycle is the `oprit` reason of a farm without an open cycle.
func NoOpenCycle() string { return "fără ciclu deschis" }

// LastCycleClosed is the sub line of that farm's row: "ultimul ciclu: Seria
// 2026, închis pe 28.02.2026".
func LastCycleClosed(series string, closed timex.Day) string {
	return "ultimul ciclu: " + series + ", închis pe " + fmtx.Day(closed)
}

// daysWord is a day count: "5 zile", "1 zi", "20 de zile", "2,5 zile".
func daysWord(d decimal.Decimal) string {
	if d.IsInteger() && d.Sign() > 0 && d.LessThan(decimal.NewFromInt(1_000_000)) {
		return countNoun(int(d.IntPart()), "1 zi", "zile")
	}
	return fmtx.DecUpTo(d, 1) + " zile"
}

// Consum (SPEC §7.4, §7.12; M3 D11, Q2, Q8).

// GroupConsumKg is the Consum kg group: "Hrană · kg".
func GroupConsumKg() string { return "Hrană · kg" }

// GroupConsumG is the Consum g/bird group: "Hrană · g/pasăre". Its leaves are
// SexLeaf(sex, LeafActual() | LeafGuide() | LeafVsGuide()).
func GroupConsumG() string { return "Hrană · g/pasăre" }

// LeafState is the Consum state column: "stare".
func LeafState() string { return "stare" }

// NoteConsumG is the Consum foot note (§7.12) with tolerance.feed_pct:
// "g/pasăre: zi = g din registru; săptămână, secțiune și perioadă = kg ÷
// zile-pasăre (♀ după găini, ♂ după cocoși). Toleranță ±10%."
func NoteConsumG(tolerancePct decimal.Decimal) string {
	return "g/pasăre: zi = g din registru; săptămână, secțiune și perioadă = kg ÷ zile-pasăre (♀ după găini, " +
		"♂ după cocoși). Toleranță ±" + fmtx.DecUpTo(tolerancePct, 1) + "%."
}

// RecordedKgWeek is one week of the D163 note, newest first.
type RecordedKgWeek struct {
	Sapt  int
	Spans []RecordedKgSpan
}

// RecordedKgSpan is the halls of a week whose rows differ over the same days.
type RecordedKgSpan struct {
	Halls    []string
	From, To timex.Day
}

// NoteRecordedKg is the D163 Consum note: allocations whose register kg
// differs from g × birds, per week, hall group and days: "♀ 460
// kg/compartiment în registru (g × păsări ≈ 690 kg): SAPT 57: H5, H6
// 03.11–04.11 · H7 03.11–06.11; SAPT 56: H6 02.11." (proposed format, M3 Q8;
// kg whole).
func NoteRecordedKg[S ~string](sex S, recordedKg, computedKg decimal.Decimal, weeks []RecordedKgWeek) string {
	ws := make([]string, 0, len(weeks))
	for _, w := range weeks {
		spans := make([]string, 0, len(w.Spans))
		for _, sp := range w.Spans {
			days := fmtx.DayMonth(sp.From)
			if sp.To != sp.From {
				days = fmtx.RangeNoYear(sp.From, sp.To)
			}
			spans = append(spans, strings.Join(sp.Halls, ", ")+" "+days)
		}
		ws = append(ws, fmtx.WeekLabel(w.Sapt)+": "+strings.Join(spans, " · "))
	}
	return sexSign(sex) + " " + fmtx.Dec(recordedKg, 0) + " kg/compartiment în registru (g × păsări ≈ " +
		fmtx.Dec(computedKg, 0) + " kg): " + strings.Join(ws, "; ") + "."
}

// Livrare hrană (SPEC §6.7, S13; M4 D5, Q9, Q13, Q15, Q16).

// DeliveryQtyRequired is the 400 of a missing or non-positive qtyKg: "Scrie
// câte kg de Breeder 2 s-au livrat la Hîrbovăț."
func DeliveryQtyRequired(feedType, farm string) string {
	return "Scrie câte kg de " + feedType + " s-au livrat la " + farm + "."
}

// PriceForbidden is the 403 PRICE_FORBIDDEN of a manager's request with price
// fields, or a manager on a price write (§6.7, M4 Q10).
func PriceForbidden() string { return "Prețul îl adaugă proprietarul în Prețuri hrană." }

// DeliveryAdded is the save Toast, kg as typed (up to 1 decimal) and the stock
// of the type at the end of the delivery date in whole kg: "Livrare adăugată ·
// 9 000 kg Breeder 2 · stoc Hîrbovăț: 25 140 kg · fără preț".
func DeliveryAdded(kg decimal.Decimal, feedType, farm string, stock decimal.Decimal) string {
	return "Livrare adăugată · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType + " · stoc " + farm + ": " +
		fmtx.Dec(stock, 0) + " kg · " + Unpriced()
}

// DeliverySummary is the audit summary and journal name of a delivery:
// "Livrare · 9 000 kg Breeder 2". (proposed, M4 Q15)
func DeliverySummary(kg decimal.Decimal, feedType string) string {
	return "Livrare · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType
}

// deliveriesWord is a delivery count: "1 livrare", "4 livrări", "20 de livrări".
func deliveriesWord(n int) string { return countNoun(n, "1 livrare", "livrări") }

// Prețuri hrană (SPEC §6.8, §7.13, S12; M4 Q10, Q11, Q15).

// PricesSaved is the S12 save Toast: "Prețuri salvate · 4 livrări · 18 160 kg
// intră în cost" (kg up to 1 decimal).
func PricesSaved(count int, kg decimal.Decimal) string {
	return "Prețuri salvate · " + deliveriesWord(count) + " · " + fmtx.DecUpTo(kg, 1) + " kg intră în cost"
}

// PricesSummary is the audit summary of a price batch: "Prețuri · 4 livrări ·
// 18 160 kg". (proposed, M4 Q10)
func PricesSummary(count int, kg decimal.Decimal) string {
	return "Prețuri · " + deliveriesWord(count) + " · " + fmtx.DecUpTo(kg, 1) + " kg"
}

// PricePerKgNotPositive is the 400 of a pricePerKg ≤ 0, naming the delivery by
// type and date: "Cocoși 17.02.2026: scrie un preț mai mare de 0 lei/kg".
func PricePerKgNotPositive(feedType string, date timex.Day) string {
	return feedType + " " + fmtx.Day(date) + ": scrie un preț mai mare de 0 lei/kg"
}

// TotalLeiNotPositive is the 400 of a totalLei ≤ 0: "Cocoși 17.02.2026: scrie
// un total mai mare de 0 lei". (proposed, M4 Q10)
func TotalLeiNotPositive(feedType string, date timex.Day) string {
	return feedType + " " + fmtx.Day(date) + ": scrie un total mai mare de 0 lei"
}

// PriceBothGiven is the 400 of an item with both pricePerKg and totalLei:
// "Cocoși 17.02.2026: scrie prețul pe kg sau totalul, nu amândouă." (proposed,
// M4 Q10)
func PriceBothGiven(feedType string, date timex.Day) string {
	return feedType + " " + fmtx.Day(date) + ": scrie prețul pe kg sau totalul, nu amândouă."
}

// AuditKeyPricePerKg is the `changes[].key` of a delivery's lei/kg: "Breeder 2
// · 12.11.2026 · lei/kg". (proposed, M4 Q10)
func AuditKeyPricePerKg(feedType string, date timex.Day) string {
	return feedType + " · " + fmtx.Day(date) + " · lei/kg"
}

// AuditKeyTotalLei is the `changes[].key` of a delivery's total: "Breeder 2 ·
// 12.11.2026 · total lei". (proposed, M4 Q10)
func AuditKeyTotalLei(feedType string, date timex.Day) string {
	return feedType + " · " + fmtx.Day(date) + " · total lei"
}

// UndoDayEnded is the 409 STALE of a price undo token used after 23:59 of the
// save day: "Nu se mai poate anula: ziua salvării s-a încheiat." (proposed,
// M4 Q11)
func UndoDayEnded() string { return "Nu se mai poate anula: ziua salvării s-a încheiat." }

// PricesUndone is the price undo Toast: "Prețuri anulate · 4 livrări înapoi
// fără preț". (proposed, M4 Q11)
func PricesUndone(count int) string {
	return "Prețuri anulate · " + deliveriesWord(count) + " înapoi " + Unpriced()
}

// Price change (SPEC §6.8, §6.15, S11 Modifică; M4 Q12).

// PriceChangeReasonRequired is the 400 of a price change without a Motiv, the
// prices in lei/kg with 2 decimals: "Breeder 2 13.11.2026: scrie motivul ca să
// schimbi prețul din 7,76 în 7,74 lei/kg".
func PriceChangeReasonRequired(feedType string, date timex.Day, oldPerKg, newPerKg decimal.Decimal) string {
	return feedType + " " + fmtx.Day(date) + ": scrie motivul ca să schimbi prețul din " + fmtx.Dec(oldPerKg, 2) +
		" în " + fmtx.Dec(newPerKg, 2) + " lei/kg"
}

// ReasonTooLong is the §6.15 400 of a trimmed Motiv over limit characters:
// "Motivul are 212 caractere; cel mult 200. Scurtează-l cu 12 ca să poți
// salva." ("220 de caractere" proposed.)
func ReasonTooLong(length, limit int) string {
	return "Motivul are " + countNoun(length, "1 caracter", "caractere") + "; cel mult " + strconv.Itoa(limit) +
		". Scurtează-l cu " + strconv.Itoa(length-limit) + " ca să poți salva."
}

// NothingChanged is the 422 of a correction or price change that changes no
// figure (§6.15). (proposed)
func NothingChanged() string { return "Nu ai schimbat nicio cifră." }

// PriceChanged is the price change Toast, lei/kg with 2 decimals and the total
// in whole lei: "Preț schimbat · Breeder 2 · 13.11.2026 · 7,74 lei/kg · 198 454
// lei". (proposed, M4 Q12)
func PriceChanged(feedType string, date timex.Day, perKg, totalLei decimal.Decimal) string {
	return "Preț schimbat · " + feedType + " · " + fmtx.Day(date) + " · " + fmtx.Dec(perKg, 2) + " lei/kg · " +
		fmtx.Dec(totalLei, 0) + " lei"
}

// PriceChangeSummary is the audit summary of a price change, the delivery by
// type and date: "Preț schimbat · Breeder 2 · 13.11.2026". The old and new
// prices and the Motiv are in the row's changes and reason, so the summary,
// like the batch's, names no price. (proposed, M4 T7)
func PriceChangeSummary(feedType string, date timex.Day) string {
	return "Preț schimbat · " + feedType + " · " + fmtx.Day(date)
}

// Rapoarte › Hrană: Livrări and Cost (SPEC §5.9, §7.12, S11; M4 D6, Q6, Q8).

// Unpriced is the tag of a delivery without a price: "fără preț".
func Unpriced() string { return "fără preț" }

// PricedFromRegister is `pricedBy` of a migrated price: "din registru" (D163).
func PricedFromRegister() string { return "din registru" }

// CostRowLabel is a Cost row's label: "Telița · Seria 2026".
func CostRowLabel(farm, series string) string { return farm + " · " + series }

// CostSpanClosed is the span of a closed cycle's Cost row, the §11.3 range:
// "07.10.2025–28.02.2026".
func CostSpanClosed(from, to timex.Day) string { return fmtx.Range(from, to) }

// CostSpanOpen is the span of the open cycle's Cost row: "din 22.02.2026 ·
// SAPT 59".
func CostSpanOpen(start timex.Day, saptToday int) string {
	return "din " + fmtx.Day(start) + " · " + fmtx.WeekLabel(saptToday)
}

// UnpricedSpan is the first–last date of a cycle's unpriced deliveries:
// "17.02–12.11.2026"; one day alone is "17.02.2026" (proposed).
func UnpricedSpan(first, last timex.Day) string {
	if first == last {
		return fmtx.Day(first)
	}
	return fmtx.Range(first, last)
}

// CostNoEggsGrowth is the `eggReason` of a growth cycle's lei/ou: "creștere,
// fără ouă".
func CostNoEggsGrowth() string { return "creștere, fără ouă" }

// CostNoEggs is the `eggReason` of a laying cycle (or a series total) without
// eggs in the period yet: "fără ouă în perioadă". (proposed, M4 T3)
func CostNoEggs() string { return "fără ouă în perioadă" }

// CostSeriesTotal is the Cost total row's label: "Total Seria 2026".
func CostSeriesTotal(series string) string { return "Total " + series }

// Zilnic (SPEC §6.2, S6; M5 Q3, Q5, Q15).

// DailyField is a bird field of a Zilnic section × sex, named as in the JSON
// body (§7.8 DailySex).
type DailyField string

// The Zilnic bird fields.
const (
	FieldMortality   DailyField = "mortality"
	FieldCull        DailyField = "cull"
	FieldCullReason  DailyField = "cullReason"
	FieldSexingError DailyField = "sexingError"
)

// EggField is a field of a Zilnic egg row, named as in the JSON body (§7.8
// DailyEggs).
type EggField string

// The Zilnic egg fields.
const (
	FieldFloor      EggField = "floor"
	FieldCat1       EggField = "cat1"
	FieldCat2       EggField = "cat2"
	FieldCat3       EggField = "cat3"
	FieldHatching   EggField = "hatching"
	FieldAvgWeightG EggField = "avgWeightG"
)

// FeedField is a field of a Hrană zilnică row, named as in the JSON body.
type FeedField string

// The Hrană zilnică fields.
const (
	FieldG          FeedField = "g"
	FieldFeedTypeID FeedField = "feedTypeId"
)

// DeliveryField is an editable field of a Livrare hrană, named as in the JSON
// body (M5 Q11).
type DeliveryField string

// The editable Livrare hrană fields.
const (
	FieldQtyKg              DeliveryField = "qtyKg"
	FieldDeliveryFeedTypeID DeliveryField = "feedTypeId"
	FieldNote               DeliveryField = "note"
)

// NotAnInteger is Z2, a count that is not an integer ≥ 0 (a sexing error
// that is not an integer): "H5.1 ♀: scrie un număr întreg." (proposed)
func NotAnInteger[S ~string](section string, sex S) string {
	return section + " " + sexSign(sex) + ": scrie un număr întreg."
}

// EggCountNotAnInteger is Z8 for an egg count that is not an integer ≥ 0:
// "H5: scrie un număr întreg." (proposed, the Z2 form)
func EggCountNotAnInteger(hall string) string { return hall + ": scrie un număr întreg." }

// NoBirdsOnDay is Z3, a value for a section × sex without birds that day (also
// a hall or a retired section), and eggs on a unit without hens at the start
// of the day: "H7.1 nu are găini pe 18.11.2026." (proposed)
func NoBirdsOnDay[S ~string](section string, sex S, date timex.Day) string {
	return section + " nu are " + fmtx.SexWord(sex) + " pe " + fmtx.Day(date) + "."
}

// CullReasonMissing is Z4, a cull without its reason: "H5.1 ♀: Motiv lipsă
// pentru 2 găini sacrificate pe 18.11.2026. Alege motivul: boală, șchiopătare
// sau altul." ("1 găină sacrificată", "1 cocoș sacrificat", "20 de cocoși
// sacrificați" proposed.)
func CullReasonMissing[S ~string](section string, sex S, culls int, date timex.Day) string {
	return section + " " + sexSign(sex) + ": Motiv lipsă pentru " + birdsWith(culls, sex, "sacrificată", "sacrificate", "sacrificat", "sacrificați") +
		" pe " + fmtx.Day(date) + ". Alege motivul: boală, șchiopătare sau altul."
}

// DayBoundExceeded is Z5, the §6.1 per-day bound: total = Mortalitate +
// Sacrificare + Eroare sexare (removals), available = the birds alive at the
// start of the day plus that day's inflows, field = the field the bound names
// and most its largest value: "H5.2 ♂: Mortalitate + Sacrificare + Eroare
// sexare = 3 230, peste cei 323 cocoși în viață pe 18.11.2026. La Mortalitate
// scrie cel mult 323." The bird count has no "de" (as SPEC writes "cei 323
// cocoși"); one bird is "cea 1 găină" / "cel 1 cocoș" (proposed).
func DayBoundExceeded[S ~string](section string, sex S, total, available int, date timex.Day, field DailyField, most int) string {
	return section + " " + sexSign(sex) + ": Mortalitate + Sacrificare + Eroare sexare = " + fmtx.Int(int64(total)) +
		", peste " + aliveArticle(available, sex) + " în viață pe " + fmtx.Day(date) + ". La " + dailyFieldName(field) +
		" scrie cel mult " + fmtx.Int(int64(most)) + "."
}

// DayBoundBanner is the Z5 SaveBar text: "refuzat · H5.2 ♂ 3 230 · cel mult 323".
func DayBoundBanner[S ~string](section string, sex S, total, most int) string {
	return "refuzat · " + section + " " + sexSign(sex) + " " + fmtx.Int(int64(total)) + " · cel mult " + fmtx.Int(int64(most))
}

// MortalitySpike is the Z6 MORTALITY_SPIKE warning: deaths typed, mean7 the
// 7-day mean (shown with one decimal) and factor alert.mortality_factor:
// "H6.1: 4 găini moarte, de peste 3 ori media pe 7 zile (0,9). Verifică
// numărătoarea; poți salva." ("1 găină moartă", "1 cocoș mort", "20 de cocoși
// morți" proposed.)
func MortalitySpike[S ~string](section string, sex S, deaths int, mean7, factor decimal.Decimal) string {
	return section + ": " + birdsWith(deaths, sex, "moartă", "moarte", "mort", "morți") + ", de peste " +
		fmtx.DecUpTo(factor, 1) + " ori media pe 7 zile (" + fmtx.Dec(mean7, 1) + "). Verifică numărătoarea; poți salva."
}

// EggsOnHall is Z7, eggs on a section that isn't its egg unit: "Ouăle se scriu
// pe hală: H5." (proposed)
func EggsOnHall(hall string) string { return "Ouăle se scriu pe hală: " + hall + "." }

// EggsGrowthFarm is Z7 at a growth farm: "Telița e fermă de creștere; ouăle se
// scriu doar la fermele de ouat." (proposed)
func EggsGrowthFarm(farm string) string {
	return farm + " e fermă de creștere; ouăle se scriu doar la fermele de ouat."
}

// EggWeightOutOfRange is Z8, Masa medie outside 20–120 g, shown as sent (up to
// 2 decimals): "H5: masa medie 130 g e în afara limitei. Scrie o valoare între
// 20 și 120 g." (proposed)
func EggWeightOutOfRange(hall string, g decimal.Decimal) string {
	return hall + ": masa medie " + fmtx.DecUpTo(g, 2) + " g e în afara limitei. Scrie o valoare între 20 și 120 g."
}

// DailyAlreadyEntered is Z9 for a bird value whose key is live in another
// entry, created at at: "H5.1 ♀ are deja valori introduse pe 18.11.2026 la
// 08:15. Apasă Editează ca să schimbi valorile." (proposed)
func DailyAlreadyEntered[S ~string](section string, sex S, date timex.Day, at time.Time) string {
	return section + " " + sexSign(sex) + " are deja valori introduse pe " + fmtx.Day(date) + " la " +
		fmtx.TimeOfDay(at) + ". Apasă Editează ca să schimbi valorile."
}

// EggsAlreadyEntered is Z9 for an egg row: "H5 are deja ouăle introduse pe
// 18.11.2026 la 08:15. Apasă Editează ca să schimbi valorile." (proposed)
func EggsAlreadyEntered(hall string, date timex.Day, at time.Time) string {
	return hall + " are deja ouăle introduse pe " + fmtx.Day(date) + " la " + fmtx.TimeOfDay(at) +
		". Apasă Editează ca să schimbi valorile."
}

// DailySaved is the Zilnic save Toast with bird values: sections with a bird
// value and Σ signed qty per sex: "Zilnic salvat · 4 secțiuni · ♀ −3 · ♂ 0".
func DailySaved(sections, f, m int) string {
	return "Zilnic salvat · " + sectionsWord(sections) + " · " + LeafHens() + " " + signedInt(f) + " · " +
		LeafRoosters() + " " + signedInt(m)
}

// DailyEggsSaved is the Toast of an egg-only Zilnic save: "Zilnic salvat · 2
// hale · 5 914 ouă". (proposed)
func DailyEggsSaved(halls, eggs int) string {
	return "Zilnic salvat · " + hallsWord(halls) + " · " + fmtx.Int(int64(eggs)) + " ouă"
}

// DailyEggs is the egg part of a Zilnic save's name: the halls with an egg
// row, in the order given (tree order), and Σ eggs of those rows (D18).
type DailyEggs struct {
	Halls []string
	Eggs  int
}

// DailySummary is the audit summary of a Zilnic save: "Mortalitate · 4
// secțiuni" (D178), eggs only "Ouă · H5, H6 · 5 914 ouă" (S4 board, M6 Q11)
// or both, "Mortalitate · 4 secțiuni · Ouă · H5, H6 · 5 914 ouă" (proposed).
// A zero section count leaves the bird part out; nil eggs or eggs without a
// hall leave the egg part out.
func DailySummary(sections int, eggs *DailyEggs) string {
	var parts []string
	if sections > 0 {
		parts = append(parts, "Mortalitate · "+sectionsWord(sections))
	}
	if p := dailyEggsPart(eggs); p != "" {
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}

// dailyEggsPart is "Ouă · H5, H6 · 5 914 ouă" ("1 ou", "20 de ouă"), or "".
func dailyEggsPart(eggs *DailyEggs) string {
	if eggs == nil || len(eggs.Halls) == 0 {
		return ""
	}
	return "Ouă · " + strings.Join(eggs.Halls, ", ") + " · " + countGrouped(eggs.Eggs, "ou", "ouă")
}

// MortalitySectionSummary is the audit summary of a per-section delete of a
// section's Zilnic bird values: "Mortalitate · H5.2". (proposed)
func MortalitySectionSummary(section string) string { return "Mortalitate · " + section }

// EggsHallSummary is the audit summary of a per-hall delete of its eggs: "Ouă
// · H5". (proposed)
func EggsHallSummary(hall string) string { return "Ouă · " + hall }

// Counts never below 0 (SPEC §6.1; M5 D4, Q4).

// CountAction is the write whose §6.1 check failed; it names the banner's
// subject.
type CountAction int

// The §6.1 banner subjects (Q4).
const (
	ActionSave       CountAction = iota // a create or a same-day author edit: "Salvarea" (proposed)
	ActionCorrection                    // a correction: "Corecția"
	ActionDelete                        // a delete or an undo: "Ștergerea" (proposed)
	ActionRestore                       // a restore: "Restaurarea" (proposed)
)

func (a CountAction) subject() string {
	switch a {
	case ActionSave:
		return "Salvarea"
	case ActionCorrection:
		return "Corecția"
	case ActionDelete:
		return "Ștergerea"
	case ActionRestore:
		return "Restaurarea"
	default:
		panic("messages: unknown count action " + strconv.Itoa(int(a)))
	}
}

// NegativeBanner is the §6.1 banner (error.message) of the first section × sex
// a write would take below 0: first = its first negative day and
// firstAliveEnd the birds at its end; todayAliveEnd = the birds at the end of
// today while still negative today, else nil.
//   - negative on earlier days only: "Corecția ar lăsa H6 cu −4 găini pe
//     16.02.2026. Nicio secțiune nu poate scădea sub 0."
//   - from an earlier day to today: "Corecția ar lăsa H5.2 cu −6 găini pe
//     17.11.2026 și cu −8 găini azi, 18.11.2026. Nicio secțiune nu poate
//     scădea sub 0."
//   - today only: "Corecția ar lăsa H5.2 cu −8 găini azi, 18.11.2026. Nicio
//     secțiune nu poate scădea sub 0."
func NegativeBanner[S ~string](a CountAction, section string, sex S, first timex.Day, firstAliveEnd int,
	todayAliveEnd *int, today timex.Day) string {
	var when string
	switch {
	case first == today:
		n := firstAliveEnd
		if todayAliveEnd != nil {
			n = *todayAliveEnd
		}
		when = "cu " + birds(n, sex) + " " + todayText(today)
	case todayAliveEnd == nil:
		when = "cu " + birds(firstAliveEnd, sex) + " pe " + fmtx.Day(first)
	default:
		when = "cu " + birds(firstAliveEnd, sex) + " pe " + fmtx.Day(first) + " și cu " + birds(*todayAliveEnd, sex) +
			" " + todayText(today)
	}
	return a.subject() + " ar lăsa " + section + " " + when + ". Nicio secțiune nu poate scădea sub 0."
}

// RemovalBound is the §6.1 field message of a removal raised too far: typed =
// the typed value, last = the last negative day, minAliveEnd the lowest end of
// day and most = typed + minAliveEnd: "H5.2 ♀ 4 292: ar lăsa −8 găini azi,
// 18.11.2026. Scrie cel mult 4 284." ("… pe 16.02.2026. …" when last is not
// today.)
func RemovalBound[S ~string](section string, sex S, typed int, last timex.Day, minAliveEnd int, today timex.Day, most int) string {
	return boundHead(section, sex, typed, last, minAliveEnd, today) + " Scrie cel mult " + fmtx.Int(int64(most)) + "."
}

// InflowBound is the §6.1 field message of an inflow lowered too far, least =
// typed − minAliveEnd: "H5.2 ♂ 4: ar lăsa −3 cocoși azi, 18.11.2026. Scrie cel
// puțin 7." (proposed, the Corectează removal form)
func InflowBound[S ~string](section string, sex S, typed int, last timex.Day, minAliveEnd int, today timex.Day, least int) string {
	return boundHead(section, sex, typed, last, minAliveEnd, today) + " Scrie cel puțin " + fmtx.Int(int64(least)) + "."
}

func boundHead[S ~string](section string, sex S, typed int, last timex.Day, minAliveEnd int, today timex.Day) string {
	day := "pe " + fmtx.Day(last)
	if last == today {
		day = todayText(today)
	}
	return section + " " + sexSign(sex) + " " + fmtx.Int(int64(typed)) + ": ar lăsa " + birds(minAliveEnd, sex) + " " + day + "."
}

func todayText(today timex.Day) string { return "azi, " + fmtx.Day(today) }

// Edit, Corectează, delete, undo, restore (SPEC §6.15, §7.8, S15, S16; M5 Q7–Q9, Q12, Q15).

// OwnEntryPastDay is the 403 FORBIDDEN of a vet changing or deleting their own
// entry after its creation day (S16 board).
func OwnEntryPastDay() string {
	return "Poți modifica sau șterge ce ai introdus doar în aceeași zi, până la 23:59. Pentru o corecție, spune-i " +
		"managerului; el o salvează cu motiv."
}

// AuditKeyDaily is the `changes[].key` of a Zilnic bird value: "H5.2 · găini
// moarte" (§4.10), "H5.2 · cocoși morți", "H5.2 · găini sacrificate", "H5.2 ·
// cocoși sacrificați", "H5.2 · motiv sacrificare găini", "H5.2 · eroare sexare
// cocoși". (proposed, M5 Q12, except the §4.10 example)
func AuditKeyDaily[S ~string](section string, sex S, field DailyField) string {
	female := sexIsF(sex)
	var what string
	switch field {
	case FieldMortality:
		what = pick(female, "găini moarte", "cocoși morți")
	case FieldCull:
		what = pick(female, "găini sacrificate", "cocoși sacrificați")
	case FieldCullReason:
		what = "motiv sacrificare " + fmtx.SexWord(sex)
	case FieldSexingError:
		what = "eroare sexare " + fmtx.SexWord(sex)
	default:
		panic("messages: unknown daily field " + string(field))
	}
	return section + " · " + what
}

// AuditKeyEggs is the `changes[].key` of a Zilnic egg value: "H5 · ouă jos",
// "H5 · Cat. 1", "H5 · incubabile", "H5 · masa medie g". (proposed, M5 Q12)
func AuditKeyEggs(hall string, field EggField) string {
	w := eggFieldWord(field)
	if field == FieldAvgWeightG {
		w += " g"
	}
	return hall + " · " + w
}

// AuditKeyFeed is the `changes[].key` of a Hrană zilnică value: "H5.1 · g
// găini", "H5.1 · tip hrană cocoși". (proposed, M5 Q12)
func AuditKeyFeed[S ~string](section string, sex S, field FeedField) string {
	switch field {
	case FieldG:
		return section + " · g " + fmtx.SexWord(sex)
	case FieldFeedTypeID:
		return section + " · tip hrană " + fmtx.SexWord(sex)
	default:
		panic("messages: unknown feed field " + string(field))
	}
}

// AuditKeyDelivery is the `changes[].key` of a Livrare hrană value: "Livrare ·
// kg", "Livrare · tip", "Livrare · notă". (proposed, M5 Q12)
func AuditKeyDelivery(field DeliveryField) string {
	switch field {
	case FieldQtyKg:
		return "Livrare · kg"
	case FieldDeliveryFeedTypeID:
		return "Livrare · tip"
	case FieldNote:
		return "Livrare · notă"
	default:
		panic("messages: unknown delivery field " + string(field))
	}
}

// Shown is a value as a sentence shows it (§11.3); build it with ShownInt,
// ShownDec, ShownText, ShownCullReason or ShownEmpty.
type Shown struct{ s string }

// ShownInt is a count: "4 292", "−2".
func ShownInt(n int) Shown { return Shown{fmtx.Int(int64(n))} }

// ShownDec is a decimal with at most places decimals: "160", "67,04".
func ShownDec(d decimal.Decimal, places int32) Shown { return Shown{fmtx.DecUpTo(d, places)} }

// ShownText is a name as stored: a feed type ("Breeder 2") or a note.
func ShownText(s string) Shown { return Shown{s} }

// ShownEmpty is an empty value (null): "–".
func ShownEmpty() Shown { return Shown{"–"} }

// ShownCullReason is a cull reason's word: boala → "boală", schiopatare →
// "șchiopătare", altul → "altul". It panics on another value.
func ShownCullReason[R ~string](reason R) Shown { return Shown{CullReasonWord(reason)} }

// CullReasonWord is a cull reason as shown and as audit `changes` text values
// carry it (M5 Q12): "boală", "șchiopătare", "altul". It panics on another
// value (reasons are checked at the boundary).
func CullReasonWord[R ~string](reason R) string {
	switch reason {
	case "boala":
		return "boală"
	case "schiopatare":
		return "șchiopătare"
	case "altul":
		return "altul"
	default:
		panic("messages: unknown cull reason " + string(reason))
	}
}

// Label names one value of a save in the correction Toasts and the Motiv
// sentence; build it with BirdLabel, EggLabel, FeedLabel or DeliveryLabel.
type Label struct {
	subject string // in a Toast: "H5.2 ♀", "H5 Cat. 1", "Livrare"
	motiv   string // in "Motiv lipsă. Scrie de ce se schimbă {motiv} din …": "H5.2 ♀", "livrarea"
	unit    string // after the new value: "g", "kg"; "" for counts and text
}

// BirdLabel is a Zilnic bird value: "H5.2 ♀" (mortality, §6.15), "H5.2 ♀
// sacrificare", "H5.2 ♀ motiv sacrificare", "H5.2 ♀ eroare sexare". (proposed
// except mortality)
func BirdLabel[S ~string](section string, sex S, field DailyField) Label {
	s := section + " " + sexSign(sex)
	switch field {
	case FieldMortality:
	case FieldCull:
		s += " sacrificare"
	case FieldCullReason:
		s += " motiv sacrificare"
	case FieldSexingError:
		s += " eroare sexare"
	default:
		panic("messages: unknown daily field " + string(field))
	}
	return Label{subject: s, motiv: s}
}

// EggLabel is a Zilnic egg value: "H5 Cat. 1", "H5 ouă jos", "H5 masa medie"
// (in g). (proposed)
func EggLabel(hall string, field EggField) Label {
	s := hall + " " + eggFieldWord(field)
	l := Label{subject: s, motiv: s}
	if field == FieldAvgWeightG {
		l.unit = "g"
	}
	return l
}

// FeedLabel is a Hrană zilnică value: "H5.1 ♀" (g) or "H5.1 ♀ tip hrană".
// (proposed)
func FeedLabel[S ~string](section string, sex S, field FeedField) Label {
	s := section + " " + sexSign(sex)
	switch field {
	case FieldG:
		return Label{subject: s, motiv: s, unit: "g"}
	case FieldFeedTypeID:
		s += " tip hrană"
		return Label{subject: s, motiv: s}
	default:
		panic("messages: unknown feed field " + string(field))
	}
}

// DeliveryLabel is a Livrare hrană value: kg ("Livrare" in a Toast, "livrarea"
// in the Motiv sentence), type, note. (proposed)
func DeliveryLabel(field DeliveryField) Label {
	switch field {
	case FieldQtyKg:
		return Label{subject: "Livrare", motiv: "livrarea", unit: "kg"}
	case FieldDeliveryFeedTypeID:
		return Label{subject: "Livrare tip", motiv: "tipul livrării"}
	case FieldNote:
		return Label{subject: "Livrare notă", motiv: "nota livrării"}
	default:
		panic("messages: unknown delivery field " + string(field))
	}
}

// ReasonMissingChange is the §6.15 400 on `reason` of a correction of one
// value: "Motiv lipsă. Scrie de ce se schimbă H5.2 ♀ din 1 în 3; fără motiv
// corecția nu se salvează." (eggs "… H5 Cat. 1 din 13 în 15; …", feed "… H5.1
// ♀ din 160 în 158 g; …", delivery "… livrarea din 9 000 în 8 000 kg; …"
// proposed).
func ReasonMissingChange(l Label, from, to Shown) string {
	return "Motiv lipsă. Scrie de ce se schimbă " + l.motiv + " din " + from.s + " în " + to.s + l.withUnit() +
		"; fără motiv corecția nu se salvează."
}

// ReasonMissingChanges is the §6.15 400 on `reason` of a correction of several
// values: "Motiv lipsă. Scrie de ce se schimbă 3 valori; fără motiv corecția
// nu se salvează." (proposed)
func ReasonMissingChanges(n int) string {
	return "Motiv lipsă. Scrie de ce se schimbă " + valuesWord(n) + "; fără motiv corecția nu se salvează."
}

// DeleteReasonMissing is the 400 on `reason` of a delete that needs a Motiv:
// "Motiv lipsă. Scrie de ce ștergi salvarea; fără motiv nu se șterge."
// (proposed, M5 Q9)
func DeleteReasonMissing() string {
	return "Motiv lipsă. Scrie de ce ștergi salvarea; fără motiv nu se șterge."
}

func (l Label) withUnit() string {
	if l.unit == "" {
		return ""
	}
	return " " + l.unit
}

func (l Label) change(from, to Shown) string {
	return l.subject + " " + from.s + " → " + to.s + l.withUnit()
}

// CorrectionSavedAlive is the Toast of a correction of one bird value, alive =
// the section's birds of sex at the end of today: "Corecție salvată · H5.2 ♀
// 1 → 3 · în viață ♀ 4 281".
func CorrectionSavedAlive[S ~string](l Label, from, to Shown, sex S, alive int) string {
	return "Corecție salvată · " + l.change(from, to) + " · în viață " + sexSign(sex) + " " + fmtx.Int(int64(alive))
}

// CorrectionSaved is the Toast of a correction of one value that moves no
// bird: "Corecție salvată · H5 Cat. 1 13 → 15". (proposed)
func CorrectionSaved(l Label, from, to Shown) string {
	return "Corecție salvată · " + l.change(from, to)
}

// CorrectionsSavedAlive is the Toast of a correction of several values that
// moves birds, with the farm alive at the end of today: "Corecție salvată · 3
// valori · în viață azi ♀ 12 561 · ♂ 794". (proposed)
func CorrectionsSavedAlive(n, aliveF, aliveM int) string {
	return "Corecție salvată · " + valuesWord(n) + " · în viață azi " + LeafHens() + " " + fmtx.Int(int64(aliveF)) +
		" · " + LeafRoosters() + " " + fmtx.Int(int64(aliveM))
}

// CorrectionsSaved is the Toast of a correction of several values that moves
// no bird: "Corecție salvată · 3 valori". (proposed)
func CorrectionsSaved(n int) string { return "Corecție salvată · " + valuesWord(n) }

// CorrectionUndone is the Toast of an undone correction of one value, from →
// to as the undo sets them: "Corecție anulată · H5.2 ♀ 3 → 1". (proposed)
func CorrectionUndone(l Label, from, to Shown) string {
	return "Corecție anulată · " + l.change(from, to)
}

// CorrectionsUndone is the Toast of an undone correction of several values:
// "Corecție anulată · 3 valori". (proposed)
func CorrectionsUndone(n int) string { return "Corecție anulată · " + valuesWord(n) }

// DeliverySaved is the Toast of a same-day author edit of a delivery, kg as
// typed and the type's stock at the end of the delivery date: "Livrare
// salvată · 9 000 kg Breeder 2 · stoc Hîrbovăț: 21 119 kg". (proposed)
func DeliverySaved(kg decimal.Decimal, feedType, farm string, stock decimal.Decimal) string {
	return "Livrare salvată · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType + " · stoc " + farm + ": " + fmtx.Dec(stock, 0) + " kg"
}

// EffectAliveFrom is a correction preview line per changed section × sex
// (§7.8): "H5.2 · găini în viață de pe 17.11.2026 se schimbă cu −2." ("+12"
// for a rise, §6.15).
func EffectAliveFrom[S ~string](section string, sex S, from timex.Day, delta int) string {
	return section + " · " + fmtx.SexWord(sex) + " în viață de pe " + fmtx.Day(from) + " se schimbă cu " + signedInt(delta) + "."
}

// EffectDeaths is a correction preview line per changed sex, the save's Σ
// signed bird qty before and after: "Mortalitate · morți ♀ −5 → −7" (§7.8).
func EffectDeaths[S ~string](sex S, before, after int) string {
	return "Mortalitate · morți " + sexSign(sex) + " " + signedInt(before) + " → " + signedInt(after)
}

// EffectFarmAliveToday is a correction preview line per changed sex, the
// farm's birds at the end of today: "Hîrbovăț · ♀ azi 12 563 → 12 561" (§7.8).
func EffectFarmAliveToday[S ~string](farm string, sex S, before, after int) string {
	return farm + " · " + sexSign(sex) + " azi " + fmtx.Int(int64(before)) + " → " + fmtx.Int(int64(after))
}

// CheckedDays is the S16 line under the preview: days from the entry date to
// today, none below 0: "Verificat pe 2 zile, până azi: nicio zi sub 0." ("1
// zi", "20 de zile" proposed.)
func CheckedDays(days int) string {
	return "Verificat pe " + countNoun(days, "1 zi", "zile") + ", până azi: nicio zi sub 0."
}

// AliveMove is a bird count before and after a change.
type AliveMove struct{ Before, After int }

// Corrected names who corrected a save and on which day, for the delete
// Dialog: "… și corectată de Ion Rusu pe 18.11.2026".
type Corrected struct {
	By string
	On timex.Day
}

// DailyDelete is what the Zilnic whole-save delete Dialog says.
type DailyDelete struct {
	Author    string     // "Dr. Ceban"
	At        time.Time  // the save's creation instant
	Corrected *Corrected // nil = never corrected
	Sections  int        // sections with a bird value (0 = egg-only save)
	F, M      int        // the save's Σ signed bird qty per sex: −5, 0
	Halls     int        // halls with an egg row
	Eggs      int        // Σ eggs of those rows
	Farm      string
	AliveF    *AliveMove // the farm's ♀ today; nil = unchanged, not named
	AliveM    *AliveMove // the farm's ♂ today; nil = unchanged, not named
}

// DailyDeleteEffect is the whole-save delete Dialog (dry-run effects[0]):
// "Se șterge salvarea Zilnic introdusă de Dr. Ceban la 08:07: 4 secțiuni · ♀
// −5 · ♂ 0. Găini în viață azi în Hîrbovăț: ♀ 12 563 → ♀ 12 568. Ștergerea
// rămâne în Istoric modificări." (§6.15); a corrected save adds "… la 08:07 și
// corectată de Ion Rusu pe 18.11.2026: …" (S16 board). (proposed: "Păsări în
// viață azi …: ♀ … · ♂ …" when ♂ changes too, "Cocoși …" when only ♂ does,
// "2 hale · 5 914 ouă" for the eggs.)
func DailyDeleteEffect(d DailyDelete) string {
	var what []string
	if d.Sections > 0 {
		what = append(what, sectionsWord(d.Sections)+" · "+sexTotals(d.F, d.M))
	}
	if d.Halls > 0 {
		what = append(what, hallsWord(d.Halls)+" · "+fmtx.Int(int64(d.Eggs))+" ouă")
	}
	s := "Se șterge salvarea Zilnic " + introduced(d.Author, d.At, d.Corrected) + ": " + strings.Join(what, " · ") + "."
	if moves := farmMoves(d.AliveF, d.AliveM); moves != "" {
		s += " " + aliveNoun(d.AliveF, d.AliveM) + " în viață azi în " + d.Farm + ": " + moves + "."
	}
	return s + deleteStays
}

// SectionDeleteEffect is the per-section delete Dialog of a compartment's
// Zilnic bird values (S15): "Se șterge rândul salvat la 08:15: ♀ −2 · ♂ 0. În
// viață în H5.2: ♀ 4 281 → 4 283. Ștergerea rămâne în Istoric modificări."
// f, m = the row's Σ signed qty; aliveF/aliveM = the section's birds today
// (nil = unchanged, not named).
func SectionDeleteEffect(at time.Time, section string, f, m int, aliveF, aliveM *AliveMove) string {
	s := "Se șterge rândul salvat la " + fmtx.TimeOfDay(at) + ": " + sexTotals(f, m) + "."
	var moves []string
	if aliveF != nil {
		moves = append(moves, LeafHens()+" "+fmtx.Int(int64(aliveF.Before))+" → "+fmtx.Int(int64(aliveF.After)))
	}
	if aliveM != nil {
		moves = append(moves, LeafRoosters()+" "+fmtx.Int(int64(aliveM.Before))+" → "+fmtx.Int(int64(aliveM.After)))
	}
	if len(moves) > 0 {
		s += " În viață în " + section + ": " + strings.Join(moves, " · ") + "."
	}
	return s + deleteStays
}

// HallEggsDeleteEffect is the per-hall delete Dialog of its eggs: "Se șterge
// rândul salvat la 08:27: 3 872 ouă. Ștergerea rămâne în Istoric modificări."
// (proposed)
func HallEggsDeleteEffect(at time.Time, eggs int) string {
	return "Se șterge rândul salvat la " + fmtx.TimeOfDay(at) + ": " + fmtx.Int(int64(eggs)) + " ouă." + deleteStays
}

// FeedDailyDeleteEffect is the Hrană zilnică delete Dialog: "Se șterge
// salvarea Hrană zilnică introdusă de Dr. Ceban la 08:44: 8 rânduri · 2 457,9
// kg. Ștergerea rămâne în Istoric modificări." (proposed)
func FeedDailyDeleteEffect(author string, at time.Time, corrected *Corrected, rows int, kg decimal.Decimal) string {
	return "Se șterge salvarea Hrană zilnică " + introduced(author, at, corrected) + ": " + rowsWord(rows) + " · " +
		fmtx.Dec(kg, 1) + " kg." + deleteStays
}

// DeliveryDeleteEffect is the Livrare hrană delete Dialog: "Se șterge livrarea
// introdusă de Ion Rusu la 10:30: 9 000 kg Breeder 2. Ștergerea rămâne în
// Istoric modificări." (proposed)
func DeliveryDeleteEffect(author string, at time.Time, corrected *Corrected, kg decimal.Decimal, feedType string) string {
	return "Se șterge livrarea " + introduced(author, at, corrected) + ": " + fmtx.DecUpTo(kg, 1) + " kg " + feedType +
		"." + deleteStays
}

const deleteStays = " Ștergerea rămâne în Istoric modificări."

func introduced(author string, at time.Time, c *Corrected) string {
	s := "introdusă de " + author + " la " + fmtx.TimeOfDay(at)
	if c != nil {
		s += " și corectată de " + c.By + " pe " + fmtx.Day(c.On)
	}
	return s
}

// MortalityDeleted is the Toast of a whole Zilnic save delete with bird
// values, the farm's birds at the end of today (nil = unchanged, not named):
// "Mortalitate ștearsă · 17.11.2026 · 4 secțiuni · în viață azi ♀ 12 568".
func MortalityDeleted(date timex.Day, sections int, aliveF, aliveM *int) string {
	return "Mortalitate ștearsă · " + fmtx.Day(date) + " · " + sectionsWord(sections) + " · în viață azi " + aliveList(aliveF, aliveM)
}

// MortalitySectionDeleted is the Toast of a per-section delete, the section's
// birds at the end of today: "Mortalitate ștearsă · H5.2 · în viață ♀ 4 283".
func MortalitySectionDeleted(section string, aliveF, aliveM *int) string {
	return "Mortalitate ștearsă · " + section + " · în viață " + aliveList(aliveF, aliveM)
}

// EggsDeleted is the Toast of an egg-only Zilnic delete or a per-hall delete:
// "Ouă șterse · 18.11.2026 · H5". (proposed)
func EggsDeleted(date timex.Day, halls []string) string {
	return "Ouă șterse · " + fmtx.Day(date) + " · " + strings.Join(halls, ", ")
}

// FeedDailyDeleted is the Hrană zilnică delete Toast: "Hrană zilnică ștearsă ·
// 18.11.2026 · 8 rânduri · stoc Breeder 2: 33 968 kg". (proposed)
func FeedDailyDeleted(date timex.Day, rows int, stockType string, stock decimal.Decimal) string {
	return "Hrană zilnică ștearsă · " + fmtx.Day(date) + " · " + rowsWord(rows) + " · stoc " + stockType + ": " +
		fmtx.Dec(stock, 0) + " kg"
}

// DeliveryDeleted is the Livrare hrană delete Toast: "Livrare ștearsă · 9 000
// kg Breeder 2 · stoc Hîrbovăț: 22 665 kg". (proposed)
func DeliveryDeleted(kg decimal.Decimal, feedType, farm string, stock decimal.Decimal) string {
	return "Livrare ștearsă · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType + " · stoc " + farm + ": " + fmtx.Dec(stock, 0) + " kg"
}

// DailyUndone is the Toast of an undone Zilnic save: "Zilnic anulat ·
// 18.11.2026". (proposed)
func DailyUndone(date timex.Day) string { return "Zilnic anulat · " + fmtx.Day(date) }

// FeedDailyUndone is the Toast of an undone Hrană zilnică save: "Hrană zilnică
// anulată · 18.11.2026". (proposed)
func FeedDailyUndone(date timex.Day) string { return "Hrană zilnică anulată · " + fmtx.Day(date) }

// DeliveryUndone is the Toast of an undone delivery: "Livrare anulată · 9 000
// kg Breeder 2". (proposed)
func DeliveryUndone(kg decimal.Decimal, feedType string) string {
	return "Livrare anulată · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType
}

// MortalityRestored is the Toast of a restored whole Zilnic save: "Mortalitate
// restaurată · 17.11.2026 · 4 secțiuni · în viață azi ♀ 12 561". (proposed)
func MortalityRestored(date timex.Day, sections int, aliveF, aliveM *int) string {
	return "Mortalitate restaurată · " + fmtx.Day(date) + " · " + sectionsWord(sections) + " · în viață azi " +
		aliveList(aliveF, aliveM)
}

// MortalitySectionRestored is the Toast of a restored per-section delete:
// "Mortalitate restaurată · H5.2 · în viață ♀ 4 281". (proposed)
func MortalitySectionRestored(section string, aliveF, aliveM *int) string {
	return "Mortalitate restaurată · " + section + " · în viață " + aliveList(aliveF, aliveM)
}

// EggsRestored is the Toast of restored eggs: "Ouă restaurate · 18.11.2026 ·
// H5". (proposed)
func EggsRestored(date timex.Day, halls []string) string {
	return "Ouă restaurate · " + fmtx.Day(date) + " · " + strings.Join(halls, ", ")
}

// FeedDailyRestored is the Toast of a restored Hrană zilnică save: "Hrană
// zilnică restaurată · 18.11.2026 · 8 rânduri · stoc Breeder 2: 31 665 kg".
// (proposed)
func FeedDailyRestored(date timex.Day, rows int, stockType string, stock decimal.Decimal) string {
	return "Hrană zilnică restaurată · " + fmtx.Day(date) + " · " + rowsWord(rows) + " · stoc " + stockType + ": " +
		fmtx.Dec(stock, 0) + " kg"
}

// DeliveryRestored is the Toast of a restored delivery: "Livrare restaurată ·
// 9 000 kg Breeder 2 · stoc Hîrbovăț: 25 140 kg". (proposed)
func DeliveryRestored(kg decimal.Decimal, feedType, farm string, stock decimal.Decimal) string {
	return "Livrare restaurată · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType + " · stoc " + farm + ": " +
		fmtx.Dec(stock, 0) + " kg"
}

// PeriodTable tabs, series view and notes (SPEC §7.4; M6 Q2–Q7). Labels are
// the S3/S4 board heads; the ♀/♂ leaves are LeafHens/LeafRoosters, the
// per-sex word leaves SexLeaf(sex, …).

// ScopeSeriesTotal is the scope label of the series view: "Total serie".
func ScopeSeriesTotal() string { return "Total serie" }

// SeriesStartNote replaces the load-more row once the series' first week is
// loaded: "Începutul seriei · SAPT 1".
func SeriesStartNote(sapt int) string { return "Începutul seriei · " + fmtx.WeekLabel(sapt) }

// GroupMortality is the Păsări "mortalitate" group (mortality only): "Mortalitate".
func GroupMortality() string { return "Mortalitate" }

// GroupCumPct is the Păsări "cumPct" group: "% cumulat".
func GroupCumPct() string { return "% cumulat" }

// GroupCull is the Păsări "sacrificare" group: "Sacrificare".
func GroupCull() string { return "Sacrificare" }

// GroupSexingError is the Păsări "eroare_sexare" group: "Eroare sexare".
func GroupSexingError() string { return "Eroare sexare" }

// GroupTransfer is the Păsări "transfer" group: "Transfer".
func GroupTransfer() string { return "Transfer" }

// GroupPlacement is the Păsări "populare" group: "Populare".
func GroupPlacement() string { return "Populare" }

// GroupDeliveriesKg is the Hrană "livrari" group (one leaf per feed type):
// "Livrări kg".
func GroupDeliveriesKg() string { return "Livrări kg" }

// GroupLei is the Hrană "lei" group (owner and manager only, D200): "Lei".
func GroupLei() string { return "Lei" }

// GroupStockKg is the Hrană "stoc" group (one leaf per feed type): "Stoc kg".
func GroupStockKg() string { return "Stoc kg" }

// GroupWeighing is the Greutate "cantarire" group: "Cântărire".
func GroupWeighing() string { return "Cântărire" }

// GroupHens is the Producție "gaini" group (hens at the start of the day): "Găini".
func GroupHens() string { return "Găini" }

// GroupHatching is the Producție "incubabile" group: "Incubabile".
func GroupHatching() string { return "Incubabile" }

// GroupFloor is the Producție "jos" group: "Jos".
func GroupFloor() string { return "Jos" }

// GroupEggWeight is the Producție "masaOu" group: "Masă ou g".
func GroupEggWeight() string { return "Masă ou g" }

// LeafCV is the Greutate coefficient-of-variation leaf: "CV %".
func LeafCV() string { return "CV %" }

// LeafUniformity is the Greutate uniformity leaf: "unif. %".
func LeafUniformity() string { return "unif. %" }

// LeafPct is the share leaf of the Incubabile and Jos groups: "%".
func LeafPct() string { return "%" }

// LeafCatPct is a Producție category leaf: "% Cat. 1".
func LeafCatPct(cat int) string { return "% Cat. " + strconv.Itoa(cat) }

// NotePasari is the Păsări note of the farm and section views. (S4 board)
func NotePasari() string {
	return "Mortalitate = doar morți reali. % cumulat = morți din sosire ÷ păsări sosite."
}

// NotePasariSeries is the Păsări note of the series view. (S3 board)
func NotePasariSeries() string {
	return "Mortalitate = doar morți reali. % cumulat = morți din populare ÷ păsări populate."
}

// NoteCullsSeparate follows the Păsări note when the period has culls. (proposed)
func NoteCullsSeparate() string { return "Sacrificările sunt separate de mortalitate." }

// NoteHranaG is the Hrană definition note. (S4 board)
func NoteHranaG() string {
	return "g/pasăre: zi = g din registru (media pe păsări a secțiunilor hrănite); săptămână și perioadă = " +
		"kg ÷ zile-pasăre hrănite. Stoc la sfârșitul zilei, al săptămânii."
}

// NoteLeiUnpriced is the Hrană lei note over the loaded days: one delivery
// "Lei fără livrarea fără preț din 12.11 (9 000 kg)." (S4 board; date is used
// only then), several "Lei fără cele 4 livrări fără preț (18 160 kg)."
// (proposed). kg up to 1 decimal.
func NoteLeiUnpriced(count int, kg decimal.Decimal, date timex.Day) string {
	if count == 1 {
		return "Lei fără livrarea fără preț din " + fmtx.DayMonth(date) + " (" + fmtx.DecUpTo(kg, 1) + " kg)."
	}
	return "Lei fără cele " + deliveriesWord(count) + " fără preț (" + fmtx.DecUpTo(kg, 1) + " kg)."
}

// NoteProductie is the Producție definition note with tolerance.lay_pts.
// (S4 board)
func NoteProductie(layPts decimal.Decimal) string {
	return "% ouat: zi = ouă ÷ găini la început de zi; săptămână și perioadă = ouă ÷ zile-găină. Găini = la " +
		"început de zi (săptămâna: la începutul ei). Stare: ±" + fmtx.DecUpTo(layPts, 1) + " pct față de ghid. " +
		"% Cat. 1–3 = ouăle categoriei ÷ ouă."
}

// NoteHallEggs is the note of a compartment's egg figures, which are its
// hall's (§5.6): "ouăle se numără pe hală (H5)".
func NoteHallEggs(hall string) string { return "ouăle se numără pe hală (" + hall + ")" }

// Jurnal names (SPEC §7.5; M6 Q10). A Hrană zilnică save is named by
// FeedDailySummary, a delivery by DeliverySummary.

// JournalDaily is a Zilnic save's Jurnal name: "Mortalitate · 4 secțiuni"
// when it has a mortality value (mortalitySections > 0), else "Sacrificare ·
// H5.2" for culls, else "Eroare sexare · H6.2", then the egg part "Ouă · H5,
// H6 · 5 914 ouă": "Mortalitate · 4 secțiuni · Ouă · H5, H6 · 5 914 ouă".
// (proposed)
func JournalDaily(mortalitySections int, culls, sexing []string, eggs *DailyEggs) string {
	var parts []string
	switch {
	case mortalitySections > 0:
		parts = append(parts, "Mortalitate · "+sectionsWord(mortalitySections))
	case len(culls) > 0:
		parts = append(parts, "Sacrificare · "+strings.Join(culls, ", "))
	case len(sexing) > 0:
		parts = append(parts, "Eroare sexare · "+strings.Join(sexing, ", "))
	}
	if p := dailyEggsPart(eggs); p != "" {
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}

// JournalSale is a sale's Jurnal name: "Vânzare · H6.1, H6.2" (S4 board).
func JournalSale(sections []string) string { return "Vânzare · " + strings.Join(sections, ", ") }

// JournalTransfer is the Jurnal name of a transfer within a farm: "Transfer ·
// H7.2 → H7.1". (proposed)
func JournalTransfer(from, to []string) string {
	return "Transfer · " + strings.Join(from, ", ") + " → " + strings.Join(to, ", ")
}

// JournalTransferFarms is the Jurnal name of a transfer between farms:
// "Transfer · Telița → Hîrbovăț · 4 secțiuni". (proposed)
func JournalTransferFarms(from, to string, sections int) string {
	return "Transfer · " + from + " → " + to + " · " + sectionsWord(sections)
}

// JournalPlacement is a placement's Jurnal name: "Populare · 6 secțiuni". (proposed)
func JournalPlacement(sections int) string { return "Populare · " + sectionsWord(sections) }

// JournalWeighing is a weighing's Jurnal name: "Cântărire · H5.1". (proposed)
func JournalWeighing(sections []string) string {
	return "Cântărire · " + strings.Join(sections, ", ")
}

// JournalCycleStart is the Jurnal row of a cycle's start: "Ciclu început ·
// Seria 2026". (proposed)
func JournalCycleStart(series string) string { return "Ciclu început · " + series }

// JournalCycleEnd is the Jurnal row of a cycle's end: "Ciclu încheiat ·
// Seria 2026". (proposed)
func JournalCycleEnd(series string) string { return "Ciclu încheiat · " + series }

// Transfer and Vânzare, cycles and their copy (SPEC §6.1, §6.4–§6.6, §6.15,
// §7.9; M7 T1). A string marked "(proposed)" has no board or SPEC text yet.

// TransferOverAlive is the §6.1 field message of a transfer typed above the
// birds alive in the source section on the day: "H2: 4 500 depășește cele
// 4 383 găini în viață la Telița pe 28.02.2026. Introdu cel mult 4 383."
func TransferOverAlive[S ~string](section string, sex S, typed, alive int, farm string, day timex.Day) string {
	return section + ": " + fmtx.Int(int64(typed)) + " depășește " + aliveArticle(alive, sex) + " în viață la " +
		farm + " pe " + fmtx.Day(day) + ". Introdu cel mult " + fmtx.Int(int64(alive)) + "."
}

// TransferRefused is the Transfer banner (error.message) of a transfer that
// would take the source section below 0: "Transfer refuzat: Telița › H2 ar
// ajunge la ♀ −117 pe 28.02.2026. Nicio secțiune nu poate scădea sub 0."
func TransferRefused[S ~string](farm, section string, sex S, aliveEnd int, day timex.Day) string {
	return refusedBanner("Transfer refuzat", farm, section, sex, aliveEnd, day)
}

// SaleOverAlive is the Vânzare field message of a sale typed above the birds
// alive in the section on the day: "H6.2: 98 depășește cei 93 cocoși în viață
// pe 18.11.2026. Introdu cel mult 93." and "H6.2: 4 depășește cel 1 cocoș în
// viață pe 18.11.2026. Introdu cel mult 1."
func SaleOverAlive[S ~string](section string, sex S, typed, alive int, day timex.Day) string {
	return section + ": " + fmtx.Int(int64(typed)) + " depășește " + aliveArticle(alive, sex) + " în viață pe " +
		fmtx.Day(day) + ". Introdu cel mult " + fmtx.Int(int64(alive)) + "."
}

// SaleRefused is the Vânzare banner (error.message) of a sale that would take
// the section below 0: "Vânzare refuzată: Hîrbovăț › H6.2 ar ajunge la ♂ −5 pe
// 18.11.2026. Nicio secțiune nu poate scădea sub 0."
func SaleRefused[S ~string](farm, section string, sex S, aliveEnd int, day timex.Day) string {
	return refusedBanner("Vânzare refuzată", farm, section, sex, aliveEnd, day)
}

// refusedBanner is the banner of a refused transfer or sale; head names the kind.
func refusedBanner[S ~string](head, farm, section string, sex S, aliveEnd int, day timex.Day) string {
	return head + ": " + farm + " › " + section + " ar ajunge la " + sexSign(sex) + " " + signedInt(aliveEnd) +
		" pe " + fmtx.Day(day) + ". Nicio secțiune nu poate scădea sub 0."
}

// TransferPickHint is the Transfer form's hint on the sections and count:
// "Alege Din, În și câte păsări muți." (proposed, §6.5 T1)
func TransferPickHint() string { return "Alege Din, În și câte păsări muți." }

// SaleNothing is the refusal of a sale with no count typed: "Scrie câte vinzi"
// (§6.6, verbatim).
func SaleNothing() string { return "Scrie câte vinzi" }

// SaleConfirmTitle is the Dialog title of a sale that empties the farm:
// "Înregistrează vânzarea și închide ciclul la Hîrbovăț".
func SaleConfirmTitle(farm string) string {
	return "Înregistrează vânzarea și închide ciclul la " + farm
}

// SaleConfirmBody is the Dialog body of a sale that empties the farm; f and m
// are the birds the sale takes out, all the farm's birds that day: "Vinzi toate
// păsările din Hîrbovăț pe 18.11.2026: ♀ 12 561 · ♂ 794. Ferma ajunge la 0
// păsări și ciclul ei se închide."
func SaleConfirmBody(farm string, day timex.Day, f, m int) string {
	return "Vinzi toate păsările din " + farm + " pe " + fmtx.Day(day) + ": " + aliveList(&f, &m) +
		". Ferma ajunge la 0 păsări și ciclul ei se închide."
}

// OtherSeriesAtFarm is the C2 refusal of a transfer in of birds of another
// series than the farm's open cycle, into a farm that still holds n birds
// (§6.3 C2, §6.4): "Telița are încă 400 de păsări din Seria 2027. Mută-le sau
// vinde-le înainte, sau începe un ciclu nou manual." ("1 pasăre", "20 de
// păsări"). (proposed)
func OtherSeriesAtFarm(farm string, birds int, series string) string {
	return farm + " are încă " + countGrouped(birds, "pasăre", "păsări") + " din " + series +
		". Mută-le sau vinde-le înainte, sau începe un ciclu nou manual."
}

// NegativeBannerSale is the Corectează banner of a correction that would take
// a section below 0 because a later sale emptied it. from is the sale's day
// and last the last negative day. With last == today: "Corecția ar lăsa
// Hîrbovăț H7.2 cu −2 găini de pe 14.11.2026 până azi: vânzarea din 14.11.2026
// a golit secțiunea. Nicio secțiune nu poate scădea sub 0." Otherwise the
// span reads "până pe 16.11.2026" (proposed).
func NegativeBannerSale[S ~string](a CountAction, farm, section string, sex S, aliveEnd int,
	from, last, today timex.Day) string {
	until := "azi"
	if last != today {
		until = "pe " + fmtx.Day(last)
	}
	return a.subject() + " ar lăsa " + farm + " " + section + " cu " + birds(aliveEnd, sex) + " de pe " +
		fmtx.Day(from) + " până " + until + ": vânzarea din " + fmtx.Day(from) +
		" a golit secțiunea. Nicio secțiune nu poate scădea sub 0."
}

// InflowBoundSale is the Corectează field message of a transfer in lowered
// below what a later sale took out of the section: "H7.2 ♀ 4 381: vânzarea din
// 14.11.2026 a scos 2 691 găini din H7.2. Scrie cel puțin 4 383." sold is the
// sale's count, written without "de" as SPEC §6.1 and the S16 board do; least
// is the lowest value the field may hold (proposed).
func InflowBoundSale[S ~string](section string, sex S, typed int, saleDay timex.Day, sold, least int) string {
	return section + " " + sexSign(sex) + " " + fmtx.Int(int64(typed)) + ": vânzarea din " + fmtx.Day(saleDay) +
		" a scos " + plainBirds(sold, sex) + " din " + section +
		". Scrie cel puțin " + fmtx.Int(int64(least)) + "."
}

// plainBirds is a count of birds with its noun and no "de" (as SPEC §6.1 writes
// it): "1 cocoș", "2 691 găini". It is the aliveArticle form without its article.
func plainBirds[S ~string](n int, sex S) string {
	if n == 1 {
		return pick(sexIsF(sex), "1 găină", "1 cocoș")
	}
	return fmtx.Int(int64(n)) + " " + fmtx.SexWord(sex)
}

// EffectCycleClosed is the preview line of a cycle that closes: "Ciclu închis
// la Telița, sapt. 21" (S9, S10).
func EffectCycleClosed(farm string, sapt int) string {
	return "Ciclu închis la " + farm + ", " + fmtx.WeekText(sapt)
}

// EffectFarmToZero is the preview line of a farm that reaches 0 birds: "ferma
// ajunge la 0 păsări" (S9, S10).
func EffectFarmToZero() string { return "ferma ajunge la 0 păsări" }

// EffectCycleContinues is the preview line of a cycle that stays open: "Ciclul
// la Hîrbovăț continuă, sapt. 59" (S9, S10).
func EffectCycleContinues(farm string, sapt int) string {
	return "Ciclul la " + farm + " continuă, " + fmtx.WeekText(sapt)
}

// EffectRemaining is the preview line of the birds left at the farm: "rămân ♀
// 12 086 · ♂ 789" (S9).
func EffectRemaining(f, m int) string { return "rămân " + aliveList(&f, &m) }

// EffectCycleNew is the preview line of a cycle that opens: "Ciclu nou la
// Telița, sapt. 59" (S9).
func EffectCycleNew(farm string, sapt int) string {
	return "Ciclu nou la " + farm + ", " + fmtx.WeekText(sapt)
}

// EffectFarmWasEmpty is the preview line of a farm that was empty: "ferma e
// goală" (S9).
func EffectFarmWasEmpty() string { return "ferma e goală" }

// EffectCycleReopened is the preview line of a closed cycle that reopens: "Ciclu
// redeschis la Telița, sapt. 21" (proposed).
func EffectCycleReopened(farm string, sapt int) string {
	return "Ciclu redeschis la " + farm + ", " + fmtx.WeekText(sapt)
}

// EffectFarmNotZero is the preview line of a farm that no longer reaches 0
// birds: "ferma nu mai ajunge la 0 păsări" (proposed).
func EffectFarmNotZero() string { return "ferma nu mai ajunge la 0 păsări" }

// EffectCycleRemoved is the preview line of an auto cycle that is removed: "Ciclu
// anulat la Telița, sapt. 59" (proposed).
func EffectCycleRemoved(farm string, sapt int) string {
	return "Ciclu anulat la " + farm + ", " + fmtx.WeekText(sapt)
}

// EffectFarmStaysEmpty is the preview line of a farm that stays empty: "ferma
// rămâne goală" (proposed).
func EffectFarmStaysEmpty() string { return "ferma rămâne goală" }

// TransferSaved is the Transfer save Toast: "Transfer salvat · ♀ 4 383 · Telița
// H2 → Hîrbovăț H7.2 · ciclul Telița închis" (S9 board). A sex with 0 is left
// out and note "" adds nothing. The forms "Transfer salvat · ♀ 475 · ♂ 5 ·
// Hîrbovăț H6.2 → Telița H1 · ciclu nou la Telița" and "Transfer salvat · ♂ 19
// · Hîrbovăț H7.2 → H7.1" are (proposed).
func TransferSaved(f, m int, from, to, note string) string {
	return joinDot("Transfer salvat", sexCountsNonZero(f, m), from+" → "+to, note)
}

// TransferNoteClosed is the S9 SaveBar note of a transfer that closes the
// farm's cycle: "ciclul Telița închis" (proposed).
func TransferNoteClosed(farm string) string { return "ciclul " + farm + " închis" }

// TransferNoteNew is the S9 SaveBar note of a transfer that opens a cycle:
// "ciclu nou la Telița" (proposed).
func TransferNoteNew(farm string) string { return "ciclu nou la " + farm }

// SaleSaved is the Vânzare save Toast: "Vânzare înregistrată · ♀ 1 831 · ♂ 289
// · Hîrbovăț · ciclul continuă" (S10 board), "… · ciclul închis" when the sale
// closes the cycle (proposed). A sex with 0 is left out.
func SaleSaved(f, m int, farm string, closed bool) string {
	cycle := "ciclul continuă"
	if closed {
		cycle = "ciclul închis"
	}
	return joinDot("Vânzare înregistrată", sexCountsNonZero(f, m), farm, cycle)
}

// SaleFarmHint is the Vânzare form's farm hint, the farm type's word, its
// sections, how many have birds and the birds alive: "ouat · 6 secțiuni · 4 cu
// păsări · în viață ♀ 12 561 · ♂ 794" (S10), "ouat · 6 secțiuni · toate cu
// păsări · în viață ♀ 23 625 · ♂ 1 924" when every section has birds (proposed),
// and "creștere" for a growth farm (proposed).
func SaleFarmHint(farmType dbq.FarmType, sections, withBirds, f, m int) string {
	withBirdsPart := fmtx.Int(int64(withBirds)) + " cu păsări"
	if sections > 0 && withBirds == sections {
		withBirdsPart = "toate cu păsări"
	}
	return joinDot(farmTypeWord(farmType), sectionsWord(sections), withBirdsPart, "în viață "+aliveList(&f, &m))
}

// AuditKeyTransfer is the `changes[].key` of a transfer's count in one sex:
// "H2 → H7.2 · găini mutate" or "H2 → H7.2 · cocoși mutați" (proposed).
func AuditKeyTransfer[S ~string](from, to string, sex S) string {
	return from + " → " + to + " · " + pick(sexIsF(sex), "găini mutate", "cocoși mutați")
}

// AuditKeySale is the `changes[].key` of a sale's count in one sex: "H6.1 ·
// găini vândute" or "H6.1 · cocoși vânduți" (proposed).
func AuditKeySale[S ~string](section string, sex S) string {
	return section + " · " + pick(sexIsF(sex), "găini vândute", "cocoși vânduți")
}

// AuditKeyBuyer is the `changes[].key` of a sale's buyer: "cumpărător" (proposed).
func AuditKeyBuyer() string { return "cumpărător" }

// AuditKeyNote is the `changes[].key` of a sale's note: "notă" (proposed).
func AuditKeyNote() string { return "notă" }

// AuditKeyGuide is the `changes[].key` of a cycle's guide: "ghidul ciclului"
// (proposed).
func AuditKeyGuide() string { return "ghidul ciclului" }

// TransferLabel is a transfer's count in one sex, the subject of its Toast and
// Motiv: "H2 → H7.2 ♀" (proposed). Its Toast reads "Corecție salvată · H2 →
// H7.2 ♀ 4 383 → 4 381"; its Motiv "Motiv lipsă. Scrie de ce se schimbă H2 →
// H7.2 ♀ din 4 383 în 4 381; fără motiv corecția nu se salvează."
func TransferLabel[S ~string](from, to string, sex S) Label {
	s := from + " → " + to + " " + sexSign(sex)
	return Label{subject: s, motiv: s}
}

// SaleLabel is a sale's count in one sex: "H6.1 ♀ vânzare" (proposed).
func SaleLabel[S ~string](section string, sex S) Label {
	s := section + " " + sexSign(sex) + " vânzare"
	return Label{subject: s, motiv: s}
}

// BuyerLabel is a sale's buyer: "cumpărător" (proposed).
func BuyerLabel() Label { return Label{subject: "cumpărător", motiv: "cumpărător"} }

// NoteLabel is a sale's note: "notă" (proposed).
func NoteLabel() Label { return Label{subject: "notă", motiv: "notă"} }

// TransferDeleteEffect is the Transfer delete Dialog (dry-run effect): "Se
// șterge transferul introdus de Ion Rusu la 10:30: ♀ 4 383 · Telița H2 →
// Hîrbovăț H7.2. Ștergerea rămâne în Istoric modificări." An imported transfer
// (author nil) reads "Se șterge transferul importat din registru: …" (proposed,
// patterned on §6.15).
func TransferDeleteEffect(author *string, at time.Time, f, m int, from, to string) string {
	return "Se șterge transferul " + transferIntroduced(author, at) + ": " +
		joinDot(sexCountsNonZero(f, m), from+" → "+to) + "." + deleteStays
}

// SaleDeleteEffect is the Vânzare delete Dialog (dry-run effect): "Se șterge
// vânzarea introdusă de Ion Rusu la 13:16: ♀ −1 831 · ♂ −289 · H6.1, H6.2.
// Păsări în viață azi în Hîrbovăț: ♀ 12 561 → ♀ 14 392 · ♂ 794 → ♂ 1 083.
// Ștergerea rămâne în Istoric modificări." f and m are the sale's signed counts;
// an imported sale (author nil) reads "… vânzarea importată din registru: …"
// (proposed, patterned on §6.15).
func SaleDeleteEffect(author *string, at time.Time, f, m int, sections []string, farm string,
	aliveF, aliveM *AliveMove) string {
	s := "Se șterge vânzarea " + saleIntroduced(author, at) + ": " +
		joinDot(sexTotals(f, m), strings.Join(sections, ", ")) + "."
	if moves := farmMoves(aliveF, aliveM); moves != "" {
		s += " " + aliveNoun(aliveF, aliveM) + " în viață azi în " + farm + ": " + moves + "."
	}
	return s + deleteStays
}

// TransferDeleted is the Transfer delete Toast: "Transfer șters · 28.02.2026 ·
// ♀ 4 383 · Telița H2 → Hîrbovăț H7.2" (proposed).
func TransferDeleted(day timex.Day, f, m int, from, to string) string {
	return joinDot("Transfer șters", fmtx.Day(day), sexCountsNonZero(f, m), from+" → "+to)
}

// SaleDeleted is the Vânzare delete Toast: "Vânzare ștearsă · 18.11.2026 · ♀ 1
// 831 · ♂ 289 · Hîrbovăț" (proposed).
func SaleDeleted(day timex.Day, f, m int, farm string) string {
	return joinDot("Vânzare ștearsă", fmtx.Day(day), sexCountsNonZero(f, m), farm)
}

// TransferUndone is the Transfer undo Toast: "Transfer anulat · 28.02.2026" (proposed).
func TransferUndone(day timex.Day) string { return "Transfer anulat · " + fmtx.Day(day) }

// SaleUndone is the Vânzare undo Toast: "Vânzare anulată · 18.11.2026" (proposed).
func SaleUndone(day timex.Day) string { return "Vânzare anulată · " + fmtx.Day(day) }

// TransferRestored is the Transfer restore Toast: "Transfer restaurat · 28.02.2026
// · ♀ 4 383 · Telița H2 → Hîrbovăț H7.2" (proposed).
func TransferRestored(day timex.Day, f, m int, from, to string) string {
	return joinDot("Transfer restaurat", fmtx.Day(day), sexCountsNonZero(f, m), from+" → "+to)
}

// SaleRestored is the Vânzare restore Toast: "Vânzare restaurată · 18.11.2026 ·
// ♀ 1 831 · ♂ 289 · Hîrbovăț" (proposed).
func SaleRestored(day timex.Day, f, m int, farm string) string {
	return joinDot("Vânzare restaurată", fmtx.Day(day), sexCountsNonZero(f, m), farm)
}

// CycleReopenBlocked is the refusal of a write that would reopen a closed
// cycle while the farm already has a later one (§6.4): "Corecția ar redeschide
// ciclul Seria 2026 la Telița, dar ferma are un ciclu nou din 18.11.2026.
// Corectează întâi ciclul nou." The subject is the action's: "Salvarea",
// "Ștergerea" and "Restaurarea" (proposed).
func CycleReopenBlocked(a CountAction, series, farm string, next timex.Day) string {
	return a.subject() + " ar redeschide ciclul " + series + " la " + farm + ", dar ferma are un ciclu nou din " +
		fmtx.Day(next) + ". Corectează întâi ciclul nou."
}

// CycleOverlap is the refusal of a write that would open a cycle running into a
// later cycle of the farm (§6.4 step 5, ErrCycleOverlap): "Salvarea ar suprapune
// două cicluri ale fermei. Corectează întâi ciclul următor." The subject is the
// action's, as in CycleReopenBlocked (proposed).
func CycleOverlap(a CountAction) string {
	return a.subject() + " ar suprapune două cicluri ale fermei. Corectează întâi ciclul următor."
}

// CycleStartTooEarly is the 422 of a manual cycle dated before the earliest
// allowed day (§7.9): "Ciclul nou poate începe cel mai devreme pe 18.11.2026,
// după ultima înregistrare a ciclului curent." (proposed)
func CycleStartTooEarly(earliest timex.Day) string {
	return "Ciclul nou poate începe cel mai devreme pe " + fmtx.Day(earliest) +
		", după ultima înregistrare a ciclului curent."
}

// CycleCloseNote is the note of a manual cycle that closes the open one (S4
// board): "Ciclul curent (sapt. 59) se închide pe 18.11.2026. Săptămâna rămâne
// cea de vârstă a păsărilor."
func CycleCloseNote(sapt int, day timex.Day) string {
	return "Ciclul curent (" + fmtx.WeekText(sapt) + ") se închide pe " + fmtx.Day(day) +
		". Săptămâna rămâne cea de vârstă a păsărilor."
}

// CycleNewLine is the preview line of a manual cycle (§7.9 dry run): "Ciclu nou
// la Telița · Seria 2027 · sapt. 7 de la 18.11.2026" (proposed).
func CycleNewLine(farm, series string, sapt int, day timex.Day) string {
	return "Ciclu nou la " + farm + " · " + series + " · " + fmtx.WeekText(sapt) + " de la " + fmtx.Day(day)
}

// CycleNewHint is the sub line of a manual cycle's preview (S4 board): "SAPT 59 ·
// ciclu nou din 18.11.2026".
func CycleNewHint(sapt int, day timex.Day) string {
	return fmtx.WeekLabel(sapt) + " · ciclu nou din " + fmtx.Day(day)
}

// CycleNewToast is the Toast of a manual cycle: "Ciclu nou la Hîrbovăț · Seria
// 2026 · sapt. 59 de la 18.11.2026 · ghid Ross 308 ouat." With no guide the
// last part reads "· fără ghid." (§6.4 step 3 pattern, proposed).
func CycleNewToast(farm, series string, sapt int, day timex.Day, guide *string) string {
	g := "fără ghid"
	if guide != nil {
		g = "ghid " + *guide
	}
	return CycleNewLine(farm, series, sapt, day) + " · " + g + "."
}

// SeriesHasOpenCycle is the refusal of a manual cycle in a series that already
// has an open cycle at the farm: "Seria 2027 are deja un ciclu deschis la
// Telița." (proposed)
func SeriesHasOpenCycle(series, farm string) string {
	return series + " are deja un ciclu deschis la " + farm + "."
}

// CycleReasonMissing is the 400 of a manual cycle without its Motiv: "Motiv
// lipsă. Scrie de ce începi un ciclu nou; fără motiv ciclul nu se începe."
// (proposed)
func CycleReasonMissing() string {
	return "Motiv lipsă. Scrie de ce începi un ciclu nou; fără motiv ciclul nu se începe."
}

// GuideWrongType is the C5 refusal of a guide of the other farm type (§6.4):
// "Ghidul „Ross 308 ouat” este pentru ouat. Ferma Telița este de creștere.
// Alege un ghid de creștere sau schimbă tipul."
func GuideWrongType(guide string, guideType dbq.FarmType, farm string, farmType dbq.FarmType) string {
	return "Ghidul „" + guide + "” este pentru " + farmTypeWord(guideType) + ". Ferma " + farm + " este de " +
		farmTypeWord(farmType) + ". Alege un ghid de " + farmTypeWord(farmType) + " sau schimbă tipul."
}

// GuideOnlyOpenCycle is the 422 of a guide change on a closed cycle: "Ghidul se
// schimbă doar pentru ciclul deschis." (proposed)
func GuideOnlyOpenCycle() string { return "Ghidul se schimbă doar pentru ciclul deschis." }

// GuideChanged is the Toast and audit summary of a guide change: "Ghid schimbat
// · Hîrbovăț · Seria 2026 · Ross 308 ouat", "… · fără ghid" without a guide
// (proposed).
func GuideChanged(farm, series string, guide *string) string {
	g := "fără ghid"
	if guide != nil {
		g = *guide
	}
	return joinDot("Ghid schimbat", farm, series, g)
}

// JournalCycleReopened is the Jurnal row of a reopened cycle: "Ciclu redeschis
// · Seria 2026" (proposed).
func JournalCycleReopened(series string) string { return "Ciclu redeschis · " + series }

// JournalCycleRemoved is the Jurnal row of a removed cycle: "Ciclu anulat ·
// Seria 2026" (proposed).
func JournalCycleRemoved(series string) string { return "Ciclu anulat · " + series }

// transferIntroduced names who entered a transfer and when, or that it was
// imported from the register.
func transferIntroduced(author *string, at time.Time) string {
	if author == nil {
		return "importat din registru"
	}
	return "introdus de " + *author + " la " + fmtx.TimeOfDay(at)
}

// saleIntroduced is transferIntroduced for a sale ("vânzarea … introdusă").
func saleIntroduced(author *string, at time.Time) string {
	if author == nil {
		return "importată din registru"
	}
	return "introdusă de " + *author + " la " + fmtx.TimeOfDay(at)
}

// sexCountsNonZero is the unsigned counts of a transfer or sale, a sex with 0
// left out: "♀ 4 383 · ♂ 5".
func sexCountsNonZero(f, m int) string {
	var parts []string
	if f != 0 {
		parts = append(parts, LeafHens()+" "+fmtx.Int(int64(f)))
	}
	if m != 0 {
		parts = append(parts, LeafRoosters()+" "+fmtx.Int(int64(m)))
	}
	return strings.Join(parts, " · ")
}

// joinDot joins the non-empty parts with " · ".
func joinDot(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

// farmTypeWord is the word of a farm or guide type: "ouat" or "creștere". It
// panics on another type, a programming error (the enum is checked at the
// boundary).
func farmTypeWord(t dbq.FarmType) string {
	switch t {
	case dbq.FarmTypeLaying:
		return "ouat"
	case dbq.FarmTypeGrowth:
		return "creștere"
	default:
		panic("messages: unknown farm type " + string(t))
	}
}

// Helpers for the M5 copy.

// sectionsWord: "1 secțiune", "4 secțiuni", "20 de secțiuni".
func sectionsWord(n int) string { return countNoun(n, "1 secțiune", "secțiuni") }

// hallsWord: "1 hală", "2 hale", "20 de hale".
func hallsWord(n int) string { return countNoun(n, "1 hală", "hale") }

// valuesWord: "1 valoare", "3 valori", "20 de valori".
func valuesWord(n int) string { return countNoun(n, "1 valoare", "valori") }

// birds is a signed bird count with its noun: "−8 găini", "−1 găină", "−20 de
// cocoși", "4 283 de găini" (U+202F, U+2212).
func birds[S ~string](n int, sex S) string {
	return countGrouped(n, pick(sexIsF(sex), "găină", "cocoș"), fmtx.SexWord(sex))
}

// birdsWith is a bird count with an agreeing participle: birdsWith(4, "F",
// "moartă", "moarte", "mort", "morți") = "4 găini moarte"; 1 → "1 găină
// moartă"; 20 ♂ → "20 de cocoși morți".
func birdsWith[S ~string](n int, sex S, oneF, manyF, oneM, manyM string) string {
	if sexIsF(sex) {
		return countGrouped(n, "găină "+oneF, "găini "+manyF)
	}
	return countGrouped(n, "cocoș "+oneM, "cocoși "+manyM)
}

// aliveArticle is the Z5 "peste …" phrase: "cele 4 283 găini", "cei 323
// cocoși", "cea 1 găină", "cel 1 cocoș" (no "de", as SPEC writes it).
func aliveArticle[S ~string](n int, sex S) string {
	female := sexIsF(sex)
	if n == 1 {
		return pick(female, "cea 1 găină", "cel 1 cocoș")
	}
	return pick(female, "cele ", "cei ") + fmtx.Int(int64(n)) + " " + fmtx.SexWord(sex)
}

// countGrouped is countNoun for any signed n, thousands grouped with U+202F
// and the minus U+2212; "de" follows the absolute value's last two digits.
func countGrouped(n int, one, many string) string {
	abs := n
	if abs < 0 {
		abs = -abs
	}
	noun := many
	switch r := abs % 100; {
	case abs == 1:
		noun = one
	case abs >= 20 && (r == 0 || r >= 20):
		noun = "de " + many
	}
	return fmtx.Int(int64(n)) + " " + noun
}

// signedInt is a difference or a signed sum: "−3", "+2", "0".
func signedInt(n int) string { return fmtx.Signed(decimal.NewFromInt(int64(n)), 0) }

// sexTotals is "♀ −5 · ♂ 0".
func sexTotals(f, m int) string {
	return LeafHens() + " " + signedInt(f) + " · " + LeafRoosters() + " " + signedInt(m)
}

// aliveList names the given sexes' counts: "♀ 12 568", "♀ 12 568 · ♂ 794".
func aliveList(f, m *int) string {
	var parts []string
	if f != nil {
		parts = append(parts, LeafHens()+" "+fmtx.Int(int64(*f)))
	}
	if m != nil {
		parts = append(parts, LeafRoosters()+" "+fmtx.Int(int64(*m)))
	}
	return strings.Join(parts, " · ")
}

// farmMoves is "♀ 12 563 → ♀ 12 568" (· "♂ 794 → ♂ 796"), the sign repeated
// as on the §6.15 Dialog.
func farmMoves(f, m *AliveMove) string {
	var parts []string
	if f != nil {
		parts = append(parts, LeafHens()+" "+fmtx.Int(int64(f.Before))+" → "+LeafHens()+" "+fmtx.Int(int64(f.After)))
	}
	if m != nil {
		parts = append(parts, LeafRoosters()+" "+fmtx.Int(int64(m.Before))+" → "+LeafRoosters()+" "+fmtx.Int(int64(m.After)))
	}
	return strings.Join(parts, " · ")
}

// aliveNoun is the Dialog's subject: "Găini", "Cocoși" or "Păsări".
func aliveNoun(f, m *AliveMove) string {
	switch {
	case f != nil && m != nil:
		return "Păsări"
	case m != nil:
		return "Cocoși"
	default:
		return "Găini"
	}
}

func dailyFieldName(f DailyField) string {
	switch f {
	case FieldMortality:
		return "Mortalitate"
	case FieldCull:
		return "Sacrificare"
	case FieldSexingError:
		return "Eroare sexare"
	default:
		panic("messages: no Z5 name for field " + string(f))
	}
}

func eggFieldWord(f EggField) string {
	switch f {
	case FieldFloor:
		return "ouă jos"
	case FieldCat1:
		return "Cat. 1"
	case FieldCat2:
		return "Cat. 2"
	case FieldCat3:
		return "Cat. 3"
	case FieldHatching:
		return "incubabile"
	case FieldAvgWeightG:
		return "masa medie"
	default:
		panic("messages: unknown egg field " + string(f))
	}
}

// Acasă, De verificat, Lipsesc date (SPEC §5.11, §5.12, §7.7, M8).

// AlertLayTitle is a lay alert's title: "H5 · ouat 45,3% · ghid 57,6% · −12,3 pct".
func AlertLayTitle(hall string, pct, guide, diffPts decimal.Decimal) string {
	return hall + " · ouat " + fmtx.Percent(pct) + " · ghid " + fmtx.Percent(guide) + " · " + fmtx.Points(diffPts)
}

// AlertLaySub is a lay alert's sub line: "18.11.2026 · SAPT 59 · sub ghid din 01.11.2026".
func AlertLaySub(day timex.Day, sapt int, since timex.Day) string {
	return fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt) + " · sub ghid din " + fmtx.Day(since)
}

// AlertFeedTitle is a feed alert's title, grams in whole g and the difference
// in whole percent: "H5.2 ♂ · 173 g · ghid 156 g · +11%". (proposed rounding)
func AlertFeedTitle[S ~string](section string, sex S, g, guide, diffPct decimal.Decimal) string {
	return section + " " + sexSign(sex) + " · " + grams(g) + " · ghid " + grams(guide) + " · " +
		fmtx.Signed(diffPct, 0) + "%"
}

// AlertDaySub is the sub line of a feed alert, "18.11.2026 · SAPT 59" (proposed),
// and of a missing-feed alert, "13.11.2026 · SAPT 58" (board).
func AlertDaySub(day timex.Day, sapt int) string {
	return fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt)
}

// AlertMissingFeedTitle is a missing feed row's alert title: "H7.1 · hrană ♀ – lipsă".
func AlertMissingFeedTitle[S ~string](section string, sex S) string {
	return section + " · hrană " + sexSign(sex) + " " + fmtx.EnDash + " lipsă"
}

// AlertMissingDailyTitle is a missing Zilnic alert's title: "H5.1 · zilnic – lipsă". (proposed)
func AlertMissingDailyTitle(section string) string {
	return section + " · zilnic " + fmtx.EnDash + " lipsă"
}

// AlertStockDaysTitle is a stock alert's title, days in 1 decimal: "Breeder 2 · 3,8 zile".
func AlertStockDaysTitle(feedType string, days decimal.Decimal) string {
	return feedType + " · " + fmtx.Dec(days, 1) + " zile"
}

// AlertStockDaysSub is a stock alert's sub line: "18.11.2026 · se termină 22.11.2026". (proposed)
func AlertStockDaysSub(day, runOut timex.Day) string {
	return fmtx.Day(day) + " · se termină " + fmtx.Day(runOut)
}

// AlertStockNegativeTitle is a stock-below-zero alert's title, kg in whole
// units with the true minus: "Breeder 2 · stoc −1 240 kg · sub 0".
func AlertStockNegativeTitle(feedType string, kg decimal.Decimal) string {
	return feedType + " · stoc " + fmtx.Dec(kg, 0) + " kg · sub 0"
}

// AlertStockNegativeSub is a stock-below-zero alert's sub line:
// "18.11.2026 · consumul depășește livrările".
func AlertStockNegativeSub(day timex.Day) string {
	return fmtx.Day(day) + " · consumul depășește livrările"
}

// AlertUnpricedTitle is the unpriced alert's title, kg in whole units:
// "Hrană · 4 livrări fără preț · 18 160 kg", singular "Hrană · 1 livrare fără
// preț · 9 000 kg" (proposed).
func AlertUnpricedTitle(count int, kg decimal.Decimal) string {
	return "Hrană · " + countNoun(count, "1 livrare "+Unpriced(), "livrări "+Unpriced()) + " · " +
		fmtx.Dec(kg, 0) + " kg"
}

// AlertUnpricedSub is the unpriced alert's sub line: "17.02–12.11.2026 · așteaptă prețul".
func AlertUnpricedSub(first, last timex.Day) string {
	return UnpricedSpan(first, last) + " · așteaptă prețul"
}

// LinkSeeProduction is the link of a lay alert: "Vezi producția".
func LinkSeeProduction() string { return "Vezi producția" }

// LinkSeeFeed is the link of a feed alert: "Vezi hrana". (proposed)
func LinkSeeFeed() string { return "Vezi hrana" }

// LinkOpenSection is the link of a missing-row alert: "Deschide secțiunea".
func LinkOpenSection() string { return "Deschide secțiunea" }

// LinkOpenStock is the link of a stock alert: "Deschide stocul".
func LinkOpenStock() string { return "Deschide stocul" }

// LinkAddPrices is the link of the unpriced alert: "Adaugă prețurile".
func LinkAddPrices() string { return "Adaugă prețurile" }

// AlertsNone is the empty De verificat block: "nimic de verificat".
func AlertsNone() string { return "nimic de verificat" }

// AlertsEmptyFarm is the De verificat note of an empty farm: "Telița e goală
// din 28.02.2026; alertele apar cu ciclul nou."
func AlertsEmptyFarm(farm string, since timex.Day) string {
	return farm + " e goală din " + fmtx.Day(since) + "; alertele apar cu ciclul nou."
}

// AlertsSub is the De verificat sub line: "4 alerte · toate fermele · 18.11.2026",
// "1 alertă · fermele tale · 18.11.2026". With count 0 it is the scope (the
// farm's name, for the manager of an empty farm) and the day: "Telița ·
// 18.11.2026".
func AlertsSub(count int, scope string, day timex.Day) string {
	if count == 0 {
		return scope + " · " + fmtx.Day(day)
	}
	return countNoun(count, "1 alertă", "alerte") + " · " + scope + " · " + fmtx.Day(day)
}

// ScopeAllFarms is the scope of an owner's home: "toate fermele".
func ScopeAllFarms() string { return "toate fermele" }

// ScopeYourFarms is the scope of a manager's or viewer's home: "fermele tale".
func ScopeYourFarms() string { return "fermele tale" }

// MissingFeedTitle is a Hrană zilnică row's title: "H7.1 · Hrană zilnică ♀ găini"
// ("♂ cocoși" for M).
func MissingFeedTitle[S ~string](section string, sex S) string {
	return section + " · Hrană zilnică " + sexSign(sex) + " " + fmtx.SexWord(sex)
}

// MissingDailyTitle is a Zilnic row's title: "H5.1 · Zilnic". (proposed)
func MissingDailyTitle(section string) string { return section + " · Zilnic" }

// MissingFeedSub is a Hrană zilnică row's sub line, with the day before's g
// when it has one: "13.11.2026 · SAPT 58 · ♀ 4 224 în viață · ieri 155 g",
// without it "13.11.2026 · SAPT 58 · ♀ 4 224 în viață".
func MissingFeedSub[S ~string](day timex.Day, sapt int, sex S, alive int, lastG *decimal.Decimal) string {
	s := fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt) + " · " + sexSign(sex) + " " +
		fmtx.Int(int64(alive)) + " în viață"
	if lastG != nil {
		s += " · ieri " + grams(*lastG)
	}
	return s
}

// MissingDailySub is a Zilnic row's sub line: "13.11.2026 · SAPT 58 · ♀ 4 224 ·
// ♂ 120 în viață". (proposed)
func MissingDailySub(day timex.Day, sapt, f, m int) string {
	return fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt) + " · " + aliveList(&f, &m) + " în viață"
}

// MissingLockedSub is a past day's row for a vet, who cannot enter it:
// "13.11.2026 · SAPT 58 · zi trecută · o completează managerul".
func MissingLockedSub(day timex.Day, sapt int) string {
	return fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt) + " · zi trecută · o completează managerul"
}

// MissingLockedTag is the tag of a locked row: "blocat".
func MissingLockedTag() string { return "blocat" }

// MissingAction is the action of an open missing row: "Completează".
func MissingAction() string { return "Completează" }

// MissingNone is the empty Lipsesc date block: "nimic lipsă".
func MissingNone() string { return "nimic lipsă" }

// MissingEmptyFarm is the Lipsesc date note of an empty farm: "Telița e goală
// din 28.02.2026. Aici apar doar secțiunile cu păsări."
func MissingEmptyFarm(farm string, since timex.Day) string {
	return farm + " e goală din " + fmtx.Day(since) + ". Aici apar doar secțiunile cu păsări."
}

// MissingSub is the Lipsesc date sub line: "Hîrbovăț · azi de la 12:00 ·
// ultimele 7 zile" from the cut-off hour on (todayIn), and before it the clock
// time: "Hîrbovăț · 10:40 · ultimele 7 zile".
func MissingSub(scope string, now time.Time, fromHour int, todayIn bool, daysBack int) string {
	when := fmtx.TimeOfDay(now)
	if todayIn {
		when = "azi de la " + fmt.Sprintf("%02d:00", fromHour)
	}
	return scope + " · " + when + " · " + lastDays(daysBack)
}

// lastDays is the look-back window: "ultimele 7 zile", "ultima zi".
func lastDays(n int) string {
	if n == 1 {
		return "ultima zi"
	}
	return "ultimele " + countNoun(n, "1 zi", "zile")
}

// HeaderFarm is a farm in a home header: its name and its open cycle's week,
// nil when the farm has no open cycle.
type HeaderFarm struct {
	Name string
	Sapt *int
}

// headerFarms lists the farms of a header, each with its week after sep when it has one.
func headerFarms(farms []HeaderFarm, sep string) []string {
	out := make([]string, 0, len(farms))
	for _, f := range farms {
		s := f.Name
		if f.Sapt != nil {
			s += sep + fmtx.WeekLabel(*f.Sapt)
		}
		out = append(out, s)
	}
	return out
}

// HomeHeaderVet is the vet's home header: "18.11.2026 · Hîrbovăț · SAPT 59". A
// farm without an open cycle adds only its name: "18.11.2026 · Telița"
// (proposed). Several farms are joined with " · " (proposed).
func HomeHeaderVet(day timex.Day, farms []HeaderFarm) string {
	parts := append([]string{fmtx.Day(day)}, headerFarms(farms, " · ")...)
	return strings.Join(parts, " · ")
}

// HomeHeaderManager is the manager's home header: "Seria 2026 · 18.11.2026 ·
// Hîrbovăț SAPT 59". It lists the farms with an open cycle; several are joined
// with " · ".
func HomeHeaderManager(series string, day timex.Day, farms []HeaderFarm) string {
	parts := []string{series, fmtx.Day(day)}
	parts = append(parts, headerFarms(farms, " ")...)
	return strings.Join(parts, " · ")
}

// HomeHeaderEmpty is the header of a single empty farm: "Telița · 18.11.2026".
func HomeHeaderEmpty(farm string, day timex.Day) string {
	return farm + " · " + fmtx.Day(day)
}

// HomeHeaderOwner is the owner's home header: "Seria 2026 · 18.11.2026 · 2
// ferme", "… · 1 fermă" (proposed). Without an active series: "18.11.2026 · 2
// ferme" (proposed).
func HomeHeaderOwner(series string, day timex.Day, farms int) string {
	parts := []string{fmtx.Day(day), countNoun(farms, "1 fermă", "ferme")}
	if series != "" {
		parts = append([]string{series}, parts...)
	}
	return strings.Join(parts, " · ")
}

// Intrări (S2 entry keys, D65). A key's label reuses the group label of the same
// entry where there is one.

// EntryKeyDaily is the Zilnic entry key: "Zilnic".
func EntryKeyDaily() string { return "Zilnic" }

// EntryHintDaily is the Zilnic entry hint: "Mortalitate, sacrificare, ouă".
func EntryHintDaily() string { return "Mortalitate, sacrificare, ouă" }

// EntryKeyFeedDaily is the Hrană zilnică entry key: "Hrană zilnică".
func EntryKeyFeedDaily() string { return "Hrană zilnică" }

// EntryHintFeedDaily is the Hrană zilnică entry hint: "Grame pe găină și cocoș".
func EntryHintFeedDaily() string { return "Grame pe găină și cocoș" }

// EntryKeyWeighing is the Cântărire entry key: "Cântărire".
func EntryKeyWeighing() string { return GroupWeighing() }

// EntryHintWeighing is the Cântărire entry hint: "Greutate, CV, uniformitate".
func EntryHintWeighing() string { return "Greutate, CV, uniformitate" }

// EntryKeyTransfer is the Transfer entry key: "Transfer".
func EntryKeyTransfer() string { return GroupTransfer() }

// EntryHintTransfer is the Transfer entry hint: "Între secțiuni sau ferme".
func EntryHintTransfer() string { return "Între secțiuni sau ferme" }

// EntryKeySale is the Vânzare entry key: "Vânzare".
func EntryKeySale() string { return GroupSale() }

// EntryHintSale is the Vânzare entry hint: "Păsări vândute pe secțiuni".
func EntryHintSale() string { return "Păsări vândute pe secțiuni" }

// EntryKeyDelivery is the Livrare hrană entry key: "Livrare hrană".
func EntryKeyDelivery() string { return "Livrare hrană" }

// EntryHintDelivery is the Livrare hrană entry hint: "Kg pe tip de hrană".
func EntryHintDelivery() string { return "Kg pe tip de hrană" }

// EntryKeysEmptyFarm is the note of an empty farm's entry keys: "Telița e goală
// din 28.02.2026. Intrările se deschid cu ciclul nou."
func EntryKeysEmptyFarm(farm string, since timex.Day) string {
	return farm + " e goală din " + fmtx.Day(since) + ". Intrările se deschid cu ciclul nou."
}

// Livrări fără preț (S2 owner, D8).

// UnpricedOldest is the note of the unpriced block: "Cea mai veche din 17.02.2026.
// Kg fără preț nu intră în cost."
func UnpricedOldest(day timex.Day) string {
	return "Cea mai veche din " + fmtx.Day(day) + ". Kg " + Unpriced() + " nu intră în cost."
}

// UnpricedAllPriced is the unpriced block when every delivery has a price:
// "Toate livrările au preț.".
func UnpricedAllPriced() string { return "Toate livrările au preț." }

// Fără acces (D88).

// NoFarmAccess is the home of a user with no farm: "Nu ai acces la nicio fermă."
func NoFarmAccess() string { return "Nu ai acces la nicio fermă." }

// NoFarmAccessHint is the hint under NoFarmAccess: "Cere proprietarului să te
// adauge la ferma la care lucrezi.".
func NoFarmAccessHint() string {
	return "Cere proprietarului să te adauge la ferma la care lucrezi."
}

// sexIsF reports whether sex is "F"; it panics on a value other than F or M.
func sexIsF[S ~string](sex S) bool { return sexSign(sex) == LeafHens() }

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// Cântărire, Introdus azi (SPEC §5.10, §6.9, §6.15, §7.8, M9).

// WeighField is a percentage field of a weighing, for WeighingPctOutOfRange.
type WeighField string

// The optional percentage fields of a Cântărire.
const (
	WeighCV         WeighField = "cv"
	WeighUniformity WeighField = "uniformity"
)

// WeighingField is an editable value of a weighing, named as in the JSON body.
type WeighingField string

// The editable Cântărire values.
const (
	FieldWeighAvg        WeighingField = "avgWeightG"
	FieldWeighCV         WeighingField = "cvPct"
	FieldWeighUniformity WeighingField = "uniformityPct"
	FieldWeighSample     WeighingField = "sampleSize"
)

// WeighingNoBirds is W1, a section without birds of that sex on the date:
// "H1 nu are cocoși pe 24.02.2026." (proposed)
func WeighingNoBirds[S ~string](section string, sex S, date timex.Day) string {
	return section + " nu are " + fmtx.SexWord(sex) + " pe " + fmtx.Day(date) + "."
}

// WeighingOneSexHint is the S8 hint of a section with one sex: "H1 are doar
// găini." / "H1 are doar cocoși." (♂ proposed)
func WeighingOneSexHint[S ~string](section string, sex S) string {
	return section + " are doar " + fmtx.SexWord(sex) + "."
}

// WeighingWeightRequired is W2, the 400 on avgWeightG: "Scrie masa medie în
// grame."
func WeighingWeightRequired() string { return "Scrie masa medie în grame." }

// WeighingPctOutOfRange is W3, CV or uniformity outside 0–100: "H5.1 ♀:
// uniformitate 790% e peste limită. Scrie o valoare între 0 și 100%." CV reads
// "H5.1 ♀: CV 120% e peste limită. …" and a value below 0 "… e sub limită. …".
// (CV and "sub" proposed) v is shown as sent (up to 2 decimals).
func WeighingPctOutOfRange[S ~string](section string, sex S, field WeighField, v decimal.Decimal) string {
	name := "CV"
	if field == WeighUniformity {
		name = "uniformitate"
	}
	side := "peste"
	if v.Sign() < 0 {
		side = "sub"
	}
	return section + " " + sexSign(sex) + ": " + name + " " + fmtx.DecUpTo(v, 2) + "% e " + side +
		" limită. Scrie o valoare între 0 și 100%."
}

// WeighingSampleTooSmall is A13, a sample size below 1: "Mărimea probei e cel
// puțin 1 pasăre." (proposed)
func WeighingSampleTooSmall() string { return "Mărimea probei e cel puțin 1 pasăre." }

// WeighingGuideWarning is the W4 warning: "H1 ♀: 2 553 g, cu 7,7% peste
// ghidul de 2 370 g de la sfârșitul SAPT 20 (prag ±5%). Verifică proba; poți
// salva." ("sub ghidul" for a negative diffPct, proposed). guideWeek is the
// SAPT − 1 of §5.10; the text shows |diffPct| with 1 decimal.
func WeighingGuideWarning[S ~string](section string, sex S, g, diffPct, guideG decimal.Decimal, guideWeek int, tolPct decimal.Decimal) string {
	side := "peste"
	if diffPct.Sign() < 0 {
		side = "sub"
	}
	return section + " " + sexSign(sex) + ": " + fmtx.DecUpTo(g, 1) + " g, cu " + fmtx.Dec(diffPct.Abs(), 1) + "% " +
		side + " ghidul de " + fmtx.DecUpTo(guideG, 1) + " g de la sfârșitul " + fmtx.WeekLabel(guideWeek) +
		" (prag ±" + fmtx.DecUpTo(tolPct, 1) + "%). Verifică proba; poți salva."
}

// WeighingGuideLine is the guide line of the form: "ghid la sfârșitul SAPT
// 20: 2 370 g", "ghid la sfârșitul SAPT 57: – fără date în ghid" (guideG nil).
func WeighingGuideLine(week int, guideG *decimal.Decimal) string {
	head := "ghid la sfârșitul " + fmtx.WeekLabel(week) + ": "
	if guideG == nil {
		return head + "– fără date în ghid"
	}
	return head + fmtx.DecUpTo(*guideG, 1) + " g"
}

// WeighingSaved is the Toast of a saved weighing: "Cântărire salvată · H5.1 ♀
// 3 960 g".
func WeighingSaved[S ~string](section string, sex S, g decimal.Decimal) string {
	return "Cântărire salvată · " + section + " " + sexSign(sex) + " " + fmtx.DecUpTo(g, 1) + " g"
}

// WeighingAlreadyEntered is the 409 ALREADY_ENTERED (W5): "H5.1 ♀ are deja
// cântărirea introdusă pe 10.11.2026 la 09:15. Apasă Editează ca să schimbi
// valorile." (proposed, the feed pattern; at = the owning entry's creation time)
func WeighingAlreadyEntered[S ~string](section string, sex S, date timex.Day, at time.Time) string {
	return section + " " + sexSign(sex) + " are deja cântărirea introdusă pe " + fmtx.Day(date) + " la " +
		fmtx.TimeOfDay(at) + ". Apasă Editează ca să schimbi valorile."
}

// WeighingPreviousLastWeek labels the previous weighing when it is 7 days
// back: "Săpt. trecută" (S8 board).
func WeighingPreviousLastWeek() string { return "Săpt. trecută" }

// WeighingPreviousEarlier labels any other previous weighing: "Cântărirea
// anterioară". (proposed)
func WeighingPreviousEarlier() string { return "Cântărirea anterioară" }

// WeighingExistingNote is the note of the weighing already on the key:
// "Cântărit pe 24.02.2026 la 09:10 de Ion Rusu." (proposed)
func WeighingExistingNote(author string, date timex.Day, at time.Time) string {
	return "Cântărit pe " + fmtx.Day(date) + " la " + fmtx.TimeOfDay(at) + " de " + author + "."
}

// WeighingImportedNote is the note of an imported weighing: "Importat din
// registru." (proposed)
func WeighingImportedNote() string { return "Importat din registru." }

// AuditKeyWeighing is the `changes[].key` of a weighing value: "H5.1 ♀ · masă
// medie", "· CV", "· uniformitate", "· mărime probă". (proposed)
func AuditKeyWeighing[S ~string](section string, sex S, field WeighingField) string {
	return section + " " + sexSign(sex) + " · " + weighingFieldWord(field)
}

func weighingFieldWord(f WeighingField) string {
	switch f {
	case FieldWeighAvg:
		return "masă medie"
	case FieldWeighCV:
		return "CV"
	case FieldWeighUniformity:
		return "uniformitate"
	case FieldWeighSample:
		return "mărime probă"
	default:
		panic("messages: unknown weighing field " + string(f))
	}
}

// WeighingLabel is a weighing value for the correction Toasts and the Motiv
// sentence: "H5.1 ♀ masă medie" (in g), "H5.1 ♀ CV", "H5.1 ♀ uniformitate",
// "H5.1 ♀ mărime probă". (proposed)
func WeighingLabel[S ~string](section string, sex S, field WeighingField) Label {
	s := section + " " + sexSign(sex) + " " + weighingFieldWord(field)
	l := Label{subject: s, motiv: s}
	if field == FieldWeighAvg {
		l.unit = "g"
	}
	return l
}

// WeighingCorrected is the Toast of a correction of one weighing value:
// "Corecție salvată · H5.1 ♀ masă medie 3 960 → 3 980 g". Several values use
// CorrectionsSaved ("Corecție salvată · 2 valori"). (proposed)
func WeighingCorrected[S ~string](section string, sex S, field WeighingField, from, to Shown) string {
	return CorrectionSaved(WeighingLabel(section, sex, field), from, to)
}

// WeighingDeleteEffect is the delete Dialog of a weighing: "Se șterge
// cântărirea introdusă de Dr. Ceban la 09:15: H5.1 ♀ 3 960 g. Ștergerea
// rămâne în Istoric modificări." Corrected (both correctedBy and correctedOn
// set): "… la 09:15 și corectată de Ion Rusu pe 18.11.2026: …". (proposed)
func WeighingDeleteEffect[S ~string](author string, at time.Time, correctedBy *string, correctedOn *timex.Day,
	section string, sex S, g decimal.Decimal) string {
	var c *Corrected
	if correctedBy != nil && correctedOn != nil {
		c = &Corrected{By: *correctedBy, On: *correctedOn}
	}
	return "Se șterge cântărirea " + introduced(author, at, c) + ": " + section + " " + sexSign(sex) + " " +
		fmtx.DecUpTo(g, 1) + " g." + deleteStays
}

// WeighingDeleted is the Toast of a deleted weighing: "Cântărire ștearsă ·
// 10.11.2026 · H5.1 ♀". (proposed)
func WeighingDeleted[S ~string](date timex.Day, section string, sex S) string {
	return "Cântărire ștearsă · " + fmtx.Day(date) + " · " + section + " " + sexSign(sex)
}

// WeighingUndone is the Toast of an undone weighing: "Cântărire anulată · H5.1
// ♀". (proposed)
func WeighingUndone[S ~string](section string, sex S) string {
	return "Cântărire anulată · " + section + " " + sexSign(sex)
}

// WeighingRestored is the Toast of a restored weighing: "Cântărire restaurată
// · H5.1 ♀ 3 960 g". (proposed)
func WeighingRestored[S ~string](section string, sex S, g decimal.Decimal) string {
	return "Cântărire restaurată · " + section + " " + sexSign(sex) + " " + fmtx.DecUpTo(g, 1) + " g"
}

// Introdus azi (S15, D98–D100). The group titles are RecordTypeLabel.

// TodaySub is the sub line: "Dr. Ceban · 3 salvări, 7 înregistrări", "Ion
// Rusu · 1 salvare, 1 înregistrare".
func TodaySub(author string, saves, records int) string {
	return author + " · " + countNoun(saves, "1 salvare", "salvări") + ", " +
		countNoun(records, "1 înregistrare", "înregistrări")
}

// TodayNote is the note under the sub line: "Poți modifica sau șterge până la
// 23:59."
func TodayNote() string { return "Poți modifica sau șterge până la " + TodayUntil() + "." }

// TodayUntil is the time up to which a row can be changed: "23:59".
func TodayUntil() string { return "23:59" }

// TodayEmpty is the empty state: "Ce salvezi azi apare aici, pe tipuri; poți
// modifica sau șterge până la 23:59."
func TodayEmpty() string {
	return "Ce salvezi azi apare aici, pe tipuri; poți modifica sau șterge până la " + TodayUntil() + "."
}

// TodayGroupTitle is a group title of a caller with several farms: "Hîrbovăț
// · Vânzare".
func TodayGroupTitle(farm, title string) string { return farm + " · " + title }

// TodayHeadDaily is the head of a Zilnic save in the Mortalitate group:
// "Zilnic · salvat la 08:15 · ♀ −3 · ♂ 0" (f, m = the signed sums).
func TodayHeadDaily(at time.Time, f, m int) string {
	return "Zilnic · salvat la " + fmtx.TimeOfDay(at) + " · " + sexTotals(f, m)
}

// TodayHeadEggs is the head of a Zilnic save in the Ouă group: "Zilnic ·
// salvat la 08:27 · 5 914 ouă · ouat 41,1%" (lay nil: the last part is left out).
func TodayHeadEggs(at time.Time, eggs int, lay *decimal.Decimal) string {
	s := "Zilnic · salvat la " + fmtx.TimeOfDay(at) + " · " + fmtx.Int(int64(eggs)) + " ouă"
	if lay != nil {
		s += " · ouat " + fmtx.Percent(*lay)
	}
	return s
}

// TypeKg is the kg of one feed type, for TodayHeadFeed.
type TypeKg struct {
	Type string
	Kg   decimal.Decimal
}

// TodayHeadFeed is the head of a Hrană zilnică save: "salvat la 08:44 ·
// Breeder 2: 2 303,2 kg · Cocoși: 154,7 kg".
func TodayHeadFeed(at time.Time, byType []TypeKg) string {
	parts := []string{"salvat la " + fmtx.TimeOfDay(at)}
	for _, t := range byType {
		parts = append(parts, t.Type+": "+fmtx.Dec(t.Kg, 1)+" kg")
	}
	return strings.Join(parts, " · ")
}

// TodayHeadSale is the head of a Vânzare save: "salvat la 13:16 · ♀ −1 831 ·
// ♂ −289" (f, m = the signed sums).
func TodayHeadSale(at time.Time, f, m int) string {
	return "salvat la " + fmtx.TimeOfDay(at) + " · " + sexTotals(f, m)
}

// TodayHeadAt is the head of a Transfer, Cântărire or Livrare save: "salvat la
// 09:15". (proposed)
func TodayHeadAt(at time.Time) string { return "salvat la " + fmtx.TimeOfDay(at) }

// TodayRowMortality is a compartment row of the Mortalitate group: "H5.1 ·
// Mortalitate · ♀ −1 · ♂ 0".
func TodayRowMortality(section string, f, m int) string {
	return section + " · Mortalitate · " + sexTotals(f, m)
}

// TodayAlive is the meta of a bird row: "în viață ♀ 4 263 · ♂ 342" (a nil sex
// is left out).
func TodayAlive(f, m *int) string { return "în viață " + aliveList(f, m) }

// TodayRowEggs is a hall row of the Ouă group: "H5 · Ouă · 3 872 ouă".
func TodayRowEggs(hall string, eggs int) string {
	return hall + " · Ouă · " + fmtx.Int(int64(eggs)) + " ouă"
}

// TodayEggsMeta is the meta of an eggs row: "incubabile 3 415 · ouat 45,3% ·
// ghid 57,6% · −12,3 puncte abatere"; in the band "… · −1,2 puncte în normă"
// (off false); without a guide "incubabile 3 415 · ouat 45,3% · ghid – fără
// date în ghid". (the last two proposed) A nil lay is left out.
func TodayEggsMeta(inc int, lay, guide, diffPts *decimal.Decimal, off bool) string {
	parts := []string{"incubabile " + fmtx.Int(int64(inc))}
	if lay != nil {
		parts = append(parts, "ouat "+fmtx.Percent(*lay))
	}
	if guide == nil {
		return strings.Join(append(parts, "ghid – fără date în ghid"), " · ")
	}
	parts = append(parts, "ghid "+fmtx.Percent(*guide))
	if diffPts != nil {
		parts = append(parts, fmtx.Signed(*diffPts, 1)+" puncte "+pick(off, "abatere", "în normă"))
	}
	return strings.Join(parts, " · ")
}

// TodayRowFeed is the row of a Hrană zilnică save: "Hrană zilnică · 8 din 8
// rânduri · 2 457,9 kg".
func TodayRowFeed(rows, expected int, kg decimal.Decimal) string {
	return FeedDailySummary(rows, expected, kg)
}

// GRange is the g/pasăre of one sex over a save's rows, one value when
// Min = Max.
type GRange struct{ Min, Max decimal.Decimal }

func (r GRange) String() string {
	if r.Min.Equal(r.Max) {
		return fmtx.DecUpTo(r.Min, 1) + " g"
	}
	return fmtx.DecUpTo(r.Min, 1) + fmtx.EnDash + fmtx.DecUpTo(r.Max, 1) + " g"
}

// TodayFeedMeta is the meta of the Hrană zilnică row: "♀ 160 g · ♂ 141–144 g".
func TodayFeedMeta(f, m GRange) string {
	return LeafHens() + " " + f.String() + " · " + LeafRoosters() + " " + m.String()
}

// TodayRowSale is the row of a Vânzare save: "Vânzare · H6.1, H6.2 · ♀
// −1 831 · ♂ −289" (f, m = the signed sums).
func TodayRowSale(sections []string, f, m int) string {
	return "Vânzare · " + strings.Join(sections, ", ") + " · " + sexTotals(f, m)
}

// TodayRowWeighing is the row of a Cântărire save: "H5.1 ♀ · Cântărire · 3 960
// g". (proposed)
func TodayRowWeighing[S ~string](section string, sex S, g decimal.Decimal) string {
	return section + " " + sexSign(sex) + " · Cântărire · " + fmtx.DecUpTo(g, 1) + " g"
}

// TodayWeighingMeta is the meta of a Cântărire row: WeighingGuideLine, plus "
// · +7,7%" when there is a guide (diffPct non-nil). (proposed)
func TodayWeighingMeta(week int, guideG, diffPct *decimal.Decimal) string {
	s := WeighingGuideLine(week, guideG)
	if guideG != nil && diffPct != nil {
		s += " · " + fmtx.PercentDiff(*diffPct)
	}
	return s
}

// TodayRowDelivery is the row of a Livrare hrană save: "Livrare · 9 000 kg
// Breeder 2". (proposed)
func TodayRowDelivery(kg decimal.Decimal, feedType string) string {
	return "Livrare · " + fmtx.DecUpTo(kg, 1) + " kg " + feedType
}

// TodayStock is the meta of a delivery row: "stoc Hîrbovăț: 25 140 kg".
// (proposed)
func TodayStock(farm string, kg decimal.Decimal) string {
	return "stoc " + farm + ": " + fmtx.Dec(kg, 0) + " kg"
}

// TodayDatePrefix precedes the meta of a row dated before today: "pe
// 17.11.2026 · ". (proposed)
func TodayDatePrefix(day timex.Day) string { return "pe " + fmtx.Day(day) + " · " }

// Istoric, Rapoarte Producție, export (SPEC §7.10, §7.11, §7.14, §10.1, M9).

// HistoryForbidden is the 403 of Istoric for a vet or a viewer: "Nu ai acces la
// Istoric modificări."
func HistoryForbidden() string { return "Nu ai acces la Istoric modificări." }

// HistorySub is the sub line of Istoric: "1 modificare · 22.10–18.11.2026 ·
// cele mai noi întâi" ("3 modificări", "20 de modificări").
func HistorySub(n int, from, to timex.Day) string {
	return countNoun(n, "1 modificare", "modificări") + " · " + fmtx.Range(from, to) + " · cele mai noi întâi"
}

// HistoryBanner is the banner of the one-record view: "Vezi doar modificările
// înregistrării Mortalitate · 4 secțiuni · ziua 17.11.2026 · Hîrbovăț, din tot
// istoricul." (day nil and an empty farm are left out)
func HistoryBanner(summary string, day *timex.Day, farm string) string {
	dayText := ""
	if day != nil {
		dayText = "ziua " + fmtx.Day(*day)
	}
	return "Vezi doar modificările înregistrării " + joinDot(summary, dayText, farm) + ", din tot istoricul."
}

// roleWord is a role's Romanian word, lower case.
func roleWord[R ~string](role R) string {
	switch role {
	case "owner":
		return "proprietar"
	case "manager":
		return "manager"
	case "vet":
		return "veterinar"
	case "viewer":
		return "observator"
	default:
		panic("messages: unknown role " + string(role))
	}
}

// HistoryUser is a user option of the Istoric filter: "Dr. Ceban · veterinar",
// "Ion Rusu · manager", "… · proprietar", "… · observator". role is auth.Role
// (a string type; messages cannot import auth).
func HistoryUser[R ~string](name string, role R) string { return name + " · " + roleWord(role) }

// HistoryYou is the caller's own option: "Proprietar (tu)", "Manager (tu)".
func HistoryYou[R ~string](role R) string {
	w := roleWord(role)
	return strings.ToUpper(w[:1]) + w[1:] + " (tu)"
}

// HistoryActionLabel is the tag of an Istoric row: update "corectat" ("modificat"
// when the author changed their own entry the same day), delete "șters", undo
// "anulat", restore "restaurat", create (voice) "adăugat cu vocea", price_set
// "preț adăugat", price_change "preț schimbat", cycle_start "ciclu nou",
// cycle_guide_change "ghid schimbat", cycle_auto_open "ciclu deschis automat",
// cycle_auto_close "ciclu închis automat", cycle_reopen "ciclu redeschis",
// series_create "serie nouă", series_age_change "vârstă schimbată",
// series_close "serie închisă", setup_change "setări schimbate", user_change
// "utilizator schimbat", password_reset "parolă resetată", user_deactivate
// "utilizator dezactivat", user_reactivate "utilizator reactivat". An action
// not in the list is returned as is. (proposed, M9 Q10)
func HistoryActionLabel(action string, sameDayAuthor bool) string {
	switch action {
	case "update":
		return pick(sameDayAuthor, "modificat", "corectat")
	case "delete":
		return "șters"
	case "undo":
		return "anulat"
	case "restore":
		return "restaurat"
	case "create":
		return "adăugat cu vocea"
	case "price_set":
		return "preț adăugat"
	case "price_change":
		return "preț schimbat"
	case "cycle_start":
		return "ciclu nou"
	case "cycle_guide_change":
		return "ghid schimbat"
	case "cycle_auto_open":
		return "ciclu deschis automat"
	case "cycle_auto_close":
		return "ciclu închis automat"
	case "cycle_reopen":
		return "ciclu redeschis"
	case "series_create":
		return "serie nouă"
	case "series_age_change":
		return "vârstă schimbată"
	case "series_close":
		return "serie închisă"
	case "setup_change":
		return "setări schimbate"
	case "user_change":
		return "utilizator schimbat"
	case "password_reset":
		return "parolă resetată"
	case "user_deactivate":
		return "utilizator dezactivat"
	case "user_reactivate":
		return "utilizator reactivat"
	default:
		return action
	}
}

// RecordTypeLabel is the chip and group name of a record type (S17 board):
// mortalitate "Mortalitate", sacrificare "Sacrificare", eroare_sexare "Eroare
// sexare", transfer "Transfer", populare "Populare", vanzare "Vânzare", hrana
// "Hrană zilnică", livrare "Livrare hrană", pret "Preț hrană", cantarire
// "Cântărire", oua "Ouă", ciclu "Ciclu", setari "Setări". An id not in the
// list is returned as is.
func RecordTypeLabel(t string) string {
	switch t {
	case "mortalitate":
		return "Mortalitate"
	case "sacrificare":
		return "Sacrificare"
	case "eroare_sexare":
		return "Eroare sexare"
	case "transfer":
		return "Transfer"
	case "populare":
		return "Populare"
	case "vanzare":
		return "Vânzare"
	case "hrana":
		return "Hrană zilnică"
	case "livrare":
		return "Livrare hrană"
	case "pret":
		return "Preț hrană"
	case "cantarire":
		return "Cântărire"
	case "oua":
		return "Ouă"
	case "ciclu":
		return "Ciclu"
	case "setari":
		return "Setări"
	default:
		return t
	}
}

// PeriodWords is the week span of a Producție title. From–To are the weeks of
// the table; OfFrom–OfTo (0 when not shown) are the cycle's weeks of a past
// cycle, which adds ", ultimele N din SAPT 23–65".
type PeriodWords struct {
	From, To     int
	OfFrom, OfTo int
}

// ProductionTitle is the table caption: "Producție · Hîrbovăț · Seria 2026 ·
// SAPT 56–59 · pe zile și hale", "Producție · Hîrbovăț · Seria 2025 · SAPT
// 62–65, ultimele 4 din SAPT 23–65 · pe zile și hale".
func ProductionTitle(farm, series string, p PeriodWords) string {
	span := fmtx.WeekRange(p.From, p.To)
	if p.OfTo > 0 {
		span += ", ultimele " + strconv.Itoa(p.To-p.From+1) + " din " + fmtx.WeekRange(p.OfFrom, p.OfTo)
	}
	return "Producție · " + farm + " · " + series + " · " + span + " · pe zile și hale"
}

// ProductionGrowthFarm is the 400 on farmId for a growth farm: "Telița e fermă
// de creștere, fără ouă." (proposed)
func ProductionGrowthFarm(farm string) string { return farm + " e fermă de creștere, fără ouă." }

// FarmOptionGrowth is the note of a growth farm in the farm select: "creștere,
// fără ouă" (S14 board: "Telița creștere, fără ouă").
func FarmOptionGrowth() string { return "creștere, fără ouă" }

// LastCycle is the last cycle of a farm, for ProductionNoLaying.
type LastCycle struct {
	Series string
	Weeks  int
	Closed timex.Day
}

// ProductionNoLayingTitle is the title of the "no laying farm" state: "fără
// ouat".
func ProductionNoLayingTitle() string { return "fără ouat" }

// ProductionNoLaying is the "no laying farm" text: "Producția (ouă, ouat,
// incubabile) se raportează pe fermele de ouat; ferma ta, Telița, e de
// creștere. Ultimul ciclu la Telița: Seria 2026, creștere, 21 săpt., încheiat
// pe 28.02.2026. Consumul și stocul de hrană sunt în Rapoarte › Hrană." (the
// "Ultimul ciclu" sentence is left out when last is nil)
func ProductionNoLaying(farm string, last *LastCycle) string {
	s := "Producția (ouă, ouat, incubabile) se raportează pe fermele de ouat; ferma ta, " + farm + ", e de creștere."
	if last != nil {
		s += " Ultimul ciclu la " + farm + ": " + last.Series + ", creștere, " + strconv.Itoa(last.Weeks) +
			" săpt., încheiat pe " + fmtx.Day(last.Closed) + "."
	}
	return s + " Consumul și stocul de hrană sunt în Rapoarte › Hrană."
}

// LinkOpenFeedReport is the link of the "no laying farm" state: "Deschide
// raportul Hrană".
func LinkOpenFeedReport() string { return "Deschide raportul Hrană" }

// ReasonEmptyingNotMortality is the reason of a mortality cell on an
// emptying-only day: "– golire, nu mortalitate".
func ReasonEmptyingNotMortality() string { return "– " + ExportReasonEmptying() }

// Producție stats (S14 board). The label of "Mortalitate cumulată ♀" is the
// summary stat's.

// StatEggsCycleLabel is "Ouă în ciclu".
func StatEggsCycleLabel() string { return "Ouă în ciclu" }

// StatEggsCycleSpan is "10.03–18.11.2026 · Cat. 1–3 + incubabile".
func StatEggsCycleSpan(from, to timex.Day) string {
	return fmtx.Range(from, to) + " · Cat. 1–3 + incubabile"
}

// StatEggsCycleFirst is "primele ouă 10.03.2026 · SAPT 23".
func StatEggsCycleFirst(day timex.Day, sapt int) string {
	return "primele ouă " + fmtx.Day(day) + " · " + fmtx.WeekLabel(sapt)
}

// StatPeakLayLabel is "Vârf de ouat".
func StatPeakLayLabel() string { return "Vârf de ouat" }

// StatPeakLayGuide is "ghid 88,1% · +2,2 pct".
func StatPeakLayGuide(guide, diffPts decimal.Decimal) string {
	return "ghid " + fmtx.Percent(guide) + " · " + fmtx.Points(diffPts)
}

// StatPeakLayWhere is "SAPT 30 · 28.04–04.05.2026".
func StatPeakLayWhere(sapt int, from, to timex.Day) string {
	return fmtx.WeekLabel(sapt) + " · " + fmtx.Range(from, to)
}

// StatIncubableLabel is "Incubabile în ciclu".
func StatIncubableLabel() string { return "Incubabile în ciclu" }

// StatNoGuideLine is "ghid: – fără date în ghid" ("ghid: – fără ghid" for a
// cycle without a guide).
func StatNoGuideLine(cycleHasGuide bool) string { return "ghid: " + noGuide(cycleHasGuide) }

// StatIncubableOf is "4 902 522 din 5 073 155 ouă".
func StatIncubableOf(inc, eggs int) string {
	return fmtx.Int(int64(inc)) + " din " + fmtx.Int(int64(eggs)) + " ouă"
}

// StatEggWeightLabel is "Masă medie ou în ciclu".
func StatEggWeightLabel() string { return "Masă medie ou în ciclu" }

// StatEggWeightLine is "medie pe ouă · din 15.03 fără 5 119 ouă fără masă".
func StatEggWeightLine(since timex.Day, without int) string {
	return "medie pe ouă · din " + fmtx.DayMonth(since) + " fără " + fmtx.Int(int64(without)) + " ouă fără masă"
}

// StatCumMortalityLabel is "Mortalitate cumulată ♀".
func StatCumMortalityLabel() string { return "Mortalitate cumulată " + LeafHens() }

// StatCumMortalityGuide is "ghid ♀ 7,25% în normă" (the guide with up to 2
// decimals; "abatere" when off).
func StatCumMortalityGuide(guide decimal.Decimal, off bool) string {
	return "ghid " + LeafHens() + " " + fmtx.DecUpTo(guide, 2) + "%" + " " + statusWord(off)
}

// StatCumMortalityFrom is "din 22.02.2026 ♀ −1 521 · ♂ −1 048" (f, m signed).
func StatCumMortalityFrom(day timex.Day, f, m int) string {
	return "din " + fmtx.Day(day) + " " + sexTotals(f, m)
}

// StatFeedLabel is "Hrană ♀ în ciclu".
func StatFeedLabel() string { return "Hrană " + LeafHens() + " în ciclu" }

// StatFeedGuide is "ghid 159,6 g · −2,0% în normă" ("abatere" when off).
func StatFeedGuide(guideG, diffPct decimal.Decimal, off bool) string {
	return "ghid " + fmtx.DecUpTo(guideG, 1) + " g · " + fmtx.PercentDiff(diffPct) + " " + statusWord(off)
}

// StatFeedBasis is "kg ÷ zile-găină hrănite".
func StatFeedBasis() string { return "kg ÷ zile-găină hrănite" }

// statusWord is the status of a figure against the guide.
func statusWord(off bool) string { return pick(off, "abatere", "în normă") }

// Producție table notes (S14 boards). The Producție tab's definition note is
// NoteProductie.

// NoteProductionLayout is the report's first note: "Sub fiecare săptămână:
// zilele fermei, apoi halele pe săptămână (ouăle se numără pe hală; zilele pe
// hale sunt în Fermă › Producție)."
func NoteProductionLayout() string {
	return "Sub fiecare săptămână: zilele fermei, apoi halele pe săptămână (ouăle se numără pe hală; zilele pe " +
		"hale sunt în Fermă › Producție)."
}

// NoteProductionSale is "Mortalitate = morți reali; golirea din 12.11 e
// Vânzare." (proposed: the date is computed)
func NoteProductionSale(day timex.Day) string {
	return "Mortalitate = morți reali; golirea din " + fmtx.DayMonth(day) + " e Vânzare."
}

// NoteProductionFeed is "Hrană ♀: zi = g din registru, săptămână = kg ÷
// zile-găină hrănite. Masă ou = medie pe ouă."
func NoteProductionFeed() string {
	return "Hrană " + LeafHens() + ": zi = g din registru, săptămână = " + StatFeedBasis() + ". Masă ou = medie pe ouă."
}

// NoteRegisterFrom is the Seria 2025 line "Registrul are date din 04.04.2025
// (SAPT 23)."
func NoteRegisterFrom(day timex.Day, sapt int) string {
	return "Registrul are date din " + fmtx.Day(day) + " (" + fmtx.WeekLabel(sapt) + ")."
}

// NoteNoFlock is the line of a cycle without a flock count: "Seria 2025 nu are
// efectiv în registru (nicio populare sau transfer): fără Găini și % ouat;
// grame de hrană nu există pentru acest ciclu. % Cat. 1–3 = ouăle categoriei ÷
// ouă."
func NoteNoFlock(series string) string {
	return series + " nu are efectiv în registru (nicio populare sau transfer): fără Găini și % ouat; grame de " +
		"hrană nu există pentru acest ciclu. % Cat. 1–3 = ouăle categoriei ÷ ouă."
}

// EmptiedHall is a hall and the day it was emptied, for NoteEmptyingNotMortality.
type EmptiedHall struct {
	Hall string
	Day  timex.Day
}

// NoteEmptyingNotMortality is "Mortalitatea nu include golirea halelor (H5 din
// 15.01, H6 din 16.01, H7 din 20.01): în zilele de golire registrul trece la
// morți și păsările scoase, deci o zi sau o săptămână numai cu golire are –.
// Jos nu intră în ouă." (proposed: the halls and days are computed)
func NoteEmptyingNotMortality(halls []EmptiedHall) string {
	parts := make([]string, len(halls))
	for i, h := range halls {
		parts[i] = h.Hall + " din " + fmtx.DayMonth(h.Day)
	}
	return "Mortalitatea nu include golirea halelor (" + strings.Join(parts, ", ") + "): în zilele de golire " +
		"registrul trece la morți și păsările scoase, deci o zi sau o săptămână numai cu golire are –. " +
		"Jos nu intră în ouă."
}

// Export (§10.1).

// ExportCycleLine is the cycle line of a sheet: "Seria 2026 · Hîrbovăț ·
// 22.02.2026–azi · SAPT 20–59" (a closed cycle: "… · 07.03.2025–28.01.2026 ·
// SAPT 19–65").
func ExportCycleLine(series, farm string, from timex.Day, to *timex.Day, saptFrom, saptTo int) string {
	return series + " · " + farm + " · " + CycleLabel(from, to, saptFrom, saptTo)
}

// ExportedBy is the line "Exportat de Ion Rusu · 18.11.2026, 13:20".
func ExportedBy(name string, at time.Time) string {
	return "Exportat de " + name + " · " + fmtx.DateTime(at)
}

// ExportEmptyCells is the note line of the empty cells: "Celule goale: H7 goală
// din 14.11.2026; H7.1, H7.2 ♀ 13–14.11.2026 fără hrană în registru." Each item
// is one reason with its cells.
func ExportEmptyCells(items []string) string {
	return "Celule goale: " + strings.Join(items, "; ") + "."
}

// ExportReasonNoGuide is "fără date în ghid". (proposed)
func ExportReasonNoGuide() string { return "fără date în ghid" }

// ExportReasonEmptySince is "goală din 14.11.2026". (proposed)
func ExportReasonEmptySince(day timex.Day) string { return "goală din " + fmtx.Day(day) }

// ExportReasonNoFeed is "fără hrană în registru". (proposed)
func ExportReasonNoFeed() string { return "fără hrană în registru" }

// ExportReasonNoWeighing is "fără cântărire". (proposed)
func ExportReasonNoWeighing() string { return "fără cântărire" }

// ExportReasonMissing is "lipsă". (proposed)
func ExportReasonMissing() string { return "lipsă" }

// ExportReasonEmptying is "golire, nu mortalitate".
func ExportReasonEmptying() string { return "golire, nu mortalitate" }

// ExportHeadDate is the first header "Data". (proposed)
func ExportHeadDate() string { return "Data" }

// ExportHeadAge is the header "Vârstă (zile)". (proposed)
func ExportHeadAge() string { return "Vârstă (zile)" }

// ExportHeadSapt is the header "SAPT". (proposed)
func ExportHeadSapt() string { return "SAPT" }

// ExportHeadWeek is the header "Săptămâna". (proposed)
func ExportHeadWeek() string { return "Săptămâna" }

// Sheet names (at most 31 characters, none of []:*?/\).

// ExportSheetSummary is "Rezumat".
func ExportSheetSummary() string { return "Rezumat" }

// ExportSheetBirds is "Păsări".
func ExportSheetBirds() string { return "Păsări" }

// ExportSheetFeed is "Hrană".
func ExportSheetFeed() string { return "Hrană" }

// ExportSheetWeight is "Greutate".
func ExportSheetWeight() string { return "Greutate" }

// ExportSheetProduction is "Producție".
func ExportSheetProduction() string { return "Producție" }

// ExportSheetLayWeekly is "Ouat pe săptămâni".
func ExportSheetLayWeekly() string { return "Ouat pe săptămâni" }

// ExportSheetStats is "Indicatori".
func ExportSheetStats() string { return "Indicatori" }

// ExportSheetStock is "Stoc".
func ExportSheetStock() string { return "Stoc" }

// ExportSheetDeliveries is "Livrări".
func ExportSheetDeliveries() string { return "Livrări" }

// ExportSheetConsumption is "Consum".
func ExportSheetConsumption() string { return "Consum" }

// ExportSheetCost is "Cost".
func ExportSheetCost() string { return "Cost" }

// File-name words, already ASCII (the farm and series names go through
// textkey.ASCII in the caller). (proposed)

// ExportFileSummary is "Rezumat".
func ExportFileSummary() string { return "Rezumat" }

// ExportFileBirds is "Pasari".
func ExportFileBirds() string { return "Pasari" }

// ExportFileFeed is "Hrana".
func ExportFileFeed() string { return "Hrana" }

// ExportFileWeight is "Greutate".
func ExportFileWeight() string { return "Greutate" }

// ExportFileProduction is "Productie".
func ExportFileProduction() string { return "Productie" }

// ExportFileAllFarms is "Toate-fermele".
func ExportFileAllFarms() string { return "Toate-fermele" }

// ExportStatusOff is the word of a `status` leaf off the guide: "abatere".
func ExportStatusOff() string { return statusWord(true) }

// ExportStatusOk is the word of a `status` leaf in the band: "în normă".
func ExportStatusOk() string { return statusWord(false) }

// Column headers of the plain export sheets (§10.1). All (proposed). The Consum
// sheet reuses the report-feed table headers.

// ExportHeadersStock is the header row of "Stoc".
func ExportHeadersStock() []string {
	return []string{"Fermă", "Tip hrană", "Pentru", "Stoc kg", "Zile rămase", "Medie zilnică kg", "Epuizat la", "Stare"}
}

// ExportHeadersDeliveries is the header row of "Livrări"; withPrices false (a
// viewer) leaves out the two lei columns.
func ExportHeadersDeliveries(withPrices bool) []string {
	h := []string{"Fermă", "Data", "Tip hrană", "Pentru", "Kg"}
	if withPrices {
		h = append(h, "Preț/kg (lei)", "Total (lei)")
	}
	return h
}

// ExportHeadersCost is the header row of "Cost" (manager and owner only): one
// row per cycle, then the series total. (proposed)
func ExportHeadersCost() []string {
	return []string{
		"Ciclu", "Perioadă", "Livrări cu preț", "Kg", "Lei", "Păsări " + LeafHens(), "Păsări " + LeafRoosters(), "Ouă",
		"Lei/pasăre", "Lei/ou", "Motiv ou", "Fără preț: livrări", "Fără preț: kg", "Fără preț: perioadă",
	}
}

// ExportHeadersStats is the header row of "Indicatori".
func ExportHeadersStats() []string {
	return []string{"Indicator", "Valoare", "Valoare " + LeafRoosters(), "Unitate", "Detalii"}
}

// ExportHeadLastCycle is the column header "Ultimul ciclu" (the sub line of a
// Stoc row of a farm without an open cycle). (proposed)
func ExportHeadLastCycle() string { return "Ultimul ciclu" }

// ExportHeadReason is the column header "Motiv".
func ExportHeadReason() string { return "Motiv" }
