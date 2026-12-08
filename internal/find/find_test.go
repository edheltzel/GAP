package find

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/fnv"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/richardwooding/bm25"
)

const fakeDims = 256

type hashEmbedder struct {
	rev   string
	mu    sync.Mutex
	calls int
}

func (e *hashEmbedder) Revision() string { return e.rev }

func (e *hashEmbedder) Embed(texts []string) ([][]float32, error) {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	out := make([][]float32, len(texts))
	for i, t := range texts {
		v := make([]float32, fakeDims)
		for _, tok := range bm25.Tokenize(t) {
			h := fnv.New32a()
			h.Write([]byte(tok))
			v[h.Sum32()%fakeDims]++
		}
		out[i] = v
	}
	return out, nil
}

func repeatWord(w string, n int) string {
	return strings.TrimSpace(strings.Repeat(w+" ", n))
}

func TestChunksHeadingsFencesAndMetadata(t *testing.T) {
	body := strings.Join([]string{
		repeatWord("alpha", 50),
		"",
		"# First",
		"",
		repeatWord("beta", 50),
		"",
		"```sh",
		"# not a heading",
		"```",
		"",
		"    # indented code",
		"",
		"## Second ##",
		"",
		repeatWord("gamma", 50),
		"",
		"~~~",
		"## also not",
		"~~~",
	}, "\n")
	chunks := Chunks("pkg", "skill", "skills/skill/SKILL.md", "does things", body)
	var headings []string
	for _, c := range chunks {
		headings = append(headings, c.Heading)
		if c.Pkg != "pkg" || c.Skill != "skill" || c.Path != "skills/skill/SKILL.md" || c.Description != "does things" {
			t.Fatalf("chunk lost metadata: %+v", c)
		}
	}
	if want := []string{"", "First", "Second"}; strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("headings = %q, want %q", headings, want)
	}
	if !strings.Contains(chunks[1].Text, "# not a heading") || !strings.Contains(chunks[1].Text, "# indented code") {
		t.Fatalf("fenced or indented line split the section: %q", chunks[1].Text)
	}
	if !strings.Contains(chunks[2].Text, "## also not") {
		t.Fatalf("tilde fence split the section: %q", chunks[2].Text)
	}
	doc := chunks[2].Doc()
	for _, part := range []string{"skill", "does things", "Second", "gamma"} {
		if !strings.Contains(doc, part) {
			t.Fatalf("Doc() = %q, missing %q", doc, part)
		}
	}
}

func TestChunksEmptyBodyKeepsMetadata(t *testing.T) {
	chunks := Chunks("pkg", "skill", "SKILL.md", "desc", "")
	if len(chunks) != 1 || chunks[0].Skill != "skill" || chunks[0].Description != "desc" || chunks[0].Text != "" {
		t.Fatalf("chunks = %+v", chunks)
	}
}

func TestChunksMergeSmall(t *testing.T) {
	forward := Chunks("p", "s", "SKILL.md", "", "## Tiny\n\nshort words here\n\n## Big\n\n"+repeatWord("delta", 80))
	if len(forward) != 1 || forward[0].Heading != "Tiny" {
		t.Fatalf("small first section did not merge forward: %+v", forward)
	}
	for _, part := range []string{"short words here", "Big", "delta"} {
		if !strings.Contains(forward[0].Text, part) {
			t.Fatalf("merged text %q missing %q", forward[0].Text, part)
		}
	}
	tail := Chunks("p", "s", "SKILL.md", "", "## Big\n\n"+repeatWord("delta", 80)+"\n\n## Tail\n\nend note")
	if len(tail) != 1 || tail[0].Heading != "Big" || !strings.Contains(tail[0].Text, "Tail") || !strings.Contains(tail[0].Text, "end note") {
		t.Fatalf("small last section did not merge back: %+v", tail)
	}
}

func TestChunksSplitLarge(t *testing.T) {
	paras := []string{repeatWord("one", 200), repeatWord("two", 200), repeatWord("three", 200), repeatWord("four", 200)}
	chunks := Chunks("p", "s", "SKILL.md", "", "## Long\n\n"+strings.Join(paras, "\n\n"))
	if len(chunks) != 4 {
		t.Fatalf("got %d chunks, want 4 paragraph chunks", len(chunks))
	}
	for i, c := range chunks {
		if c.Heading != "Long" || c.Text != paras[i] {
			t.Fatalf("chunk %d = heading %q, text starts %q", i, c.Heading, c.Text[:min(len(c.Text), 20)])
		}
	}
	words := Chunks("p", "s", "SKILL.md", "", "## Wall\n\n"+repeatWord("word", 1000))
	if len(words) != 3 {
		t.Fatalf("got %d chunks from one 1000-word paragraph, want 3", len(words))
	}
	total := 0
	for _, c := range words {
		if tokens(c.Text) > maxTokens {
			t.Fatalf("chunk has %d tokens, over %d", tokens(c.Text), maxTokens)
		}
		if c.Heading != "Wall" {
			t.Fatalf("split chunk lost heading: %q", c.Heading)
		}
		total += len(strings.Fields(c.Text))
	}
	if total != 1000 {
		t.Fatalf("split kept %d words, want 1000", total)
	}
}

func TestChunksKeepHeadingAfterSplitMerge(t *testing.T) {
	body := "## Overview\n\nshort\n\n## Installation\n\n" + repeatWord("install", 800)
	chunks := Chunks("p", "s", "SKILL.md", "", body)
	if len(chunks) < 2 {
		t.Fatalf("got %d chunks, want the installation section split", len(chunks))
	}
	if chunks[0].Heading != "Overview" || strings.Contains(chunks[0].Text, "install") {
		t.Fatalf("first chunk = heading %q text %q", chunks[0].Heading, chunks[0].Text)
	}
	saw := false
	for _, c := range chunks[1:] {
		if c.Heading != "Installation" || !strings.Contains(c.Text, "install") {
			t.Fatalf("split piece lost Installation: heading %q text starts %q", c.Heading, c.Text[:min(40, len(c.Text))])
		}
		if tokens(joinChunk(c.Heading, c.Text)) > maxTokens {
			t.Fatalf("chunk has %d tokens, over %d", tokens(c.Heading)+tokens(c.Text), maxTokens)
		}
		saw = true
	}
	if !saw {
		t.Fatal("no installation chunk")
	}
}

