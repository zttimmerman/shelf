package config

import (
	"bytes"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/zttimmerman/shelf/internal/identity"
)

const good = `
host = "shelf.example.ts.net"
auth_mode = "tailscale"
trusted_proxies = ["127.0.0.1"]
files_port = 8443
app_port = 9443
read_only = true

[groups]
admins = ["alice@example.com"]
family = ["bob@example.com"]

[[folder]]
name = "media"
path = "/data/media"

[[rules]]
group = "admins"
folder = "media"
access = "modify"

[[rules]]
group = "family"
folder = "media"
access = "view"
`

// with returns good with one text replaced. It stops the test if old is gone.
func with(t *testing.T, old, repl string) string {
	t.Helper()
	if !strings.Contains(good, old) {
		t.Fatalf("good config lacks %q", old)
	}
	return strings.Replace(good, old, repl, 1)
}

func problems(t *testing.T, err error) []Problem {
	t.Helper()
	var ce *Error
	if !errors.As(err, &ce) || len(ce.Problems) == 0 {
		t.Fatalf("want a *config.Error with problems, got %v", err)
	}
	return ce.Problems
}

func TestParseGood(t *testing.T) {
	c, err := Parse(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if c.AppListenPort != 8080 || c.FilesListenPort != 8443 || !c.ReadOnly || c.AuthMode != AuthTailscale {
		t.Errorf("unexpected config: %+v", c)
	}
	if len(c.Groups) != 2 || len(c.Folders) != 1 || len(c.Rules) != 2 || c.Rules[0] != (Rule{"admins", "media", Modify}) {
		t.Errorf("unexpected groups, folders or rules: %+v", c)
	}
}

// TestParseRefuses covers each bad config. Each must give exactly one problem,
// naming the key.
func TestParseRefuses(t *testing.T) {
	const top = "files_port = 8443\n"
	cases := []struct {
		name, toml, key string
		line            int // 0: position not known
	}{
		{"unknown top-level key", with(t, "read_only", "read_onyl"), "read_onyl", 7},
		{"unknown nested key", with(t, "path =", "paht ="), "folder.paht", 15},
		{"unknown table", good + "\n[standin]\nlogin = \"x\"\n", "standin", 27},
		{"key in other case, overriding", with(t, "read_only = true", "read_only = true\nRead_Only = false"), "Read_Only", 0},
		{"key in other case, alone", with(t, "read_only", "READ_ONLY"), "READ_ONLY", 0},
		{"nested key in other case", with(t, "access =", "Access ="), "rules.Access", 0},
		{"table in other case", with(t, "[groups]", "[Groups]"), "Groups", 0},
		{"key with a folding letter", with(t, "[[folder]]\nname = \"media\"\npath", "[[folder]]\nname = \"media\"\nPath"), "folder.Path", 0},
		{"syntax error", with(t, `"shelf.example.ts.net"`, `"shelf`), "", 2},
		{"duplicate key", with(t, top, top+top), "files_port", 6},

		{"no host", with(t, "host = \"shelf.example.ts.net\"\n", ""), "host", 0},
		{"host with scheme", with(t, "shelf.example.ts.net", "https://x"), "host", 0},
		{"host with port", with(t, "shelf.example.ts.net", "x:443"), "host", 0},
		{"host with space", with(t, "shelf.example.ts.net", "a b"), "host", 0},
		{"host with wildcard", with(t, "shelf.example.ts.net", "*.x"), "host", 0},
		{"host with semicolon", with(t, "shelf.example.ts.net", "x;y"), "host", 0},
		{"host with upper case", with(t, "shelf.example.ts.net", "Shelf.x"), "host", 0},
		{"host with newline", with(t, "shelf.example.ts.net", `x\n`), "host", 0},
		{"host with trailing dot", with(t, "shelf.example.ts.net", "x."), "host", 0},
		{"host is an IP address", with(t, "shelf.example.ts.net", "127.0.0.1"), "host", 0},
		{"host is a number", with(t, `"shelf.example.ts.net"`, "7"), "host", 2},
		{"host is a date", with(t, `"shelf.example.ts.net"`, "2026-01-01"), "host", 2},

		{"no auth mode", with(t, "auth_mode = \"tailscale\"\n", ""), "auth_mode", 0},
		{"other auth mode", with(t, `"tailscale"`, `"none"`), "auth_mode", 0},
		{"auth mode in other case", with(t, `"tailscale"`, `"Tailscale"`), "auth_mode", 0},

		{"no trusted proxies", with(t, "trusted_proxies = [\"127.0.0.1\"]\n", ""), "trusted_proxies", 0},
		{"empty trusted proxies", with(t, `["127.0.0.1"]`, `[]`), "trusted_proxies", 0},
		{"proxy not loopback", with(t, `"127.0.0.1"`, `"10.0.0.5"`), "trusted_proxies", 0},
		{"second proxy not loopback", with(t, `"127.0.0.1"`, `"127.0.0.1", "10.0.0.5"`), "trusted_proxies", 0},
		{"proxy by name", with(t, `"127.0.0.1"`, `"127.0.0.1", "localhost"`), "trusted_proxies", 0},
		{"proxy range", with(t, `"127.0.0.1"`, `"127.0.0.1", "127.0.0.0/8"`), "trusted_proxies", 0},
		{"proxy only IPv6 loopback", with(t, `"127.0.0.1"`, `"::1"`), "trusted_proxies", 0},
		{"proxy only another loopback", with(t, `"127.0.0.1"`, `"127.0.0.2"`), "trusted_proxies", 0},
		{"proxies without Serve's address", with(t, `"127.0.0.1"`, `"127.0.0.2", "::1"`), "trusted_proxies", 0},
		{"proxies, one not loopback, without Serve's address", with(t, `"127.0.0.1"`, `"::1", "10.0.0.5"`), "trusted_proxies", 0},
		{"proxy unspecified", with(t, `"127.0.0.1"`, `"127.0.0.1", "0.0.0.0"`), "trusted_proxies", 0},

		{"no files port", with(t, top, ""), "files_port", 0},
		{"files port zero", with(t, top, "files_port = 0\n"), "files_port", 0},
		{"files port too big", with(t, top, "files_port = 65536\n"), "files_port", 0},
		{"files port is the default app port", strings.Replace(with(t, "app_port = 9443\n", ""), top, "files_port = 443\n", 1), "app_port", 0},
		{"same listener ports", with(t, top, top+"app_listen_port = 8443\n"), "app_listen_port", 0},
		{"bad listener port", with(t, top, top+"files_listen_port = 0\n"), "files_listen_port", 0},
		{"read_only as text", with(t, "read_only = true", `read_only = "false"`), "read_only", 7},

		{"empty login", with(t, `"alice@example.com"`, `""`), "groups", 0},
		{"empty group name", with(t, "admins = [", "\"\" = [\"x@example.com\"]\nadmins = ["), "groups", 0},
		{"folder without a name", with(t, `name = "media"`, `name = "media"`+"\npath = \"/x\"\n[[folder]]"), "folder.name", 0},
		{"folder name with a slash", good + "[[folder]]\nname = \"a/b\"\npath = \"/x\"\n", "folder.name", 0},
		{"folder name dot dot", good + "[[folder]]\nname = \"..\"\npath = \"/x\"\n", "folder.name", 0},
		{"two folders with one name", good + "[[folder]]\nname = \"media\"\npath = \"/x\"\n", "folder.name", 0},
		{"relative folder path", with(t, `"/data/media"`, `"data/media"`), "folder.path", 0},
		{"folder path with dot dot", with(t, `"/data/media"`, `"/data/../etc"`), "folder.path", 0},
		{"folder without a path", with(t, "path = \"/data/media\"\n", ""), "folder.path", 0},
		{"rule with undefined group", with(t, `group = "admins"`, `group = "admin"`), "rules.group", 0},
		{"rule with undefined folder", with(t, `folder = "media"`, `folder = "music"`), "rules.folder", 0},
		{"rule with bad access", with(t, `"modify"`, `"write"`), "rules.access", 0},
		{"rule without access", with(t, "access = \"modify\"\n", ""), "rules.access", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := Parse(strings.NewReader(c.toml))
			if err == nil || cfg != nil {
				t.Fatalf("accepted: %+v", cfg)
			}
			ps := problems(t, err)
			if len(ps) != 1 {
				t.Fatalf("want one problem, got %q", ps)
			}
			p := ps[0]
			if p.Key != c.key || p.Line != c.line || (p.Line > 0) != (p.Column > 0) || p.Message == "" {
				t.Errorf("got key %q line %d column %d message %q; want key %q line %d", p.Key, p.Line, p.Column, p.Message, c.key, c.line)
			}
		})
	}
}

