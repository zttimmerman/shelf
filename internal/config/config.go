// Package config loads and validates Shelf's one config file. Shelf refuses
// to start on anything it cannot vouch for (INV-11), so every check here fails
// closed. docs/config.md is the contract for the file's keys.
//
// Problems never quote a value from the file: they name the key, the position
// where it is known, and what is wrong (INV-14).
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

// AuthTailscale is the only auth mode in v1.
const AuthTailscale = "tailscale"

// Defaults for the optional keys.
const (
	defaultAppPort         = 443
	defaultAppListenPort   = 8080
	defaultFilesListenPort = 8443
)

// maxFileSize bounds how much of the config file is read.
const maxFileSize = 1 << 20

// Access is what a rule gives a group on a folder.
type Access string

// The two access values a rule may hold.
const (
	View   Access = "view"
	Modify Access = "modify"
)

// Config is a validated config.
type Config struct {
	Host            string // the name browsers use, with no scheme or port
	AuthMode        string
	TrustedProxies  []netip.Addr // loopback addresses only (INV-10)
	AppPort         int          // public port of the app origin
	FilesPort       int          // public port of the files origin
	AppListenPort   int          // loopback port of the app listener
	FilesListenPort int          // loopback port of the files listener
	ReadOnly        bool
	Groups          map[string][]string // group name to Tailscale logins
	Folders         []Folder
	Rules           []Rule
}

// Folder is a named folder and its directory.
type Folder struct {
	Name string
	Path string
}

// Rule gives a group access to a folder. Group and Folder are always defined.
type Rule struct {
	Group  string
	Folder string
	Access Access
}

// AppOrigin is the app's origin as a browser sends it, for the INV-07 Origin
// check. Browsers leave out the default port, so 443 is left out here too.
func (c *Config) AppOrigin() string { return origin(c.Host, c.AppPort) }

// FilesOrigin is the files port's origin, for the INV-06 CSP. It never depends
// on app_port.
func (c *Config) FilesOrigin() string { return origin(c.Host, c.FilesPort) }

func origin(host string, port int) string {
	if port == 443 {
		return "https://" + host
	}
	return "https://" + host + ":" + strconv.Itoa(port)
}

// Problem is one thing wrong with the config. Line and Column are 0 when the
// position is not known. No field ever holds a value from the file.
type Problem struct {
	Key     string // empty when the problem is not about one key
	Line    int
	Column  int
	Message string
}

func (p Problem) String() string {
	s := p.Message
	if p.Key != "" {
		s = p.Key + ": " + s
	}
	if p.Line > 0 {
		s = fmt.Sprintf("line %d, column %d: %s", p.Line, p.Column, s)
	}
	return s
}

// Error is the error Load and Parse return: every problem found.
type Error struct {
	Problems []Problem
}

func (e *Error) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.String()
	}
	return "config: " + strings.Join(parts, "; ")
}

func refuse(p ...Problem) error { return &Error{Problems: p} }

// Load reads the config at path. It checks the file's type, mode and owner on
// the open descriptor, so the file checked is the file read. euid is Shelf's
// effective uid. The warnings are for a config that is accepted but could be
// safer.
func Load(path string, euid int) (*Config, []Problem, error) {
	// O_NONBLOCK: opening a FIFO must not hang; the type check refuses it.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // #nosec G304 -- the operator's -config flag, never request data
	if err != nil {
		return nil, nil, refuse(Problem{Message: "cannot open the config file: " + reason(err)})
	}
	defer func() { _ = f.Close() }() // read-only; nothing to lose

	info, err := f.Stat()
	if err != nil {
		return nil, nil, refuse(Problem{Message: "cannot stat the config file: " + reason(err)})
	}
	if !info.Mode().IsRegular() {
		return nil, nil, refuse(Problem{Message: "the config file is not a regular file"})
	}
	if info.Mode().Perm()&0o022 != 0 {
		return nil, nil, refuse(Problem{Message: "the config file is writable by its group or by everyone; run: chmod go-w " + path})
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, nil, refuse(Problem{Message: "cannot read the config file's owner"})
	}

	cfg, err := Parse(f)
	if err != nil {
		return nil, nil, err
	}
	if p := exposed(path, cfg.Folders); len(p) > 0 {
		return nil, nil, refuse(p...)
	}
	return cfg, ownerWarnings(path, int64(st.Uid), int64(euid)), nil
}

// ownerWarnings warns when Shelf's own user owns the config file.
func ownerWarnings(path string, owner, euid int64) []Problem {
	if owner != euid {
		return nil
	}
	fix := "as root, run: chown root " + path + " && chmod 0644 " + path
	if euid == 0 {
		fix = "run Shelf as a user other than root"
	}
	return []Problem{{Message: "the config file is owned by the user Shelf runs as, so a bug in Shelf could rewrite its access rules; " + fix}}
}

