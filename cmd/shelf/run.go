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

// run starts Shelf and serves until ctx ends. Everything is checked before
// either listener opens. stateDir holds Shelf's own files; run starts without
// it, but then audits to stdout only. ready, if not nil, gets the listeners'
// addresses. run logs every error it returns.
func run(ctx context.Context, log *slog.Logger, load loader, stateDir string, ready func(app, files net.Addr)) error {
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

	missing := false
	for i, f := range cfg.Folders {
		if err := fsroot.Check(f.Path); err != nil {
			missing = true
			logProblem(log, slog.LevelError, "config refused", config.Problem{
				Key:     "folder.path",
				Message: "folder " + strconv.Itoa(i+1) + ": cannot open the directory: " + err.Error(),
			})
		}
	}
	if missing {
		return errRefused
	}

	// Closed when run returns, after both listeners have stopped, so no entry
	// is written without the lock.
	auditLog := audit.Open(stateDir, log)
	defer func() {
		if err := auditLog.Close(); err != nil {
			log.Warn("audit file not closed cleanly", "error", err.Error())
		}
	}()

	appHandler, err := web.Handler(web.Options{
		Config:   cfg,
		Sessions: session.NewStore(time.Now),
		Audit:    auditLog.Write,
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
	return result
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
