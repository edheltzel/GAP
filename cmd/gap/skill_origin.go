package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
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
		return rec, false, err
	}
	entry, err := recordField(skills, name)
	if err != nil || entry == nil {
		return rec, false, err
	}
	if _, err = recordField(entry, "source"); err != nil {
		return rec, false, err
	}
	version, _ := recordField(raw, "version")
	if project && string(version) != "2" || !project && string(version) != "3" {
		return rec, false, errors.New("unsupported skills.sh lock version")
	}
	if err = json.Unmarshal(entry, &rec); err != nil {
		return rec, false, err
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
	if !b.strict {
		project := filepath.Dir(o.dest) == canonicalRoot(filepath.Join(b.project, ".agents", "skills"))
		global := filepath.Dir(o.dest) == canonicalRoot(filepath.Join(b.home, ".agents", "skills"))
		if project || global {
			path := skillLockPath(b.home)
			if project && !global {
				path = filepath.Join(b.project, "skills-lock.json")
			}
			raw, err := b.version(path)
			if err != nil {
				return err
			}
			rec, found, err := readDirectoryRecord(raw, name, project && !global)
			if err != nil {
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
					owner, _, ok := githubIdentity(o.remote)
					if !ok {
						return errors.New("invalid GitHub source")
					}
					if other, _, ok := githubIdentity(rec.Source); ok && !strings.EqualFold(other, owner) {
						return errors.New("conflicting repository records")
					}
					o.remote = "github.com/" + owner
				}
				if rec.SkillPath != "" {
					if !filepath.IsLocal(rec.SkillPath) || filepath.Base(rec.SkillPath) != "SKILL.md" {
						return errors.New("invalid skill path")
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
	gitDir, err := os.Lstat(filepath.Join(o.dest, ".git"))
	if err == nil {
		if o.manager != "" || !gitDir.IsDir() {
			return errors.New("conflicting or linked Git checkout")
		}
		o.manager = "git"
		o.key = o.dest
		upstream, err := skillGit(o.dest, "rev-parse", "--symbolic-full-name", "@{upstream}")
		if err != nil {
			return errors.New("missing tracked branch")
		}
		remote, branch, ok := strings.Cut(strings.TrimPrefix(upstream, "refs/remotes/"), "/")
		if !ok || !strings.HasPrefix(upstream, "refs/remotes/") {
			return errors.New("missing tracking remote")
		}
		o.remote, err = skillGit(o.dest, "remote", "get-url", remote)
		if err != nil {
			return err
		}
		o.ref = "refs/heads/" + branch
		o.sub = "."
		o.current, err = skillGit(o.dest, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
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
		want := b.state.Components[o.key].DestTrees[o.dest]
		if want != "" {
			parent := filepath.Dir(storePath(b.home, o.key, "commit"))
			entries, _ := os.ReadDir(parent)
			for _, item := range entries {
				if !item.IsDir() || !isHexLen(item.Name(), 40) {
					continue
				}
				store := filepath.Join(parent, item.Name())
				src := filepath.Join(store, o.sub)
				if !insideCheckout(store, src) {
					continue
				}
				if _, err := (treeCheck{noLocks: b.strict}).sum(src); err != nil {
					continue
				}
				if tree, err := treeHash(src); err == nil && tree == want && verifiedStore(store, item.Name()) {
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
		o.oldDir = o.newDir
	} else {
		old, err := os.MkdirTemp(b.scratch, "before-")
		if err != nil {
			return err
		}
		if _, err := skillGit(o.target.dir, "worktree", "add", "--quiet", "--detach", old, o.current); err != nil {
			return err
		}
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
	log, err := skillGit(o.target.dir, "log", "--format=%H", "--", o.sub)
	if err != nil {
		return ""
	}
	for commit := range strings.SplitSeq(log, "\n") {
		dir := o.newDir
		if len(want) == 64 && commit != o.target.commit {
			tmp, err := os.MkdirTemp(b.scratch, "history-")
			if err != nil {
				return ""
			}
			if _, err := skillGit(o.target.dir, "worktree", "add", "--quiet", "--detach", tmp, commit); err != nil {
				return ""
			}
			dir = filepath.Join(tmp, o.sub)
			if !insideCheckout(tmp, dir) {
				return ""
			}
			hash, err := o.digest(commit, dir)
			if _, removeErr := skillGit(o.target.dir, "worktree", "remove", "--force", tmp); removeErr != nil {
				return ""
			}
			if err == nil && hash == want {
				return commit
			}
			continue
		}
		if digest, err := o.digest(commit, dir); err == nil && digest == want {
			return commit
		}
	}
	return ""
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
	seen := map[string]bool{}
	for _, agent := range agentTable {
		base := agentBaseDir(agent.ID, !o.projectCopy, root, "", env)
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		dir := filepath.Join(base, o.key)
		_, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || realOr(dir) != o.dest {
			return fmt.Errorf("shared skills.sh version may control another copy: %s", dir)
		}
	}
	return nil
}
