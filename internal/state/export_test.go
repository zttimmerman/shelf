package state

import (
	"log/slog"
	"os"
)

// Options are the parts of an Audit that only tests set. A zero field keeps
// the production value.
type Options struct {
	FileBytes int64
	Keep      int
	Fault     func(step string) error
	Write     func(*os.File, []byte) (int, error)
}

func OpenAuditWith(stateDir string, log *slog.Logger, o Options) *Audit {
	a := newAudit(stateDir, log)
	if o.FileBytes != 0 {
		a.limits.file = o.FileBytes
	}
	if o.Keep != 0 {
		a.limits.keep = o.Keep
	}
	if o.Write != nil {
		a.write = o.Write
	}
	a.fault = o.Fault
	a.start()
	return a
}

// LiveFD is the live file's descriptor number.
func (a *Audit) LiveFD() uintptr {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.live.Fd()
}

// SetLimit gives the cache another limit than 512 MB.
func (t *Thumbs) SetLimit(n int64) { t.limit = n }
