// main.go
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// stringFlags is the set of flags that take a value argument.
var stringFlags = map[string]bool{
	"--browser":       true,
	"--dir-conflict":  true,
	"--file-conflict": true,
	"--binary":        true,
	"--profile":       true,
	"--config":        true,
	"--exclude":       true,
	"--manifest":      true,
}

// flagMusl holds the --musl flag for the update subcommand
// (selects the musl Linux build).
var flagMusl bool

// separateArgs splits a mixed argument list into flag arguments
// and positional arguments, allowing flags to appear anywhere in
// the command line (before or after positional args).
// This works around Go's flag package, which stops parsing flags
// at the first non-flag argument.
func separateArgs(args []string) (flags []string, positionals []string) {
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "--") {
			flags = append(flags, args[i])
			// If this flag takes a value and one is provided, grab it
			if stringFlags[args[i]] && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
		} else if strings.HasPrefix(args[i], "-") && args[i] != "-" {
			flags = append(flags, args[i])
		} else {
			positionals = append(positionals, args[i])
		}
	}
	return flags, positionals
}

// maxPositionals returns the maximum number of positional arguments
// a subcommand accepts.
func maxPositionals(subcommand string) int {
	if subcommand == "list" {
		return 1
	}
	return 2 // push, pull
}

// validatePositionals rejects extra positional arguments (previously
// silently ignored) and warns when a push passes the same source path
// twice, which likely means the user intended multiple sources and
// only the first will be processed.
func validatePositionals(subcommand string, positional []string) error {
	if max := maxPositionals(subcommand); len(positional) > max {
		return fmt.Errorf(
			"%s takes at most %d positional argument(s) (%s), got %d: %q",
			subcommand, max,
			map[bool]string{true: "<remote>", false: "<local> <remote>"}[subcommand == "list"],
			len(positional), strings.Join(positional, " "))
	}
	if subcommand == "push" && len(positional) > 1 && positional[0] == positional[1] {
		fmt.Fprintf(os.Stderr, "Warning: duplicate source '%s' — only the first occurrence is processed; if you meant multiple sources, run one push per source\n", positional[0])
	}
	return nil
}

// usage prints the help text for protonshift.
func usage() {
	fmt.Fprintln(os.Stderr, `protonshift — a wrapper for the Proton Drive CLI

Usage:
  protonshift push <local> <remote> [flags]
  protonshift pull <remote> <local> [flags]
  protonshift list <path> [flags]

Subcommands:
  push   Upload files from a local source to Proton Drive
  pull   Download files from Proton Drive to a local destination
  list   List files and folders on Proton Drive
  update Download the latest Proton Drive CLI (proton-drive)
         into ~/.protonshift/bin, with checksum verification

Flags:
  --browser <path>       Browser executable to open auth URL
  --dir-conflict <str>   Folder conflict strategy: merge, rename,
                         replace, skip (default: merge)
  --file-conflict <str>  File conflict strategy: create-new-revision,
                         rename, replace, skip (default: skip)
  --binary <path>        Path to proton-drive executable
                         (default: proton-drive, assumes PATH)
  --profile <name>       Use a named profile from config file
  --config <path>        Path to config file (default: searched)
  --exclude <patterns>   Comma-separated glob patterns to skip
                         (e.g. "*.tmp,thumbnails/,*.cache")
  --manifest <path>      Path to push manifest
                         (default: $PROTONSHIFT_MANIFEST or
                          ~/.protonshift/manifest.json)
  --verbose              Show raw proton-drive CLI output
  --deep                 Hash all files even if manifest matches
                         (paranoid full verification)
  --musl                 (update only) Download the musl Linux build
  --version              Print the ProtonShift version and exit

Examples:
  protonshift push D:\DCIM /my-files
  protonshift pull /my-files/docs C:\Downloads
  protonshift list /my-files
  protonshift push --profile dcim
  protonshift pull --profile dcim
  protonshift push D:\DCIM /my-files --dir-conflict merge --file-conflict skip
  protonshift push D:\DCIM /my-files --exclude "*.tmp,thumbnails/"`)
}

func main() {
	args := os.Args[1:]

	// Need at least a subcommand
	if len(args) < 1 {
		usage()
		os.Exit(1)
	}

	// Standalone --version: valid only as the sole argument; embedded
	// occurrences fall through to normal subcommand parsing.
	if len(args) == 1 && args[0] == "--version" {
		fmt.Printf("protonshift %s\n", version)
		return
	}

	subcommand := args[0]
	rest := args[1:]

	switch subcommand {
	case "push", "pull", "list":
		if err := run(subcommand, rest); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "update":
		fs := flag.NewFlagSet("update", flag.ExitOnError)
		fs.BoolVar(&flagMusl, "musl", false, "Download the musl Linux build")
		flagArgs, _ := separateArgs(rest)
		if err := fs.Parse(flagArgs); err != nil {
			os.Exit(1)
		}
		if _, err := doUpdate(false); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
	case "-h", "--help", "help":
		usage()
		os.Exit(0)
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand: %s\n\n", subcommand)
		usage()
		os.Exit(1)
	}
}

