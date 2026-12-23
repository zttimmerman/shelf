// Command shelf is the Shelf server. It is a placeholder until story 5 adds
// config loading and listeners; it exists so the release build has a main
// package to build.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "shelf: not runnable yet")
	os.Exit(1)
}