func TestChunksFenceEndsWithListItem(t *testing.T) {
	body := strings.Join([]string{
		"# Parent",
		"",
		repeatWord("alpha", 50),
		"",
		"- item",
		"  ```",
		"  # stays code",
		"",
		"# Next",
		"",
		repeatWord("beta", 50),
	}, "\n")
	chunks := Chunks("p", "s", "SKILL.md", "", body)
	var headings []string
	for _, c := range chunks {
		headings = append(headings, c.Heading)
	}
	if strings.Join(headings, "|") != "Parent|Next" {
		t.Fatalf("headings = %q, want Parent|Next", headings)
	}
	if !strings.Contains(chunks[0].Text, "# stays code") {
		t.Fatalf("list fence dropped its code: %q", chunks[0].Text)
	}
	if strings.Contains(chunks[1].Text, "beta") == false || strings.Contains(chunks[0].Text, "beta") {
		t.Fatalf("top-level heading stayed inside the fence: %+v", chunks)
	}
	loose := strings.Join([]string{
		"- item",
		"",
		"```",
		"# setup",
		"```",
		"",
		"# Next",
		"",
		repeatWord("gamma", 50),
	}, "\n")
	looseChunks := Chunks("p", "s", "SKILL.md", "", loose)
	if len(looseChunks) != 1 || looseChunks[0].Heading != "Next" || !strings.Contains(looseChunks[0].Text, "# setup") {
		t.Fatalf("flush fence after a list stayed attached: %+v", looseChunks)
	}
	inline := strings.Join([]string{
		"- ```sh",
		"  # setup",
		"  ```",
		"",
		"# Next",
		"",
		repeatWord("delta", 50),
	}, "\n")
	inlineChunks := Chunks("p", "s", "SKILL.md", "", inline)
	if len(inlineChunks) != 1 || inlineChunks[0].Heading != "Next" || !strings.Contains(inlineChunks[0].Text, "# setup") {
		t.Fatalf("fence on the marker line split the item: %+v", inlineChunks)
	}
	spaced := strings.Join([]string{
		"-  item",
		"   ```",
		"   # stays code",
		"",
		"   still code",
		"   ```",
		"",
		"# Next",
		"",
		repeatWord("epsilon", 50),
	}, "\n")
	spacedChunks := Chunks("p", "s", "SKILL.md", "", spaced)
	if len(spacedChunks) != 1 || spacedChunks[0].Heading != "Next" || !strings.Contains(spacedChunks[0].Text, "# stays code") || !strings.Contains(spacedChunks[0].Text, "still code") {
		t.Fatalf("padded list fence broke across the blank line: %+v", spacedChunks)
	}
}

func TestChunksListFenceEdges(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []string
	}{
		{"thematic break", []string{"- - -", "  ```sh", "# code", "  ```", "# Next"}},
		{"loose item fence", []string{"- item", "", "  ```sh", "  # code", "# Next"}},
		{"tab across the item column", []string{"- item", "\t```sh", "  # code", "\t```", "", "# Next"}},
		{"empty item then blank", []string{"- ", "", "  ```sh", "# code", "  ```", "# Next"}},
		{"heading inside the item", []string{"- Item", "  ## Subheading", "  " + repeatWord("eta", 60), "  ~~~sh", "  # code", "# Next"}},
		{"after a nested item", []string{"- Item", "  - Nested", "  ```sh", "  # code", "# Next"}},
		{"deep nested item", []string{"1. a", "   - b", "     - c", "       ```sh", "       # code", "# Next"}},
		{"tab after the item column", []string{"- Item", "  \t```sh", "  # code", "  \t```", "", "# Next"}},
		{"ordered line inside a paragraph", []string{"Some text", "2. and continues", "   ```sh", "# code", "   ```", "# Next"}},
		{"ordered item after a thematic break", []string{"***", "2. Item", "   ```sh", "   # code", "# Next"}},
		{"empty nested item then blanks", []string{"- Outer", "", "  - ", "", "", "  ```sh", "  # code", "# Next"}},
		{"nonbreaking space after the marker", []string{"Some text", "- \u00a0", "  ```sh", "  # code", "# Next"}},
		{"compact nested opener", []string{"- - Nested", "    ```sh", "    # code", "  # Next"}},
		{"wide padding after the marker", []string{"- Outer", "  -     code", "    ```sh", "    # code", "  # Next"}},
		{"lazy line in a nested item", []string{"- Outer", "  - Inner", "  continued text", "    ```sh", "    # code", "  # Next"}},
		{"indented thematic break in a paragraph", []string{"Some text", "    ***", "2. continued", "   ```sh", "# code", "   ```", "# Next"}},
		{"html block after an item", []string{"- Item", "<div></div>", "", "  ```sh", "# code", "  ```", "# Next"}},
		{"nonbreaking space continues an empty item", []string{"- ", "  \u00a0", "", "  ```sh", "  # code", "# Next"}},
		{"indented code then an ordered item", []string{"    ***", "2. Item", "   ```sh", "   # code", "# Next"}},
		{"html comment before an ordered item", []string{"- Item", "<!-- comment -->", "2. Item", "   ```sh", "   # code", "# Next"}},
		{"marker line ending in a NUL byte", []string{"- - -\x00", "  ```sh", "  # code", "# Next"}},
		{"ordered item after a setext underline", []string{"Setup", "=====", "2. Item", "   ~~~sh", "   # code", "     ~~~", "# Next"}},
		{"ordered item after an empty quote line", []string{"> Quote", ">", "2. Item", "   ~~~sh", "   # code", "     ~~~", "# Next"}},
		{"ordered item after a nested empty quote line", []string{"> > Quote", "> >", "2. Item", "   ~~~sh", "   # code", "     ~~~", "# Next"}},
		{"ordered item after a quoted setext underline", []string{"> Setup", "> =====", "2. Item", "   ~~~sh", "   # code", "# Next"}},
		{"bare underline continues a quote lazily", []string{"> Setup", "=====", "2. continued", "   ~~~sh", "# code", "   ~~~", "# Next"}},
		{"over-indented quote marker is paragraph text", []string{"> Text", ">     >", "2. continued", "   ~~~sh", "# code", "   ~~~", "# Next"}},
		{"underline opening a nested quote", []string{"> Setup", "> > =====", "2. continued", "   ~~~sh", "# code", "   ~~~", "# Next"}},
		{"over-indented quote marker after a blank", []string{"Text", "", ">     >", "2. Item", "   ~~~sh", "   # code", "# Next"}},
		{"tab before a nested quote marker", []string{"> > Quote", "> \t >", "2. Item", "   ~~~sh", "   # code", "# Next"}},
		{"thematic break in an outer quote", []string{"> > Setup", "> ---", "2. Item", "   ~~~sh", "   # code", "# Next"}},
		{"underline after leaving a quoted item", []string{"- > Setup", "> =====", "2. continued", "   ~~~sh", "# code", "   ~~~", "# Next"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Join(append(tc.body, "", repeatWord("zeta", 50)), "\n")
			chunks := Chunks("p", "s", "SKILL.md", "", body)
			var headings []string
			text := ""
			for _, c := range chunks {
				headings = append(headings, c.Heading)
				text += c.Text + "\n"
			}
			if !slices.Contains(headings, "Next") || slices.Contains(headings, "code") {
				t.Fatalf("headings = %q, want Next and no code", headings)
			}
			if !strings.Contains(text, "# code") {
				t.Fatalf("fenced line left the body: %+v", chunks)
			}
		})
	}
}

