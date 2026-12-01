package main

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMCPServerOnlyOwnLocalAPITailnetIP(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("GAP_MCP_TOKEN", "never-forward")
	cli := filepath.Join(home, "tailscale")
	if err := os.WriteFile(cli, []byte(`#!/bin/sh
[ "$*" = 'status --json --peers=false' ] && [ -z "$GAP_MCP_TOKEN" ] || exit 1
printf '%s' '{"BackendState":"Running","Self":{"TailscaleIPs":["100.77.10.5"]},"Peer":{"another":{"TailscaleIPs":["100.77.10.6"]}}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	ips, err := gapLocalTailnet(t.Context())
	if err != nil || !slices.Equal(ips, []netip.Addr{netip.MustParseAddr("100.77.10.5")}) {
		t.Fatal(ips, err)
	}
	if _, err := gapMCPBind("100.77.10.6:0", "tailnet", ips); err == nil {
		t.Fatal("peer in bind allowlist")
	}
}
