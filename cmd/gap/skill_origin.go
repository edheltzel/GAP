package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type skillBatch struct {
	directoryOptions
	home, project, repo, base, scratch string
	config                             distro
	state                              stateFile
	fetched                            map[[2]string]*directorySource
	records                            map[string][]byte
	afterWrite                         func(int)
}

type directorySource struct {
	dir, ref, commit, tree string
	err                    error
}

type skillOrigin struct {
	directorySkill
	dest, manager, remote, ref, current, sub, oldDir, newDir string
	pkg                                                      component
	target                                                   *directorySource
	lockPath, key                                            string
	record                                                   directoryRecord
	eve, projectCopy                                         bool
	upstream, oldRoot                                        string
	treeTails                                                []string
	aliasPaths, aliasAgents                                  []string
}

type directoryRecord struct {
	lockEntry
	Ref, Commit, ComputedHash, InstallMode string
	SourceName                             string `json:"skillName"`
}

func (b *skillBatch) load() error {
	b.base = canonicalRoot(b.base)
	b.records = map[string][]byte{}
	b.fetched = map[[2]string]*directorySource{}
	var err error
	b.state, err = readState(b.home)
	if err != nil {
		return err
	}
	b.config, err = readDistro(b.repo)
	if err != nil {
		return err
	}
	b.config, err = mergeOverrides(b.config, b.home, b.repo, b.project, "", nil)
	if err != nil {
		return err
	}
	if b.config.Profile == "crew" {
		return errCrew
	}
	return nil
}

func (b *skillBatch) version(path string) ([]byte, error) {
	if b.strict {
		return nil, errors.New("strict mode cannot read a version lock")
	}
	if data, ok := b.records[path]; ok {
		return data, nil
	}
	data, err := readRegular(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty lock: %s", path)
	}
	b.records[path] = data
	return data, nil
}

func recordField(raw []byte, key string) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errors.New("expected a skills.sh object")
	}
	seen := map[string]bool{}
	var out []byte
	for d.More() {
		k, _, err := jsonMember(d, raw)
		if err != nil {
			return nil, err
		}
		if seen[k] {
			return nil, fmt.Errorf("duplicate field %q", k)
		}
		seen[k] = true
		start, end, err := jsonValueSpan(d, raw)
		if err != nil {
			return nil, err
		}
		if k == key {
			out = raw[start:end]
		}
	}
	return out, nil
}

func containsRecord(raw []byte, keys ...string) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for d.More() {
		key, _, err := jsonMember(d, raw)
		if err != nil {
			return false
		}
		start, end, err := jsonValueSpan(d, raw)
		if err != nil {
			return false
		}
		if key == keys[0] && (len(keys) == 1 || containsRecord(raw[start:end], keys[1:]...)) {
			return true
		}
	}
	return false
}

func readDirectoryRecord(raw []byte, name string, project bool) (directoryRecord, bool, error) {
	var rec directoryRecord
	if raw == nil {
		return rec, false, nil
	}
	if !json.Valid(raw) {
		return rec, false, errors.New("malformed skills.sh lock")
	}
	skills, err := recordField(raw, "skills")
	if err != nil {
		return rec, containsRecord(raw, "skills", name), err
	}
	entry, err := recordField(skills, name)
	if err != nil || entry == nil {
		return rec, err != nil && containsRecord(skills, name), err
	}
	if _, err = recordField(entry, "source"); err != nil {
		return rec, true, err
	}
	version, _ := recordField(raw, "version")
	if project && string(version) != "2" || !project && string(version) != "3" {
		return rec, true, errors.New("unsupported skills.sh lock version")
	}
	if err = json.Unmarshal(entry, &rec); err != nil {
		return rec, true, err
	}
	return rec, true, nil
}

func skillGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "fetch.recurseSubmodules=false", "-c", "protocol.ext.allow=never", "-c", "gc.auto=0"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(gitEnv(), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s failed", args[0])
	}
	return strings.TrimSpace(string(out)), nil
}

