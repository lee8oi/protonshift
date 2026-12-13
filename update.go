// update.go
package main

import (
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// cliIndexURL is the official page listing the current Proton Drive
// CLI release: version, per-platform download URLs, and SHA-512
// checksums.
const cliIndexURL = "https://proton.me/download/drive/cli/index.html"

// httpClient is the shared HTTP client for update downloads.
var httpClient = &http.Client{Timeout: 10 * time.Minute}

// cliRelease describes one downloadable build from the CLI index page.
type cliRelease struct {
	Version  string // e.g. "0.9.0"
	URL      string // direct download URL
	SHA512   string // hex-encoded checksum from the index page
	Platform string // e.g. "linux/x64"
}

// parseCLIIndex extracts the version and all platform rows from the
// CLI download index page.
//
// The page is a plain HTML table whose rows look like:
//
//	<tr>
//	    <td>linux/x64</td>
//	    <td><a href=".../0.9.0/linux-x64/proton-drive">...</a></td>
//	    <td><code>3533025ba...91ca8</code></td>
//	</tr>
func parseCLIIndex(html string) (version string, releases []cliRelease, err error) {
	rowRe := regexp.MustCompile(`(?s)<tr>(.*?)</tr>`)
	platRe := regexp.MustCompile(`<td>(.*?)</td>\s*<td>.*?href="(.*?)"`)
	hashRe := regexp.MustCompile(`<code>([0-9a-fA-F]{128})</code>`)
	verRe := regexp.MustCompile(`/(\d+\.\d+\.\d+)/`)

	rows := rowRe.FindAllStringSubmatch(html, -1)
	for _, row := range rows {
		body := row[1]
		m := platRe.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		h := hashRe.FindStringSubmatch(body)
		if h == nil {
			continue
		}
		vm := verRe.FindStringSubmatch(m[2])
		if vm == nil {
			continue
		}
		version = vm[1]
		releases = append(releases, cliRelease{
			Version:  vm[1],
			URL:      m[2],
			SHA512:   strings.ToLower(h[1]),
			Platform: strings.TrimSpace(m[1]),
		})
	}

	if version == "" || len(releases) == 0 {
		return "", nil, fmt.Errorf(
			"could not parse the Proton Drive CLI download page\n"+
				"The page layout may have changed; check %s", cliIndexURL,
		)
	}
	return version, releases, nil
}

// cliPlatformLabel maps the current Go runtime (GOOS/GOARCH) to the
// platform label used on the CLI download page.
func cliPlatformLabel(goos, goarch string, musl bool) string {
	osName := map[string]string{
		"linux":   "linux",
		"darwin":  "macos",
		"windows": "windows",
		"freebsd": "freebsd",
	}[goos]
	if osName == "" {
		osName = goos
	}

	var archName string
	switch goarch {
	case "amd64":
		archName = "x64"
	case "386":
		archName = "x86"
	case "arm64":
		archName = "arm64"
	default:
		archName = goarch
	}

	label := osName + "/" + archName
	if musl {
		label += "-musl"
	}
	return label
}

// fetchCLIIndex downloads and returns the CLI index page HTML.
func fetchCLIIndex() (string, error) {
	resp, err := httpClient.Get(cliIndexURL)
	if err != nil {
		return "", fmt.Errorf("could not fetch the CLI download page: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(
			"unexpected status fetching CLI download page: %s", resp.Status,
		)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("error reading CLI download page: %w", err)
	}
	return string(data), nil
}

// currentCLIVersion runs `proton-drive version` against the given
// executable path and extracts the semver string, if possible.
// Returns "" when the binary is absent or output is unparseable.
func currentCLIVersion(exe string) string {
	out, err := captureOutput(exe, "version")
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`(\d+\.\d+\.\d+)`).FindStringSubmatch(out)
	if m == nil {
		return ""
	}
	return m[1]
}

