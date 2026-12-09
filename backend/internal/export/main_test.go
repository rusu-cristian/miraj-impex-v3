package export_test

import (
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/testdb/seed"
)

// TestMain serves the seeded tests of the package (seed imports periodtable
// and farms, so the tests live in the external package).
func TestMain(m *testing.M) { seed.Main(m) }