// exposed returns a problem for each folder that holds, is or sits inside the
// config file's directory: serving it would give away the access rules, or let
// them be rewritten. It compares paths as written, so it does not see links.
func exposed(configPath string, folders []Folder) []Problem {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		return []Problem{{Message: "cannot find the config file's directory"}}
	}
	dir := filepath.Dir(abs)
	var out []Problem
	for i, f := range folders {
		if within(f.Path, dir) || within(dir, f.Path) {
			out = append(out, Problem{Key: "folder.path", Message: fmt.Sprintf("folder %d: must not contain, be or sit inside the config file's directory", i+1)})
		}
	}
	return out
}

// within reports whether p is dir or below it. Both are clean absolute paths.
func within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/")
}

// reason is the cause of a file error without the path.
func reason(err error) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return "unknown error"
}

// file is the TOML schema. A pointer tells an absent key from a zero value.
type file struct {
	Host            string              `toml:"host"`
	AuthMode        string              `toml:"auth_mode"`
	TrustedProxies  []string            `toml:"trusted_proxies"`
	AppPort         *int64              `toml:"app_port"`
	FilesPort       *int64              `toml:"files_port"`
	AppListenPort   *int64              `toml:"app_listen_port"`
	FilesListenPort *int64              `toml:"files_listen_port"`
	ReadOnly        bool                `toml:"read_only"`
	Groups          map[string][]string `toml:"groups"`
	Folder          []struct {
		Name string `toml:"name"`
		Path string `toml:"path"`
	} `toml:"folder"`
	Rules []struct {
		Group  string `toml:"group"`
		Folder string `toml:"folder"`
		Access string `toml:"access"`
	} `toml:"rules"`
}

// spelling lists every key exactly as it must be written, by table. A key
// added to file but not here is refused, so the two cannot drift silently.
var spelling = map[string][]string{
	"": {"host", "auth_mode", "trusted_proxies", "app_port", "files_port", "app_listen_port",
		"files_listen_port", "read_only", "groups", "folder", "rules"},
	"folder": {"name", "path"},
	"rules":  {"group", "folder", "access"},
}

// Parse decodes and validates a config.
func Parse(r io.Reader) (*Config, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxFileSize+1))
	if err != nil {
		return nil, refuse(Problem{Message: "cannot read the config file: " + reason(err)})
	}
	if len(data) > maxFileSize {
		return nil, refuse(Problem{Message: "the config file is larger than 1 MiB"})
	}

	var f file
	if err := decodeStrict(data, &f); err != nil {
		return nil, refuse(decodeProblems(err)...)
	}
	// go-toml matches struct fields whatever their case, so Read_Only would
	// silently override read_only. Decoded into a map, keys keep their case.
	var raw map[string]any
	if err := decodeStrict(data, &raw); err != nil {
		return nil, refuse(decodeProblems(err)...)
	}
	if p := misspelt("", raw); len(p) > 0 {
		return nil, refuse(p...)
	}
	return validate(&f)
}

