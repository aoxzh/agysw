package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	RepoOwner    = "aoxzh"
	RepoName     = "agysw"
	LatestAPIURL = "https://api.github.com/repos/" + RepoOwner + "/" + RepoName + "/releases/latest"

	downloadPrefix = "https://github.com/" + RepoOwner + "/" + RepoName + "/releases/download/"
)

// Info describes the result of checking GitHub Releases for a newer version.
type Info struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	TagName        string `json:"tag_name"`
	Available      bool   `json:"available"`
	ReleaseURL     string `json:"release_url"`
	AssetName      string `json:"asset_name"`
	AssetURL       string `json:"asset_url"`
	ChecksumsURL   string `json:"checksums_url"`
	Notes          string `json:"notes,omitempty"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	HTMLURL string        `json:"html_url"`
	Body    string        `json:"body"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Check queries GitHub Releases (strictly aoxzh/agysw only) for the latest version.
func Check(currentVersion string) (*Info, error) {
	return CheckWithEndpoint(currentVersion, LatestAPIURL, runtime.GOOS, runtime.GOARCH, false)
}

// CheckAppBundle queries GitHub Releases looking for the macOS .app zip bundle when running inside Agysw.app.
func CheckAppBundle(currentVersion string) (*Info, error) {
	return CheckWithEndpoint(currentVersion, LatestAPIURL, runtime.GOOS, runtime.GOARCH, runtime.GOOS == "darwin")
}

// CheckWithEndpoint allows isolated unit tests to point at a local httptest server.
func CheckWithEndpoint(currentVersion, apiURL, goos, goarch string, macAppBundle bool) (*Info, error) {
	client := &http.Client{Timeout: 12 * time.Second}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "agysw/"+strings.TrimPrefix(currentVersion, "v"))
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check GitHub release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}

	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode GitHub release: %w", err)
	}

	latestClean := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	curClean := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")

	info := &Info{
		CurrentVersion: curClean,
		LatestVersion:  latestClean,
		TagName:        rel.TagName,
		Available:      IsNewer(curClean, latestClean),
		ReleaseURL:     rel.HTMLURL,
		Notes:          strings.TrimSpace(rel.Body),
	}

	wantSuffix := expectedAssetSuffix(goos, goarch, macAppBundle)
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, "SHA256SUMS.txt") {
			info.ChecksumsURL = a.BrowserDownloadURL
		}
		if wantSuffix != "" && strings.HasSuffix(strings.ToLower(a.Name), wantSuffix) {
			info.AssetName = a.Name
			info.AssetURL = a.BrowserDownloadURL
		}
	}
	return info, nil
}

func expectedAssetSuffix(goos, goarch string, macAppBundle bool) string {
	switch goos {
	case "windows":
		return fmt.Sprintf("-windows-%s.zip", goarch)
	case "darwin":
		if macAppBundle {
			return "-macos-universal.zip"
		}
		return fmt.Sprintf("-darwin-%s.tar.gz", goarch)
	case "linux":
		return fmt.Sprintf("-linux-%s.tar.gz", goarch)
	default:
		return ""
	}
}

// IsNewer reports whether latest is strictly newer than current using semver major.minor.patch comparison.
func IsNewer(current, latest string) bool {
	cMaj, cMin, cPat, cOK := parseSemver(current)
	lMaj, lMin, lPat, lOK := parseSemver(latest)
	if !lOK {
		return false
	}
	if !cOK {
		// e.g. dev build -> never force-downgrade/nag unless numeric
		return false
	}
	if lMaj != cMaj {
		return lMaj > cMaj
	}
	if lMin != cMin {
		return lMin > cMin
	}
	return lPat > cPat
}

func parseSemver(s string) (int, int, int, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "v"))
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat := 0
	var err3 error
	if len(parts) == 3 {
		pat, err3 = strconv.Atoi(parts[2])
	}
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return maj, min, pat, true
}

// ValidateDownloadURL ensures downloads only originate from our official GitHub Releases host.
func ValidateDownloadURL(rawURL string) error {
	if strings.HasPrefix(rawURL, downloadPrefix) {
		return nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	// Allow loopback only for unit tests (handled via explicit test helper).
	if u.Scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS download URL: %s", rawURL)
	}
	return fmt.Errorf("download URL outside %s/%s releases: %s", RepoOwner, RepoName, rawURL)
}

func allowedRedirectHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "github.com" ||
		h == "objects.githubusercontent.com" ||
		h == "release-assets.githubusercontent.com" ||
		strings.HasSuffix(h, ".githubusercontent.com")
}

// DownloadVerified downloads the release archive and verifies its SHA-256 against SHA256SUMS.txt.
func DownloadVerified(info *Info) ([]byte, error) {
	return downloadVerifiedInternal(info, true)
}