func TestMarkdownSplitterShortSetext(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
	}{
		{"one dash", "Setup\n-"},
		{"two dashes", "Setup\n--"},
		{"quoted", "> Setup\n> --"},
		{"three dashes", "Setup\n---"},
		{"equals", "Setup\n=="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.prefix + "\n2. Item\n   ~~~sh\n   # code"
			assertMarkdownSections(t, body, "\n# Next")
		})
	}
}

func TestMarkdownSplitterHTML(t *testing.T) {
	for _, tc := range []struct {
		name, body, next string
	}{
		{"raw", "<pre>\n2. Item\n   ~~~\n# Example\n   ~~~\n</pre>", "\n# Next"},
		{"comment", "<!-- open\n\n# Example\n-->", "\n# Next"},
		{"processing instruction", "<?open\n# Example\n?>", "\n# Next"},
		{"declaration", "<!OPEN\n# Example\n>", "\n# Next"},
		{"CDATA", "<![CDATA[\n# Example\n]]>", "\n# Next"},
		{"blank terminated", "<div>\n</div>\n# Example", "\n\n# Next"},
		{"nested raw", "- <PRE>\n  # Example\n  </pRe>", "\n# Next"},
		{"dedented raw", "- <pre>\n  # Example", "\n# Next"},
		{"quoted raw", "> <pre>\n> # Example", "\n# Next"},
		{"quoted blank termination", "> <div>\n> \n> <pre>\n> </pre>", "\n# Next"},
		{"one line comment", "<!-- closed -->\n2. Item\n   ~~~sh\n   # code", "\n# Next"},
		{"inline HTML", "Some <div> text", "\n# Next"},
		{"tag prefix", "<preview> inline", "\n# Next"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertMarkdownSections(t, tc.body, tc.next)
		})
	}
}

func assertMarkdownSections(t *testing.T, body, next string) {
	t.Helper()
	got := sections(body + next)
	if len(got) != 2 || got[0].heading != "" || got[0].text != body || got[1].heading != "Next" {
		t.Fatalf("sections = %+v, want body %q followed by heading Next", got, body)
	}
}

func TestChunksKeepItemFenceTogetherAfterHeading(t *testing.T) {
	for _, gap := range [][]string{{""}, nil} {
		lines := append([]string{"- Item", "  ## Sub", "  " + repeatWord("prose", 200)}, gap...)
		body := strings.Join(append(lines,
			"    ```",
			"    "+repeatWord("one", 100),
			"",
			"    "+repeatWord("two", 100),
			"    ```",
		), "\n")
		for _, c := range Chunks("p", "s", "SKILL.md", "", body) {
			if strings.Contains(c.Text, "one") != strings.Contains(c.Text, "two") {
				t.Fatalf("list fence split across chunks (blank before fence: %v): %q", gap != nil, c.Text)
			}
		}
	}
}

func TestChunksSplitAtFenceThatEndsAnItemFence(t *testing.T) {
	body := strings.Join([]string{
		"- Item",
		"  ```",
		"  " + repeatWord("one", 200),
		"```",
		repeatWord("two", 200),
		"```",
	}, "\n")
	for _, c := range Chunks("p", "s", "SKILL.md", "", body) {
		if strings.Contains(c.Text, "one") && strings.Contains(c.Text, "two") {
			t.Fatalf("two fences merged into one paragraph: %q", c.Text[:min(80, len(c.Text))])
		}
	}
}

