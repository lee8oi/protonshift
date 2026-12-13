// binary.go
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// managedBinDir returns the directory where protonshift keeps its
// managed copy of the proton-drive CLI: ~/.protonshift/bin
func managedBinDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".protonshift", "bin"), nil
}

// driveExeName returns the platform-appropriate proton-drive binary name.
func driveExeName() string {
	if runtime.GOOS == "windows" {
		return "proton-drive.exe"
	}
	return "proton-drive"
}

// stdinIsTerminal reports whether stdin is an interactive terminal.
// Used to decide whether prompting for input is possible.
func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// stdoutIsTerminal reports whether stdout is an interactive terminal.
// Used to decide whether \r-style inline progress rewriting is safe.
func stdoutIsTerminal() bool {
	st, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return st.Mode()&os.ModeCharDevice != 0
}

// askYesNo prints a yes/no question and reads the answer from stdin.
// Only "y" and "yes" (any case) count as yes.
func askYesNo(question string) bool {
	fmt.Printf("%s [y/N]: ", question)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// isPathLike reports whether the given binary value contains a path
// separator or is absolute, meaning the user (or config) pointed at a
// specific file rather than a bare command name.
func isPathLike(exe string) bool {
	return strings.ContainsRune(exe, '/') ||
		strings.ContainsRune(exe, '\\') ||
		filepath.IsAbs(exe)
}

// resolveProtonExe locates the proton-drive executable.
//
// Resolution order:
//  1. If the configured value is path-like, it is used as-is
//     (reported as missing if the file does not exist).
//  2. Otherwise (bare command name): the managed directory
//     (~/.protonshift/bin) is checked first, then PATH.
//
// On Windows the ".exe" suffix is appended when the bare name is
// not found, matching how the CLI is distributed.
//
// When resolution falls through to PATH, a stderr notice points at
// the managed copy — an unmanaged binary there may be stale or
// untrusted (it would be served silently if the managed copy went
// missing).
func resolveProtonExe(exe string) (path string, found bool) {
	if isPathLike(exe) {
		if _, err := os.Stat(exe); err == nil {
			return exe, true
		}
		return exe, false
	}

	dir, err := managedBinDir()
	managedOK := err == nil
	if managedOK {
		candidate := filepath.Join(dir, exe)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, true
		}
		if runtime.GOOS == "windows" {
			candidate = filepath.Join(dir, exe+".exe")
			if _, err := os.Stat(candidate); err == nil {
				return candidate, true
			}
		}
	}

	if p, err := lookPath(exe); err == nil {
		warnUnmanagedBinary(p, dir)
		return p, true
	}
	if runtime.GOOS == "windows" && !strings.HasSuffix(exe, ".exe") {
		if p, err := lookPath(exe + ".exe"); err == nil {
			warnUnmanagedBinary(p, dir)
			return p, true
		}
	}

	return exe, false
}

// warnUnmanagedBinary prints a one-line stderr notice that a PATH
// copy of proton-drive is being used instead of the managed one.
// Resolution behavior is unchanged — this is informational only.
func warnUnmanagedBinary(resolved, managedDir string) {
	if managedDir == "" {
		fmt.Fprintf(os.Stderr, "Warning: using an unmanaged PATH copy of proton-drive: %s\nConsider 'protonshift update' to install the managed copy.\n", resolved)
		return
	}
	fmt.Fprintf(os.Stderr, "Warning: using an unmanaged PATH copy of proton-drive: %s\nThe managed copy would live at %s — run 'protonshift update' to install it.\n", resolved, filepath.Join(managedDir, driveExeName()))
}

// ensureBinary verifies that the configured proton-drive executable
// exists and can be executed. If it is missing, it offers to download
// the latest Proton Drive CLI into the managed directory.
//
// On success cfg.ProtonExe is replaced with the resolved absolute
// path so subsequent exec calls always use a concrete file.
func ensureBinary(cfg *RuntimeConfig) error {
	resolved, found := resolveProtonExe(cfg.ProtonExe)
	if found {
		cfg.ProtonExe = resolved
		if cfg.Verbose {
			fmt.Printf("[binary] using %s\n", resolved)
		}
		return nil
	}

	// A path-like value was configured explicitly (flag or config);
	// do not second-guess it, just report clearly.
	if isPathLike(cfg.ProtonExe) {
		return fmt.Errorf(
			"configured proton-drive binary not found at %s\n"+
				"Fix the --binary flag or \"binary\" setting in your config",
			cfg.ProtonExe,
		)
	}

	// Bare name missing everywhere: offer the managed download.
	if !stdinIsTerminal() {
		return fmt.Errorf(
			"proton-drive not found (not on PATH or in ~/.protonshift/bin)\n" +
				"Run 'protonshift update' to install the Proton Drive CLI, or\n" +
				"download it manually from https://proton.me/drive/download",
		)
	}

	fmt.Println("proton-drive not found.")
	if !askYesNo("Download the latest Proton Drive CLI now?") {
		return fmt.Errorf(
			"proton-drive not found. Run 'protonshift update' to install it,\n" +
				"or download it manually from https://proton.me/drive/download",
		)
	}

	installed, err := doUpdate(true)
	if err != nil {
		return err
	}

	cfg.ProtonExe = installed
	fmt.Println("Continuing...")
	return nil
}