// run executes a subcommand with the given flags.
func run(subcommand string, args []string) error {
	fs := flag.NewFlagSet(subcommand, flag.ExitOnError)

	rt := &RuntimeConfig{
		Subcommand: subcommand,
	}

	var dirConflict, fileConflict, browserPath, protonExe, profile, configPath, exclude, manifestPathArg string
	var verbose, deep bool

	fs.StringVar(&dirConflict, "dir-conflict", "", "Directory conflict strategy")
	fs.StringVar(&fileConflict, "file-conflict", "", "File conflict strategy")
	fs.StringVar(&browserPath, "browser", "", "Browser executable path for auth")
	fs.StringVar(&protonExe, "binary", "", "Path to proton-drive executable")
	fs.StringVar(&profile, "profile", "", "Named profile from config file")
	fs.StringVar(&configPath, "config", "", "Path to config file")
	fs.StringVar(&exclude, "exclude", "", "Comma-separated glob patterns to exclude")
	fs.StringVar(&manifestPathArg, "manifest", "", "Path to push manifest (default: $PROTONSHIFT_MANIFEST or ~/.protonshift/manifest.json)")
	fs.BoolVar(&verbose, "verbose", false, "Show raw proton-drive output")
	fs.BoolVar(&deep, "deep", false, "Hash all files even if manifest matches (paranoid)")

	// Separate flags from positional args so flags can appear
	// anywhere in the command line (before or after paths).
	flagArgs, positional := separateArgs(args)

	// Reject extra positionals before any other work; does not affect
	// where flags may appear (separateArgs has already run).
	if err := validatePositionals(subcommand, positional); err != nil {
		return err
	}

	if err := fs.Parse(flagArgs); err != nil {
		return err
	}

	// Resolve the manifest path once, before any manifest I/O:
	// --manifest flag > PROTONSHIFT_MANIFEST env var > default
	// (~/.protonshift/manifest.json).
	manifestOverride = manifestPathArg

	// Map parsed flags into RuntimeConfig and track which were explicit
	rt.DirConflict = dirConflict
	rt.FileConflict = fileConflict
	rt.BrowserPath = browserPath
	rt.ProtonExe = protonExe
	rt.ProfileName = profile
	rt.ConfigPath = configPath
	rt.Verbose = verbose
	rt.Exclude = exclude
	rt.Deep = deep

	// Track explicit flags
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "dir-conflict":
			rt.Explicit.DirConflict = true
		case "file-conflict":
			rt.Explicit.FileConflict = true
		case "browser":
			rt.Explicit.BrowserPath = true
		case "binary":
			rt.Explicit.ProtonExe = true
		case "exclude":
			rt.Explicit.Exclude = true
		case "verbose":
			rt.Explicit.Verbose = true
		}
	})

	// Handle positional args
	// For "list", only one positional arg (path) is expected
	// For "push"/"pull", two positional args expected
	if subcommand == "list" {
		if len(positional) >= 1 {
			rt.Remote = positional[0]
			rt.Explicit.Remote = true
		}
	} else {
		if len(positional) >= 1 {
			if subcommand == "push" {
				rt.Local = positional[0]
				rt.Explicit.Local = true
			} else { // pull
				rt.Remote = positional[0]
				rt.Explicit.Remote = true
			}
		}
		if len(positional) >= 2 {
			if subcommand == "push" {
				rt.Remote = positional[1]
				rt.Explicit.Remote = true
			} else { // pull
				rt.Local = positional[1]
				rt.Explicit.Local = true
			}
		}
	}

	// Validate: push and pull require local and remote
	config, err := resolveConfig(rt)
	if err != nil {
		return err
	}

	if subcommand == "push" || subcommand == "pull" {
		if config.Local == "" || config.Remote == "" {
			if config.ProfileName == "" {
				return fmt.Errorf(
					"%s requires <local> <remote>, "+
						"or a --profile with those values set",
					subcommand,
				)
			}
			return fmt.Errorf(
				"profile '%s' is missing local or remote",
				config.ProfileName,
			)
		}
	}

	if subcommand == "list" && config.Remote == "" {
		if config.ProfileName == "" {
			return fmt.Errorf("list requires <path>")
		}
		return fmt.Errorf(
			"profile '%s' is missing remote path for list",
			config.ProfileName,
		)
	}

	// Ensure the proton-drive binary is available (offer to download
	// it if missing), then ensure auth is valid.
	if err := ensureBinary(config); err != nil {
		return err
	}
	if err := ensureAuth(config); err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}

	// Dispatch to the appropriate operation
	switch subcommand {
	case "push":
		return doPush(config)
	case "pull":
		return doPull(config)
	case "list":
		return doList(config)
	}

	return nil
}