func TestChunksCountHeadingInBudget(t *testing.T) {
	heading := repeatWord("title", 400)
	chunks := Chunks("p", "s", "SKILL.md", "", "# "+heading)
	if len(chunks) < 2 {
		t.Fatalf("got %d chunks, want the heading split", len(chunks))
	}
	total := 0
	for _, c := range chunks {
		if c.Text != "" {
			t.Fatalf("heading-only section gained text %q", c.Text)
		}
		if tokens(c.Heading) > maxTokens {
			t.Fatalf("heading chunk has %d tokens, over %d", tokens(c.Heading), maxTokens)
		}
		total += len(strings.Fields(c.Heading))
	}
	if total != 400 {
		t.Fatalf("split heading kept %d words, want 400", total)
	}
	long := Chunks("p", "s", "SKILL.md", "", "## Section\n\n"+repeatWord("body", 380))
	if len(long) != 2 {
		t.Fatalf("heading plus body gave %d chunks, want 2", len(long))
	}
	if long[0].Heading != "Section" || tokens(joinChunk(long[0].Heading, long[0].Text)) > maxTokens {
		t.Fatalf("first piece = heading %q, %d tokens", long[0].Heading, tokens(long[0].Heading)+tokens(long[0].Text))
	}
	if long[1].Heading != "Section" || !strings.Contains(long[1].Text, "body") {
		t.Fatalf("second piece = %+v", long[1])
	}
	repeated := Chunks("p", "s", "SKILL.md", "", "## Install now\n\nInstall now\n\n## Usage\n\n"+repeatWord("use", 371))
	if len(repeated) != 2 || repeated[0].Heading != "Install now" || repeated[1].Heading != "Usage" {
		t.Fatalf("repeated heading merged over the budget: %+v", repeated)
	}
	split := Chunks("p", "s", "SKILL.md", "", "## Overview\n\nshort\n\n## Installation\n\n"+repeatWord("alpha", 100)+"\n\n"+repeatWord("beta", 300))
	if len(split) != 3 || split[0].Heading != "Overview" || split[1].Heading != "Installation" || split[2].Heading != "Installation" {
		t.Fatalf("split section lost its heading in the merge: %+v", split)
	}
	huge := repeatWord("title", 370) + " alpha beta gamma delta epsilon"
	both := Chunks("p", "s", "SKILL.md", "", "# "+huge+"\n\nbody")
	seen := 0
	for i, c := range both {
		got := strings.Fields(c.Heading)
		if i == len(both)-1 {
			got = append(got, strings.Fields(c.Text)...)
		}
		want := strings.Fields(huge + " body")[seen : seen+len(got)]
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("chunk %d is out of source order: got %q, want %q", i, got, want)
		}
		seen += len(got)
	}
	words := 0
	for _, c := range both {
		n := tokens(joinChunk(c.Heading, c.Text))
		if n > maxTokens {
			t.Fatalf("heading plus body chunk has %d tokens, over %d: heading %q text %q", n, maxTokens, c.Heading, c.Text)
		}
		words += len(strings.Fields(c.Heading)) + len(strings.Fields(c.Text))
	}
	if words != 376 || !strings.Contains(both[len(both)-1].Text, "body") || !strings.Contains(both[0].Heading, "alpha") {
		t.Fatalf("split heading plus body kept %d words: %+v", words, both)
	}
	short := Chunks("p", "s", "SKILL.md", "", "## Two words\n\n"+repeatWord("body", 400))
	if len(short) < 2 {
		t.Fatalf("got %d chunks, want the body split", len(short))
	}
	for _, c := range short {
		if c.Heading != "Two words" || !strings.Contains(c.Text, "body") {
			t.Fatalf("short heading was split off its body: %+v", short)
		}
	}
	tabbed := strings.Join([]string{
		"-\titem",
		"\t```",
		"\t# stays code",
		"\t```",
		"",
		"# Next",
		"",
		repeatWord("zeta", 50),
	}, "\n")
	tabbedChunks := Chunks("p", "s", "SKILL.md", "", tabbed)
	if len(tabbedChunks) != 1 || tabbedChunks[0].Heading != "Next" || !strings.Contains(tabbedChunks[0].Text, "# stays code") {
		t.Fatalf("tabbed list fence used the wrong column: %+v", tabbedChunks)
	}
}

func intp(n int) *int { return &n }

func rankEq(got, want *int) bool {
	if got == nil || want == nil {
		return got == want
	}
	return *got == *want
}

func TestFuseRRFCollapseAndNilRanks(t *testing.T) {
	idx := &Loaded{Chunks: []Chunk{
		{Pkg: "p", Skill: "a", Heading: "Worse"},
		{Pkg: "p", Skill: "a", Heading: "Better"},
		{Pkg: "p", Skill: "b", Heading: "B"},
		{Pkg: "p", Skill: "c", Heading: "C"},
	}}
	bm := []Hit{{Chunk: 1, Score: 3}, {Chunk: 2, Score: 2}, {Chunk: 0, Score: 1}}
	vec := []Hit{{Chunk: 0, Score: 0.9}, {Chunk: 3, Score: 0.5}}
	got := fuse(idx, [][]Hit{bm, vec}, 10)
	want := []Result{
		{Pkg: "p", Skill: "a", Heading: "Better", RRF: 1.0/61 + 1.0/61, BM25Rank: intp(1), VectorRank: intp(1)},
		{Pkg: "p", Skill: "b", Heading: "B", RRF: 1.0 / 62, BM25Rank: intp(2)},
		{Pkg: "p", Skill: "c", Heading: "C", RRF: 1.0 / 62, VectorRank: intp(2)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Skill != w.Skill || g.Heading != w.Heading || math.Abs(g.RRF-w.RRF) > 1e-12 || !rankEq(g.BM25Rank, w.BM25Rank) || !rankEq(g.VectorRank, w.VectorRank) {
			t.Fatalf("result %d = %+v (bm25 %v vector %v), want %+v", i, g, g.BM25Rank, g.VectorRank, w)
		}
	}
	if top := fuse(idx, [][]Hit{bm, vec}, 1); len(top) != 1 || top[0].Skill != "a" {
		t.Fatalf("k=1 gave %+v", top)
	}
}

func TestBM25DropsZeroScores(t *testing.T) {
	idx := &Loaded{Chunks: []Chunk{
		{Pkg: "p", Skill: "deploy", Text: "deploy the service to production"},
		{Pkg: "p", Skill: "logo", Text: "draw a logo for the brand"},
	}, Vectors: [][]float32{nil, nil}, Revisions: []string{NoVectors}}
	hits := BM25{}.Rank("deploy production", nil, idx)
	if len(hits) != 1 || hits[0].Chunk != 0 || hits[0].Score <= 0 {
		t.Fatalf("hits = %+v, want only the deploy chunk", hits)
	}
	resp := Search(idx, nil, "deploy production", 10)
	if resp.Vector != VectorOff || resp.Reason != ReasonNoModel {
		t.Fatalf("vector = %q reason = %q", resp.Vector, resp.Reason)
	}
	if len(resp.Results) != 1 || resp.Results[0].Skill != "deploy" || resp.Results[0].VectorRank != nil {
		t.Fatalf("results = %+v", resp.Results)
	}
}

func embedChunks(t *testing.T, emb Embedder, chunks []Chunk) [][]float32 {
	t.Helper()
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Doc()
	}
	vecs, err := emb.Embed(texts)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vecs {
		Normalize(v)
	}
	return vecs
}

