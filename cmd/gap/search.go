package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// catalogEntry is one [utilities.<id>] table in catalog.toml.
type catalogEntry struct {
	ID          string
	Repo        string
	Description string
	Tags        []string
}

// parseCatalog reads catalog.toml: [utilities.<id>] tables with repo, description, and tags.
// Ids must pass validID and repos must be the github.com/owner/repo form gap add resolves to.
func parseCatalog(text string) ([]catalogEntry, error) {
	doc, err := parseTOML(text)
	if err != nil {
		return nil, err
	}
	for key := range doc {
		if key != "utilities" {
			return nil, fmt.Errorf("catalog: unknown key %q", key)
		}
	}
	raw := doc["utilities"]
	tables, ok := raw.(map[string]any)
	if raw != nil && !ok {
		return nil, fmt.Errorf("catalog: utilities must be a table")
	}
	entries := make([]catalogEntry, 0, len(tables))
	for id, v := range tables {
		if id == "\x00header" {
			continue
		}
		if !validID(id) {
			return nil, fmt.Errorf("catalog: invalid id %q", id)
		}
		t, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("catalog: utilities.%s must be a table", id)
		}
		e := catalogEntry{ID: id, Tags: []string{}}
		for key, val := range t {
			switch key {
			case "repo":
				e.Repo, ok = val.(string)
			case "description":
				e.Description, ok = val.(string)
			case "tags":
				e.Tags, ok = val.([]string)
			case "\x00header":
			default:
				return nil, fmt.Errorf("catalog: utilities.%s: unknown key %q", id, key)
			}
			if !ok {
				return nil, fmt.Errorf("catalog: utilities.%s.%s has the wrong type", id, key)
			}
		}
		if err := validCatalogRepo(e.Repo); err != nil {
			return nil, fmt.Errorf("catalog: utilities.%s: %w", id, err)
		}
		if strings.TrimSpace(e.Description) == "" || strings.Contains(e.Description, "\n") {
			return nil, fmt.Errorf("catalog: utilities.%s needs a one-line description", id)
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

// validCatalogRepo accepts only the canonical github.com/owner/repo that gap add records for a GitHub repo.
func validCatalogRepo(repo string) error {
	if repo == "" {
		return fmt.Errorf("repo is required")
	}
	if owner, sub, ok := githubIdentity(repo); !ok || sub != "" || strings.Contains(repo, "@") || repo != "github.com/"+owner {
		return fmt.Errorf("repo must be github.com/owner/repo: %s", repo)
	}
	return nil
}

func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
}

func phrase(text, query string) bool {
	got, want := words(text), words(query)
	if len(want) == 0 || len(got) < len(want) {
		return false
	}
	for i := 0; i+len(want) <= len(got); i++ {
		if slices.Equal(got[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

func searchCatalog(entries []catalogEntry, query string) []catalogEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	var literal, equivalent, matches []catalogEntry
	for _, e := range entries {
		if q != "" && strings.EqualFold(e.ID, q) {
			literal = append(literal, e)
			continue
		}
		if q != "" && slices.Equal(words(e.ID), words(q)) {
			equivalent = append(equivalent, e)
			continue
		}
		if q == "" || phrase(e.ID, q) || tagMatches(e.Tags, q) || phrase(e.Description, q) {
			matches = append(matches, e)
		}
	}
	byID := func(rows []catalogEntry) func(i, j int) bool {
		return func(i, j int) bool { return rows[i].ID < rows[j].ID }
	}
	sort.Slice(literal, byID(literal))
	sort.Slice(equivalent, byID(equivalent))
	sort.Slice(matches, byID(matches))
	return append(append(literal, equivalent...), matches...)
}

func tagMatches(tags []string, q string) bool {
	for _, t := range tags {
		if phrase(t, q) {
			return true
		}
	}
	return false
}

// addCommand is the gap add line for an entry, with --id when gap add would pick a different id.
// An entry the distro already ships gets no add line, because gap add refuses a distro id.
func addCommand(e catalogEntry, distroIDs map[string]bool) string {
	if distroIDs[e.ID] {
		return "included with GAP; gap sync installs it"
	}
	if sourceID(e.Repo) != e.ID {
		return "gap add " + e.Repo + " --id " + e.ID
	}
	return "gap add " + e.Repo
}

// runSearch prints skills.sh hits for a query, or the package catalog when the query is empty or
// packages is set. It exits 0 with matches and 1 with none or on error.
func runSearch(args []string, packages bool) int {
	query := strings.Join(args, " ")
	if packages || strings.TrimSpace(query) == "" {
		return searchTo(os.Stdout, os.Stderr, query)
	}
	return searchSkillsTo(os.Stdout, os.Stderr, query)
}

// searchSkillsTo prints one gap add line per skills.sh hit. A query with no hit names the catalog instead.
func searchSkillsTo(stdout, stderr io.Writer, query string) int {
	hits, err := searchSkills(context.Background(), query, 20)
	if err != nil {
		fmt.Fprintln(stderr, "gap search:", err)
		return 1
	}
	if len(hits) == 0 {
		fmt.Fprintf(stderr, "No skill matches %q.\n", query)
		fmt.Fprintln(stderr, "gap search with no query lists the known packages.")
		return 1
	}
	for _, h := range hits {
		fmt.Fprintf(stdout, "gap add %s --skill %s\n", h.Source, h.Skill)
	}
	return 0
}

func searchMatches(query string) ([]catalogEntry, map[string]bool, error) {
	root, err := sourceRoot()
	if err != nil {
		return nil, nil, err
	}
	return searchMatchesAt(root, query)
}

func searchMatchesAt(root, query string) ([]catalogEntry, map[string]bool, error) {
	b, err := os.ReadFile(filepath.Join(root, "catalog.toml"))
	if err != nil {
		return nil, nil, err
	}
	entries, err := parseCatalog(string(b))
	if err != nil {
		return nil, nil, err
	}
	if entries, err = withUserCatalog(entries); err != nil {
		return nil, nil, err
	}
	d, err := readDistro(root)
	if err != nil {
		return nil, nil, err
	}
	distroIDs := map[string]bool{}
	for id := range d.Components {
		distroIDs[id] = true
	}
	return searchCatalog(entries, query), distroIDs, nil
}

// withUserCatalog adds ~/.config/gap/catalog.toml to the checkout catalog. An id both define is refused.
func withUserCatalog(entries []catalogEntry) ([]catalogEntry, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return entries, nil
	}
	path := filepath.Join(userConfigDir(home), "catalog.toml")
	b, err := readRegular(path)
	if errors.Is(err, fs.ErrNotExist) {
		return entries, nil
	}
	if err != nil {
		return nil, err
	}
	mine, err := parseCatalog(string(b))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.ID] = true
	}
	for _, e := range mine {
		if seen[e.ID] {
			return nil, fmt.Errorf("%s: %s is already in the GAP catalog; pick another id", path, e.ID)
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	return entries, nil
}

func searchTo(stdout, stderr io.Writer, query string) int {
	matches, distroIDs, err := searchMatches(query)
	if err != nil {
		fmt.Fprintln(stderr, "gap search:", err)
		return 1
	}
	if len(matches) == 0 {
		fmt.Fprintf(stderr, "No package matches %q.\n", query)
		fmt.Fprintln(stderr, "gap search with no query lists the known packages.")
		return 1
	}
	rows := make([][]string, 0, len(matches))
	for _, e := range matches {
		rows = append(rows, []string{e.ID, e.Description, strings.Join(e.Tags, ", "), addCommand(e, distroIDs)})
	}
	printSearch(newReport(stdout), query, rows)
	return 0
}

// printSearch writes search matches: two plain lines per match when piped, a framed table with a match count on a terminal.
func printSearch(out *report, query string, rows [][]string) {
	if !out.tty {
		for _, row := range rows {
			out.printf("%s - %s\n  %s\n", row[0], row[1], row[3])
		}
		return
	}
	detail := "package catalog"
	if q := strings.TrimSpace(query); q != "" {
		detail = strconv.Quote(q)
	}
	out.title("gap search", detail)
	out.framed([]string{"id", "description", "tags", "add"}, rows)
	noun := "matches"
	if len(rows) == 1 {
		noun = "match"
	}
	out.footer(fmt.Sprintf("%d %s", len(rows), noun))
}