// downloadToFile streams the release URL to a temporary file in the
// managed bin directory, verifying the SHA-512 checksum as it goes.
func downloadToFile(rel cliRelease, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("cannot create %s: %w", destDir, err)
	}

	tmp, err := os.CreateTemp(destDir, ".proton-drive-*")
	if err != nil {
		return "", fmt.Errorf("cannot create temp file: %w", err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmpName)
		}
	}()

	resp, err := httpClient.Get(rel.URL)
	if err != nil {
		tmp.Close()
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		tmp.Close()
		return "", fmt.Errorf("download failed: HTTP %s", resp.Status)
	}

	hasher := sha512.New()
	if _, err := io.Copy(io.MultiWriter(tmp, hasher), resp.Body); err != nil {
		tmp.Close()
		return "", fmt.Errorf("download interrupted: %w", err)
	}
	tmp.Close()

	got := hex.EncodeToString(hasher.Sum(nil))
	if got != rel.SHA512 {
		return "", fmt.Errorf(
			"checksum mismatch for %s\nexpected %s\ngot      %s",
			rel.Platform, rel.SHA512, got,
		)
	}

	if err := os.Chmod(tmpName, 0o755); err != nil {
		return "", fmt.Errorf("cannot make binary executable: %w", err)
	}

	ok = true
	return tmpName, nil
}

// installCLI downloads the given release into the managed bin
// directory, atomically replacing any existing managed copy.
// Returns the installed path.
func installCLI(rel cliRelease) (string, error) {
	dir, err := managedBinDir()
	if err != nil {
		return "", err
	}

	tmpName, err := downloadToFile(rel, dir)
	if err != nil {
		os.Remove(tmpName)
		return "", err
	}

	dest := filepath.Join(dir, driveExeName())
	if err := os.Rename(tmpName, dest); err != nil {
		// Windows cannot rename onto a running/existing binary; remove first.
		if rmErr := os.Remove(dest); rmErr == nil {
			if err2 := os.Rename(tmpName, dest); err2 == nil {
				return dest, nil
			}
		}
		os.Remove(tmpName)
		return "", fmt.Errorf("cannot install to %s: %w", dest, err)
	}
	return dest, nil
}

// doUpdate implements the `protonshift update` subcommand: it
// downloads the current Proton Drive CLI release from Proton's
// download page into ~/.protonshift/bin.
//
// quiet suppresses the "already up to date" report (used by the
// interactive fallback in ensureBinary).
func doUpdate(quiet bool) (string, error) {
	html, err := fetchCLIIndex()
	if err != nil {
		return "", err
	}
	latest, releases, err := parseCLIIndex(html)
	if err != nil {
		return "", err
	}

	// Find the platform entry for this build of protonshift.
	// Default Linux/macOS builds are glibc; --musl selects the musl variant.
	label := cliPlatformLabel(runtime.GOOS, runtime.GOARCH, flagMusl)
	var rel *cliRelease
	for i := range releases {
		r := &releases[i]
		if r.Version == latest && r.Platform == label {
			rel = r
			break
		}
	}
	if rel == nil {
		return "", fmt.Errorf(
			"no Proton Drive CLI %s build for platform %s (%s)",
			latest, label, cliIndexURL,
		)
	}

	// Compare with the currently installed version, if any.
	dir, err := managedBinDir()
	if err != nil {
		return "", err
	}
	installed := filepath.Join(dir, driveExeName())
	current := currentCLIVersion(installed)
	if current != "" && current == latest {
		if !quiet {
			fmt.Printf("Proton Drive CLI %s already installed (%s)\n",
				current, installed)
		}
		return installed, nil
	}

	fmt.Printf("Downloading Proton Drive CLI %s (%s)...\n", rel.Version, rel.Platform)
	dest, err := installCLI(*rel)
	if err != nil {
		return "", err
	}

	fmt.Printf("Installed %s -> %s\n", rel.Version, dest)
	if current != "" {
		fmt.Printf("(previous: %s)\n", current)
	}
	return dest, nil
}
