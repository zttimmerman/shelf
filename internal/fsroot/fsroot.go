// Package fsroot is the only way Shelf reaches served folders (INV-01). For
// now it only checks that a folder can be opened; story 1.8 adds the rest.
package fsroot

import (
	"errors"
	"io/fs"
	"os"
)

// Check reports whether dir can be opened as a root. The error gives the
// cause without the path, so it is safe to log (INV-14).
func Check(dir string) error {
	r, err := os.OpenRoot(dir)
	if err != nil {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			return pe.Err
		}
		return errors.New("cannot open the directory")
	}
	return r.Close()
}