func corpus() []Chunk {
	return []Chunk{
		{Pkg: "p", Skill: "deploy", Heading: "Ship", Text: "deploy the service to production servers"},
		{Pkg: "p", Skill: "review", Heading: "Review", Text: "review a pull request and leave code comments"},
		{Pkg: "p", Skill: "logo", Heading: "Logo", Text: "design a logo for the brand"},
	}
}

func TestSearchHybridOn(t *testing.T) {
	emb := &hashEmbedder{rev: "fake-1"}
	chunks := corpus()
	idx := &Loaded{Chunks: chunks, Vectors: embedChunks(t, emb, chunks), Revisions: []string{"fake-1"}}
	resp := Search(idx, emb, "review pull request", 10)
	if resp.Vector != VectorOn || resp.Reason != "" {
		t.Fatalf("vector = %q reason = %q", resp.Vector, resp.Reason)
	}
	if len(resp.Results) == 0 {
		t.Fatal("no results")
	}
	top := resp.Results[0]
	if top.Skill != "review" || !rankEq(top.BM25Rank, intp(1)) || !rankEq(top.VectorRank, intp(1)) || math.Abs(top.RRF-2.0/61) > 1e-12 {
		t.Fatalf("top = %+v (bm25 %v vector %v)", top, top.BM25Rank, top.VectorRank)
	}
	for _, r := range resp.Results {
		if math.IsNaN(r.RRF) || r.RRF <= 0 {
			t.Fatalf("bad score %+v", r)
		}
	}
}

func TestSearchZeroQueryVectorTurnsVectorsOff(t *testing.T) {
	if Normalize(make([]float32, fakeDims)) {
		t.Fatal("Normalize accepted a zero vector")
	}
	emb := &hashEmbedder{rev: "fake-1"}
	chunks := corpus()
	idx := &Loaded{Chunks: chunks, Vectors: embedChunks(t, emb, chunks), Revisions: []string{"fake-1"}}
	resp := Search(idx, emb, "?!", 10)
	if resp.Vector != VectorOff || resp.Reason == "" {
		t.Fatalf("vector = %q reason = %q, want off with a reason", resp.Vector, resp.Reason)
	}
	if len(resp.Results) != 0 {
		t.Fatalf("results = %+v", resp.Results)
	}
}

func baseKey() KeyInput {
	return KeyInput{
		Pkg:       "do-skills",
		Commit:    "c1",
		Tree:      "t1",
		SkillPath: "skills",
		From:      map[string]string{"a": "x", "b": "y"},
		Skills:    []SkillRef{{Name: "one", Path: "skills/one/SKILL.md"}, {Name: "two", Path: "skills/two/SKILL.md"}},
		Scope:     "skill",
		Model:     "rev-1",
	}
}

func TestKeyStableAndSensitive(t *testing.T) {
	base := Key(baseKey())
	if base != Key(baseKey()) {
		t.Fatal("same input gave different keys")
	}
	reordered := baseKey()
	reordered.Skills = []SkillRef{reordered.Skills[1], reordered.Skills[0]}
	if Key(reordered) != base {
		t.Fatal("skill order changed the key")
	}
	if !keyPattern.MatchString(base) {
		t.Fatalf("key %q is not 64 hex", base)
	}
	cases := map[string]func(*KeyInput){
		"pkg":        func(k *KeyInput) { k.Pkg = "other" },
		"commit":     func(k *KeyInput) { k.Commit = "c2" },
		"tree":       func(k *KeyInput) { k.Tree = "t2" },
		"skill path": func(k *KeyInput) { k.SkillPath = "src" },
		"discover":   func(k *KeyInput) { k.Discover = true },
		"from":       func(k *KeyInput) { k.From = map[string]string{"a": "x"} },
		"names": func(k *KeyInput) {
			k.Skills = []SkillRef{{Name: "one", Path: "skills/one/SKILL.md"}, {Name: "three", Path: "skills/two/SKILL.md"}}
		},
		"resolved": func(k *KeyInput) {
			k.Skills = []SkillRef{{Name: "one", Path: "skills/one/SKILL.md"}, {Name: "two", Path: "skills/two/README/SKILL.md"}}
		},
		"scope":       func(k *KeyInput) { k.Scope = "all" },
		"model":       func(k *KeyInput) { k.Model = "rev-2" },
		"model none":  func(k *KeyInput) { k.Model = "" },
		"skill added": func(k *KeyInput) { k.Skills = append(k.Skills, SkillRef{Name: "z", Path: "z/SKILL.md"}) },
	}
	seen := map[string]string{base: "base"}
	for name, mutate := range cases {
		in := baseKey()
		mutate(&in)
		k := Key(in)
		if prev, dup := seen[k]; dup {
			t.Fatalf("%s gave the same key as %s", name, prev)
		}
		seen[k] = name
	}
	old := keyFormat
	keyFormat = IndexFormat + 1
	t.Cleanup(func() { keyFormat = old })
	if Key(baseKey()) == base {
		t.Fatal("IndexFormat change kept the key")
	}
}

