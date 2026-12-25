package templatecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// History scans every committed version of every file under templates/ in the commits reachable from HEAD
// and not from base. It reads trees and raw blobs, never patch text, so git color, text conversion, binary
// detection and merge diff modes cannot hide a line: a line added and later removed, or added only while
// resolving a merge, is in some committed tree.
func History(dir, base string) ([]string, error) {
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", append([]string{"--no-replace-objects", "-c", "core.quotePath=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_GRAFT_FILE=") }), "GIT_NO_REPLACE_OBJECTS=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		return out, nil
	}
	common, err := git("rev-parse", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	grafts := filepath.Join(strings.TrimSpace(string(common)), "info", "grafts")
	if !filepath.IsAbs(grafts) {
		grafts = filepath.Join(dir, grafts)
	}
	if _, err := os.Stat(grafts); err == nil {
		return nil, fmt.Errorf("this clone has a grafts file, which can hide history; remove %s first", grafts)
	}
	shallow, err := git("rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return nil, fmt.Errorf("this clone has shallow history, so some template commits are missing; run git fetch --unshallow first")
	}
	commits, err := git("rev-list", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var problems []string
	for _, c := range strings.Fields(string(commits)) {
		tree, err := git("ls-tree", "-r", "-t", "-z", "--full-tree", c, "--", "templates")
		if err != nil {
			return nil, err
		}
		digests, err := treeDigests(git, string(tree))
		if err != nil {
			return nil, err
		}
		if p := digestProblems(c, base, digests, git); p != nil {
			problems = append(problems, p...)
		}
		for _, entry := range strings.Split(strings.TrimSuffix(string(tree), "\x00"), "\x00") {
			meta, path, ok := strings.Cut(entry, "\t")
			fields := strings.Fields(meta)
			if !ok || len(fields) != 3 || seen[fields[2]+path] {
				continue
			}
			seen[fields[2]+path] = true
			problems = append(problems, Scan("history path", path)...)
			if fields[1] == "tree" {
				continue
			}
			if path == "templates" {
				problems = append(problems, fmt.Sprintf("history templates at %s: a %s %s entry where the templates folder belongs", c[:min(12, len(c))], fields[0], fields[1]))
				if blob, err := git("cat-file", "-p", fields[2]); err == nil {
					problems = append(problems, Scan("history templates entry", string(blob))...)
				}
				continue
			}
			if fields[1] != "blob" || fields[0] == "120000" {
				problems = append(problems, fmt.Sprintf("history %s at %s: a %s %s entry; templates/ may hold only regular files", path, c[:min(12, len(c))], fields[0], fields[1]))
				continue
			}
			blob, err := git("cat-file", "blob", fields[2])
			if err != nil {
				return nil, err
			}
			name := fmt.Sprintf("history %s@%s", path, fields[2][:12])
			if path == Dir+"/MANIFEST.tsv" {
				older, err := ParseManifest(string(blob))
				if err != nil {
					problems = append(problems, fmt.Sprintf("%s: %v", name, err))
					continue
				}
				for _, p := range ScanManifest(older) {
					problems = append(problems, name+": "+p)
				}
				continue
			}
			problems = append(problems, Scan(name, string(blob))...)
		}
	}
	slices.Sort(problems)
	return slices.Compact(problems), nil
}

// treeDigests maps each file under the starter folder in one commit's tree to the sha256 of its blob.
func treeDigests(git func(...string) ([]byte, error), tree string) (map[string]string, error) {
	out := map[string]string{}
	for _, entry := range strings.Split(strings.TrimSuffix(tree, "\x00"), "\x00") {
		meta, path, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		rel, inStarter := strings.CutPrefix(path, Dir+"/")
		if !ok || len(fields) != 3 || fields[1] != "blob" || !inStarter {
			continue
		}
		blob, err := git("cat-file", "blob", fields[2])
		if err != nil {
			return nil, err
		}
		out[rel] = digest(blob)
	}
	return out, nil
}

// provenanceSource checks a rev:path:line provenance against git: rev must be a commit the base already has, so
// it is public, and the lines must exist in that file at that commit. It returns why it fails, or "".
func provenanceSource(value, base string, git func(...string) ([]byte, error)) string {
	if value == "new" {
		return ""
	}
	p := provenanceV.FindStringSubmatch(value)
	if p == nil {
		return fmt.Sprintf("provenance %q is not rev:path:line or new", value)
	}
	rev, _, _ := strings.Cut(value, ":")
	if _, err := git("merge-base", "--is-ancestor", rev, base); err != nil {
		return fmt.Sprintf("provenance revision %s is not a commit the base %s already has", rev, base)
	}
	text, err := git("cat-file", "blob", rev+":"+p[1])
	if err != nil {
		return fmt.Sprintf("provenance file %s does not exist at %s", p[1], rev)
	}
	lines := strings.Count(string(text), "\n")
	if !strings.HasSuffix(string(text), "\n") {
		lines++
	}
	span := value[strings.LastIndex(value, ":")+1:]
	first, last, ok := strings.Cut(span, "-")
	if !ok {
		last = first
	}
	a, errA := strconv.Atoi(first)
	b, errB := strconv.Atoi(last)
	if errA != nil || errB != nil || a < 1 || b < a || b > lines {
		return fmt.Sprintf("provenance lines %s are not inside %s at %s (%d lines)", span, p[1], rev, lines)
	}
	return ""
}

// digestProblems checks one commit's MANIFEST.tsv against that same commit's files: every file row's sha256
// must be its blob's digest, and every review row's tree_sha256 must be that commit's payload tree hash, so a
// digest column can never carry another value.
func digestProblems(commit, base string, digests map[string]string, git func(...string) ([]byte, error)) []string {
	if _, ok := digests["MANIFEST.tsv"]; !ok {
		return nil
	}
	raw, err := git("cat-file", "blob", commit+":"+Dir+"/MANIFEST.tsv")
	if err != nil {
		return []string{err.Error()}
	}
	m, err := ParseManifest(string(raw))
	if err != nil {
		return nil
	}
	var payload []string
	for rel := range digests {
		if !slices.Contains(metadata, rel) && strings.HasSuffix(rel, ".example") {
			payload = append(payload, rel)
		}
	}
	slices.Sort(payload)
	h := sha256.New()
	for _, rel := range payload {
		fmt.Fprintf(h, "%s\x00%s\n", rel, digests[rel])
	}
	tree := hex.EncodeToString(h.Sum(nil))
	short := commit[:min(12, len(commit))]
	var out []string
	for _, r := range m.Rows {
		switch r.Kind {
		case "file":
			if got := digests[r.Fields["path"]]; got != r.Fields["sha256"] {
				out = append(out, fmt.Sprintf("history MANIFEST.tsv@%s:%d: sha256 does not match %s in that commit", short, r.Line, r.Fields["path"]))
			}
			if p := provenanceSource(r.Fields["provenance"], base, git); p != "" {
				out = append(out, fmt.Sprintf("history MANIFEST.tsv@%s:%d: %s", short, r.Line, p))
			}
		case "review":
			if r.Fields["tree_sha256"] != tree {
				out = append(out, fmt.Sprintf("history MANIFEST.tsv@%s:%d: review tree_sha256 does not match that commit's payload", short, r.Line))
			}
			from, to, _ := strings.Cut(r.Fields["commits"], "..")
			for _, end := range []string{from, to} {
				if baseReviewRow(base, r, git) {
					break
				}
				if _, err := git("merge-base", "--is-ancestor", end+"^{commit}", commit); err != nil {
					out = append(out, fmt.Sprintf("history MANIFEST.tsv@%s:%d: review commits end %s is not a commit before that one", short, r.Line, end))
				}
			}
		}
	}
	return out
}

// baseReviewRow reports whether the base's own manifest holds this exact review row. The base is trusted, and a
// squash merge leaves its review row naming branch commits that are not on the base's history, so a row a
// candidate inherits unchanged from the base needs no reachable range. A row the candidate writes itself does.
func baseReviewRow(base string, r Row, git func(...string) ([]byte, error)) bool {
	raw, err := git("cat-file", "blob", base+":"+Dir+"/MANIFEST.tsv")
	if err != nil {
		return false
	}
	m, err := ParseManifest(string(raw))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(m.Reviews, func(b Row) bool { return maps.Equal(b.Fields, r.Fields) })
}