// TestProxyMessages: an entry that is not loopback is named by its position,
// and a list that only lacks Serve's address says what to add, not what is there
// (INV-14).
func TestProxyMessages(t *testing.T) {
	for _, c := range []struct{ list, want, refused string }{
		{`"10.0.0.5"`, "entry 1 ", "10.0.0.5"},
		{`"::1", "10.0.0.5"`, "entry 2 ", "10.0.0.5"},
		{`"::1"`, "127.0.0.1", "::1"},
		{`"127.0.0.2"`, "127.0.0.1", "127.0.0.2"},
	} {
		_, err := Parse(strings.NewReader(with(t, `"127.0.0.1"`, c.list)))
		if err == nil {
			t.Errorf("%s: accepted", c.list)
			continue
		}
		ps := problems(t, err)
		if len(ps) != 1 || !strings.Contains(ps[0].Message, c.want) || strings.Contains(ps[0].Message, c.refused) {
			t.Errorf("%s: problems %q, want one with %q and without %q", c.list, ps, c.want, c.refused)
		}
	}
}

func TestParseAcceptsLoopbackProxies(t *testing.T) {
	for list, want := range map[string]string{
		`"127.0.0.1"`:                            "[127.0.0.1]",
		`"::ffff:127.0.0.1"`:                     "[127.0.0.1]",
		`"127.0.0.2", "::ffff:127.0.0.1"`:        "[127.0.0.2 127.0.0.1]",
		`"::1", "127.0.0.1", "::ffff:127.0.0.1"`: "[::1 127.0.0.1 127.0.0.1]",
	} {
		c, err := Parse(strings.NewReader(with(t, `"127.0.0.1"`, list)))
		if err != nil {
			t.Errorf("%s: %v", list, err)
		} else if got := fmt.Sprint(c.TrustedProxies); got != want {
			t.Errorf("%s: trusted proxies = %s, want %s", list, got, want)
		}
	}
}