// decodeStrict is the only place Shelf decodes TOML (E01-REQ-44).
func decodeStrict(data []byte, v any) error {
	d := toml.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

// decodeProblems turns a go-toml error into problems. It never uses the
// error's own text, which can quote the file (INV-14).
func decodeProblems(err error) []Problem {
	var strict *toml.StrictMissingError
	if errors.As(err, &strict) {
		out := make([]Problem, 0, len(strict.Errors))
		for i := range strict.Errors {
			out = append(out, problemAt(&strict.Errors[i], "unknown key"))
		}
		return out
	}
	var de *toml.DecodeError
	if errors.As(err, &de) {
		if len(de.Key()) == 0 {
			return []Problem{problemAt(de, "not valid TOML")}
		}
		return []Problem{problemAt(de, "wrong type of value, out of range, or set twice")}
	}
	return []Problem{{Message: "cannot decode the config file"}}
}

func problemAt(e *toml.DecodeError, msg string) Problem {
	line, col := e.Position()
	return Problem{Key: strings.Join(e.Key(), "."), Line: line, Column: col, Message: msg}
}

// misspelt returns a problem for each key in table that is not written exactly
// as in spelling. Group names are free, so it does not look inside groups.
func misspelt(name string, table map[string]any) []Problem {
	var out []Problem
	for k, v := range table {
		full := k
		if name != "" {
			full = name + "." + k
		}
		if !slices.Contains(spelling[name], k) {
			out = append(out, Problem{Key: full, Message: "unknown key; keys are lower case, exactly as documented"})
			continue
		}
		if name != "" || spelling[k] == nil {
			continue
		}
		entries, _ := v.([]any) // file's type already made this an array of tables
		for _, e := range entries {
			if t, ok := e.(map[string]any); ok {
				out = append(out, misspelt(k, t)...)
			}
		}
	}
	slices.SortFunc(out, func(a, b Problem) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// validate checks every value and reports every problem it finds.
func validate(f *file) (*Config, error) {
	var problems []Problem
	bad := func(key, format string, args ...any) {
		problems = append(problems, Problem{Key: key, Message: fmt.Sprintf(format, args...)})
	}
	port := func(key string, v *int64, def int) int {
		if v == nil {
			if def == 0 {
				bad(key, "required, and missing")
			}
			return def
		}
		if *v < 1 || *v > 65535 {
			bad(key, "must be from 1 to 65535")
			return 0
		}
		return int(*v)
	}

	c := &Config{
		Host:            f.Host,
		AuthMode:        f.AuthMode,
		ReadOnly:        f.ReadOnly,
		Groups:          f.Groups,
		AppPort:         port("app_port", f.AppPort, defaultAppPort),
		FilesPort:       port("files_port", f.FilesPort, 0),
		AppListenPort:   port("app_listen_port", f.AppListenPort, defaultAppListenPort),
		FilesListenPort: port("files_listen_port", f.FilesListenPort, defaultFilesListenPort),
	}

	switch {
	case f.Host == "":
		bad("host", "required, and missing")
	case !validHost(f.Host):
		bad("host", "must be a lower-case DNS name with no scheme, port or path")
	}
	switch f.AuthMode {
	case AuthTailscale:
	case "":
		bad("auth_mode", "required, and missing")
	default:
		bad("auth_mode", "must be %q", AuthTailscale)
	}
	if len(f.TrustedProxies) == 0 {
		bad("trusted_proxies", "required: list at least one loopback address")
	}
	for i, s := range f.TrustedProxies {
		a, err := netip.ParseAddr(s)
		if err != nil || a.Zone() != "" || !a.Unmap().IsLoopback() {
			bad("trusted_proxies", "entry %d is not a loopback IP address", i+1)
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, a.Unmap())
	}
	if c.AppPort != 0 && c.AppPort == c.FilesPort {
		bad("app_port", "must differ from files_port")
	}
	if c.AppListenPort != 0 && c.AppListenPort == c.FilesListenPort {
		bad("app_listen_port", "must differ from files_listen_port")
	}

	for name, logins := range f.Groups {
		if !cleanText(name) {
			bad("groups", "a group has an empty name, or one with control characters or spaces around it")
		}
		for i, l := range logins {
			// An empty login could match a request with no identity.
			if !cleanText(l) {
				bad("groups", "a group's login %d is empty, or has control characters or spaces around it", i+1)
			}
		}
	}
	folders := make(map[string]bool, len(f.Folder))
	for i, d := range f.Folder {
		switch {
		case !validFolderName(d.Name):
			bad("folder.name", "folder %d: missing, or not usable as one part of a URL path", i+1)
		case folders[d.Name]:
			bad("folder.name", "folder %d: another folder has the same name", i+1)
		}
		if !path.IsAbs(d.Path) || path.Clean(d.Path) != d.Path || strings.ContainsRune(d.Path, 0) {
			bad("folder.path", "folder %d: must be an absolute path with no trailing slash, '.', '..' or double slash", i+1)
		}
		folders[d.Name] = true
		c.Folders = append(c.Folders, Folder{Name: d.Name, Path: d.Path})
	}
	for i, r := range f.Rules {
		if _, ok := f.Groups[r.Group]; !ok {
			bad("rules.group", "rule %d: names no group defined in [groups]", i+1)
		}
		if !folders[r.Folder] {
			bad("rules.folder", "rule %d: names no folder defined in [[folder]]", i+1)
		}
		a := Access(r.Access)
		if a != View && a != Modify {
			bad("rules.access", "rule %d: must be %q or %q", i+1, View, Modify)
		}
		c.Rules = append(c.Rules, Rule{Group: r.Group, Folder: r.Folder, Access: a})
	}

	if len(problems) > 0 {
		return nil, refuse(problems...)
	}
	return c, nil
}

// validHost reports whether s is a DNS name safe to place in the CSP and to
// compare with an Origin header: lower-case letters, digits and hyphens in
// dot-separated labels. The last label starts with a letter, so an IP address,
// which browsers may rewrite, is refused.
func validHost(s string) bool {
	if len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := range len(l) {
			if c := l[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	c := labels[len(labels)-1][0]
	return c >= 'a' && c <= 'z'
}

func validFolderName(s string) bool {
	return cleanText(s) && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// cleanText reports whether s is non-empty with no control characters and no
// spaces around it.
func cleanText(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}
