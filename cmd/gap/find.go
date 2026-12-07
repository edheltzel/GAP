package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/edheltzel/gap/internal/find"
	"github.com/spf13/cobra"
)

var newEmbedder = find.OpenEmbedder

const (
	findScopeSkill = "skill"
	findScopeAll   = "all"
)

func indexDir(home string) string  { return filepath.Join(home, ".gap", "index") }
func modelsDir(home string) string { return filepath.Join(home, ".gap", "models") }
func findConfig(home string) string {
	return filepath.Join(userConfigDir(home), "find.toml")
}

func findCmd() *cobra.Command {
	var k int
	cmd := readOnly(&cobra.Command{
		Use:     "find <query>",
		Example: "  gap find \"review my PR\"\n  gap find \"commit my changes\" --k 5",
		Short:   "Search the installed skills offline, by keyword and by meaning",
		Long: `find ranks the skills gap installed for this machine and the current project. It
reads the local index in ~/.gap/index and never uses the network. Keyword (BM25) and
meaning (embedding) ranks are merged; without the embedding model only keywords count.
gap sync keeps the index current; gap reindex rebuilds it and fetches the model.
~/.config/gap/find.toml sets scope = "skill" (SKILL.md only, the default) or "all"
(every .md file in each skill folder).`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return finish(runFind(args[0], k)) },
	})
	cmd.Flags().IntVar(&k, "k", 10, "number of skills to show")
	return cmd
}

