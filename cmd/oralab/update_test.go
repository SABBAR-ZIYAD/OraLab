package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type mockUpdateManager struct {
	release   githubRelease
	downloads map[string][]byte
	execPath  string
}

func (m *mockUpdateManager) LatestRelease(ctx context.Context) (githubRelease, error) {
	return m.release, nil
}

func (m *mockUpdateManager) Download(ctx context.Context, url string) ([]byte, error) {
	data, ok := m.downloads[url]
	if !ok {
		return nil, fmt.Errorf("not found: %s", url)
	}
	return data, nil
}

func (m *mockUpdateManager) ExecutablePath() (string, error) {
	return m.execPath, nil
}

func createZip(filename string, content []byte) ([]byte, error) {
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)
	w, err := zw.Create(filename)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(content); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func createTarGz(filename string, content []byte) ([]byte, error) {
	buf := new(bytes.Buffer)
	gw := gzip.NewWriter(buf)
	tw := tar.NewWriter(gw)
	header := &tar.Header{
		Name: filename,
		Mode: 0o755,
		Size: int64(len(content)),
	}
	if err := tw.WriteHeader(header); err != nil {
		return nil, err
	}
	if _, err := tw.Write(content); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func TestUpdateCheckOnly(t *testing.T) {
	var stdout, stderr bytes.Buffer
	a := app{stdout: &stdout, stderr: &stderr}

	mgr := &mockUpdateManager{
		release: githubRelease{
			TagName: "v2.1.0",
		},
	}

	code := a.executeUpdate(context.Background(), mgr, true)
	if code != 0 {
		t.Fatalf("expected code 0, got %d. stderr: %s", code, stderr.String())
	}

	if !strings.Contains(stdout.String(), "A new version of OraLab is available: v2.1.0") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}

func TestUpdateExecution(t *testing.T) {
	tempDir := t.TempDir()
	targetBinary := filepath.Join(tempDir, "oralab.exe")
	if err := os.WriteFile(targetBinary, []byte("old-binary-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	osName := runtime.GOOS
	arch := runtime.GOARCH

	var archiveBytes []byte
	var assetName string
	newBinaryContent := []byte("new-binary-content-v2.1.0")

	if osName == "windows" {
		assetName = fmt.Sprintf("oralab_2.1.0_%s_%s.zip", osName, arch)
		var err error
		archiveBytes, err = createZip("oralab.exe", newBinaryContent)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		assetName = fmt.Sprintf("oralab_2.1.0_%s_%s.tar.gz", osName, arch)
		var err error
		archiveBytes, err = createTarGz("oralab", newBinaryContent)
		if err != nil {
			t.Fatal(err)
		}
	}

	hasher := sha256.New()
	hasher.Write(archiveBytes)
	hashStr := hex.EncodeToString(hasher.Sum(nil))
	checksumContent := fmt.Sprintf("%s  %s\n", hashStr, assetName)

	mgr := &mockUpdateManager{
		release: githubRelease{
			TagName: "v2.1.0",
			Assets: []githubAsset{
				{Name: assetName, BrowserDownloadURL: "https://example.com/asset"},
				{Name: "checksums.txt", BrowserDownloadURL: "https://example.com/checksums"},
			},
		},
		downloads: map[string][]byte{
			"https://example.com/asset":     archiveBytes,
			"https://example.com/checksums": []byte(checksumContent),
		},
		execPath: targetBinary,
	}

	var stdout, stderr bytes.Buffer
	a := app{stdout: &stdout, stderr: &stderr}

	code := a.executeUpdate(context.Background(), mgr, false)
	if code != 0 {
		t.Fatalf("expected code 0, got %d. stderr: %s", code, stderr.String())
	}

	updatedContent, err := os.ReadFile(targetBinary)
	if err != nil {
		t.Fatal(err)
	}
	if string(updatedContent) != string(newBinaryContent) {
		t.Fatalf("expected %q, got %q", newBinaryContent, updatedContent)
	}
}