type fakeModel struct {
	mu    sync.Mutex
	files map[string][]byte
}

func (f *fakeModel) set(name string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[name] = data
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	data, ok := f.files[strings.TrimPrefix(r.URL.Path, "/")]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Write(data)
}

func useFakeModel(t *testing.T) (*fakeModel, *httptest.Server, map[string][]byte) {
	t.Helper()
	good := map[string][]byte{safetensors: []byte("fake safetensors weights"), tokenizer: []byte(`{"fake":"tokenizer"}`)}
	old := modelFiles
	modelFiles = nil
	for _, name := range []string{safetensors, tokenizer} {
		sum := sha256.Sum256(good[name])
		modelFiles = append(modelFiles, modelFile{Name: name, Size: int64(len(good[name])), SHA256: hex.EncodeToString(sum[:])})
	}
	t.Cleanup(func() { modelFiles = old })
	fm := &fakeModel{files: map[string][]byte{}}
	for k, v := range good {
		fm.set(k, v)
	}
	srv := httptest.NewServer(fm)
	t.Cleanup(srv.Close)
	return fm, srv, good
}

func modelEntries(t *testing.T, modelsDir string) []string {
	t.Helper()
	entries, err := os.ReadDir(ModelDir(modelsDir))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestFetchChecksum(t *testing.T) {
	fm, srv, good := useFakeModel(t)
	ctx := context.Background()

	bad := t.TempDir()
	fm.set(tokenizer, []byte(strings.ToUpper(string(good[tokenizer]))))
	err := Fetch(ctx, srv.Client(), srv.URL, bad)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("bad bytes: err = %v, want a sha256 mismatch", err)
	}
	if Verified(bad) {
		t.Fatal("bad bytes left a verified model")
	}
	if names := modelEntries(t, bad); len(names) != 0 {
		t.Fatalf("bad bytes left files: %v", names)
	}

	fm.set(tokenizer, append(append([]byte{}, good[tokenizer]...), 'x'))
	if err := Fetch(ctx, srv.Client(), srv.URL, bad); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Fatalf("long body: err = %v, want a size mismatch", err)
	}
	if Verified(bad) {
		t.Fatal("long body left a verified model")
	}

	dir := t.TempDir()
	fm.set(tokenizer, good[tokenizer])
	if err := Fetch(ctx, srv.Client(), srv.URL+"/", dir); err != nil {
		t.Fatal(err)
	}
	if !Verified(dir) {
		t.Fatal("good bytes not verified")
	}
	for name, want := range good {
		got, err := os.ReadFile(filepath.Join(ModelDir(dir), name))
		if err != nil || string(got) != string(want) {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(ModelDir(dir), markerName))
	if err != nil {
		t.Fatal(err)
	}
	var m marker
	if err := json.Unmarshal(data, &m); err != nil || m.Revision != ModelRevision || m.SafetensorsSHA256 != modelFiles[0].SHA256 || m.TokenizerSHA256 != modelFiles[1].SHA256 {
		t.Fatalf("marker = %s (%v)", data, err)
	}

	fm.set(safetensors, []byte(strings.ToUpper(string(good[safetensors]))))
	if err := Fetch(ctx, srv.Client(), srv.URL, dir); err == nil {
		t.Fatal("refetch with bad bytes succeeded")
	}
	if Verified(dir) {
		t.Fatal("failed refetch kept the old marker")
	}
	for _, name := range modelEntries(t, dir) {
		if strings.Contains(name, ".tmp-") || name == markerName {
			t.Fatalf("failed refetch left %s", name)
		}
	}
}

func TestOpenEmbedderWithoutModel(t *testing.T) {
	emb, reason := OpenEmbedder(t.TempDir())
	if emb != nil || reason != ReasonNoModel {
		t.Fatalf("emb = %v reason = %q", emb, reason)
	}
	emb, reason = OpenEmbedderReadOnly(t.TempDir())
	if emb != nil || reason != ReasonNoModel {
		t.Fatalf("read-only emb = %v reason = %q", emb, reason)
	}
}