func reindexCmd() *cobra.Command {
	var noModel bool
	cmd := &cobra.Command{
		Use:     "reindex",
		Example: "  gap reindex\n  gap reindex --no-model",
		Short:   "Rebuild the local search index for gap find",
		Long: `reindex rebuilds ~/.gap/index from the installed skills, reusing every unchanged
package. When the embedding model is missing it downloads it into ~/.gap/models and
checks its size and sha256 first. It changes no lock.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return finish(runReindex(cmd.Context(), noModel)) },
	}
	cmd.Flags().BoolVar(&noModel, "no-model", false, "skip the model download; use the model only if it is already in ~/.gap/models")
	return cmd
}

type indexStats struct {
	Packages int `json:"packages"`
	Chunks   int `json:"chunks"`
	Rebuilt  int `json:"rebuilt"`
	Reused   int `json:"reused"`
	Stale    int `json:"stale"`
}

type reindexResult struct {
	indexStats
	Vector string `json:"vector"`
	Reason string `json:"reason"`
}

type findResult struct {
	Query   string    `json:"query"`
	Vector  string    `json:"vector"`
	Reason  string    `json:"reason"`
	Results []findHit `json:"results"`
}

type findHit struct {
	Rank    int     `json:"rank"`
	Package string  `json:"package"`
	Skill   string  `json:"skill"`
	Path    string  `json:"path"`
	Heading string  `json:"heading"`
	RRF     float64 `json:"rrf"`
	BM25    *int    `json:"bm25"`
	Vector  *int    `json:"vector"`
	Stale   bool    `json:"stale"`
}

func readFindScope(home string) (string, error) {
	path := findConfig(home)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return findScopeSkill, nil
	}
	if err != nil {
		return "", err
	}
	doc, err := parseTOML(string(raw))
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	scope := findScopeSkill
	for key, v := range doc {
		switch key {
		case "\x00header":
		case "scope":
			s, ok := v.(string)
			if !ok || (s != findScopeSkill && s != findScopeAll) {
				return "", fmt.Errorf("%s: scope must be %q or %q", path, findScopeSkill, findScopeAll)
			}
			scope = s
		default:
			return "", fmt.Errorf("%s: unknown key %q", path, key)
		}
	}
	return scope, nil
}

type indexSkill struct {
	dir string
	ref find.SkillRef
}

func resolveIndexSkills(home string, e manifestEntry) []indexSkill {
	out := make([]indexSkill, 0, len(e.Skills))
	for _, name := range e.Skills {
		s := indexSkill{ref: find.SkillRef{Name: name}}
		if dir := entrySkillDir(e, name); dir != "" {
			if rel, err := filepath.Rel(e.Path, filepath.Join(dir, "SKILL.md")); err == nil {
				s.dir, s.ref.Path = dir, filepath.ToSlash(rel)
			}
		}
		out = append(out, s)
	}
	return out
}

func markdownBody(raw []byte) string {
	if _, body, err := parseFrontmatter(string(raw)); err == nil {
		return body
	}
	return string(raw)
}

func extraMarkdown(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(d.Name()), ".md") && path != filepath.Join(dir, "SKILL.md") {
			out = append(out, path)
		}
		return nil
	})
	slices.Sort(out)
	return out, err
}

func skillChunks(pkg, root, scope string, s indexSkill) ([]find.Chunk, error) {
	if s.dir == "" {
		return nil, nil
	}
	path := filepath.Join(s.dir, "SKILL.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	meta, _ := parseSkillMD(path, raw, true, nil)
	chunks := find.Chunks(pkg, s.ref.Name, s.ref.Path, meta.Description, markdownBody(raw))
	if scope != findScopeAll {
		return chunks, nil
	}
	extra, err := extraMarkdown(s.dir)
	if err != nil {
		return nil, err
	}
	for _, p := range extra {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, find.Chunks(pkg, s.ref.Name, filepath.ToSlash(rel), meta.Description, markdownBody(raw))...)
	}
	return chunks, nil
}

func buildSegment(pkg, root, scope string, skills []indexSkill, emb find.Embedder) (find.Segment, error) {
	var seg find.Segment
	for _, s := range skills {
		chunks, err := skillChunks(pkg, root, scope, s)
		if err != nil {
			return seg, err
		}
		seg.Chunks = append(seg.Chunks, chunks...)
	}
	if emb == nil || len(seg.Chunks) == 0 {
		return seg, nil
	}
	docs := make([]string, len(seg.Chunks))
	for i, c := range seg.Chunks {
		docs[i] = c.Doc()
	}
	vecs, err := emb.Embed(docs)
	if err != nil {
		return seg, fmt.Errorf("embed: %w", err)
	}
	if len(vecs) != len(docs) {
		return seg, fmt.Errorf("embed: %d vectors for %d chunks", len(vecs), len(docs))
	}
	for _, v := range vecs {
		find.Normalize(v)
	}
	seg.Vectors = vecs
	return seg, nil
}

type indexView struct {
	d    distro
	pins map[string]lockEntryM1
	ids  map[string]bool
}

func (v indexView) has(id string) bool {
	if v.ids != nil {
		return v.ids[id]
	}
	_, ok := v.d.Components[id]
	return ok
}

// buildIndex rebuilds the home scope from the global view and projectRoot's scope from the project view.
// The home scope never takes a project's overrides; the project scope hides each package whose home
// placements differ in its view and carries that view's segments instead.
// A package without a verified store keeps its earlier segments, marked stale.
// A package missing from this sync's selection keeps its segments when the view still
// includes it. A nil global view leaves the home scope as it is. The project scope
// keeps a package it previously inherited when that package's store cannot be verified,
// and records an exclusion for every known package the project leaves out.
// When known is set, segments of any package it does not name are dropped from every scope.
func buildIndex(home, projectRoot string, global *indexView, local indexView, emb find.Embedder, known map[string]bool) (indexStats, error) {
	var stats indexStats
	scope, err := readFindScope(home)
	if err != nil {
		return stats, err
	}
	model := find.NoVectors
	if emb != nil {
		model = emb.Revision()
	}
	dir := indexDir(home)
	unlock, err := find.Lock(dir)
	if err != nil {
		return stats, err
	}
	defer unlock()
	m, err := find.ReadManifest(dir)
	if err != nil {
		m = find.NewManifest()
	}
	if known != nil {
		disabled := map[string]bool{}
		for scope, pkgs := range m.Hidden {
			for _, pkg := range pkgs {
				if known[pkg] {
					continue
				}
				off, err := projectDisables(scope, pkg)
				if err != nil {
					return stats, err
				}
				disabled[scope+"\x00"+pkg] = off
			}
		}
		m.PrunePackages(func(pkg string) bool { return known[pkg] }, func(scope, pkg string) bool { return disabled[scope+"\x00"+pkg] })
	}
	scopes := []string{find.HomeScope}
	if projectRoot != "" {
		scopes = append(scopes, find.ProjectScope(projectRoot))
	}
	next := map[string][]string{}
	placed := map[string]bool{}
	packages := map[string]bool{}
	stale := map[string]bool{}
	retain := func(s, id string) bool {
		kept := false
		for _, key := range m.Scopes[s] {
			if info := m.Segments[key]; info.Pkg == id {
				info.Stale = true
				m.Segments[key] = info
				next[s] = append(next[s], key)
				kept = true
			}
		}
		return kept
	}
	place := func(id string, pin lockEntryM1, e manifestEntry) (string, error) {
		e.Skills = indexableSkillNames(home, e)
		skills := resolveIndexSkills(home, e)
		refs := make([]find.SkillRef, len(skills))
		for i, sk := range skills {
			refs[i] = sk.ref
		}
		key := find.Key(find.KeyInput{Pkg: id, Commit: pin.Commit, Tree: pin.Tree, SkillPath: e.SkillPath, Discover: e.discovery != nil, From: e.From, Skills: refs, Scope: scope, Model: model})
		if placed[key] {
			return key, nil
		}
		if info, ok := m.Segments[key]; ok && info.Pkg == id && find.HasSegment(dir, key) {
			info.Stale = false
			m.Segments[key] = info
			placed[key] = true
			stats.Reused++
			return key, nil
		}
		seg, err := buildSegment(id, e.Path, scope, skills, emb)
		if err != nil {
			return "", fmt.Errorf("%s: %w", id, err)
		}
		if len(seg.Chunks) == 0 {
			return "", nil
		}
		if err := find.WriteSegment(dir, key, seg); err != nil {
			return "", err
		}
		vectors := find.NoVectors
		if seg.Vectors != nil {
			vectors = model
		}
		m.Segments[key] = find.SegmentInfo{Pkg: id, Commit: pin.Commit, Skills: slices.Clone(e.Skills), Vectors: vectors, Chunks: len(seg.Chunks)}
		placed[key] = true
		stats.Rebuilt++
		return key, nil
	}
	homeKeys := func(v indexView, root, s string) (map[string][]string, map[string]bool, error) {
		keys := map[string][]string{}
		staleIDs := map[string]bool{}
		for _, key := range m.Scopes[s] {
			pkg := m.Segments[key].Pkg
			if _, listed := v.d.Components[pkg]; !listed && v.has(pkg) {
				next[s] = append(next[s], key)
			}
		}
		for _, id := range sortedIDs(v.d.Components) {
			c := v.d.Components[id]
			if c.Disabled {
				continue
			}
			pin, pinned := v.pins[id]
			if c.Store == "" || !pinned {
				staleIDs[id] = true
				if retain(s, id) && !stale[id] {
					stale[id] = true
					stats.Stale++
				}
				continue
			}
			packages[id] = true
			keys[id] = []string{}
			for _, e := range selectedEntries(c, c.Store, root) {
				if root == "" && e.Project != "" {
					continue
				}
				if _, err := os.Stat(c.Store); errors.Is(err, fs.ErrNotExist) {
					continue
				}
				key, err := place(id, pin, e)
				if err != nil {
					return nil, nil, err
				}
				if key == "" {
					continue
				}
				if e.Project != "" {
					next[s] = append(next[s], key)
				} else {
					keys[id] = append(keys[id], key)
				}
			}
			slices.Sort(keys[id])
		}
		return keys, staleIDs, nil
	}
	globalKeys, globalStale := map[string][]string{}, map[string]bool{}
	if global != nil {
		globalKeys, globalStale, err = homeKeys(*global, "", find.HomeScope)
		if err != nil {
			return stats, err
		}
		for _, keys := range globalKeys {
			next[find.HomeScope] = append(next[find.HomeScope], keys...)
		}
	} else {
		next[find.HomeScope] = slices.Clone(m.Scopes[find.HomeScope])
		for _, key := range m.Scopes[find.HomeScope] {
			globalKeys[m.Segments[key].Pkg] = nil
		}
	}
	if projectRoot != "" {
		ps := find.ProjectScope(projectRoot)
		wasHidden := map[string]bool{}
		for _, id := range m.Hidden[ps] {
			wasHidden[id] = true
		}
		localKeys, localStale, err := homeKeys(local, projectRoot, ps)
		if err != nil {
			return stats, err
		}
		ids := maps.Clone(wasHidden)
		for id := range globalKeys {
			ids[id] = true
		}
		for id := range localKeys {
			ids[id] = true
		}
		if global != nil {
			for id := range global.d.Components {
				ids[id] = true
			}
		}
		for id := range known {
			ids[id] = true
		}
		var hidden, staleIn []string
		for _, id := range m.StaleIn[ps] {
			if _, placed := local.d.Components[id]; !placed && local.has(id) && !wasHidden[id] {
				staleIn = append(staleIn, id)
			}
		}
		for _, id := range slices.Sorted(maps.Keys(ids)) {
			_, placed := local.d.Components[id]
			hide := wasHidden[id]
			switch {
			case !local.has(id):
				hide = true
			case !placed:
			case localStale[id] || global != nil && globalStale[id]:
			case global == nil:
				hide = true
			default:
				hide = !slices.Equal(globalKeys[id], localKeys[id])
			}
			if !hide {
				if localStale[id] && slices.ContainsFunc(next[find.HomeScope], func(k string) bool { return m.Segments[k].Pkg == id }) {
					staleIn = append(staleIn, id)
					if !stale[id] {
						stale[id] = true
						stats.Stale++
					}
				}
				continue
			}
			hidden = append(hidden, id)
			if placed {
				next[ps] = append(next[ps], localKeys[id]...)
			}
		}
		m.SetHidden(ps, hidden)
		m.SetStaleIn(ps, staleIn)
	}
	stats.Packages = len(packages)
	for _, s := range scopes {
		m.SetScope(s, next[s])
	}
	m.BuiltAt = time.Now().UTC()
	if err := find.WriteManifest(dir, m); err != nil {
		return stats, err
	}
	markMutated()
	counted := map[string]bool{}
	for _, s := range scopes {
		for _, key := range m.Scopes[s] {
			if !counted[key] {
				counted[key] = true
				stats.Chunks += m.Segments[key].Chunks
			}
		}
	}
	if _, err := find.GC(dir, m); err != nil {
		return stats, err
	}
	return stats, nil
}

func projectDisables(scope, id string) (bool, error) {
	root, ok := strings.CutPrefix(scope, find.ProjectScope(""))
	if !ok || root == "" {
		return false, nil
	}
	path := projectConfigFile(root)
	b, err := readRegular(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err == nil {
		var doc map[string]any
		if doc, err = parseTOML(string(b)); err == nil {
			tables, _ := doc["components"].(map[string]any)
			table, _ := tables[id].(map[string]any)
			enabled, set := table["enabled"].(bool)
			return set && !enabled, nil
		}
	}
	return false, fmt.Errorf("read %s to keep its search exclusions: %w", path, err)
}

// dropFromIndex removes a package's segments from every scope after it is removed.
func dropFromIndex(home, id string) error {
	dir := indexDir(home)
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := find.Lock(dir)
	if err != nil {
		return err
	}
	defer unlock()
	m, err := find.ReadManifest(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !m.DropPackage(id) {
		return nil
	}
	if err := find.WriteManifest(dir, m); err != nil {
		return err
	}
	_, err = find.GC(dir, m)
	return err
}

func indexableSkillNames(home string, e manifestEntry) []string {
	state, err := readState(home)
	recorded := map[string]bool{}
	if err == nil {
		entry := state.Components[e.ID]
		root := entryHome(home, e)
		for _, name := range entry.Skills {
			recorded[name] = true
		}
		for _, name := range entry.ProjectSkills[root] {
			recorded[name] = true
		}
		for name := range entry.Dests[root] {
			recorded[name] = true
		}
	}
	var names []string
	target := entryHome(home, e)
	for _, name := range e.Skills {
		if !recorded[name] {
			names = append(names, name)
			continue
		}
		if skillInstalledInScope(target, e, name) {
			names = append(names, name)
		}
	}
	return names
}

// skillInstalledInScope reports whether any managed harness destination in the
// skill's current scope holds a usable SKILL.md. A recorded skill stays indexed
// while one copy remains and drops only when every copy is absent.
func skillInstalledInScope(home string, e manifestEntry, name string) bool {
	dests := entryDests(home, e, name)
	if len(dests) == 0 {
		return false
	}
	for _, d := range dests {
		if info, err := os.Stat(filepath.Join(d.Dir, "SKILL.md")); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return true
		}
	}
	return false
}

// indexAfterSync refreshes the search index for the packages this sync selected. It never
// downloads the model and never fails the sync: an error is a warning line plus a reindex next step.
func indexAfterSync(home, projectRoot, profile string, d distro, pins map[string]lockEntryM1) bool {
	err := func() error {
		repoRoot, err := sourceRoot()
		if err != nil {
			return err
		}
		registered, _, err := registeredPins(repoRoot, home)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for id := range registered.Components {
			known[id] = true
		}
		stores := newStoreCache()
		full, _, err := effectivePinsWith(repoRoot, home, projectRoot, profile, stores)
		if err != nil {
			return err
		}
		local := indexView{d: d, pins: pins, ids: map[string]bool{}}
		for id := range full.Components {
			local.ids[id] = true
		}
		emb, _ := newEmbedder(modelsDir(home))
		_, err = buildIndex(home, projectRoot, globalView(repoRoot, home, stores), local, emb, known)
		return err
	}()
	if err == nil {
		return true
	}
	msg := "search index: " + err.Error()
	noteNext([]string{"gap reindex    " + msg})
	if !activeProgress.println(msg) {
		fmt.Fprintln(os.Stderr, msg)
	}
	return false
}

// globalView resolves the packages with no project overrides. It returns nil when that view
// cannot be resolved, for example a project ref pin the user lock now holds.
func globalView(repoRoot, home string, stores *storeCache) *indexView {
	d, lk, err := effectivePinsWith(repoRoot, home, "", "", stores)
	if err != nil {
		return nil
	}
	return &indexView{d: d, pins: lk.Components}
}

func runReindex(ctx context.Context, noModel bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	repoRoot, err := sourceRoot()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	stop := beginWorking("Reading packages")
	stores := newStoreCache()
	d, lk, err := effectivePinsWith(repoRoot, home, projectRoot, "", stores)
	var global *indexView
	known := map[string]bool{}
	if err == nil {
		global = globalView(repoRoot, home, stores)
		var registered distro
		registered, _, err = registeredPins(repoRoot, home)
		for id := range registered.Components {
			known[id] = true
		}
	}
	stop.end()
	if err != nil {
		return err
	}
	if d.Profile == "crew" {
		return &axiError{Code: codeCrew, Message: "This is a crew project; gap does not index its skills.", Hint: "run gap reindex outside the crew project"}
	}
	models := modelsDir(home)
	if !noModel && !find.Verified(models) {
		if _, err := spin("Downloading the embedding model", func() (struct{}, error) {
			return struct{}{}, find.Fetch(ctx, nil, find.ModelBaseURL, models)
		}); err != nil {
			return err
		}
		markMutated()
	}
	emb, reason := newEmbedder(models)
	stats, err := spin("Building the search index", func() (indexStats, error) {
		return buildIndex(home, projectRoot, global, indexView{d: d, pins: lk.Components}, emb, known)
	})
	if err != nil {
		return err
	}
	res := reindexResult{indexStats: stats, Vector: find.VectorOn}
	if emb == nil {
		res.Vector, res.Reason = find.VectorOff, reason
	}
	setResult(res)
	if !agentMode() {
		printReindex(newReport(os.Stdout), res)
	}
	if emb == nil && !noModel {
		return fmt.Errorf("embedding model: %s", reason)
	}
	return nil
}

func printReindex(out *report, res reindexResult) {
	out.printf("Search index: %d packages, %d chunks (%d rebuilt, %d reused)\n", res.Packages, res.Chunks, res.Rebuilt, res.Reused)
	if res.Stale > 0 {
		out.printf("%d packages kept from an earlier build because their store is not ready; run gap sync\n", res.Stale)
	}
	if res.Vector == find.VectorOff {
		out.println(out.tone("vector: off - "+res.Reason, colorDim))
	} else {
		out.println("vector: on")
	}
}

func runFind(query string, k int) error {
	if k < 1 {
		return &axiError{Code: codeValidation, Message: "--k must be at least 1", Hint: "gap find <query> --k 10", RetryCmd: retryCmd("find", query)}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	projectRoot, err := invokingProjectRoot()
	if err != nil {
		return err
	}
	idx, notes := find.Load(indexDir(home), []string{find.HomeScope, find.ProjectScope(projectRoot)})
	if idx == nil || len(idx.Chunks) == 0 {
		msg := "No search index yet. Run gap reindex to build it. gap find searches installed skills only; gap search finds one to install."
		if len(notes) > 0 {
			msg = "The search index cannot be read (" + strings.Join(notes, "; ") + "). Run gap reindex to rebuild it."
		}
		return &axiError{Code: codeNotFound, Message: msg, Hint: "gap reindex builds the index; gap sync keeps it current", RetryCmd: retryCmd("reindex")}
	}
	for _, note := range notes {
		if agentMode() {
			raise(&axiError{Code: codeIO, Message: note, Hint: "gap reindex rebuilds the search index", RetryCmd: retryCmd("reindex")})
		} else {
			fmt.Fprintln(os.Stderr, "search index: "+note)
		}
	}
	emb, reason := newEmbedder(modelsDir(home))
	resp := find.Search(idx, emb, query, k)
	if emb == nil && reason != "" {
		resp.Reason = reason
	}
	if len(resp.Results) == 0 {
		return &axiError{Code: codeNotFound, Message: fmt.Sprintf("No skill matches %q.", query), Hint: "try other words"}
	}
	res := findResult{Query: query, Vector: resp.Vector, Reason: resp.Reason, Results: make([]findHit, 0, len(resp.Results))}
	for i, r := range resp.Results {
		res.Results = append(res.Results, findHit{Rank: i + 1, Package: r.Pkg, Skill: r.Skill, Path: r.Path, Heading: r.Heading, RRF: r.RRF, BM25: r.BM25Rank, Vector: r.VectorRank, Stale: r.Stale})
	}
	setResult(res)
	if !agentMode() {
		printFind(newReport(os.Stdout), res)
	}
	return nil
}

func rankText(r *int) string {
	if r == nil {
		return "-"
	}
	return strconv.Itoa(*r)
}

func findCell(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '\t':
			return ' '
		case '\x1b':
			return -1
		}
		return r
	}, sanitizeMetadata(s))
}

func printFind(out *report, res findResult) {
	out.title("gap find", strconv.Quote(res.Query))
	if res.Vector == find.VectorOff {
		out.println(out.tone("vector: off - "+res.Reason, colorDim))
	}
	rows := make([][]string, 0, len(res.Results))
	for _, h := range res.Results {
		skill := h.Skill
		if h.Stale {
			skill += " (stale)"
		}
		rows = append(rows, []string{strconv.Itoa(h.Rank), findCell(h.Package), findCell(skill), findCell(h.Path), findCell(h.Heading), fmt.Sprintf("%.4f", h.RRF), rankText(h.BM25), rankText(h.Vector)})
	}
	if !out.tty {
		for _, row := range rows {
			out.printf("%s\n", strings.Join(row, "\t"))
		}
		return
	}
	out.framed([]string{"#", "package", "skill", "path", "heading", "rrf", "bm25", "vector"}, rows)
	noun := "skills"
	if len(rows) == 1 {
		noun = "skill"
	}
	out.footer(fmt.Sprintf("%d %s, vector %s", len(rows), noun, res.Vector))
}