// sentBySignIn is the login that internal/identity reads when Serve signs login
// in, with Serve's encoder (encTailscaleHeaderValue).
func sentBySignIn(login string) (string, bool) {
	r := &http.Request{Header: http.Header{}}
	r.Header.Set("Tailscale-User-Login", mime.QEncoding.Encode("utf-8", login))
	return identity.Login(r)
}

// TestParseAcceptsServedLogins: whatever Serve sends and identity accepts can
// be written in the config, and is kept as written.
func TestParseAcceptsServedLogins(t *testing.T) {
	long := strings.Repeat("ë", 40) + "@example.com"
	for login, want := range map[string]string{
		"alice@example.com":    "alice@example.com",
		"alice@github":         "alice@github",
		"a_b=c?@x":             "a_b=c?@x",
		"a=?utf-8?q?b?=@x":     "a=?utf-8?q?b?=@x",
		"Alice Smith@x":        "Alice Smith@x",
		"zoë@example.com":      "=?utf-8?q?zo=C3=AB@example.com?=",
		"zoë smith_=?@x":       "=?utf-8?q?zo=C3=AB_smith=5F=3D=3F@x?=",
		"\u65e5\u672c@example": "=?utf-8?q?=E6=97=A5=E6=9C=AC@example?=",
		long:                   mime.QEncoding.Encode("utf-8", long),
	} {
		sent, ok := sentBySignIn(login)
		if !ok || sent != want {
			t.Errorf("%q: identity reads %q, %v; want %q", login, sent, ok, want)
		}
		c, err := Parse(strings.NewReader(with(t, "alice@example.com", want)))
		if err != nil {
			t.Errorf("%q: %v", want, err)
		} else if got := c.Groups["admins"][0]; got != want {
			t.Errorf("%q: kept as %q", want, got)
		}
	}
	if !strings.Contains(mime.QEncoding.Encode("utf-8", long), "?= =?") {
		t.Error("the long login is not in several words")
	}
}