func (b *skillBatch) fetch(remote, ref string) *directorySource {
	key := [2]string{remote, ref}
	if s := b.fetched[key]; s != nil {
		return s
	}
	s := &directorySource{}
	b.fetched[key] = s
	s.err = s.resolve(b.scratch, remote, ref)
	return s
}

func (s *directorySource) resolve(tmp, remote, ref string) error {
	url, err := cloneURL(remote)
	if err != nil || strings.ContainsAny(url, "\r\n\x00") {
		return errors.New("unverified repository URL")
	}
	if strings.HasPrefix(ref, "refs/tags/") || commitSHAPattern.MatchString(ref) {
		return errors.New("fixed tag or commit")
	}
	branch := strings.TrimPrefix(ref, "refs/heads/")
	if ref == "" {
		head, err := skillGit(tmp, "ls-remote", "--symref", "--", url, "HEAD")
		if err != nil {
			return err
		}
		line, _, _ := strings.Cut(head, "\t")
		branch = strings.TrimPrefix(line, "ref: refs/heads/")
		if line == branch {
			return errors.New("missing tracked branch")
		}
	}
	if _, err := skillGit(tmp, "check-ref-format", "--branch", branch); err != nil {
		return errors.New("invalid branch")
	}
	refs, err := skillGit(tmp, "ls-remote", "--refs", "--", url, "refs/heads/"+branch, "refs/tags/"+branch)
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(refs, "\n") {
		sha, name, _ := strings.Cut(line, "\t")
		if name == "refs/tags/"+branch && ref == branch {
			return errors.New("fixed tag or ambiguous branch and tag")
		}
		if name == "refs/heads/"+branch {
			s.commit = sha
		}
	}
	if !isHexLen(s.commit, 40) {
		return errors.New("tracked branch unavailable")
	}
	s.ref = branch
	s.dir, err = os.MkdirTemp(tmp, "source-")
	if err != nil {
		return err
	}
	if _, err = skillGit(tmp, "clone", "--quiet", "--no-local", "--no-tags", "--single-branch", "--branch", branch, "--", url, s.dir); err != nil {
		return err
	}
	got, err := skillGit(s.dir, "rev-parse", "HEAD")
	if err != nil || got != s.commit {
		return errors.New("branch changed during fetch")
	}
	s.tree, err = skillGit(s.dir, "rev-parse", "HEAD^{tree}")
	return err
}

func (b *skillBatch) origin(row directorySkill) *skillOrigin {
	o := &skillOrigin{directorySkill: row, dest: filepath.Join(b.base, row.path)}
	if o.reason == "" {
		if err := b.identify(o); err != nil {
			o.reason = err.Error()
		}
	}
	return o
}

