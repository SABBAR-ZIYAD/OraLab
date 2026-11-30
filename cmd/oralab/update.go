package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

const (
	githubRepository = "SABBAR-ZIYAD/OraLab"
	updateTimeout    = 2 * time.Minute
)

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type updateManager interface {
	LatestRelease(ctx context.Context) (githubRelease, error)
	Download(ctx context.Context, url string) ([]byte, error)
	ExecutablePath() (string, error)
}

type defaultUpdateManager struct {
	client *http.Client
}

func newDefaultUpdateManager() *defaultUpdateManager {
	return &defaultUpdateManager{
		client: &http.Client{Timeout: 60 * time.Second},
	}
}

func (m *defaultUpdateManager) LatestRelease(ctx context.Context) (githubRelease, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", githubRepository)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return githubRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OraLab-Updater")

	resp, err := m.client.Do(req)
	if err != nil {
		return githubRelease{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return githubRelease{}, fmt.Errorf("GitHub API returned status %s", resp.Status)
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return githubRelease{}, err
	}
	return release, nil
}

func (m *defaultUpdateManager) Download(ctx context.Context, downloadURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", "OraLab-Updater")

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with status %s", resp.Status)
	}

	return io.ReadAll(resp.Body)
}

func (m *defaultUpdateManager) ExecutablePath() (string, error) {
	execPath, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(execPath)
}