// TestParseRefusesUnservedLogins: each would start and then match nobody.
func TestParseRefusesUnservedLogins(t *testing.T) {
	for name, login := range map[string]string{
		"not ASCII":                "zoë@example.com",
		"not ASCII after encoded":  "=?utf-8?q?zo=C3=AB?=ë",
		"upper-case charset":       "=?UTF-8?q?zo=C3=AB@example.com?=",
		"other charset":            "=?iso-8859-1?q?zo=EB@example.com?=",
		"unknown charset":          "=?koi8-r?q?zo=EB@example.com?=",
		"upper-case encoding":      "=?utf-8?Q?zo=C3=AB@example.com?=",
		"base64":                   "=?utf-8?b?em/Dqw==?=",
		"lower-case hex":           "=?utf-8?q?zo=c3=ab@example.com?=",
		"no end":                   "=?utf-8?q?zo=C3=AB@example.com",
		"only the start":           "=?",
		"not UTF-8":                "=?utf-8?q?zo=FF@example.com?=",
		"plain ASCII inside":       "=?utf-8?q?alice@example.com?=",
		"nothing inside":           "=?utf-8?q??=",
		"text after it":            "=?utf-8?q?zo=C3=AB?=@example.com",
		"encodes what needs none":  "=?utf-8?q?zo=C3=AB=40example.com?=",
		"split where Serve is not": "=?utf-8?q?zo=C3=AB?= =?utf-8?q?@example.com?=",
	} {
		// Second in its group, so that the position shows.
		_, err := Parse(strings.NewReader(with(t, `"alice@example.com"`, `"alice@example.com", "`+login+`"`)))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		ps := problems(t, err)
		if len(ps) != 1 || ps[0].Key != "groups" || !strings.Contains(ps[0].Message, "login 2 ") || !strings.Contains(ps[0].Message, `plain ASCII login as it is, and any other one exactly as the audit log shows it in "sub"`) {
			t.Errorf("%s: problems %q, want one for login 2 that says how to write it", name, ps)
		}
		if len(login) > 2 && strings.Contains(err.Error(), login) { // INV-14
			t.Errorf("%s: the error quotes the login: %v", name, err)
		}
	}
}

func TestParseReportsEveryProblem(t *testing.T) {
	_, err := Parse(strings.NewReader("read_only = true"))
	if ps := problems(t, err); len(ps) != 4 { // host, auth_mode, trusted_proxies, files_port
		t.Errorf("want 4 problems, got %q", ps)
	}
	_, err = Parse(strings.NewReader("a = 1\n[[folder]]\nb = 1\n"))
	if ps := problems(t, err); len(ps) != 2 || ps[0].Line != 1 || ps[1].Line != 3 {
		t.Errorf("want both unknown keys with their lines, got %q", ps)
	}
}

// TestProblemsNeverQuoteTheFile puts a marker in values, comments and nearby
// lines, and breaks the file in several ways (INV-14).
func TestProblemsNeverQuoteTheFile(t *testing.T) {
	const marker = "s3cr3t-m4rker"
	base := "# " + marker + "\nhost = \"" + marker + "!\"\n"
	for name, toml := range map[string]string{
		"unknown key":  base + "read_onyl = \"" + marker + "\"\n# " + marker,
		"syntax":       base + "auth_mode = \"" + marker,
		"bare value":   base + "auth_mode = " + marker,
		"login":        base + "[groups]\nadmins = [\"" + marker + "\u00eb\", \"=?utf-8?q?" + marker + "?=\"]",
		"type":         base + "files_port = \"" + marker + "\"",
		"other case":   base + "Read_Only = true",
		"every values": base + "auth_mode = \"" + marker + "\"\ntrusted_proxies = [\"" + marker + "\"]\nfiles_port = 1\n[groups]\n\" " + marker + "\" = [\" " + marker + "\"]\n[[folder]]\nname = \"/" + marker + "\"\npath = \"" + marker + "\"\n[[rules]]\ngroup = \"" + marker + "\"\nfolder = \"" + marker + "\"\naccess = \"" + marker + "\"\n",
	} {
		_, err := Parse(strings.NewReader(toml))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if strings.Contains(err.Error(), marker) {
			t.Errorf("%s: error quotes the file: %v", name, err)
		}
	}
}

