package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/zttimmerman/shelf/internal/audit"
	"github.com/zttimmerman/shelf/internal/authz"
	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/content"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
	"github.com/zttimmerman/shelf/internal/session"
	"github.com/zttimmerman/shelf/internal/web"
)

// Limits on both listeners (threat D2). A route that streams media raises its
// own write limit with http.ResponseController.
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	writeTimeout      = 60 * time.Second
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 32 << 10

	stopTimeout = 5 * time.Second
)

// errRefused means Shelf did not start; the log says why.
var errRefused = errors.New("refused to start")

// loader returns the config, with warnings.
type loader func() (*config.Config, []config.Problem, error)

// paths are the files Shelf keeps for itself, which no folder may hold.
type paths struct {
	config string // the config file
	state  string // the directory for Shelf's own files; it may not exist
}

// run starts Shelf and serves until ctx ends. Everything is checked before
// either listener opens. Without the state directory it starts too, but then
// audits to stdout only. restrict confines the process to the open folders and
// its own files, for good (fsroot.Roots.Restrict); it logs why it fails. Every
// file Shelf needs outside them must be open by then. One read comes later: Go's
// first Listen reads /proc/sys/net/core/somaxconn. Landlock refuses it, and Go
// falls back to a backlog of 128. ready, if not nil, gets the listeners'
// addresses. run logs every error it returns.
func run(ctx context.Context, log *slog.Logger, load loader, at paths, restrict func(*fsroot.Roots) error, ready func(app, files net.Addr)) error {
	cfg, warnings, err := load()
	if err != nil {
		var ce *config.Error
		if !errors.As(err, &ce) {
			log.Error("config refused")
			return errRefused
		}
		for _, p := range ce.Problems {
			logProblem(log, slog.LevelError, "config refused", p)
		}
		return errRefused
	}
	for _, p := range warnings {
		logProblem(log, slog.LevelWarn, "config warning", p)
	}

	roots, problems := fsroot.Open(at.config, at.state, folders(cfg))
	for _, p := range problems {
		out := config.Problem{Message: p.Message}
		if p.Folder >= 0 {
			out.Key, out.Message = "folder.path", "folder "+strconv.Itoa(p.Folder+1)+": "+p.Message
		}
		logProblem(log, slog.LevelError, "config refused", out)
	}
	if len(problems) > 0 {
		return errRefused
	}
	defer func() { _ = roots.Close() }() // only read from
	warnNested(log, cfg, roots)

	// Closed when run returns, after both listeners have stopped, so no entry
	// is written without the lock.
	auditLog := audit.Open(at.state, log)
	defer func() {
		if err := auditLog.Close(); err != nil {
			log.Warn("audit file not closed cleanly", "error", err.Error())
		}
	}()

	if err := restrict(roots); err != nil {
		return errRefused
	}

	appHandler, err := web.Handler(web.Options{
		Config:   cfg,
		Sessions: session.NewStore(time.Now),
		Audit:    auditLog.Write,
		Folders:  roots,
		Log:      log,
	})
	if err != nil {
		log.Error("route audit failed", "listener", "app", "error", err.Error())
		return errRefused
	}
	filesHandler, err := content.Handler()
	if err != nil {
		log.Error("route audit failed", "listener", "files", "error", err.Error())
		return errRefused
	}

	appLn, err := listen(ctx, cfg.AppListenPort)
	if err != nil {
		log.Error("cannot listen", "listener", "app", "error", err.Error())
		return errRefused
	}
	filesLn, err := listen(ctx, cfg.FilesListenPort)
	if err != nil {
		_ = appLn.Close() // already failing
		log.Error("cannot listen", "listener", "files", "error", err.Error())
		return errRefused
	}

	servers := []*http.Server{
		newServer(log, "app", web.ErrorPage, appHandler),
		newServer(log, "files", nil, filesHandler),
	}
	failed := make(chan error, len(servers))
	for i, ln := range []net.Listener{appLn, filesLn} {
		go func() { failed <- servers[i].Serve(ln) }()
	}
	log.Info("shelf ready", "app", appLn.Addr().String(), "files", filesLn.Addr().String(), "read_only", cfg.ReadOnly)
	if ready != nil {
		ready(appLn.Addr(), filesLn.Addr())
	}

	var result error
	select {
	case <-ctx.Done():
		log.Info("shelf stopping")
	case result = <-failed:
		log.Error("listener failed", "error", result.Error())
	}
	stop(ctx, log, servers, []net.Listener{appLn, filesLn})
	return result
}

