package history_test

import (
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb/seed"
)

// TestMain serves the whole test binary: the seeded tests (external package)
// take testdb.NewSeeded, which only an external test package may import.
func TestMain(m *testing.M) { seed.Main(m) }