func downloadVerifiedInternal(info *Info, enforceHost bool) ([]byte, error) {
	if info == nil || info.AssetURL == "" || info.AssetName == "" {
		return nil, errors.New("no matching release archive found for this platform")
	}
	if info.ChecksumsURL == "" {
		return nil, errors.New("release is missing SHA256SUMS.txt; refusing unverified update")
	}
	if enforceHost {
		if err := ValidateDownloadURL(info.AssetURL); err != nil {
			return nil, err
		}
		if err := ValidateDownloadURL(info.ChecksumsURL); err != nil {
			return nil, err
		}
	}

	client := &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			if enforceHost && (req.URL.Scheme != "https" || !allowedRedirectHost(req.URL.Hostname())) {
				return fmt.Errorf("blocked redirect to untrusted host %q", req.URL.Hostname())
			}
			return nil
		},
	}

	sumData, err := httpGetBytes(client, info.ChecksumsURL, info.CurrentVersion, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("download SHA256SUMS.txt: %w", err)
	}
	expectedHash, ok := LookupChecksum(sumData, info.AssetName)
	if !ok {
		return nil, fmt.Errorf("SHA256SUMS.txt has no entry for %s", info.AssetName)
	}

	archiveData, err := httpGetBytes(client, info.AssetURL, info.CurrentVersion, 100<<20)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", info.AssetName, err)
	}

	actualSum := sha256.Sum256(archiveData)
	actualHex := hex.EncodeToString(actualSum[:])
	if !strings.EqualFold(actualHex, expectedHash) {
		return nil, fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", info.AssetName, actualHex, expectedHash)
	}
	return archiveData, nil
}

func httpGetBytes(client *http.Client, targetURL, ver string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "agysw/"+strings.TrimPrefix(ver, "v"))
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxBytes))
}

// LookupChecksum parses a standard SHA256SUMS.txt file for targetName.
func LookupChecksum(data []byte, targetName string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		hash := strings.TrimSpace(fields[0])
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if len(hash) == 64 && strings.EqualFold(filepath.Base(name), targetName) {
			return strings.ToLower(hash), true
		}
	}
	return "", false
}

// ApplyToDir downloads, verifies, and seamlessly replaces matching agysw binaries in targetDir.
// Returns the list of updated binary paths.
func ApplyToDir(info *Info, targetDir string) ([]string, error) {
	archive, err := DownloadVerified(info)
	if err != nil {
		return nil, err
	}
	return ExtractAndReplace(archive, info.AssetName, targetDir)
}

// ExtractAndReplace extracts binaries from a verified .zip or .tar.gz archive and swaps them atomically.
func ExtractAndReplace(archive []byte, assetName, targetDir string) ([]string, error) {
	files, err := extractBinaries(archive, assetName)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no agysw binaries found inside %s", assetName)
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, err
	}

	var updated []string
	for name, content := range files {
		dest := filepath.Join(targetDir, name)
		if err := replaceBinaryAtomic(dest, content); err != nil {
			return updated, fmt.Errorf("replace %s: %w", name, err)
		}
		updated = append(updated, dest)
	}
	return updated, nil
}

func extractBinaries(archive []byte, assetName string) (map[string][]byte, error) {
	allowed := map[string]bool{
		"agysw":          true,
		"agysw.exe":      true,
		"agysw-tray":     true,
		"agysw-tray.exe": true,
	}
	out := make(map[string][]byte)
	lower := strings.ToLower(assetName)

	switch {
	case strings.HasSuffix(lower, ".zip"):
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, fmt.Errorf("open zip: %w", err)
		}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			base := filepath.Base(f.Name)
			if !allowed[base] {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			data, err := io.ReadAll(io.LimitReader(rc, 64<<20))
			_ = rc.Close()
			if err != nil {
				return nil, err
			}
			out[base] = data
		}
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(bytes.NewReader(archive))
		if err != nil {
			return nil, fmt.Errorf("open gzip: %w", err)
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			hdr, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("read tar: %w", err)
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			base := filepath.Base(hdr.Name)
			if !allowed[base] {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(tr, 64<<20))
			if err != nil {
				return nil, err
			}
			out[base] = data
		}
	default:
		return nil, fmt.Errorf("unsupported archive format: %s", assetName)
	}
	return out, nil
}

// replaceBinaryAtomic swaps dest safely even if dest is currently executing on Windows
// (Windows permits renaming a running .exe to .old before moving the new binary into place).
func replaceBinaryAtomic(dest string, content []byte) error {
	dir := filepath.Dir(dest)
	tmp, err := os.CreateTemp(dir, ".agysw-upd-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, 0o755)

	oldPath := dest + ".old"
	_ = os.Remove(oldPath)

	hadOld := false
	if _, err := os.Stat(dest); err == nil {
		if err := os.Rename(dest, oldPath); err != nil {
			return fmt.Errorf("move active binary aside: %w", err)
		}
		hadOld = true
	}

	if err := os.Rename(tmpPath, dest); err != nil {
		if hadOld {
			_ = os.Rename(oldPath, dest)
		}
		return fmt.Errorf("install new binary: %w", err)
	}
	cleanupTmp = false

	// Best-effort cleanup immediately; on Windows if old binary is still running, CleanupOld removes it on next boot.
	_ = os.Remove(oldPath)
	return nil
}

// CleanupOld removes leftover .old binaries from a previous seamless Windows self-update.
func CleanupOld(dir string) {
	if dir == "" {
		return
	}
	for _, name := range []string{"agysw.exe.old", "agysw-tray.exe.old", "agysw.old", "agysw-tray.old"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
}
