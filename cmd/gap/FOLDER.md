# GAP CLI

See [CLI ownership](AGENTS.md) for command contracts. Run `go test ./cmd/gap` from the repo root. The installer test builds real binaries from local Git fixtures.

## Explore the TUI with Bombadil

`TestTUIBombadil` is a macOS-only pilot, skipped unless `GAP_BOMBADIL` names a [Bombadil](https://github.com/antithesishq/bombadil) binary. The rules in `testdata/tui.bombadil.ts` are written for v0.9.0. CI does not run it.

```sh
GAP_BOMBADIL=/path/to/bombadil GAP_BOMBADIL_TIME=5m go test ./cmd/gap -run '^TestTUIBombadil$' -count=1 -v
```

- Each run starts from a fresh throwaway home, project, and six local packages. `sandbox-exec` blocks the network, reads of your real home, and writes outside that fixture.
- It presses random keys and resizes the terminal, and checks that the TUI exits cleanly, never panics, keeps its mode line on screen, asks about every marked package, and removes nothing until every package ID was shown.
- It samples the screen, so a removal that starts and ends between two samples can go unseen. `TestTUIMassDeleteConfirmsEveryID` checks the exact removal jobs.
- Every run takes a different path. A pass does not prove the TUI correct.
- The log names the trace folder, which is kept. Read a failure with `bombadil trace <file> --screen`, replay it with `GAP_BOMBADIL_REPRODUCE=<file>` (best effort), then turn it into a normal Go test.
- `-timeout` defaults to 10 minutes; raise it for a longer `GAP_BOMBADIL_TIME`. The run stops and cleans up 15 seconds before that limit.