func (b *skillBatch) identify(o *skillOrigin) error {
	name := filepath.Base(o.dest)
	for id, state := range b.state.Components {
		roots := []string{b.home, b.project}
		for root := range state.Dests {
			roots = appendMissing(roots, root)
		}
		for _, root := range roots {
			if len(state.Dests[root][name]) == 0 && !slices.Contains(state.ProjectSkills[root], name) && !(root == b.home && slices.Contains(state.Skills, name)) {
				continue
			}
			if !slices.ContainsFunc(ownedDests(b.state, id, root, name), func(dir string) bool { return realOr(dir) == o.dest }) {
				continue
			}
			if o.pkg.ID != "" && o.pkg.ID != id {
				return errors.New("conflicting GAP owners")
			}
			c, ok := b.config.Components[id]
			if !ok || c.Disabled {
				return errors.New("missing or disabled GAP package")
			}
			o.pkg = c
			o.projectCopy = !sameInstallRoot(root, b.home)
			o.current = state.Commit
			if !o.projectCopy {
				o.current = cmp.Or(state.SkillCopies[name], o.current)
			}
			o.manager = "gap"
			o.remote = c.Repo
			o.ref = c.Ref
			o.key = id
		}
	}
	gitDir, gitErr := os.Lstat(filepath.Join(o.dest, ".git"))
	standalone := gitErr == nil && gitDir.IsDir() && o.manager == ""
	if !b.strict {
		project := filepath.Dir(o.dest) == canonicalRoot(filepath.Join(b.project, ".agents", "skills"))
		global := filepath.Dir(o.dest) == canonicalRoot(filepath.Join(b.home, ".agents", "skills"))
		if project || global {
			path := skillLockPath(b.home)
			if project && !global {
				path = filepath.Join(b.project, "skills-lock.json")
			}
			raw, err := b.version(path)
			var rec directoryRecord
			var found bool
			if err == nil {
				rec, found, err = readDirectoryRecord(raw, name, project && !global)
			}
			if err != nil && (found || !standalone) {
				return err
			}
			if found {
				if o.manager != "" {
					return errors.New("conflicting manager records")
				}
				o.record = rec
				o.projectCopy = project && !global
				o.manager = "skills.sh"
				o.lockPath = path
				o.key = name
				if err := b.externalIsolation(o); err != nil {
					return err
				}
				o.ref = rec.Ref
				o.current = rec.Commit
				o.remote = cmp.Or(rec.SourceURL, rec.Source)
				if rec.SourceType == "github" {
					if err := o.githubRecord(); err != nil {
						return err
					}
					if len(o.treeTails) > 0 {
						url, err := cloneURL(o.remote)
						if err != nil {
							return err
						}
						if err := o.resolveTreeURL(b.scratch, url); err != nil {
							return err
						}
					}
				}
				if rec.SkillPath != "" {
					if !filepath.IsLocal(rec.SkillPath) || filepath.Base(rec.SkillPath) != "SKILL.md" {
						return errors.New("invalid skill path")
					}
					if o.sub != "" && !withinRoot(o.sub, filepath.Dir(rec.SkillPath)) {
						return errors.New("conflicting source skill paths")
					}
					o.sub = filepath.Dir(rec.SkillPath)
				}
			}
		}
	}
	if o.manager == "gap" {
		c := o.pkg
		if c.Pin && !b.override {
			return errors.New("update held by configuration")
		}
		if !b.strict {
			dir := userConfigDir(b.home)
			if !c.User {
				dir = b.repo
			}
			o.lockPath = filepath.Join(dir, "gap.lock")
			raw, err := b.version(o.lockPath)
			if err != nil {
				return err
			}
			if raw != nil {
				lk, err := parseLockBytes(raw)
				if err != nil {
					return err
				}
				if p, ok := lk.Components[c.ID]; ok {
					if c.RefOverride && p.Ref != c.Ref {
						return errors.New("conflicting configured and locked branch")
					}
					o.ref = p.Ref
					o.current = cmp.Or(o.current, p.Commit)
				}
			}
		}
		if o.ref == "" {
			return errors.New("missing configured branch")
		}
	}
	if gitErr == nil {
		if o.manager != "" || !gitDir.IsDir() {
			return errors.New("conflicting or linked Git checkout")
		}
		o.manager = "git"
		o.key = o.dest
		head, err := skillGit(o.dest, "symbolic-ref", "HEAD")
		if err != nil {
			return errors.New("missing tracked branch")
		}
		mapping, err := skillGit(o.dest, "for-each-ref", "--format=%(refname)%09%(upstream:remotename)%09%(upstream:remoteref)%09%(upstream)", head)
		fields := strings.Split(mapping, "\t")
		if err != nil || len(fields) != 4 || fields[0] != head || fields[1] == "" || !strings.HasPrefix(fields[2], "refs/heads/") || !strings.HasPrefix(fields[3], "refs/remotes/") {
			return errors.New("missing or ambiguous tracked branch")
		}
		o.ref, o.upstream = fields[2], fields[3]
		if _, err := skillGit(o.dest, "symbolic-ref", "-q", o.upstream); err == nil {
			return errors.New("symbolic tracking destination")
		}
		merge, err := skillGit(o.dest, "config", "--get-all", "branch."+strings.TrimPrefix(head, "refs/heads/")+".merge")
		if err != nil || merge != o.ref {
			return errors.New("ambiguous tracked branch")
		}
		o.remote, err = skillGit(o.dest, "remote", "get-url", fields[1])
		if err != nil {
			return err
		}
		o.sub = "."
		o.current, err = skillGit(o.dest, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(gitErr) {
		return gitErr
	}
	if o.remote == "" {
		return errors.New("no verified repository or tracked branch")
	}
	o.target = b.fetch(o.remote, o.ref)
	if o.target.err != nil {
		return o.target.err
	}
	want := cmp.Or(o.pkg.SkillSet[name].From, o.record.SourceName, name)
	if o.manager == "git" {
		want = o.name
	}
	if o.sub == "" {
		root, err := os.OpenRoot(o.target.dir)
		if err != nil {
			return err
		}
		defer root.Close()
		rows, err := directoryInventory(root)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.name != want || r.reason != "" || !withinRoot(filepath.Join(o.target.dir, o.pkg.SkillPath), filepath.Join(o.target.dir, r.path)) {
				continue
			}
			if o.sub != "" {
				return errors.New("ambiguous upstream skill path")
			}
			o.sub = r.path
		}
	}
	if o.sub == "" {
		return errors.New("missing upstream skill path")
	}
	o.newDir = filepath.Join(o.target.dir, o.sub)
	if !insideCheckout(o.target.dir, o.newDir) {
		return errors.New("skill path outside checkout")
	}
	data, err := readRegular(filepath.Join(o.newDir, "SKILL.md"))
	if err != nil {
		return errors.New("missing upstream SKILL.md")
	}
	meta, ok := parseSkillMD(o.newDir, data, true, nil)
	if !ok || meta.Name != want {
		return errors.New("conflicting upstream skill name")
	}
	if o.current == "" && o.manager == "skills.sh" {
		o.current = b.matchHistory(o)
	}
	if o.current == "" && o.manager == "gap" {
		pkg, err := applyManifest(o.pkg, o.target.dir)
		if err != nil {
			return err
		}
		for _, entry := range selectedEntries(pkg, o.target.dir, b.project) {
			if !slices.Contains(entry.Skills, name) {
				continue
			}
			for _, d := range entryDests(b.home, entry, name) {
				if realOr(d.Dir) == o.dest {
					o.eve = d.Eve
				}
			}
		}
		want := b.state.Components[o.key].DestTrees[o.dest]
		if want != "" {
			parent := filepath.Dir(storePath(b.home, o.key, "commit"))
			entries, _ := os.ReadDir(parent)
			for _, item := range entries {
				if !item.IsDir() || !isHexLen(item.Name(), 40) {
					continue
				}
				if b.historyMatches(o, item.Name(), want, "", nil) {
					o.current = item.Name()
					break
				}
			}
		}
	}
	if !isHexLen(o.current, 40) {
		return errors.New("missing verified installed version")
	}
	if _, err := skillGit(o.target.dir, "merge-base", "--is-ancestor", o.current, o.target.commit); err != nil {
		return errors.New("installed history diverges from branch")
	}
	if o.current == o.target.commit {
		o.oldRoot = o.target.dir
		o.oldDir = o.newDir
	} else {
		old, err := os.MkdirTemp(b.scratch, "before-")
		if err != nil {
			return err
		}
		if _, err := skillGit(o.target.dir, "worktree", "add", "--quiet", "--detach", old, o.current); err != nil {
			return err
		}
		o.oldRoot = old
		o.oldDir = filepath.Join(old, o.sub)
		if !insideCheckout(old, o.oldDir) {
			return errors.New("invalid baseline path")
		}
	}
	if o.manager == "skills.sh" {
		hash, err := o.digest(o.current, o.oldDir)
		if err != nil || hash != cmp.Or(o.record.ComputedHash, o.record.SkillFolderHash) {
			return errors.New("installed source hash does not match record")
		}
	}
	return nil
}

func (o *skillOrigin) digest(commit, dir string) (string, error) {
	if isHexLen(o.record.SkillFolderHash, 40) {
		sub := filepath.ToSlash(o.sub)
		if sub == "." {
			sub = ""
		}
		return skillGit(o.target.dir, "rev-parse", commit+":"+sub)
	}
	if o.record.ComputedHash != "" && o.record.SourceName != "" {
		tmp, err := os.MkdirTemp("", "gap-alias-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		rendered := filepath.Join(tmp, "copy")
		if err := renderSkill(dir, rendered, renderOpts{Quiet: true, Rename: o.key}); err != nil {
			return "", err
		}
		return skillsComputedHash(rendered)
	}
	return skillsComputedHash(dir)
}

func (b *skillBatch) matchHistory(o *skillOrigin) string {
	want := cmp.Or(o.record.ComputedHash, o.record.SkillFolderHash)
	if !isHexLen(want, 40) && !isHexLen(want, 64) {
		return ""
	}
	live, err := (treeCheck{}).sum(o.dest)
	if err != nil {
		return ""
	}
	var verified string
	if b.historyMatches(o, o.target.commit, want, live, &verified) {
		return o.target.commit
	}
	paths := []string{"log", "--full-history", "--format=%H", "--", o.sub}
	for dir := filepath.Dir(o.sub); ; dir = filepath.Dir(dir) {
		paths = append(paths, filepath.Join(dir, ".gitattributes"))
		if dir == "." {
			break
		}
	}
	log, err := skillGit(o.target.dir, paths...)
	if err != nil {
		return verified
	}
	for commit := range strings.SplitSeq(log, "\n") {
		if commit != o.target.commit && isHexLen(commit, 40) && b.historyMatches(o, commit, want, live, &verified) {
			return commit
		}
	}
	return verified
}

func (b *skillBatch) historyMatches(o *skillOrigin, commit, want, live string, verified *string) bool {
	if o.manager == "skills.sh" && len(want) == 40 {
		if hash, err := o.digest(commit, ""); err != nil || hash != want {
			return false
		}
	}
	tmp, err := os.MkdirTemp(b.scratch, "history-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(tmp)
	dir := o.newDir
	if commit != o.target.commit {
		root := filepath.Join(tmp, "source")
		if _, err := skillGit(o.target.dir, "worktree", "add", "--quiet", "--detach", root, commit); err != nil {
			return false
		}
		defer skillGit(o.target.dir, "worktree", "remove", "--force", root)
		dir = filepath.Join(root, o.sub)
		if !insideCheckout(root, dir) {
			return false
		}
	}
	check := treeCheck{noLocks: b.strict}
	if b.strict {
		if _, err := check.sum(dir); err != nil {
			return false
		}
	}
	rendered := filepath.Join(tmp, "copy")
	opts := renderOpts{Quiet: true, Eve: o.eve}
	name := filepath.Base(o.dest)
	if o.record.SourceName != "" || o.pkg.SkillSet[name].From != "" {
		opts.Rename = name
	}
	if err := renderSkill(dir, rendered, opts); err != nil {
		return false
	}
	if o.manager == "gap" {
		hash, err := treeHash(rendered)
		return err == nil && hash == want
	}
	if len(want) == 64 {
		hash, err := o.digest(commit, dir)
		if err != nil || hash != want {
			return false
		}
	}
	if verified != nil && *verified == "" {
		*verified = commit
	}
	hash, err := check.sum(rendered)
	return err == nil && hash == live
}

func (b *skillBatch) externalIsolation(o *skillOrigin) error {
	if mode := o.record.InstallMode; mode != "" && mode != "copy" && mode != "symlink" {
		return errors.New("unrecognized skills.sh install mode")
	}
	root := b.home
	if o.projectCopy {
		root = b.project
	}
	env := currentAgentEnv()
	o.aliasPaths = nil
	o.aliasAgents = nil
	seen := map[string]bool{}
	for _, agent := range agentTable {
		base := agentBaseDir(agent.ID, !o.projectCopy, root, "", env)
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		dir := filepath.Join(base, o.key)
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || realOr(dir) != o.dest {
			return fmt.Errorf("shared skills.sh version may control another copy: %s", dir)
		}
		if len(b.adopt) > 0 && info.Mode()&os.ModeSymlink != 0 {
			if agent.ID == "eve" || !o.projectCopy && readsCanonicalGlobally(agent.ID) {
				return errors.New("unrepresentable skills.sh alias")
			}
			o.aliasPaths = append(o.aliasPaths, dir)
			o.aliasAgents = append(o.aliasAgents, agent.ID)
		}
	}
	return nil
}

func (o *skillOrigin) githubRecord() error {
	var owner string
	selector := o.ref
	constrain := func(ref string) error {
		if ref == "" {
			return nil
		}
		if strings.HasPrefix(ref, "refs/") && !strings.HasPrefix(ref, "refs/heads/") {
			return errors.New("fixed or unsupported source ref")
		}
		if selector != "" && strings.TrimPrefix(selector, "refs/heads/") != strings.TrimPrefix(ref, "refs/heads/") {
			return errors.New("conflicting explicit source refs")
		}
		if selector == "" || strings.HasPrefix(ref, "refs/heads/") {
			selector = ref
		}
		return nil
	}
	if err := constrain(o.record.Ref); err != nil {
		return err
	}
	o.treeTails = nil
	o.sub = ""
	for _, raw := range []string{o.record.Source, o.record.SourceURL} {
		if raw == "" {
			continue
		}
		raw = strings.TrimPrefix(raw, "github:")
		route, web := pathOnHost(raw, "github.com")
		if web {
			_, fragment, hasFragment := strings.Cut(raw, "#")
			raw = "https://github.com" + route
			if hasFragment {
				raw += "#" + fragment
			}
			if _, err := url.Parse(raw); err != nil {
				return errors.New("invalid GitHub URL")
			}
		}
		plain, fragment, _ := parseFragmentRef(raw)
		if err := constrain(fragment); err != nil {
			return err
		}
		treeURL := web && githubTreePattern.MatchString(route) || githubSSHTreePattern.MatchString(plain)
		var source skillSource
		var err error
		if parts := shorthandPattern.FindStringSubmatch(plain); !web && !strings.ContainsAny(plain, ":@") && parts != nil {
			source.URL = "https://github.com/" + parts[1] + "/" + parts[2]
			source.Subpath = parts[3]
		} else {
			source, err = parseSkillSource(raw, "")
			if web && treeURL {
				parts := githubTreePattern.FindStringSubmatch(route)
				source.URL = "https://github.com/" + parts[1] + "/" + parts[2]
			}
		}
		if err != nil {
			return errors.New("invalid GitHub source")
		}
		id, _, ok := githubIdentity(source.URL)
		if !ok || owner != "" && !strings.EqualFold(owner, id) {
			return errors.New("conflicting repository records")
		}
		owner = id
		if treeURL && source.Ref != "" {
			tail := source.Ref
			if source.Subpath != "" {
				tail += "/" + source.Subpath
			}
			if !web {
				tail = strings.ReplaceAll(tail, "%", "%25")
			}
			decoded, err := url.PathUnescape(tail)
			if err != nil || strings.ContainsAny(decoded, "\x00\r\n") || unsafeSubpath(decoded) != nil {
				return errors.New("invalid GitHub tree selector")
			}
			o.treeTails = appendMissing(o.treeTails, tail)
			continue
		}
		if err := constrain(source.Ref); err != nil {
			return err
		}
		if source.Subpath != "" {
			if err := o.narrowPath(source.Subpath); err != nil {
				return err
			}
		}
	}
	if owner == "" {
		return errors.New("missing GitHub owner")
	}
	o.ref = selector
	for _, tail := range o.treeTails {
		name := strings.TrimPrefix(selector, "refs/heads/")
		if name != "" && !hasTreePrefix(tail, name) {
			return errors.New("conflicting tree and explicit source refs")
		}
	}
	o.remote = "github.com/" + owner
	return nil
}

func (o *skillOrigin) narrowPath(raw string) error {
	if raw == "" {
		return nil
	}
	if unsafeSubpath(raw) != nil || !filepath.IsLocal(raw) {
		return errors.New("invalid source skill path")
	}
	sub := filepath.Clean(raw)
	if sub == "." {
		return nil
	}
	if o.sub == "" || withinRoot(o.sub, sub) {
		o.sub = sub
		return nil
	}
	if withinRoot(sub, o.sub) {
		return nil
	}
	return errors.New("conflicting source paths")
}

func hasTreePrefix(tail, name string) bool {
	for {
		if decodeURIComponent(tail) == name {
			return true
		}
		i := strings.LastIndexByte(tail, '/')
		if i < 0 {
			return false
		}
		tail = tail[:i]
	}
}

func (o *skillOrigin) resolveTreeURL(tmp, url string) error {
	if len(o.treeTails) == 0 || commitSHAPattern.MatchString(o.ref) {
		return errors.New("unresolved or fixed GitHub tree selector")
	}
	args := []string{"ls-remote", "--refs", "--", url}
	for _, tail := range o.treeTails {
		decoded := decodeURIComponent(tail)
		first, _, _ := strings.Cut(decoded, "/")
		if first == "" || commitSHAPattern.MatchString(first) || strings.HasPrefix(decoded, "refs/tags/") {
			return errors.New("fixed GitHub tree selector")
		}
		for p := tail; ; {
			ref := decodeURIComponent(p)
			args = append(args, "refs/heads/"+ref, "refs/tags/"+ref)
			i := strings.LastIndexByte(p, '/')
			if i < 0 {
				break
			}
			p = p[:i]
		}
	}
	lines, err := skillGit(tmp, args...)
	if err != nil {
		return err
	}
	qualified := strings.HasPrefix(o.ref, "refs/heads/")
	resolved := ""
	for _, tail := range o.treeTails {
		ref, sub := "", ""
		for line := range strings.SplitSeq(lines, "\n") {
			_, full, ok := strings.Cut(line, "\t")
			if !ok {
				continue
			}
			_, name, _ := strings.Cut(strings.TrimPrefix(full, "refs/"), "/")
			if !hasTreePrefix(tail, name) {
				continue
			}
			if qualified && full != o.ref || !qualified && o.ref != "" && name != o.ref {
				continue
			}
			path := strings.TrimLeft(strings.TrimPrefix(decodeURIComponent(tail), name), "/")
			if path != "" {
				if unsafeSubpath(path) != nil || !filepath.IsLocal(path) {
					return errors.New("invalid GitHub tree path")
				}
				path = filepath.Clean(path)
				if path == "." {
					path = ""
				}
			}
			if path != "" && o.record.SkillPath != "" && !withinRoot(path, filepath.Dir(o.record.SkillPath)) {
				continue
			}
			if ref != "" || strings.HasPrefix(full, "refs/tags/") {
				return errors.New("fixed tag or ambiguous GitHub tree selector")
			}
			ref, sub = name, path
		}
		if ref == "" {
			return errors.New("unresolved or fixed GitHub tree selector")
		}
		if resolved != "" && resolved != ref {
			return errors.New("conflicting GitHub tree branches")
		}
		resolved = ref
		if err := o.narrowPath(sub); err != nil {
			return err
		}
	}
	if qualified {
		resolved = "refs/heads/" + resolved
	}
	o.ref = resolved
	return nil
}