func TestParseRefusesHugeFile(t *testing.T) {
	if _, err := Parse(strings.NewReader(good + strings.Repeat("#", maxFileSize))); err == nil {
		t.Error("accepted a file over the size limit")
	}
}

func TestConfigAppPort(t *testing.T) {
	const line = "app_port = 9443\n"
	for _, c := range []struct {
		toml string
		want int // 0: refused, naming app_port
	}{
		{"", 443},
		{"app_port = 443\n", 443},
		{"app_port = 9443\n", 9443},
		{"app_port = 65535\n", 65535},
		{"app_port = 0\n", 0},
		{"app_port = 65536\n", 0},
		{"app_port = -1\n", 0},
		{"app_port = 99999999999999999999\n", 0},
		{"app_port = 443.0\n", 0},
		{"app_port = \"9443\"\n", 0},
		{"app_port = 8443\n", 0}, // equal to files_port
	} {
		cfg, err := Parse(strings.NewReader(with(t, line, c.toml)))
		if c.want == 0 {
			if err == nil {
				t.Errorf("%q: accepted", c.toml)
			} else if ps := problems(t, err); len(ps) != 1 || ps[0].Key != "app_port" {
				t.Errorf("%q: problems %q, want one naming app_port", c.toml, ps)
			}
			continue
		}
		if err != nil || cfg.AppPort != c.want {
			t.Errorf("%q: got %+v, %v; want port %d", c.toml, cfg, err, c.want)
		}
	}
}

func TestAppOriginUsesAppPort(t *testing.T) {
	for toml, want := range map[string]string{
		"":                  "https://shelf.example.ts.net",
		"app_port = 443\n":  "https://shelf.example.ts.net",
		"app_port = 9443\n": "https://shelf.example.ts.net:9443",
	} {
		c, err := Parse(strings.NewReader(with(t, "app_port = 9443\n", toml)))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.AppOrigin(); got != want {
			t.Errorf("%q: app origin %q, want %q", toml, got, want)
		}
		if got := c.FilesOrigin(); got != "https://shelf.example.ts.net:8443" {
			t.Errorf("%q: files origin %q", toml, got)
		}
	}
}

// TestSpellingMatchesSchema fails when a key is added to file but not to
// spelling: every documented key must parse.
func TestSpellingMatchesSchema(t *testing.T) {
	all := with(t, "read_only = true", "read_only = true\napp_listen_port = 1\nfiles_listen_port = 2")
	if _, err := Parse(strings.NewReader(all)); err != nil {
		t.Error(err)
	}
}

func writeConfig(t *testing.T, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "shelf.toml")
	if err := os.WriteFile(p, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil { // chmod: the umask does not apply
		t.Fatal(err)
	}
	return p
}

func TestLoadMode(t *testing.T) {
	for mode, ok := range map[os.FileMode]bool{0o664: false, 0o666: false, 0o646: false, 0o644: true, 0o600: true} {
		p := writeConfig(t, mode)
		cfg, _, err := Load(p, os.Geteuid()+1)
		if ok {
			if err != nil || cfg == nil {
				t.Errorf("mode %o: refused: %v", mode, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("mode %o: accepted", mode)
		} else if !strings.Contains(err.Error(), "chmod go-w "+p) {
			t.Errorf("mode %o: error lacks the fix: %v", mode, err)
		}
	}
}

func TestLoadOwner(t *testing.T) {
	notAsRoot(t)
	p := writeConfig(t, 0o644)
	// One for the file, and one for its directory, which this process may
	// write as whatever uid Load is told.
	for uid, want := range map[int]int{os.Geteuid(): 2, os.Geteuid() + 1: 1, 0: 1} {
		cfg, warnings, err := Load(p, uid)
		if err != nil || cfg == nil {
			t.Fatalf("uid %d: refused: %v", uid, err)
		}
		if len(warnings) != want {
			t.Errorf("uid %d: %d warnings, want %d", uid, len(warnings), want)
		}
	}
}

func TestOwnerWarningFix(t *testing.T) {
	const notRoot = "run Shelf as a user other than root"
	for _, c := range []struct {
		owner, uid int64
		want       string
	}{{99, 99, "chown root /c.toml"}, {0, 0, notRoot}, {99, 0, notRoot}} {
		w := ownerWarnings("/c.toml", c.owner, c.uid)
		if len(w) != 1 || !strings.Contains(w[0].Message, c.want) || (c.uid == 0 && strings.Contains(w[0].Message, "chown")) {
			t.Errorf("owner %d, uid %d: warnings %q, want one with the fix %q", c.owner, c.uid, w, c.want)
		}
	}
}

// notAsRoot skips a test that needs the kernel to refuse it something.
func notAsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root may write every directory")
	}
}

