package find

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	HomeScope   = "home"
	NoVectors   = "none"
	KeptVectors = "kept-vectors"
	layoutDir   = "v1"
)

const chunkVersion = 3

var keyFormat = IndexFormat + chunkVersion

var keyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ProjectScope(root string) string {
	return "project:" + root
}

type SkillRef struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type KeyInput struct {
	Pkg       string
	Commit    string
	Tree      string
	SkillPath string
	Discover  bool
	From      map[string]string
	Skills    []SkillRef
	Scope     string
	Model     string
}

func Key(in KeyInput) string {
	skills := slices.Clone(in.Skills)
	slices.SortFunc(skills, func(a, b SkillRef) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.Path, b.Path)
	})
	from := in.From
	if from == nil {
		from = map[string]string{}
	}
	if skills == nil {
		skills = []SkillRef{}
	}
	model := in.Model
	if model == "" {
		model = NoVectors
	}
	data, err := json.Marshal(struct {
		Format    int               `json:"format"`
		Pkg       string            `json:"pkg"`
		Commit    string            `json:"commit"`
		Tree      string            `json:"tree"`
		SkillPath string            `json:"skill_path"`
		Discover  bool              `json:"discover"`
		From      map[string]string `json:"from"`
		Skills    []SkillRef        `json:"skills"`
		Scope     string            `json:"scope"`
		Model     string            `json:"model"`
	}{keyFormat, in.Pkg, in.Commit, in.Tree, in.SkillPath, in.Discover, from, skills, in.Scope, model})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type SegmentInfo struct {
	Pkg     string   `json:"pkg"`
	Commit  string   `json:"commit"`
	Skills  []string `json:"skills"`
	Vectors string   `json:"vectors"`
	Chunks  int      `json:"chunks"`
	Stale   bool     `json:"stale,omitempty"`
}

type Manifest struct {
	Format   int                    `json:"format"`
	BuiltAt  time.Time              `json:"built_at"`
	Scopes   map[string][]string    `json:"scopes"`
	Segments map[string]SegmentInfo `json:"segments"`
	Hidden   map[string][]string    `json:"hidden,omitempty"`
	StaleIn  map[string][]string    `json:"stale_in,omitempty"`
}

func NewManifest() *Manifest {
	return &Manifest{Format: IndexFormat, Scopes: map[string][]string{}, Segments: map[string]SegmentInfo{}}
}

func (m *Manifest) SetScope(scope string, keys []string) {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if len(keys) == 0 {
		delete(m.Scopes, scope)
	} else {
		m.Scopes[scope] = keys
	}
}

// SetHidden names the packages whose home segments the scope's view replaces or leaves out.
func (m *Manifest) SetHidden(scope string, pkgs []string) {
	pkgs = slices.Clone(pkgs)
	slices.Sort(pkgs)
	pkgs = slices.Compact(pkgs)
	if len(pkgs) == 0 {
		delete(m.Hidden, scope)
		return
	}
	if m.Hidden == nil {
		m.Hidden = map[string][]string{}
	}
	m.Hidden[scope] = pkgs
}

func (m *Manifest) SetStaleIn(scope string, pkgs []string) {
	pkgs = slices.Clone(pkgs)
	slices.Sort(pkgs)
	pkgs = slices.Compact(pkgs)
	if len(pkgs) == 0 {
		delete(m.StaleIn, scope)
		return
	}
	if m.StaleIn == nil {
		m.StaleIn = map[string][]string{}
	}
	m.StaleIn[scope] = pkgs
}

func (m *Manifest) PrunePackages(known func(pkg string) bool, disabled func(scope, pkg string) bool) {
	for scope, keys := range m.Scopes {
		m.SetScope(scope, slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !known(m.Segments[k].Pkg) }))
	}
	for scope, pkgs := range m.Hidden {
		m.SetHidden(scope, slices.DeleteFunc(slices.Clone(pkgs), func(p string) bool { return !known(p) && !disabled(scope, p) }))
	}
	for scope, pkgs := range m.StaleIn {
		m.SetStaleIn(scope, slices.DeleteFunc(slices.Clone(pkgs), func(p string) bool { return !known(p) }))
	}
	m.prune()
}

