package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const gapMCPProtocol = "2026-07-28"
const gapMCPBodyLimit = 1 << 20

func gapMCPBind(address, network string, own []netip.Addr) (netip.AddrPort, error) {
	addr, err := netip.ParseAddrPort(address)
	if err == nil && addr.String() == address {
		ip := addr.Addr()
		if ip.Zone() == "" && !ip.Is4In6() {
			switch network {
			case "loopback":
				if ip.IsLoopback() {
					return addr, nil
				}
			case "tailnet":
				if (netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("fd7a:115c:a1e0::/48").Contains(ip)) && slices.Contains(own, ip) {
					return addr, nil
				}
			}
		}
	}
	return netip.AddrPort{}, errors.New("listen must name a numeric loopback or a verified local tailnet address")
}

func gapMCPToken(file, env string) (string, error) {
	bad := errors.New("use one private token file or GAP_MCP_TOKEN containing at least 32 random bytes in base64url, base64 or hex")
	if (file == "") == (env == "") {
		return "", bad
	}
	if file != "" {
		st, err := os.Lstat(file)
		safe := func(st os.FileInfo) bool {
			return st.Mode().IsRegular() && st.Mode().Perm()&0177 == 0 && gapOwnedFile(st) && st.Size() <= 4096
		}
		if err != nil || !safe(st) {
			return "", bad
		}
		f, err := os.Open(file)
		if err != nil {
			return "", bad
		}
		defer f.Close()
		actual, err := f.Stat()
		if err != nil || !safe(actual) || !os.SameFile(st, actual) {
			return "", bad
		}
		b, err := io.ReadAll(io.LimitReader(f, 4097))
		if err != nil || len(b) > 4096 {
			return "", bad
		}
		env = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
	}
	if len(env) > 4096 || strings.ContainsAny(env, "\r\n\t ") {
		return "", bad
	}
	if b, err := hex.DecodeString(env); err == nil {
		if len(b) >= 32 {
			return env, nil
		}
		return "", bad
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.Strict().DecodeString(env); err == nil && len(b) >= 32 {
			return env, nil
		}
	}
	return "", bad
}

var gapDNSLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func gapHost(host, port string) (string, bool) {
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return "", false
	}
	host = strings.ToLower(host)
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || ip.Is4In6() {
			return "", false
		}
		host = ip.String()
	} else {
		if len(host) > 253 {
			return "", false
		}
		for _, part := range strings.Split(host, ".") {
			if !gapDNSLabel.MatchString(part) {
				return "", false
			}
		}
	}
	return net.JoinHostPort(host, port), true
}

func gapOrigin(s string) (string, bool) {
	if s == "" || strings.ContainsAny(s, "%#?*\\ \t\r\n") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Path != "" || u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return "", false
	}
	port := u.Port()
	switch u.Scheme {
	case "https":
		if port == "" {
			port = "443"
		}
	case "http":
		if port == "" {
			port = "80"
		}
	default:
		return "", false
	}
	h, ok := gapHost(u.Hostname(), port)
	return u.Scheme + "://" + h, ok
}

func gapAccept(headers []string) bool {
	var jsonOK, sseOK bool
	for _, h := range headers {
		for _, part := range strings.Split(h, ",") {
			typ, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil {
				return false
			}
			if q, ok := params["q"]; ok {
				v, err := strconv.ParseFloat(q, 64)
				if err != nil || !(v >= 0 && v <= 1) {
					return false
				}
				if v == 0 {
					continue
				}
			}
			switch typ {
			case "application/json":
				jsonOK = true
			case "text/event-stream":
				sseOK = true
			}
		}
	}
	return jsonOK && sseOK
}