// chmodDir sets a directory's mode until the test ends.
func chmodDir(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, mode|0o700) }) // so that TempDir can remove it
}

// TestDirWarnings covers what the directory's owner and mode allow (threat E2).
// Told another uid than its own, dirWarnings sees a directory of somebody
// else's. The kernel still answers for this process, the owner, so the mode's
// owner bits play the part of whatever lets Shelf write: group, others or ACL.
func TestDirWarnings(t *testing.T) {
	notAsRoot(t)
	own := int64(os.Geteuid())
	for _, c := range []struct {
		name string
		mode os.FileMode
		uid  int64
		want int
	}{
		{"own directory", 0o755, own, 1},
		{"own directory, not writable", 0o555, own, 1},
		{"own directory, sticky", 0o755 | os.ModeSticky, own, 1},
		{"another's, writable", 0o755, own + 1, 1},
		{"another's, not writable", 0o555, own + 1, 0},
		{"another's, writable and sticky", 0o777 | os.ModeSticky, own + 1, 0},
		{"root", 0o755, 0, 0}, // ownerWarnings says it
	} {
		t.Run(c.name, func(t *testing.T) {
			p := writeConfig(t, 0o644)
			dir := filepath.Dir(p)
			chmodDir(t, dir, c.mode)
			w := dirWarnings(p, c.uid)
			if len(w) != c.want {
				t.Fatalf("warnings %q, want %d", w, c.want)
			}
			if fix := "as root, run: chown root " + dir + " && chmod 0755 " + dir; c.want == 1 && !strings.HasSuffix(w[0].Message, fix) {
				t.Errorf("warning %q lacks the fix %q", w[0].Message, fix)
			}
		})
	}
}

// TestLoadWarnsOfReplaceableFile: the install layout loads with no warning, and
// a directory that Shelf can write earns one.
func TestLoadWarnsOfReplaceableFile(t *testing.T) {
	notAsRoot(t)
	p := writeConfig(t, 0o644)
	for mode, want := range map[os.FileMode]int{0o555: 0, 0o755: 1} {
		chmodDir(t, filepath.Dir(p), mode)
		cfg, w, err := Load(p, os.Geteuid()+1)
		if err != nil || cfg == nil || len(w) != want {
			t.Errorf("mode %o: %v, warnings %q; want %d", mode, err, w, want)
		}
	}
}

// TestDirWarningsRelativePath: the fix must not say "chown root .".
func TestDirWarningsRelativePath(t *testing.T) {
	notAsRoot(t)
	t.Chdir(filepath.Dir(writeConfig(t, 0o644)))
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	w := dirWarnings("shelf.toml", int64(os.Geteuid()))
	if len(w) != 1 || !strings.HasSuffix(w[0].Message, "chown root "+dir+" && chmod 0755 "+dir) {
		t.Errorf("warnings %q, want one with the fix for %s", w, dir)
	}
}