func TestOpenEmbedderReadOnlyLeavesUnalignedModel(t *testing.T) {
	dir := t.TempDir()
	model := ModelDir(dir)
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	header := []byte(`{"embeddings":{"dtype":"F32","shape":[3,2],"data_offsets":[0,24]}}`)
	for len(header) < 4104-1 {
		header = append(header, ' ')
	}
	body := binary.LittleEndian.AppendUint64(nil, uint64(len(header)))
	body = append(body, header...)
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(7))
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(7))
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(3))
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(9))
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(1))
	body = binary.LittleEndian.AppendUint32(body, math.Float32bits(1))
	if (8+len(header))%4096 == 0 {
		t.Fatal("fixture is already aligned, so it cannot prove the rewrite")
	}
	weights := filepath.Join(model, safetensors)
	if err := os.WriteFile(weights, body, 0o644); err != nil {
		t.Fatal(err)
	}
	tok := `{"model":{"type":"WordPiece","vocab":{"hello":0,"other":1,"[UNK]":2},"unk_token":"[UNK]"}}`
	if err := os.WriteFile(filepath.Join(model, tokenizer), []byte(tok), 0o644); err != nil {
		t.Fatal(err)
	}
	marker, err := json.Marshal(marker{Revision: ModelRevision})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(model, markerName), append(marker, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := fileSHA256(weights)
	if err != nil {
		t.Fatal(err)
	}
	beforeCopies := modelScratchDirs(t)
	emb, reason := OpenEmbedderReadOnly(dir)
	if emb == nil || reason != "" {
		t.Fatalf("read-only open: emb=%v reason=%q", emb != nil, reason)
	}
	norm := func(a, b float32) []float32 {
		n := float32(math.Hypot(float64(a), float64(b)))
		return []float32{a / n, b / n}
	}
	wantHello, wantMissing := norm(7, 7), norm(3, 9)
	vecs, err := emb.Embed([]string{"hello", "other"})
	if err != nil || len(vecs) != 2 || !slices.Equal(vecs[0], wantHello) || !slices.Equal(vecs[1], wantMissing) {
		t.Fatalf("read-only embed from the scratch copy: %v (%v), want hello %v missing %v", err, vecs, wantHello, wantMissing)
	}
	if left := newModelScratchDirs(t, beforeCopies); len(left) != 0 {
		t.Fatalf("read-only open left temp model copies: %v", left)
	}
	after, err := fileSHA256(weights)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("read-only open rewrote model.safetensors: %s -> %s", before, after)
	}
	emb, reason = OpenEmbedder(dir)
	if emb == nil || reason != "" {
		t.Fatalf("writing open: emb=%v reason=%q", emb != nil, reason)
	}
	vecs, err = emb.Embed([]string{"hello"})
	if err != nil || len(vecs) != 1 || !slices.Equal(vecs[0], wantHello) {
		t.Fatalf("writing embed: %v (%v)", err, vecs)
	}
	rewritten, err := fileSHA256(weights)
	if err != nil {
		t.Fatal(err)
	}
	if rewritten == before {
		t.Fatal("writing open left an unaligned model.safetensors unchanged")
	}
	if left := newModelScratchDirs(t, beforeCopies); len(left) != 0 {
		t.Fatalf("writing open left temp model copies: %v", left)
	}
}

func TestOpenEmbedderReadOnlyPanicRemovesScratch(t *testing.T) {
	dir := t.TempDir()
	model := ModelDir(dir)
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{safetensors, tokenizer} {
		if err := os.WriteFile(filepath.Join(model, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	marker, err := json.Marshal(marker{Revision: ModelRevision})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(model, markerName), append(marker, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	before := modelScratchDirs(t)
	old := loadEmbedderHook
	loadEmbedderHook = func() { panic("loader") }
	t.Cleanup(func() { loadEmbedderHook = old })
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("loader did not panic")
			}
		}()
		OpenEmbedderReadOnly(dir)
	}()
	if left := newModelScratchDirs(t, before); len(left) != 0 {
		t.Fatalf("loader panic left temp model copies: %v", left)
	}
}

func TestModelScratchParentStaysOutsideGap(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	gap := filepath.Join(home, ".gap")
	inside := filepath.Join(gap, "tmp")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", inside)
	parent, err := modelScratchParent()
	if err != nil {
		t.Fatal(err)
	}
	rel, relErr := filepath.Rel(gap, parent)
	if relErr != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("scratch parent %s is inside %s", parent, gap)
	}
	dir, err := os.MkdirTemp(parent, "gap-model-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if rel, relErr = filepath.Rel(gap, dir); relErr != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("scratch dir %s is inside %s", dir, gap)
	}
}

func TestModelScratchParentFollowsTempSymlink(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	outside := filepath.Join(home, "outside")
	target := filepath.Join(home, ".gap", "tmp")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, outside); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", outside)
	parent, err := modelScratchParent()
	if err != nil {
		t.Fatal(err)
	}
	gap, err := filepath.EvalSymlinks(filepath.Join(home, ".gap"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := filepath.EvalSymlinks(parent)
	if err != nil {
		t.Fatal(err)
	}
	rel, relErr := filepath.Rel(gap, got)
	if relErr != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		t.Fatalf("scratch parent %s resolves inside %s", got, gap)
	}
}

func modelScratchDirs(t *testing.T) map[string]bool {
	t.Helper()
	tmp := os.TempDir()
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "gap-model-") {
			found[filepath.Join(tmp, e.Name())] = true
		}
	}
	return found
}

func newModelScratchDirs(t *testing.T, before map[string]bool) []string {
	t.Helper()
	var left []string
	for path := range modelScratchDirs(t) {
		if !before[path] {
			left = append(left, path)
		}
	}
	return left
}

