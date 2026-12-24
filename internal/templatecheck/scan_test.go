package templatecheck

import (
	"strings"
	"testing"
)

// The starter holds no URLs: every URL-like token fails, with no allow-list.
func TestAnyURLFails(t *testing.T) {
	for _, url := range []string{
		"https://github.com/cursor/plugins",
		"http://example.com",
		"https:",
		"ftp://files.example.net/a",
		"file:///home/x",
		"//intranet/notes",
		"www.intranet",
		"mailto:fixture",
		"tel:+12025550123",
		"javascript:alert(1)",
		"github.com/<owner>/<repo>",
		"build.md/privateperson",
		"intranet.local:8080",
		"path:line",
		"<https:>",
	} {
		for _, wrap := range []string{"%s", "see %s now", "[x](%s)", "\"%s\"", "`%s`", "(%s)."} {
			text := strings.Replace(wrap, "%s", url, 1) + "\n"
			if p := Scan("policy/AGENTS.md.example", text); len(p) == 0 {
				t.Errorf("%q passed", text)
			}
		}
	}
	for _, text := range []string{
		"See [replies](docs/replies.md) and policy/docs/vcs.md.example.\n",
		"Edit ~/.config/gap/policy/AGENTS.md, then run gap sync.\n",
		"Use `id:<slug>` and `dep:<slug>`; cite `<file>` and line number.\n",
		"Then an optional `Start here:` line. Edit gap.toml: add keys.\n",
	} {
		if p := Scan("policy/AGENTS.md.example", text); len(p) != 0 {
			t.Errorf("%q: %v", text, p)
		}
	}
}

// Markup a renderer would read differently from the plain text fails: raw HTML, non-placeholder angle
// brackets, reference definitions, link targets that are not plain relative paths, encodings and non-ASCII.
func TestRenderedMarkupFails(t *testing.T) {
	for name, text := range map[string]string{
		"README.md":                       "<br>\n",
		"policy/docs/vcs.md.example":      "use <img hidden> here\n",
		"policy/AGENTS.md.example":        "<a href=x>y</a>\n",
		"history templates/x.md@01234567": "a <your trash tool> b\n",
		"policy/docs/plans.md.example":    "`<br>` and `<img hidden>`\n",
		"policy/docs/naming.md.example":   "<default-branch>\n",
		"catalog.toml.example":            "# <script>\n",
		"policy/docs/dry.md.example":      "[x]: notes\n",
		"policy/docs/a.md.example":        "> [s]: msteams:\n",
		"policy/docs/b.md.example":        "[x](foo(a)b)\n",
		"policy/docs/c.md.example":        "[x]( docs/a.md)\n",
		"policy/docs/d.md.example":        "[x](docs/../../etc)\n",
		"policy/docs/e.md.example":        "a &amp; b\n",
		"policy/docs/f.md.example":        "code %2F here\n",
		"policy/docs/g.md.example":        "caf\u00e9\n",
		"policy/docs/h.md.example":        "a\x00b\n",
	} {
		if p := Scan(name, text); len(p) == 0 {
			t.Errorf("%s: %q passed", name, text)
		}
	}
	for name, text := range map[string]string{
		"policy/AGENTS.md.example":     "use `<your trash tool>` and `<default-branch>`\n",
		"policy/docs/tasks.md.example": "`<repo>/todo.txt` and `+<project>` and `id:<slug>`\n",
		"catalog.toml.example":         "# repo = \"<repo>\"\n",
	} {
		if p := Scan(name, text); len(p) != 0 {
			t.Errorf("%s: %q: %v", name, text, p)
		}
	}
}