func TestDirWarningsFollowLink(t *testing.T) {
	notAsRoot(t)
	other := int64(os.Geteuid() + 1)
	target := writeConfig(t, 0o644)
	linkDir, targetDir := t.TempDir(), filepath.Dir(target)
	link := filepath.Join(linkDir, "shelf.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	// The temp directory may itself be reached through a link.
	realDir, err := filepath.EvalSymlinks(targetDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name             string
		linkMode, target os.FileMode
		want             []string
	}{
		{"neither", 0o555, 0o555, nil},
		{"target's", 0o555, 0o755, []string{realDir}},
		{"link's", 0o755, 0o555, []string{linkDir}},
		{"both", 0o755, 0o755, []string{linkDir, realDir}},
	} {
		chmodDir(t, linkDir, c.linkMode)
		chmodDir(t, targetDir, c.target)
		w := dirWarnings(link, other)
		if len(w) != len(c.want) {
			t.Errorf("%s: warnings %q, want %d", c.name, w, len(c.want))
			continue
		}
		for i, dir := range c.want {
			if !strings.Contains(w[i].Message, " "+dir+",") {
				t.Errorf("%s: warning %q does not name %s", c.name, w[i].Message, dir)
			}
		}
	}

	// A link beside its target, or a directory reached by a link, is one
	// directory and one warning.
	beside := filepath.Join(targetDir, "beside.toml")
	if err := os.Symlink("shelf.toml", beside); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(targetDir, dirLink); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{beside, filepath.Join(dirLink, "shelf.toml")} {
		if w := dirWarnings(p, other); len(w) != 1 {
			t.Errorf("%s: warnings %q, want 1", p, w)
		}
	}
}

// fakeInfo is a file with a chosen owner, which a test cannot make without root.
type fakeInfo struct {
	os.FileInfo
	uid  uint32
	mode os.FileMode
}

func (f fakeInfo) Mode() os.FileMode { return f.mode }
func (f fakeInfo) Sys() any          { return &syscall.Stat_t{Uid: f.uid} }

// TestReplaceFix covers owners that a test cannot set up on disk.
func TestReplaceFix(t *testing.T) {
	const (
		root, shelf = 0, 99
		link        = os.ModeSymlink | 0o777
		fixDir      = "chown root /d && chmod 0755 /d"
	)
	broken := errors.New("broken")
	for _, c := range []struct {
		name       string
		dir, entry fakeInfo
		writable   bool
		err        error
		want       string
	}{
		{"install layout", fakeInfo{uid: root, mode: 0o755}, fakeInfo{uid: root, mode: 0o644}, false, nil, ""},
		{"Shelf's directory", fakeInfo{uid: shelf, mode: 0o555}, fakeInfo{uid: root, mode: 0o644}, false, nil, fixDir},
		{"Shelf's directory, sticky", fakeInfo{uid: shelf, mode: 0o755 | os.ModeSticky}, fakeInfo{uid: root, mode: 0o644}, true, nil, fixDir},
		{"group, others or ACL", fakeInfo{uid: root, mode: 0o775}, fakeInfo{uid: root, mode: 0o644}, true, nil, fixDir},
		{"sticky", fakeInfo{uid: root, mode: 0o777 | os.ModeSticky}, fakeInfo{uid: root, mode: 0o644}, true, nil, ""},
		{"sticky, Shelf's link", fakeInfo{uid: root, mode: 0o777 | os.ModeSticky}, fakeInfo{uid: shelf, mode: link}, true, nil, "chown -h root /d/f"},
		{"sticky and not writable, Shelf's link", fakeInfo{uid: root, mode: 0o755 | os.ModeSticky}, fakeInfo{uid: shelf, mode: link}, false, nil, ""},
		{"sticky, Shelf's file: ownerWarnings says it", fakeInfo{uid: root, mode: 0o777 | os.ModeSticky}, fakeInfo{uid: shelf, mode: 0o644}, true, nil, ""},
		{"access fails", fakeInfo{uid: root, mode: 0o755}, fakeInfo{uid: root, mode: 0o644}, false, broken, ""},
	} {
		got, err := replaceFix("/d/f", c.dir, c.entry, shelf, func(string) (bool, error) { return c.writable, c.err })
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %q, %v; want %q, %v", c.name, got, err, c.want, c.err)
		}
	}
}

func TestDirWarningsCannotCheck(t *testing.T) {
	w := dirWarnings(filepath.Join(t.TempDir(), "none", "shelf.toml"), 99)
	if len(w) != 1 || !strings.Contains(w[0].Message, "cannot check") {
		t.Errorf("warnings %q, want one that says it cannot check", w)
	}
	if w, err := canWriteDir(filepath.Join(t.TempDir(), "none")); w || err == nil {
		t.Errorf("canWriteDir of a missing directory = %v, %v; want an error", w, err)
	}
}

func TestLoadRefusesNonFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"missing": filepath.Join(dir, "none"), "directory": dir, "fifo": fifo} {
		done := make(chan error, 1)
		go func() { _, _, err := Load(p, 0); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: accepted", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: Load hangs", name)
		}
	}
}