// DropPackage removes every segment of pkg from every scope.
func (m *Manifest) DropPackage(pkg string) bool {
	dropped := false
	for scope, keys := range m.Scopes {
		kept := slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return m.Segments[k].Pkg == pkg })
		if len(kept) != len(keys) {
			dropped = true
			m.SetScope(scope, kept)
		}
	}
	for scope, pkgs := range m.Hidden {
		if slices.Contains(pkgs, pkg) {
			dropped = true
			m.SetHidden(scope, slices.DeleteFunc(slices.Clone(pkgs), func(p string) bool { return p == pkg }))
		}
	}
	for scope, pkgs := range m.StaleIn {
		if slices.Contains(pkgs, pkg) {
			dropped = true
			m.SetStaleIn(scope, slices.DeleteFunc(slices.Clone(pkgs), func(p string) bool { return p == pkg }))
		}
	}
	m.prune()
	return dropped
}

func (m *Manifest) referenced() map[string]bool {
	refs := map[string]bool{}
	for _, keys := range m.Scopes {
		for _, k := range keys {
			refs[k] = true
		}
	}
	return refs
}

func (m *Manifest) prune() {
	refs := m.referenced()
	for k := range m.Segments {
		if !refs[k] {
			delete(m.Segments, k)
		}
	}
}

type Segment struct {
	Chunks  []Chunk
	Vectors [][]float32
}

func layout(dir string) string {
	return filepath.Join(dir, layoutDir)
}

func manifestPath(dir string) string {
	return filepath.Join(layout(dir), "manifest.json")
}

func segmentsDir(dir string) string {
	return filepath.Join(layout(dir), "segments")
}

func segmentPath(dir, key string) string {
	return filepath.Join(segmentsDir(dir), key+".gob")
}

func ReadManifest(dir string) (*Manifest, error) {
	path := manifestPath(dir)
	data, err := openRegular(path)
	if err != nil {
		return nil, err
	}
	m := NewManifest()
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("read %s: %w", manifestPath(dir), err)
	}
	if m.Format != IndexFormat {
		return nil, fmt.Errorf("read %s: format %d, want %d", manifestPath(dir), m.Format, IndexFormat)
	}
	if m.Scopes == nil {
		m.Scopes = map[string][]string{}
	}
	if m.Segments == nil {
		m.Segments = map[string]SegmentInfo{}
	}
	for scope, keys := range m.Scopes {
		for _, k := range keys {
			if !keyPattern.MatchString(k) {
				return nil, fmt.Errorf("read %s: scope %q has invalid key %q", manifestPath(dir), scope, k)
			}
		}
	}
	return m, nil
}

func WriteManifest(dir string, m *Manifest) error {
	m.Format = IndexFormat
	m.prune()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(manifestPath(dir), 0o600, func(w io.Writer) error {
		_, err := w.Write(append(data, '\n'))
		return err
	})
}

func HasSegment(dir, key string) bool {
	if !keyPattern.MatchString(key) {
		return false
	}
	_, err := readSegment(dir, key)
	return err == nil
}

func ValidSegment(dir, key string) bool {
	seg, err := readSegment(dir, key)
	if err != nil {
		return false
	}
	return len(seg.Vectors) == 0 || len(seg.Vectors) == len(seg.Chunks)
}

func WriteSegment(dir, key string, seg Segment) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("invalid segment key %q", key)
	}
	if seg.Vectors != nil && len(seg.Vectors) != len(seg.Chunks) {
		return fmt.Errorf("segment %s: %d vectors for %d chunks", key, len(seg.Vectors), len(seg.Chunks))
	}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(seg); err != nil {
		return err
	}
	return writeAtomic(segmentPath(dir, key), 0o600, func(w io.Writer) error {
		_, err := w.Write(buf.Bytes())
		return err
	})
}

