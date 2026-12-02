package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPServerBindPolicy(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	local := []netip.Addr{netip.MustParseAddr("100.70.80.90"), netip.MustParseAddr("fd7a:115c:a1e0::1"), netip.MustParseAddr("8.8.8.8")}
	for _, tc := range []struct {
		addr, mode string
		want       bool
	}{{"127.0.0.1:0", "loopback", true}, {"[::1]:991", "loopback", true}, {"localhost:8000", "loopback", false}, {"0.0.0.0:4", "loopback", false}, {"[::]:8", "loopback", false}, {"192.168.1.1:8", "loopback", false}, {"100.70.80.90:8", "loopback", false}, {"100.70.80.90:8", "tailnet", true}, {"100.70.80.91:8", "tailnet", false}, {"[fd7a:115c:a1e0::1]:8", "tailnet", true}, {"8.8.8.8:8", "tailnet", false}, {"0.0.0.0:8", "tailnet", false}, {"127.0.0.1:8", "other", false}} {
		_, err := gapMCPBind(tc.addr, tc.mode, local)
		if (err == nil) != tc.want {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestMCPServerTokenSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32))
	path := filepath.Join(home, "token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file, env string
		ok        bool
	}{{path, "", true}, {link, "", false}, {"", token, true}, {"", "", false}, {path, token, false}, {"", "short", false}, {"", "**=", false}} {
		_, err := gapMCPToken(tc.file, tc.env)
		if (err == nil) != tc.ok {
			t.Errorf("unexpected token acceptance: want %t", tc.ok)
		}
	}
	os.Chmod(path, 0644)
	if _, err := gapMCPToken(path, ""); err == nil {
		t.Fatal("accepted group-readable token")
	}
}

func TestMCPServerHTTPGuard(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const host = "127.0.0.1:56789"
	const token = "a-256-bit-token-from-the-operator"
	count := 0
	h, err := newGapHTTPGuard(host, nil, []string{"https://Local.Test:443"}, token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.Header.Get("Authorization") != "" {
			t.Error("forwarded token")
		}
		w.WriteHeader(200)
	}))
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"},"name":"gap_source","arguments":{}}}`
	for _, tc := range []struct {
		key, value string
		status     int
	}{{"ok", "", 200}, {"Host", "127.0.0.1:56788", 403}, {"Host", "localhost:56789", 403}, {"Host", "rebound.test:56789", 403}, {"Origin", "null", 403}, {"Origin", "*", 403}, {"Origin", "https://hostile.test", 403}, {"Origin", "https://local.test.", 403}, {"Origin", "https://%6Cocal.test", 403}, {"Origin", "https://u@local.test", 403}, {"Origin", "https://local.test/path", 403}, {"Origin", "HTTPS://LOCAL.TEST", 200}, {"Origin", "https://local.test:443", 200}, {"Origin", "", 403}, {"Authorization", "", 401}, {"Authorization", "Basic " + token, 401}, {"Authorization", "Bearer replaced-by-rotation", 401}, {"query", "", 401}, {"Cookie", "session=" + token, 401}, {"forwarded", "", 403}, {"method", "GET", 405}, {"method", "DELETE", 405}, {"Accept", "", 406}, {"Accept", "text/html", 406}, {"Content-Type", "", 415}, {"Content-Type", "text/plain", 415}, {"Mcp-Protocol-Version", "", 400}, {"Mcp-Protocol-Version", "invalid", 400}, {"Mcp-Protocol-Version", "2030-01-01", 400}, {"Mcp-Method", "", 400}, {"Mcp-Method", "ignored", 400}, {"Mcp-Name", "", 400}, {"Mcp-Name", "=?base64?!!!?=", 400}, {"Mcp-Name", "gap_list", 400}, {"Mcp-Name", "=?base64?Z2FwX3NvdXJjZQ==?=", 200}, {"badmeta", "", 400}, {"oversized", "", 413}} {
		t.Run(tc.key+fmt.Sprint(tc.status)+tc.value[:min(3, len(tc.value))], func(t *testing.T) {
			before := count
			text := body
			if tc.key == "badmeta" {
				text = strings.Replace(text, "2026-07-28", "2025-11-25", 1)
			}
			if tc.key == "oversized" {
				text = "not-json" + strings.Repeat("x", 1<<20)
			}
			r := httptest.NewRequest(http.MethodPost, "http://"+host+"/mcp", strings.NewReader(text))
			r.Header.Set("Accept", "application/json, text/event-stream")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Mcp-Protocol-Version", "2026-07-28")
			r.Header.Set("Mcp-Method", "tools/call")
			r.Header.Set("Mcp-Name", "gap_source")
			r.Header.Set("Authorization", "Bearer "+token)
			switch tc.key {
			case "ok", "badmeta":
			case "oversized":
				r.ContentLength = -1
				r.Header.Set("Mcp-Method", "tools/list")
			case "query":
				r.URL.RawQuery = "token=" + token
			case "Host":
				r.Host = tc.value
				r.Header.Del("Authorization")
			case "forwarded":
				r.Host = "rebound.test"
				r.Header.Set("X-Forwarded-Host", host)
			case "method":
				r.Method = tc.value
			default:
				r.Header.Set(tc.key, tc.value)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.status || count-before != map[bool]int{true: 1}[tc.status == 200] || strings.Contains(w.Body.String(), token) {
				t.Fatalf("got %d, dispatch delta %d: %s", w.Code, count-before, w.Body.String())
			}
			if tc.status == 401 && w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing challenge")
			}
		})
	}
}
