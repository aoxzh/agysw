package updater

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestIsNewer(t *testing.T) {
	cases := []struct {
		cur, lat string
		want     bool
	}{
		{"0.1.0", "0.2.0", true},
		{"v0.1.0", "v0.1.1", true},
		{"0.2.0", "0.2.0", false},
		{"0.2.1", "0.2.0", false},
		{"1.0.0", "0.9.9", false},
		{"dev", "0.2.0", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.cur, tc.lat); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestValidateDownloadURL(t *testing.T) {
	if err := ValidateDownloadURL("https://github.com/aoxzh/agysw/releases/download/v0.2.0/agysw-0.2.0-windows-amd64.zip"); err != nil {
		t.Fatalf("expected valid release URL to pass: %v", err)
	}
	if err := ValidateDownloadURL("https://evil.example.com/agysw.zip"); err == nil {
		t.Fatalf("expected untrusted host to be rejected")
	}
	if err := ValidateDownloadURL("http://github.com/aoxzh/agysw/releases/download/v0.2.0/agysw.zip"); err == nil {
		t.Fatalf("expected non-HTTPS URL to be rejected")
	}
}

func TestCheckDownloadVerifyAndReplace(t *testing.T) {
	// Build a fake zip archive containing agysw.exe & agysw-tray.exe
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	for name, body := range map[string]string{
		"agysw.exe":      "NEW-CLI-BINARY",
		"agysw-tray.exe": "NEW-TRAY-BINARY",
		"README.md":      "ignored",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()
	zipBytes := zbuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	sumLine := hex.EncodeToString(sum[:]) + "  agysw-0.2.0-windows-amd64.zip\n"

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v0.2.0",
				HTMLURL: srv.URL + "/releases/v0.2.0",
				Assets: []githubAsset{
					{Name: "agysw-0.2.0-windows-amd64.zip", BrowserDownloadURL: srv.URL + "/dl/win.zip"},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: srv.URL + "/dl/SHA256SUMS.txt"},
				},
			})
		case "/dl/win.zip":
			_, _ = w.Write(zipBytes)
		case "/dl/SHA256SUMS.txt":
			_, _ = w.Write([]byte(sumLine))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	info, err := CheckWithEndpoint("0.1.0", srv.URL+"/latest", "windows", "amd64", false)
	if err != nil {
		t.Fatalf("CheckWithEndpoint failed: %v", err)
	}
	if !info.Available || info.LatestVersion != "0.2.0" {
		t.Fatalf("unexpected info: %+v", info)
	}

	archive, err := downloadVerifiedInternal(info, false)
	if err != nil {
		t.Fatalf("downloadVerifiedInternal failed: %v", err)
	}

	targetDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(targetDir, "agysw.exe"), []byte("OLD-CLI"), 0o755)
	_ = os.WriteFile(filepath.Join(targetDir, "agysw-tray.exe"), []byte("OLD-TRAY"), 0o755)

	updated, err := ExtractAndReplace(archive, info.AssetName, targetDir)
	if err != nil {
		t.Fatalf("ExtractAndReplace failed: %v", err)
	}
	if len(updated) != 2 {
		t.Fatalf("expected 2 binaries updated, got %v", updated)
	}
	gotCLI, _ := os.ReadFile(filepath.Join(targetDir, "agysw.exe"))
	if string(gotCLI) != "NEW-CLI-BINARY" {
		t.Fatalf("agysw.exe content = %q, want NEW-CLI-BINARY", gotCLI)
	}
}

func TestValidateExecutableHeader(t *testing.T) {
	if err := ValidateExecutableHeader("agysw.exe", []byte("MZ\x90\x00")); err != nil {
		t.Fatalf("valid PE should pass: %v", err)
	}
	if err := ValidateExecutableHeader("agysw.exe", []byte("<html>404</html>")); err == nil {
		t.Fatalf("HTML masquerading as exe must fail")
	}
	if err := ValidateExecutableHeader("agysw", []byte{0x7f, 'E', 'L', 'F'}); err != nil {
		t.Fatalf("valid ELF should pass: %v", err)
	}
	if err := ValidateExecutableHeader("agysw", []byte{0xcf, 0xfa, 0xed, 0xfe}); err != nil {
		t.Fatalf("valid Mach-O 64-bit should pass: %v", err)
	}
	if err := ValidateExecutableHeader("agysw", []byte("plain text")); err == nil {
		t.Fatalf("plain text masquerading as Unix binary must fail")
	}
}
