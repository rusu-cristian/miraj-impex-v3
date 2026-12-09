package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/rusu-cristian/miraj-impex-v3/backend/internal/platform/httpx"
)

// firstIssuePath is the issues[0].path of a 400 VALIDATION body ("" for
// another body).
func firstIssuePath(t *testing.T, r response) string {
	t.Helper()
	var b struct {
		Error struct {
			Code   string        `json:"code"`
			Issues []httpx.Issue `json:"issues"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.body), &b); err != nil || b.Error.Code != httpx.CodeValidation || len(b.Error.Issues) == 0 {
		return ""
	}
	return b.Error.Issues[0].Path
}

// TestM9JSONRoutesContract: each new JSON route (§7.8 forms/weighing and
// entries/today, §7.10 audit, §7.11 reports/production) answers its seeded
// roles with no null list, no snake_case key and asOf; the viewer's and the
// vet's bodies carry no price key (D2); a bad parameter is 400 VALIDATION
// with the parameter as issues[0].path.
func TestM9JSONRoutesContract(t *testing.T) {
	t.Parallel()
	s := newSeededStack(t)
	hirb := seededFarm(t, s, "hirbovat").String()
	routes := []struct {
		path    string
		roles   []string // seeded logins that get 200
		badPath string   // a request with a bad parameter, answered by every role in roles
		bad     string
	}{
		{"/api/forms/weighing?farmId=" + hirb + "&date=2026-11-10", []string{"proprietar", "ion.rusu", "dr.ceban"},
			"/api/forms/weighing?farmId=" + hirb + "&sex=X", "sex"},
		{"/api/entries/today", []string{"proprietar", "ion.rusu", "dr.ceban"}, "/api/entries/today?farmId=" + hirb, "farmId"},
		{"/api/audit", []string{"proprietar", "ion.rusu"}, "/api/audit?limit=0", "limit"},
		{"/api/reports/production", []string{"proprietar", "ion.rusu", "observator"}, "/api/reports/production?period=weeks:0", "period"},
		{"/api/reports/production?farmId=" + hirb + "&period=cycle", []string{"proprietar", "ion.rusu", "observator"},
			"/api/reports/production?farmId=nu-e-uuid", "farmId"},
	}
	for _, rt := range routes {
		for _, login := range rt.roles {
			t.Run(rt.path+" as "+login, func(t *testing.T) {
				t.Parallel()
				u := seededSession(t, s, login)
				r := s.do(t, call{method: http.MethodGet, path: rt.path, cookie: u.token})
				if r.status != http.StatusOK {
					t.Fatalf("GET %s as %s: %s, want 200", rt.path, login, r)
				}
				noNullLists(t, rt.path+" as "+login, r.body)
				if snakeKey.MatchString(r.body) {
					t.Errorf("GET %s as %s: a snake_case key in %s", rt.path, login, r.body)
				}
				var b struct {
					AsOf string `json:"asOf"`
				}
				if err := json.Unmarshal([]byte(r.body), &b); err != nil || b.AsOf == "" {
					t.Errorf("GET %s as %s: asOf %q (%v), want it present", rt.path, login, b.AsOf, err)
				}
				if login == "observator" || login == "dr.ceban" {
					noPrices(t, rt.path+" as "+login, r)
				}
				bad := s.do(t, call{method: http.MethodGet, path: rt.badPath, cookie: u.token})
				if bad.status != http.StatusBadRequest || firstIssuePath(t, bad) != rt.bad {
					t.Errorf("GET %s as %s: %s, want 400 VALIDATION with issues[0].path %q", rt.badPath, login, bad, rt.bad)
				}
			})
		}
	}
}

// TestM9ExportContract: the three export routes (§7.14, M9-D9) answer the
// owner, the manager and the viewer with the .xlsx headers and a ZIP body
// (PK\x03\x04); the vet is refused with the JSON envelope; a bad parameter is
// 400 VALIDATION with the parameter as issues[0].path, never a file.
func TestM9ExportContract(t *testing.T) {
	t.Parallel()
	s := newSeededStack(t)
	hirb := seededFarm(t, s, "hirbovat").String()
	const xlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	routes := []struct {
		path, bad, badPath string
	}{
		{"/api/export?format=xlsx&view=farm&farmId=" + hirb + "&period=weeks:4", "format",
			"/api/export?format=csv&view=farm&farmId=" + hirb},
		{"/api/export/production?format=xlsx&farmId=" + hirb + "&period=weeks:4", "bogus",
			"/api/export/production?format=xlsx&bogus=1"},
		{"/api/export/feed?format=xlsx&farmId=" + hirb + "&period=weeks:4", "format",
			"/api/export/feed?format=csv&farmId=" + hirb},
	}
	for _, rt := range routes {
		for _, login := range []string{"proprietar", "ion.rusu", "observator", "dr.ceban"} {
			t.Run(rt.path+" as "+login, func(t *testing.T) {
				t.Parallel()
				u := seededSession(t, s, login)
				r := s.do(t, call{method: http.MethodGet, path: rt.path, cookie: u.token})
				if login == "dr.ceban" {
					if r.status != http.StatusForbidden || errorCode(t, r) != httpx.CodeForbidden {
						t.Fatalf("GET %s as the vet: %s, want 403 FORBIDDEN", rt.path, r)
					}
					return
				}
				if r.status != http.StatusOK {
					t.Fatalf("GET %s as %s: status %d, want 200", rt.path, login, r.status)
				}
				if got := r.header.Get("Content-Type"); got != xlsx {
					t.Errorf("Content-Type %q, want %q", got, xlsx)
				}
				if got := r.header.Get("Content-Disposition"); !strings.HasPrefix(got, `attachment; filename="`) || !strings.HasSuffix(got, `.xlsx"`) {
					t.Errorf("Content-Disposition %q, want attachment with an .xlsx name", got)
				}
				if got := r.header.Get("Cache-Control"); got != "no-store" {
					t.Errorf("Cache-Control %q, want no-store", got)
				}
				if !bytes.HasPrefix([]byte(r.body), []byte("PK\x03\x04")) {
					t.Errorf("body starts %q, want the ZIP magic PK\\x03\\x04", r.body[:min(4, len(r.body))])
				}
				bad := s.do(t, call{method: http.MethodGet, path: rt.badPath, cookie: u.token})
				if bad.status != http.StatusBadRequest || firstIssuePath(t, bad) != rt.bad {
					t.Errorf("GET %s as %s: %s, want 400 VALIDATION with issues[0].path %q", rt.badPath, login, bad, rt.bad)
				}
			})
		}
	}
}