func ReadSegment(dir, key string) (Segment, error) {
	return readSegment(dir, key)
}

func readSegment(dir, key string) (Segment, error) {
	var seg Segment
	path := segmentPath(dir, key)
	data, err := openRegular(path)
	if err != nil {
		return seg, err
	}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(&seg); err != nil {
		return seg, err
	}
	if seg.Vectors != nil && len(seg.Vectors) != len(seg.Chunks) {
		return seg, fmt.Errorf("%d vectors for %d chunks", len(seg.Vectors), len(seg.Chunks))
	}
	return seg, nil
}

type Loaded struct {
	Chunks    []Chunk
	Vectors   [][]float32
	Revisions []string
	pkgs      []string
}

var loadProbe func(dir string)

func Load(dir string, scopes []string) (*Loaded, []string) {
	return LoadHiding(dir, scopes, nil)
}

func LoadHiding(dir string, scopes []string, disabled map[string]bool) (*Loaded, []string) {
	if _, err := os.Lstat(dir); openMissing(err) {
		return nil, nil
	}
	unlock, err := RLock(dir)
	if openMissing(err) {
		if _, statErr := os.Lstat(manifestPath(dir)); openMissing(statErr) {
			return nil, nil
		}
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	defer unlock()
	m, err := ReadManifest(dir)
	if openMissing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	var notes []string
	idx := &Loaded{}
	seen := map[string]bool{}
	hidden := map[string]bool{}
	staleIn := map[string]bool{}
	for _, scope := range scopes {
		if scope == KeptVectors {
			continue
		}
		if scope != HomeScope {
			for _, pkg := range m.Hidden[scope] {
				hidden[pkg] = true
			}
			for _, pkg := range m.StaleIn[scope] {
				staleIn[pkg] = true
			}
		}
	}
	for _, scope := range scopes {
		if scope == KeptVectors {
			continue
		}
		for _, key := range m.Scopes[scope] {
			info := m.Segments[key]
			if seen[key] || disabled[info.Pkg] || (scope == HomeScope && hidden[info.Pkg]) {
				continue
			}
			seen[key] = true
			if loadProbe != nil {
				loadProbe(dir)
			}
			seg, err := readSegment(dir, key)
			if err != nil {
				notes = append(notes, fmt.Sprintf("skipped segment %s (%s): %v", key, info.Pkg, err))
				continue
			}
			rev := info.Vectors
			if rev == "" || seg.Vectors == nil {
				rev = NoVectors
			}
			for i, c := range seg.Chunks {
				c.Stale = info.Stale || staleIn[info.Pkg]
				idx.Chunks = append(idx.Chunks, c)
				var v []float32
				if seg.Vectors != nil {
					v = seg.Vectors[i]
				}
				idx.Vectors = append(idx.Vectors, v)
			}
			idx.Revisions = append(idx.Revisions, rev)
			idx.pkgs = append(idx.pkgs, info.Pkg)
		}
	}
	return idx, notes
}

func GC(dir string, m *Manifest) (int, error) {
	refs := m.referenced()
	entries, err := os.ReadDir(segmentsDir(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	var errs []error
	for _, e := range entries {
		name := e.Name()
		key, isSeg := strings.CutSuffix(name, ".gob")
		leftover := strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-")
		if (isSeg && keyPattern.MatchString(key) && !refs[key]) || leftover {
			if err := os.Remove(filepath.Join(segmentsDir(dir), name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
				continue
			}
			removed++
		}
	}
	return removed, errors.Join(errs...)
}

func writeAtomic(path string, mode os.FileMode, write func(io.Writer) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(tmp)
		}
	}()
	if err := write(f); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Chmod(mode); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}
