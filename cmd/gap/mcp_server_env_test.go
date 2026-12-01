package main

import (
	"os"
	"strings"
	"testing"
)

func TestMCPServerIsolatedEnvironment(t *testing.T) {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "XDG_") || strings.HasPrefix(k, "GIT_") {
			t.Errorf("inherited %s", k)
		}
	}
}
