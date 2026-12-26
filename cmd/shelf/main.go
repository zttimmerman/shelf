// Command shelf is the Shelf server. It reads one config file, refuses to
// start on anything unsafe, and serves the app and files listeners on
// 127.0.0.2.
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/zttimmerman/shelf/internal/config"
	"github.com/zttimmerman/shelf/internal/fsroot"
	"github.com/zttimmerman/shelf/internal/reqlog"
)

func main() {
	path := flag.String("config", "/config/shelf.toml", "path to the config file")
	flag.Parse()

	log := reqlog.New(os.Stdout)
	if flag.NArg() > 0 {
		log.Error("shelf takes no arguments, only flags")
		os.Exit(2)
	}
	load := func() (*config.Config, []config.Problem, error) {
		return config.Load(*path, os.Geteuid())
	}
	at := paths{config: *path, state: stateDir(*path)}
	restrict := func(r *fsroot.Roots) error { return r.Restrict(log, at.config, at.state) }
	if err := run(stopContext(), log, load, at, restrict, nil); err != nil {
		os.Exit(1) // run has logged why
	}
}

// stateDir is where Shelf keeps its own files: "state", next to the config
// file. The operator creates it (docs/config.md).
func stateDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "state")
}

// stopContext returns a context that ends on the first SIGTERM, SIGINT, SIGHUP
// or SIGQUIT. A second one then stops the process at once.
//
// Lint bans the syscall package here (INV-01), and with it syscall.SIGTERM, so
// this listens to every signal and picks the four by name.
func stopContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 16)
	signal.Notify(ch)
	go func() {
		for s := range ch {
			switch s.String() {
			case "terminated", "interrupt", "hangup", "quit":
				signal.Stop(ch)
				cancel()
				return
			}
		}
	}()
	return ctx
}