// Each form the round-1 review of the URL-free starter found passing now fails.
func TestReviewEscapesFail(t *testing.T) {
	for name, text := range map[string]string{
		"policy/docs/a.md.example":    "see data:,hello\n",
		"catalog.toml.example":        "# <center>\n",
		"gap.toml.example":            "\"token\" = \"short-private-value\"\n",
		"gap.toml.example ":           "\"username\" = \"fixtureperson\"\n",
		"policy/docs/b.md.example":    "hostname = private-team.sh\n",
		"policy/docs/c.md.example":    "address = fd00::\n",
		"policy/docs/y.md.example":    "ask Morgan before you start\n",
		"policy/docs/d.md.example":    "mail \"ops\"@example.sh\n",
		"policy/docs/e.md.example":    "edit ~fixtureperson/work\n",
		"policy/docs/f.md.example":    "ask `@fixtureperson`\n",
		"policy/docs/g.md.example":    "see fixture.md for notes\n",
		"policy/docs/m.md.example":    "ask @waiting_fixture\n",
		"policy/docs/n.md.example":    "hostname = privatebox\n",
		"policy/docs/k.md.example":    "token_value = \"shortpass\"\n",
		"policy/docs/l.md.example":    "login-name = \"fixtureperson\"\n",
		"policy/docs/i.md.example":    "home = /root\n",
		"policy/docs/j.md.example":    "see `~/.config/gap/../../privateperson/key`\n",
		"catalog.toml.example  ":      "# <selectedcontent>\n",
		"policy/docs/o.md.example":    "see |/Users/fixtureperson/private|\n",
		"policy/docs/p.md.example":    "token2 = \"shortpass\"\n",
		"policy/docs/q.md.example":    "account2 = \"fixtureperson\"\n",
		"policy/docs/r.md.example":    "see `<name>private.md`\n",
		"policy/docs/s.md.example":    "mail \"ops\"@waiting\n",
		"policy/docs/t.md.example":    "see about:!\n",
		"gap.toml.example   ":         "password = \"\"\"shortpass\"\"\"\n",
		"gap.toml.example    ":        "username = \"\"\"fixtureperson\"\"\"\n",
		"policy/docs/u.md.example":    ">/Users/fixtureperson/private\n",
		"policy/docs/v.md.example":    "edit $HOME/private-config\n",
		"policy/docs/w.md.example":    "``<demo-widget>`\n",
		"policy/docs/x.md.example":    "ssh privatebox\n",
		"policy/docs/z.md.example":    ">/Users/root/private\n",
		"gap.toml.example       ":     "keys = \"\"\"\nprivate\n\"\"\"\n",
		"gap.toml.example        ":    "account = [\"private\"]\n",
		"policy/docs/aa.md.example":   "`\na` <my-policy> `code`\n",
		"policy/docs/ab.md.example":   "ssh 10.1\n",
		"policy/docs/ae.md.example":   "Use 1.1\n",
		"policy/docs/ag.md.example":   "use todo.txt-private\n",
		"policy/docs/ah.md.example":   "use private_todo.todo.txt\n",
		"policy/docs/af.md.example":   "Use 1.1.1\n",
		"catalog.toml.example   ":     "account = { name = \"mark\" }\n",
		"catalog.toml.example    ":    "[account]\nname = \"mark\"\n",
		"gap.toml.example         ":   "# [account]\n# name = \"mark\"\n",
		"policy/docs/ad.md.example":   "name = mark\n",
		"policy/docs/ax.md.example":   "| a | a |\n| - | - |\n| ` | <owner> ` |\n",
		"policy/docs/ay.md.example":   "see gap:! now\n",
		"policy/docs/ba.md.example":   "See `about:)policy`.\n",
		"policy/docs/bb.md.example":   "See x:`y`.\n",
		"policy/docs/az.md.example":   "see `x:-` now\n",
		"policy/docs/ai.md.example":   "see `$()/Users/owner`\n",
		"policy/docs/al.md.example":   "Edit `~/.config/gap/policy;/Users/root/private`.\n",
		"policy/docs/ar.md.example":   "Edit `/+private/owner`.\n",
		"policy/docs/au.md.example":   "Edit _/+private/owner_ now.\n",
		"policy/docs/av.md.example":   "Edit -/+private/owner now.\n",
		"policy/docs/aw.md.example":   "Edit ./+private/owner now.\n",
		"policy/docs/as.md.example":   "Edit `/!private/owner`.\n",
		"policy/docs/at.md.example":   "Edit `/(private)/owner`.\n",
		"policy/docs/ap.md.example":   "see _/root/private_ now\n",
		"policy/docs/aq.md.example":   "see __/root/private__ now\n",
		"policy/docs/am.md.example":   "Edit `$(git rev-parse --git-common-dir)/info/exclude;/Users/root/private`.\n",
		"policy/docs/an.md.example":   "Edit `$(git rev-parse --git-common-dir)/../../../../Users/root/private`.\n",
		"policy/docs/ao.md.example":   "Edit `<repo>/todo.txt;/Users/root/private`.\n",
		"policy/docs/ak.md.example":   "see `$(true)/Users/owner`\n",
		"gap.toml.example          ":  "\"your name\" = \"mark\"\n",
		"gap.toml.example           ": "# policy . name = \"mark\"\n",
		"catalog.toml.example     ":   "# user . name = \"mark\"\n",
		"catalog.toml.example      ":  "# \"user name\" = \"mark\"\n",
		"catalog.toml.example       ": "# tags = [\n# \"mark\" ]\n",
		"policy/docs/ac.md.example":   "ssh 167772161\n",
		"gap.toml.example     ":       "keys = \"\"\"private\"\"\"\n",
		"gap.toml.example      ":      "owner = \"\"\"private\"\"\"\n",
	} {
		if p := Scan(name, text); len(p) == 0 {
			t.Errorf("%s: %q passed", name, text)
		}
	}
	for name, text := range map[string]string{
		"policy/docs/tasks-todo-txt.md.example": "Mark a hold with `@waiting` plus the reason.\n",
		"README.md":                             "Edit `~/.config/gap/policy/AGENTS.md` and `gap.toml`, see `todo.txt`.\n",
		"policy/docs/plans.md.example":          "- `<name>.md` and `<name>.human.md`\n",
	} {
		if p := Scan(name, text); len(p) != 0 {
			t.Errorf("%s: %q: %v", name, text, p)
		}
	}
}