// stop shuts the servers down and closes their listeners. Shutdown closes only
// a listener that Serve has already registered, and the goroutine that calls
// Serve may not have run yet.
func stop(ctx context.Context, log *slog.Logger, servers []*http.Server, listeners []net.Listener) {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range servers { // together, so both stop accepting at once and get the full time
		wg.Go(func() {
			if err := s.Shutdown(stopCtx); err != nil {
				log.Warn("requests cut off at shutdown", "error", err.Error())
				_ = s.Close() // stopping anyway
			}
		})
	}
	wg.Wait()
	for _, ln := range listeners {
		_ = ln.Close() // usually closed already
	}
}

// folders are the config's folders. Landlock lets Shelf change one only if a
// rule lets some group modify it and Shelf is not read-only.
func folders(cfg *config.Config) []fsroot.Folder {
	grants := authz.NewGrants(cfg)
	out := make([]fsroot.Folder, len(cfg.Folders))
	for i, f := range cfg.Folders {
		out[i] = fsroot.Folder{Name: f.Name, Path: f.Path, Writable: grants.Modifiable(f.Name) && !cfg.ReadOnly}
	}
	return out
}

// warnNested warns of each folder that some account gets more access to through
// a folder around it than its own rules give (threat I1). It is legal, so it
// does not stop Shelf.
func warnNested(log *slog.Logger, cfg *config.Config, roots *fsroot.Roots) {
	nested, err := roots.Nested()
	if err != nil {
		logProblem(log, slog.LevelWarn, "config warning", config.Problem{
			Key: "folder.path", Message: "cannot check whether one folder is inside another: " + err.Error(),
		})
		return
	}
	grants := authz.NewGrants(cfg)
	for _, n := range nested {
		outer, inner := cfg.Folders[n.Outer].Name, cfg.Folders[n.Inner].Name
		var more string
		switch {
		case grants.Exceeds(outer, inner, authz.View):
			more = "view"
		case !cfg.ReadOnly && grants.Exceeds(outer, inner, authz.Modify):
			more = "modify"
		default:
			continue
		}
		o, i := strconv.Itoa(n.Outer+1), strconv.Itoa(n.Inner+1)
		logProblem(log, slog.LevelWarn, "config warning", config.Problem{
			Key:     "folder.path",
			Message: "folder " + i + " is inside folder " + o + ", or is the same directory: an account that may " + more + " folder " + o + " can " + more + " folder " + i + " through it, against folder " + i + "'s own rules",
		})
	}
}

// logProblem logs one config problem on one line. It holds no config values.
func logProblem(log *slog.Logger, level slog.Level, msg string, p config.Problem) {
	attrs := []slog.Attr{slog.String("problem", p.Message)}
	if p.Key != "" {
		attrs = append(attrs, slog.String("key", p.Key))
	}
	if p.Line > 0 {
		attrs = append(attrs, slog.Int("line", p.Line), slog.Int("column", p.Column))
	}
	log.LogAttrs(context.Background(), level, msg, attrs...)
}

// listenHost is loopback, so nothing outside the container connects (E01-REQ-07),
// but not 127.0.0.1: tailscaled in userspace mode forwards every tailnet port
// that Serve does not handle to 127.0.0.1, from 127.0.0.1. A tailnet peer could
// then reach a listener there from a trusted address, with an identity header
// of its own making (INV-10, threat S1). It never forwards to 127.0.0.2.
const listenHost = "127.0.0.2"

// listen opens a TCP port on listenHost only.
func listen(ctx context.Context, port int) (net.Listener, error) {
	var lc net.ListenConfig
	return lc.Listen(ctx, "tcp4", net.JoinHostPort(listenHost, strconv.Itoa(port)))
}

func newServer(log *slog.Logger, name string, page reqlog.ErrorPage, h http.Handler) *http.Server {
	return &http.Server{
		Handler:           reqlog.Middleware(log, name, page, h),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
		ErrorLog:          reqlog.ServerErrorLog(log, name),
		// Without this, net/http answers OPTIONS * itself with 200.
		DisableGeneralOptionsHandler: true,
	}
}
