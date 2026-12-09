package history

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/audit"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/auth"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/calc"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/db/dbq"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/messages"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/textkey"
	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/timex"
)

// toRow maps one stored row to its JSON row (§7.10). The stored `changes`
// become {key, old, new}; the SAPT is that of the record date in the series of
// the row's first farm; the link is "/ferme/<slug>?zi=<record date>" (M9 Q11).
func toRow(r dbq.HistoryRowsRow) (Row, error) {
	changes, err := mapChanges(r.Changes)
	if err != nil {
		return Row{}, fmt.Errorf("history: audit row %d: %w", r.ID, err)
	}
	row := Row{
		ID: r.ID, At: timex.At(r.At), Action: string(r.Action),
		ActionLabel: messages.HistoryActionLabel(string(r.Action), r.SameDayAuthor),
		EntryID:     r.EntryID, Summary: r.Summary, RecordDate: r.RecordDate,
		Changes: changes, Reason: r.Reason, Source: string(r.Source), VoiceTranscript: r.VoiceTranscript,
	}
	if r.UserName != nil && r.UserRole != nil {
		row.User = &RowUser{Name: *r.UserName, Role: string(*r.UserRole)}
	}
	if r.PlacementDate != nil && r.AgeAtPlacementDays != nil && r.RecordDate != nil {
		s := calc.SAPT(calc.SeriesAge{PlacementDate: *r.PlacementDate, AgeAtPlacementDays: int(*r.AgeAtPlacementDays)}, *r.RecordDate)
		row.Sapt = &s
	}
	row.Farm = joinFarms(r.FarmNames)
	row.Link = link(r.FarmNames, r.RecordDate)
	return row, nil
}

// mapChanges decodes the stored `changes` (audit.Change) into the pairs
// Istoric shows; the result is never nil.
func mapChanges(raw []byte) ([]Change, error) {
	out := []Change{}
	if len(raw) == 0 {
		return out, nil
	}
	var stored []audit.Change
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("changes: %w", err)
	}
	for _, c := range stored {
		out = append(out, Change{Key: c.Key, Old: c.Old, New: c.New})
	}
	return out, nil
}

// joinFarms is the farm names joined with " · ", in farm_ids order.
func joinFarms(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += " · "
		}
		out += n
	}
	return out
}

// link is "/ferme/hirbovat?zi=2026-11-17", the first farm's page on the
// record's day; nil without a farm or a record date.
func link(farms []string, day *timex.Day) *string {
	if len(farms) == 0 || day == nil {
		return nil
	}
	s := "/ferme/" + textkey.Slug(farms[0]) + "?zi=" + day.String()
	return &s
}

// chipsOf orders the record types found in the window as the S17 chips.
func chipsOf(found []string) []Chip {
	out := []Chip{}
	for _, t := range recordTypes {
		for _, f := range found {
			if f == t {
				out = append(out, Chip{Type: t, Label: messages.RecordTypeLabel(t)})
				break
			}
		}
	}
	return out
}

// userOptions are the "Utilizator" options: the other users by name as
// "name · role", the caller last as "Proprietar (tu)" / "Manager (tu)".
func userOptions(users []dbq.HistoryUsersRow, me uuid.UUID, myRole auth.Role) []UserOption {
	out := []UserOption{}
	for _, u := range users {
		if u.ID != me {
			out = append(out, UserOption{ID: u.ID, Label: messages.HistoryUser(u.Name, u.Role)})
		}
	}
	return append(out, UserOption{ID: me, Label: messages.HistoryYou(myRole)})
}

// windowBounds are the instants of a window of local days: [from 00:00,
// to + 1 day 00:00).
func windowBounds(from, to timex.Day) (time.Time, time.Time) {
	return from.Start(), to.AddDays(1).Start()
}
