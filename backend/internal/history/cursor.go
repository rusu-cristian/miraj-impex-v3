package history

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ErrCursor is returned for a cursor that is not one.
var ErrCursor = errors.New("history: not a cursor")

// Cursor is the keyset position of a page: the last row's (at, id).
type Cursor struct {
	At time.Time
	ID int64
}

// String is the opaque cursor: base64url of "at|id" (at as RFC 3339 with
// nanoseconds, so the microseconds of timestamptz survive).
func (c Cursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.At.UTC().Format(time.RFC3339Nano) + "|" + strconv.FormatInt(c.ID, 10)))
}

// ParseCursor reads what Cursor.String wrote.
func ParseCursor(s string) (Cursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, ErrCursor
	}
	at, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return Cursor{}, ErrCursor
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return Cursor{}, ErrCursor
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		return Cursor{}, ErrCursor
	}
	return Cursor{At: t, ID: n}, nil
}