// TestDocumentedSample parses every toml block in docs/config.md.
func TestDocumentedSample(t *testing.T) {
	doc, err := os.ReadFile("../../docs/config.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```toml\n(.*?)```").FindAllSubmatch(doc, -1)
	if len(blocks) != 2 {
		t.Fatalf("docs/config.md has %d toml blocks, want 2", len(blocks))
	}
	for i, b := range blocks {
		c, err := Parse(strings.NewReader(string(b[1])))
		if err != nil {
			t.Errorf("block %d: %v", i+1, err)
			continue
		}
		if c.FilesPort != 8443 {
			t.Errorf("block %d: files_port %s, want 8443", i+1, strconv.Itoa(c.FilesPort))
		}
	}
}

// TestUnraidSample parses the config that docs/install.md has the operator copy.
func TestUnraidSample(t *testing.T) {
	data, err := os.ReadFile("../../deploy/unraid/shelf.toml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(bytes.NewReader(data)); err != nil {
		t.Error(err)
	}
}

// TestDevConfig loads the development stack's config, which must be one that
// production accepts (E01-REQ-40).
func TestDevConfig(t *testing.T) {
	data, err := os.ReadFile("../../deploy/dev/shelf.toml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if c.Host != "localhost" || c.FilesPort != 8443 || c.AppPort != 443 {
		t.Errorf("host %q, files_port %d, app_port %d; want localhost, 8443, 443", c.Host, c.FilesPort, c.AppPort)
	}
	if len(c.TrustedProxies) != 1 || c.TrustedProxies[0].String() != "127.0.0.1" {
		t.Errorf("trusted_proxies = %v, want only 127.0.0.1", c.TrustedProxies)
	}
	if len(c.Folders) != 2 || len(c.Groups) != 2 {
		t.Errorf("%d folders and %d groups, want 2 of each", len(c.Folders), len(c.Groups))
	}
}

// TestConfigRefusesStandInKeys is X-7 in the stand-in ADR: no key can turn the
// development identity stand-in on (INV-11, threat S5). X-6 in
// deploy/ci/check-release-exclusion.sh tries the same keys on the release
// binary.
func TestConfigRefusesStandInKeys(t *testing.T) {
	for _, c := range []struct{ name, toml, key string }{
		{"dev_identity", "dev_identity = true\n" + good, "dev_identity"},
		{"[standin] login", good + "\n[standin]\nlogin = \"alice@example.com\"\n", "standin"},
		{"standin_login", "standin_login = \"alice@example.com\"\n" + good, "standin_login"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := writeConfig(t, 0o644)
			if err := os.WriteFile(p, []byte(c.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, _, err := Load(p, os.Geteuid()+1)
			if err == nil || cfg != nil {
				t.Fatalf("accepted: %+v", cfg)
			}
			if ps := problems(t, err); len(ps) != 1 || ps[0].Key != c.key {
				t.Errorf("problems %q, want one naming %s", ps, c.key)
			}
		})
	}
}

// TestLoadRefusesFoldersThatExposeTheConfig covers folders that overlap the
// config file's directory (INV-11).
func TestLoadRefusesFoldersThatExposeTheConfig(t *testing.T) {
	p := writeConfig(t, 0o644)
	dir := filepath.Dir(p)
	for folder, ok := range map[string]bool{
		"/":                 false,
		filepath.Dir(dir):   false,
		dir:                 false,
		dir + "/tailscale":  false,
		p:                   false,
		dir + "-media":      true,
		"/data/media":       true,
		dir + "x/tailscale": true,
	} {
		if err := os.WriteFile(p, []byte(with(t, "/data/media", folder)), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := Load(p, os.Geteuid()+1)
		if ok {
			if err != nil {
				t.Errorf("%s: refused: %v", folder, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: accepted", folder)
		} else if ps := problems(t, err); len(ps) != 1 || ps[0].Key != "folder.path" {
			t.Errorf("%s: problems %q, want one naming folder.path", folder, ps)
		}
	}

	// A relative config path is resolved before the comparison.
	t.Chdir(dir)
	if err := os.WriteFile(p, []byte(with(t, "/data/media", dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Load("shelf.toml", os.Geteuid()+1); err == nil {
		t.Error("relative config path: accepted a folder that holds it")
	}
}