var gapWireVersion = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2}|v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6})$`)

func newGapHTTPGuard(bound string, allowedHosts, allowedOrigins []string, token string, next http.Handler) (http.Handler, error) {
	hosts, origins := map[string]bool{}, map[string]bool{}
	for _, raw := range append(slices.Clone(allowedHosts), bound) {
		h, p, e := net.SplitHostPort(raw)
		can, ok := gapHost(h, p)
		if e != nil || !ok || can != raw {
			return nil, errors.New("invalid canonical host:port")
		}
		hosts[raw] = true
	}
	for _, s := range allowedOrigins {
		origin, ok := gapOrigin(s)
		if !ok {
			return nil, errors.New("invalid allowed origin")
		}
		origins[origin] = true
	}
	if token == "" {
		return nil, errors.New("token is required")
	}
	want := sha256.Sum256([]byte("Bearer " + token))
	slots := make(chan struct{}, 33)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "Forbidden", 403)
			return
		}
		if values := r.Header.Values("Origin"); len(values) > 0 {
			origin, ok := gapOrigin(values[0])
			if len(values) != 1 || !ok || !origins[origin] {
				http.Error(w, "Forbidden", 403)
				return
			}
		}
		auth := r.Header.Values("Authorization")
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if len(auth) != 1 || subtle.ConstantTimeCompare(want[:], got[:]) != 1 || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Cookie")) != 0 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "Unauthorized", 401)
			return
		}
		if r.URL.EscapedPath() != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", 405)
			return
		}
		if !gapAccept(r.Header.Values("Accept")) {
			http.Error(w, "Not acceptable", 406)
			return
		}
		typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || typ != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
			http.Error(w, "Expected application/json", 415)
			return
		}
		var rpcID json.RawMessage = []byte("null")
		mismatch := func() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"HeaderMismatch"}}`, rpcID, mcp.CodeHeaderMismatch)
		}
		method := r.Header.Get("Mcp-Method")
		if len(r.Header.Values("Mcp-Protocol-Version")) != 1 || !gapWireVersion.MatchString(r.Header.Get("Mcp-Protocol-Version")) || len(r.Header.Values("Mcp-Method")) != 1 || method == "" {
			mismatch()
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Busy", 503)
			return
		}
		body := http.MaxBytesReader(w, r.Body, gapMCPBodyLimit)
		defer body.Close()
		b, err := io.ReadAll(body)
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, "Body too large", 413)
			} else {
				http.Error(w, "Invalid body", 400)
			}
			return
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string                     `json:"name"`
				Meta map[string]json.RawMessage `json:"_meta"`
			} `json:"params"`
		}
		if json.Unmarshal(b, &msg) != nil {
			http.Error(w, "Invalid JSON request", 400)
			return
		}
		if len(msg.ID) > 0 && len(msg.ID) <= 128 && (msg.ID[0] == '"' || msg.ID[0] == '-' || msg.ID[0] >= '0' && msg.ID[0] <= '9') {
			rpcID = msg.ID
		}
		var version string
		if json.Unmarshal(msg.Params.Meta[mcp.MetaKeyProtocolVersion], &version) != nil || version == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32602,"message":"Missing or invalid protocol version"}}`, rpcID)
			return
		}
		if version == r.Header.Get("Mcp-Protocol-Version") && version != gapMCPProtocol {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"Unsupported protocol version","data":{"supported":["2026-07-28"],"requested":%q}}}`, rpcID, mcp.CodeUnsupportedProtocolVersion, version)
			return
		}
		if msg.Method != method || version != r.Header.Get("Mcp-Protocol-Version") {
			mismatch()
			return
		}
		if method == "initialize" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(404)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"Method not found"}}`, rpcID)
			return
		}
		if method == "tools/call" {
			name := r.Header.Get("Mcp-Name")
			if strings.HasPrefix(name, "=?base64?") {
				enc, ok := strings.CutSuffix(strings.TrimPrefix(name, "=?base64?"), "?=")
				decoded, err := base64.StdEncoding.Strict().DecodeString(enc)
				if !ok || err != nil {
					mismatch()
					return
				}
				name = string(decoded)
			}
			if len(r.Header.Values("Mcp-Name")) != 1 || name == "" || name != msg.Params.Name {
				mismatch()
				return
			}
		}
		r = r.Clone(r.Context())
		r.Header.Del("Authorization")
		r.Body = io.NopCloser(bytes.NewReader(b))
		next.ServeHTTP(w, r)
	}), nil
}
