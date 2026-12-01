package main

import (
	"bytes"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
)

func TestMCPServerForegroundMutationContends(t *testing.T) {
	a, _ := mcpReadFixture(t)
	release, e := lockGapMutations(a.Project.Home)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	var out bytes.Buffer
	h := handoff{cmd: exec.Command("echo", "update"), in: strings.NewReader("\n"), out: &out, err: io.Discard}
	if e := h.Run(); !errors.Is(e, errGapMutationBusy) {
		t.Fatal(e)
	}
}
