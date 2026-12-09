package export

import (
	"fmt"
	"strings"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/textkey"
)

// FileName is the download name (§7.14): "Hirbovat-Pasari-SAPT20-59.xlsx". The
// farm and tab are folded to ASCII, case kept, and every run of other
// characters becomes one "-", so the name needs no filename* parameter.
func FileName(farm, tab string, saptFrom, saptTo int) string {
	return fmt.Sprintf("%s-%s-SAPT%d-%d.xlsx", fileWord(farm), fileWord(tab), saptFrom, saptTo)
}

// fileWord is s as one ASCII file name word, first letter upper-cased.
func fileWord(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range textkey.ASCII(s) {
		if r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			if b.Len() == 0 {
				r = rune(strings.ToUpper(string(r))[0])
			}
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	return b.String()
}