func writeIndex(t *testing.T, dir string, segs map[string]Segment, revs map[string]string) map[string]string {
	t.Helper()
	m := NewManifest()
	keys := map[string]string{}
	var all []string
	for pkg, seg := range segs {
		key := Key(KeyInput{Pkg: pkg, Scope: "skill"})
		keys[pkg] = key
		all = append(all, key)
		if err := WriteSegment(dir, key, seg); err != nil {
			t.Fatal(err)
		}
		m.Segments[key] = SegmentInfo{Pkg: pkg, Vectors: revs[pkg]}
	}
	m.SetScope(HomeScope, all)
	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := WriteManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestLoadSkipsCorruptSegment(t *testing.T) {
	dir := t.TempDir()
	if idx, notes := Load(dir, []string{HomeScope}); idx != nil || notes != nil {
		t.Fatalf("no index: idx = %+v notes = %v", idx, notes)
	}
	keys := writeIndex(t, dir, map[string]Segment{
		"good":   {Chunks: []Chunk{{Pkg: "good", Skill: "g", Text: "fine"}}},
		"broken": {Chunks: []Chunk{{Pkg: "broken", Skill: "b", Text: "lost"}}},
	}, map[string]string{"good": NoVectors, "broken": NoVectors})
	if err := os.WriteFile(segmentPath(dir, keys["broken"]), []byte("not a gob"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, notes := Load(dir, []string{HomeScope})
	if idx == nil || len(idx.Chunks) != 1 || idx.Chunks[0].Pkg != "good" {
		t.Fatalf("idx = %+v", idx)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], keys["broken"]) || !strings.Contains(notes[0], "broken") {
		t.Fatalf("notes = %v", notes)
	}
}

func TestIndexIsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	dir := filepath.Join(t.TempDir(), "index")
	if err := os.MkdirAll(segmentsDir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(segmentsDir(dir), "old.gob")
	if err := os.WriteFile(old, []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(old, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, layout(dir), segmentsDir(dir)} {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	keys := writeIndex(t, dir, map[string]Segment{
		"private": {Chunks: []Chunk{{Pkg: "private", Skill: "p", Text: "secret"}}},
	}, map[string]string{"private": NoVectors})
	want := map[string]os.FileMode{
		dir:                               0o700,
		filepath.Join(dir, "lock"):        0o600,
		layout(dir):                       0o700,
		segmentsDir(dir):                  0o700,
		manifestPath(dir):                 0o600,
		segmentPath(dir, keys["private"]): 0o600,
		old:                               0o600,
	}
	for path, mode := range want {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%s: mode %o, want %o", path, got, mode)
		}
	}
}

func TestHasSegmentRejectsUnreadable(t *testing.T) {
	dir := t.TempDir()
	keys := writeIndex(t, dir, map[string]Segment{
		"good": {Chunks: []Chunk{{Pkg: "good", Skill: "g", Text: "fine"}}},
	}, map[string]string{"good": NoVectors})
	if !HasSegment(dir, keys["good"]) {
		t.Fatal("a readable segment was rejected")
	}
	if err := os.Truncate(segmentPath(dir, keys["good"]), 0); err != nil {
		t.Fatal(err)
	}
	if HasSegment(dir, keys["good"]) {
		t.Fatal("an empty segment counted as reusable")
	}
	if err := os.WriteFile(segmentPath(dir, keys["good"]), []byte("not a gob"), 0o600); err != nil {
		t.Fatal(err)
	}
	if HasSegment(dir, keys["good"]) {
		t.Fatal("a truncated segment counted as reusable")
	}
}

func TestLockRefusesLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(root, "linked")
	if err := os.Symlink(shared, linked); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(linked); err == nil {
		t.Fatal("Lock followed a linked index dir")
	}
	dir := filepath.Join(root, "index")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "lock")); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir); err == nil {
		t.Fatal("Lock followed a linked lock file")
	}
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, layout(nested)); err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(nested); err == nil {
		t.Fatal("Lock accepted a linked layout dir")
	}
	for p, mode := range map[string]os.FileMode{shared: 0o755, target: 0o644} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != mode {
			t.Errorf("%s: mode %o, want %o", p, got, mode)
		}
	}
}

func TestStaleRevisionBesideCurrentTurnsVectorsOff(t *testing.T) {
	emb := &hashEmbedder{rev: "fake-1"}
	chunks := corpus()
	dir := t.TempDir()
	m := NewManifest()
	curKey := Key(KeyInput{Pkg: "tools", Model: "fake-1"})
	staleKey := Key(KeyInput{Pkg: "tools", Model: "fake-0"})
	for key, seg := range map[string]Segment{
		curKey:   {Chunks: chunks[:2], Vectors: embedChunks(t, emb, chunks[:2])},
		staleKey: {Chunks: chunks[2:], Vectors: embedChunks(t, emb, chunks[2:])},
	} {
		if err := WriteSegment(dir, key, seg); err != nil {
			t.Fatal(err)
		}
	}
	m.Segments[curKey] = SegmentInfo{Pkg: "tools", Vectors: "fake-1"}
	m.Segments[staleKey] = SegmentInfo{Pkg: "tools", Vectors: "fake-0"}
	m.SetScope(HomeScope, []string{curKey, staleKey})
	unlock, err := Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = WriteManifest(dir, m)
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	idx, notes := Load(dir, []string{HomeScope})
	if len(notes) != 0 {
		t.Fatalf("notes = %v", notes)
	}
	resp := Search(idx, emb, "design a logo", 10)
	if resp.Vector != VectorOff || !strings.Contains(resp.Reason, "run gap reindex") {
		t.Fatalf("vector = %q reason = %q", resp.Vector, resp.Reason)
	}
}

func TestMixedVectorRevisionsTurnVectorsOff(t *testing.T) {
	emb := &hashEmbedder{rev: "fake-1"}
	chunks := corpus()
	a, b := chunks[:2], chunks[2:]
	cases := map[string]struct {
		bSeg Segment
		bRev string
		on   bool
	}{
		"no vectors":     {Segment{Chunks: b}, NoVectors, false},
		"other revision": {Segment{Chunks: b, Vectors: embedChunks(t, emb, b)}, "fake-0", false},
		"same revision":  {Segment{Chunks: b, Vectors: embedChunks(t, emb, b)}, "fake-1", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeIndex(t, dir, map[string]Segment{
				"a": {Chunks: a, Vectors: embedChunks(t, emb, a)},
				"b": tc.bSeg,
			}, map[string]string{"a": "fake-1", "b": tc.bRev})
			idx, notes := Load(dir, []string{HomeScope})
			if len(notes) != 0 {
				t.Fatalf("notes = %v", notes)
			}
			emb.mu.Lock()
			emb.calls = 0
			emb.mu.Unlock()
			resp := Search(idx, emb, "design a logo", 10)
			if (resp.Vector == VectorOn) != tc.on {
				t.Fatalf("vector = %q reason = %q, want on=%v", resp.Vector, resp.Reason, tc.on)
			}
			if !tc.on {
				if !strings.Contains(resp.Reason, "run gap reindex") {
					t.Fatalf("reason = %q", resp.Reason)
				}
				if emb.calls != 0 {
					t.Fatalf("embedded the query %d times with vectors off", emb.calls)
				}
				for _, r := range resp.Results {
					if r.VectorRank != nil {
						t.Fatalf("vector rank with vectors off: %+v", r)
					}
				}
			}
			if len(resp.Results) == 0 || resp.Results[0].Skill != "logo" {
				t.Fatalf("results = %+v", resp.Results)
			}
		})
	}
}
