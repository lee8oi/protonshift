// helpers.go
package main

import (
	"bytes"
	"os/exec"
)

// lookPath is a thin wrapper around exec.LookPath so that binary.go
// and update.go do not each need to import os/exec solely for this.
func lookPath(name string) (string, error) {
	return exec.LookPath(name)
}

// captureOutput runs the given executable and returns its combined
// stdout+stderr output. Used for lightweight probes such as
// `proton-drive version`.
func captureOutput(exe string, args ...string) (string, error) {
	var buf bytes.Buffer
	cmd := exec.Command(exe, args...)
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}
