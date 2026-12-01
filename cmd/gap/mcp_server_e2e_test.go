package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type gapAuthClient struct{ token string }

func (a gapAuthClient) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(r)
}
func TestMCPServerBinaryTransports(t *testing.T) {
	a, base := mcpReadFixture(t)
	bin := filepath.Join(base, "gap")
	_, file, _, _ := runtime.Caller(0)
	build := exec.Command("go", "build", "-ldflags", "-X 'main.sourceRootFor="+a.Project.Source+"'", "-o", bin, "./cmd/gap")
	build.Dir = filepath.Dir(filepath.Dir(filepath.Dir(file)))
	if b, e := build.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	var tokenBytes [32]byte
	rand.Read(tokenBytes[:])
	token := base64.RawURLEncoding.EncodeToString(tokenBytes[:])
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, append([]string{"mcp", "--project", a.Project.Root}, args...)...)
		cmd.Dir = a.Project.Root
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + a.Project.Home, "GAP_FORMAT=json", "GIT_CONFIG_NOSYSTEM=1"}
		return cmd
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "gap-e2e", Version: "1"}, nil)
	prove := func(transport string, tr mcp.Transport) {
		t.Helper()
		cs, e := client.Connect(ctx, tr, nil)
		if e != nil {
			t.Fatal(transport, e)
		}
		defer cs.Close()
		if cs.InitializeResult().ProtocolVersion != gapMCPProtocol {
			t.Fatal("unexpected protocol negotiation", cs.InitializeResult().ProtocolVersion)
		}
		list, e := cs.ListTools(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		if strings.Join(names, ",") != "gap_dashboard,gap_describe,gap_list,gap_search,gap_source,gap_status" {
			t.Fatal(names)
		}
		t.Logf("%s protocol=%s tools=%s", transport, cs.InitializeResult().ProtocolVersion, strings.Join(names, ","))
		res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: "gap_source", Arguments: map[string]any{}})
		if e != nil || res.IsError {
			t.Fatal(e, res)
		}
		raw, _ := json.Marshal(res.StructuredContent)
		if !bytes.Contains(raw, []byte(a.Project.Source)) {
			t.Fatal(string(raw))
		}
		t.Logf("%s gap_source: %s", transport, raw)
	}
	stdio := command()
	var diag bytes.Buffer
	stdio.Stderr = &diag
	prove("stdio", &mcp.CommandTransport{Command: stdio})
	if !strings.Contains(diag.String(), "stdio ready") {
		t.Fatal("missing readiness diagnostics", diag.String())
	}
	t.Log("stdio EOF: client disconnected; readiness on stderr")
	httpCmd := command("--transport", "http")
	httpCmd.Env = append(httpCmd.Env, "GAP_MCP_TOKEN="+token)
	r, e := httpCmd.StderrPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = httpCmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if httpCmd.ProcessState == nil {
			httpCmd.Process.Kill()
			httpCmd.Wait()
		}
	}()
	line, e := bufio.NewReader(r).ReadString('\n')
	if e != nil {
		t.Fatalf("readiness: %q %s", line, e)
	}
	endpoint := strings.TrimSpace(strings.TrimPrefix(line, "GAP MCP HTTP ready: "))
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
		t.Fatal(line)
	}
	prove("HTTP", &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: gapAuthClient{token}}, DisableStandaloneSSE: true})
	for _, tc := range []struct {
		name, method string
		auth         bool
		host         string
		want         int
	}{{"no bearer", "POST", false, "", 401}, {"wrong Host", "POST", true, "untrusted.invalid:80", 403}, {"stateless GET", "GET", true, "", 405}, {"stateless DELETE", "DELETE", true, "", 405}} {
		req, _ := http.NewRequestWithContext(ctx, tc.method, endpoint, strings.NewReader("bad JSON"))
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if tc.host != "" {
			req.Host = tc.host
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Fatal(tc, res.StatusCode)
		}
		t.Logf("HTTP %s: %d", tc.name, res.StatusCode)
	}
	httpCmd.Process.Signal(os.Interrupt)
	if e := httpCmd.Wait(); e != nil {
		t.Fatal(e)
	}
	t.Log("HTTP SIGINT: clean exit")
	for _, version := range []string{"2025-11-25", "2031-12-31", "not-a-version"} {
		cmd := command()
		method := "server/discover"
		if version == "2025-11-25" {
			method = "initialize"
		}
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{"protocolVersion":%q,"capabilities":{},"clientInfo":{"name":"test","version":"1"},"_meta":{"io.modelcontextprotocol/protocolVersion":%q}}}`, method, version, version)
		stdin, e := cmd.StdinPipe()
		if e != nil {
			t.Fatal(e)
		}
		stdout, _ := cmd.StdoutPipe()
		if e = cmd.Start(); e != nil {
			t.Fatal(e)
		}
		fmt.Fprintln(stdin, body)
		got, e := bufio.NewReader(stdout).ReadBytes('\n')
		stdin.Close()
		cmd.Wait()
		if e != nil || !bytes.Contains(got, []byte(`"error"`)) {
			t.Fatalf("version %s: %s %v", version, got, e)
		}
		t.Logf("stdio rejects %s %s", method, version)
	}
}
