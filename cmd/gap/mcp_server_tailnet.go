package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os/exec"
	"time"
)

func gapLocalTailnet(ctx context.Context) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tailscale", "status", "--json", "--peers=false")
	cmd.Env = []string{}
	cmd.WaitDelay = 250 * time.Millisecond
	out := gapBoundedOutput{Limit: 1 << 20}
	cmd.Stdout = &out
	var status struct {
		BackendState string
		Self         struct{ TailscaleIPs []netip.Addr }
	}
	if err := cmd.Run(); err != nil || out.Truncated || json.Unmarshal(out.buf.Bytes(), &status) != nil || status.BackendState != "Running" || len(status.Self.TailscaleIPs) == 0 {
		return nil, errors.New("could not verify a running local Tailscale node")
	}
	return status.Self.TailscaleIPs, nil
}