func (a app) v2Update(args []string) int {
	checkOnly := false
	for _, arg := range args {
		if arg == "--check" {
			checkOnly = true
		} else {
			fmt.Fprintf(a.stderr, "oralab: unknown update option %q\nusage: oralab update [--check]\n", arg)
			return 2
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()

	mgr := newDefaultUpdateManager()
	return a.executeUpdate(ctx, mgr, checkOnly)
}

func (a app) executeUpdate(ctx context.Context, mgr updateManager, checkOnly bool) int {
	fmt.Fprintln(a.stdout, "Checking for latest OraLab release...")
	release, err := mgr.LatestRelease(ctx)
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: failed to check for releases: %v\n", err)
		return 1
	}

	latestVersion := strings.TrimPrefix(release.TagName, "v")
	currentVersion := strings.TrimPrefix(version, "v")

	displayCurrent := version
	if displayCurrent != "dev" && !strings.HasPrefix(displayCurrent, "v") {
		displayCurrent = "v" + displayCurrent
	}
	displayLatest := release.TagName
	if !strings.HasPrefix(displayLatest, "v") {
		displayLatest = "v" + displayLatest
	}

	if currentVersion != "dev" && currentVersion == latestVersion {
		fmt.Fprintf(a.stdout, "OraLab is already up to date (%s). Nothing to update.\n", displayCurrent)
		return 0
	}

	if checkOnly {
		fmt.Fprintf(a.stdout, "A new version of OraLab is available: %s (current: %s)\nRun 'oralab update' to upgrade.\n", displayLatest, displayCurrent)
		return 0
	}

	fmt.Fprintf(a.stdout, "Found new version %s (current: %s). Updating...\n", displayLatest, displayCurrent)

	osName := runtime.GOOS
	arch := runtime.GOARCH
	if arch != "amd64" {
		fmt.Fprintf(a.stderr, "oralab update: unsupported architecture: %s\n", arch)
		return 1
	}

	extension := "tar.gz"
	if osName == "windows" {
		extension = "zip"
	}

	assetName := fmt.Sprintf("oralab_%s_%s_%s.%s", latestVersion, osName, arch, extension)

	var binaryAsset *githubAsset
	var checksumAsset *githubAsset
	for i := range release.Assets {
		asset := &release.Assets[i]
		if asset.Name == assetName {
			binaryAsset = asset
		} else if asset.Name == "checksums.txt" {
			checksumAsset = asset
		}
	}

	if binaryAsset == nil {
		fmt.Fprintf(a.stderr, "oralab update: release %s does not contain %s\n", release.TagName, assetName)
		return 1
	}
	if checksumAsset == nil {
		fmt.Fprintf(a.stderr, "oralab update: release %s does not contain checksums.txt\n", release.TagName)
		return 1
	}

	fmt.Fprintf(a.stdout, "Downloading %s...\n", assetName)
	archiveBytes, err := mgr.Download(ctx, binaryAsset.BrowserDownloadURL)
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: failed to download asset: %v\n", err)
		return 1
	}

	checksumBytes, err := mgr.Download(ctx, checksumAsset.BrowserDownloadURL)
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: failed to download checksums: %v\n", err)
		return 1
	}

	expectedChecksum, err := parseChecksum(string(checksumBytes), assetName)
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: %v\n", err)
		return 1
	}

	hasher := sha256.New()
	hasher.Write(archiveBytes)
	actualChecksum := hex.EncodeToString(hasher.Sum(nil))

	if !strings.EqualFold(expectedChecksum, actualChecksum) {
		fmt.Fprintf(a.stderr, "oralab update: checksum verification failed for %s\n", assetName)
		return 1
	}
	fmt.Fprintln(a.stdout, "[PASS] SHA-256 checksum verified.")

	binaryData, err := extractBinaryFromArchive(archiveBytes, osName)
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: extract failed: %v\n", err)
		return 1
	}

	currentExec, err := mgr.ExecutablePath()
	if err != nil {
		fmt.Fprintf(a.stderr, "oralab update: locate current binary: %v\n", err)
		return 1
	}

	if err := replaceExecutable(currentExec, binaryData); err != nil {
		fmt.Fprintf(a.stderr, "oralab update: replace executable failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(a.stdout, "[PASS] OraLab successfully updated to %s!\n", release.TagName)
	return 0
}

func parseChecksum(checksums, assetName string) (string, error) {
	re := regexp.MustCompile(`(?m)^([a-fA-F0-9]{64})\s+\*?` + regexp.QuoteMeta(assetName) + `$`)
	match := re.FindStringSubmatch(checksums)
	if len(match) < 2 {
		return "", fmt.Errorf("asset %s missing from checksums.txt", assetName)
	}
	return match[1], nil
}

func extractBinaryFromArchive(archiveData []byte, osName string) ([]byte, error) {
	expectedName := "oralab"
	if osName == "windows" {
		expectedName = "oralab.exe"
	}

	if osName == "windows" {
		zipReader, err := zip.NewReader(bytes.NewReader(archiveData), int64(len(archiveData)))
		if err != nil {
			return nil, err
		}
		for _, file := range zipReader.File {
			if filepath.Base(file.Name) == expectedName {
				rc, err := file.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}
		}
		return nil, fmt.Errorf("%s not found in zip archive", expectedName)
	}

	gzReader, err := gzip.NewReader(bytes.NewReader(archiveData))
	if err != nil {
		return nil, err
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if filepath.Base(header.Name) == expectedName {
			return io.ReadAll(tarReader)
		}
	}
	return nil, fmt.Errorf("%s not found in tar.gz archive", expectedName)
}

func replaceExecutable(targetPath string, newBytes []byte) error {
	dir := filepath.Dir(targetPath)

	// Create temp file in same directory to ensure atomic rename
	tempFile, err := os.CreateTemp(dir, "oralab-update-*.tmp")
	if err != nil {
		return err
	}
	tempName := tempFile.Name()
	defer func() {
		_ = os.Remove(tempName)
	}()

	if _, err := tempFile.Write(newBytes); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Chmod(0o755); err != nil {
		_ = tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}

	// On Windows, running binaries cannot be directly overwritten, but they CAN be renamed.
	if runtime.GOOS == "windows" {
		oldBackup := targetPath + ".old." + fmt.Sprintf("%d", time.Now().UnixNano())
		if err := os.Rename(targetPath, oldBackup); err != nil {
			return fmt.Errorf("failed to move running executable: %w", err)
		}
		defer func() {
			_ = os.Remove(oldBackup)
		}()

		if err := os.Rename(tempName, targetPath); err != nil {
			// Roll back
			_ = os.Rename(oldBackup, targetPath)
			return fmt.Errorf("failed to install new executable: %w", err)
		}
		return nil
	}

	// Unix atomic replace
	if err := os.Rename(tempName, targetPath); err != nil {
		return err
	}
	return nil
}
