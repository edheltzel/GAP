package main

import "testing"

func TestGapDescribeNetwork(t *testing.T) {
	for command, want := range map[string]bool{"reindex": true, "find": false} {
		out, err := gapReadApp{}.describe(command)
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		safety := out["command"].(gapFields)["safety"].(gapFields)
		if got := safety["network"]; got != want {
			t.Errorf("%s: network = %v, want %v", command, got, want)
		}
	}
}
