package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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
		{"proxy by name", with(t, `"127.0.0.1"`, `"localhost"`), "trusted_proxies", 0},
		{"proxy range", with(t, `"127.0.0.1"`, `"127.0.0.0/8"`), "trusted_proxies", 0},
		{"proxy unspecified", with(t, `"127.0.0.1"`, `"0.0.0.0"`), "trusted_proxies", 0},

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

func TestParseAcceptsLoopbackProxies(t *testing.T) {
	c, err := Parse(strings.NewReader(with(t, `"127.0.0.1"`, `"::1", "127.0.0.1", "::ffff:127.0.0.1"`)))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.TrustedProxies) != 3 || c.TrustedProxies[2].String() != "127.0.0.1" {
		t.Errorf("trusted proxies = %v", c.TrustedProxies)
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
	p := writeConfig(t, 0o644)
	for uid, want := range map[int]int{os.Geteuid(): 1, os.Geteuid() + 1: 0} {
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
	for uid, want := range map[int64]string{99: "chown root /c.toml", 0: "run Shelf as a user other than root"} {
		w := ownerWarnings("/c.toml", uid, uid)
		if len(w) != 1 || !strings.Contains(w[0].Message, want) || (uid == 0 && strings.Contains(w[0].Message, "chown")) {
			t.Errorf("uid %d: warnings %q, want one with the fix %q", uid, w, want)
		}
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
