package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpdateDownloadsAndReplacesExecutable(t *testing.T) {
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			return response(`{"tag_name":"v1.2.0","assets":[{"name":"tool_linux_amd64","browser_download_url":"https://api.github.test/asset"}]}`), nil
		}
		return response("new binary"), nil
	})}
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	u, err := New(Config{Repository: "acme/tool", HTTPClient: client, Executable: path, GOOS: "linux", GOARCH: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := u.Update(context.Background(), "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Updated || result.LatestVersion != "v1.2.0" {
		t.Fatalf("unexpected result: %+v", result)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new binary" {
		t.Fatalf("binary = %q", data)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(body string) *http.Response {
	return responseStatus(http.StatusOK, body)
}

func responseStatus(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestUpdateSkipsOlderRelease(t *testing.T) {
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return response(`{"tag_name":"v1.2.0"}`), nil
	})}
	u, err := New(Config{Repository: "acme/tool", HTTPClient: client, Executable: filepath.Join(t.TempDir(), "missing")})
	if err != nil {
		t.Fatal(err)
	}
	result, err := u.Update(context.Background(), "v1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated {
		t.Fatal("updated an equal version")
	}
}

func TestNewRejectsInvalidRepository(t *testing.T) {
	if _, err := New(Config{Repository: "invalid"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestSHA256ValidatorAcceptsMatchingChecksum(t *testing.T) {
	binary := []byte("new binary")
	digest := sha256.Sum256(binary)
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases/latest"):
			return response(`{"tag_name":"v1.2.0","assets":[{"name":"tool_linux_amd64","browser_download_url":"https://example.test/tool"},{"name":"checksums.txt","browser_download_url":"https://example.test/checksum"}]}`), nil
		case r.URL.Path == "/tool":
			return response(string(binary)), nil
		case r.URL.Path == "/checksum":
			return response(hex.EncodeToString(digest[:]) + "  tool_linux_amd64\n"), nil
		default:
			return responseStatus(http.StatusNotFound, "missing"), nil
		}
	})}
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	u, err := New(Config{Repository: "acme/tool", HTTPClient: client, Executable: path, GOOS: "linux", GOARCH: "amd64", Validator: SHA256Validator{}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := u.Update(context.Background(), "v1.1.0")
	if err != nil || !result.Updated {
		t.Fatalf("Update() = %+v, %v", result, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(binary) {
		t.Fatalf("binary = %q", got)
	}
}

func TestSHA256ValidatorRejectsMismatchWithoutReplacing(t *testing.T) {
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/releases/latest") {
			return response(`{"tag_name":"v1.2.0","assets":[{"name":"tool_linux_amd64","browser_download_url":"https://example.test/tool"},{"name":"checksums.txt","browser_download_url":"https://example.test/checksum"}]}`), nil
		}
		if r.URL.Path == "/checksum" {
			return response(strings.Repeat("0", 64) + "  tool_linux_amd64\n"), nil
		}
		return response("tampered binary"), nil
	})}
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("old binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	u, err := New(Config{Repository: "acme/tool", HTTPClient: client, Executable: path, GOOS: "linux", GOARCH: "amd64", Validator: SHA256Validator{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Update(context.Background(), "v1.1.0"); err == nil {
		t.Fatal("Update() succeeded with a mismatched checksum")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old binary" {
		t.Fatalf("existing binary was replaced: %q", got)
	}
}

func TestSHA256ValidatorUsesCustomAggregateAssetName(t *testing.T) {
	binary := []byte("custom checksum target")
	digest := sha256.Sum256(binary)
	file, err := os.CreateTemp(t.TempDir(), "binary")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Write(binary); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return response("unused\n" + hex.EncodeToString(digest[:]) + "  tool_linux_amd64\n"), nil
	})}
	err = (SHA256Validator{AssetName: "SHA256SUMS"}).Validate(context.Background(), client, ReleaseAsset{Name: "tool_linux_amd64", URL: "https://example.test/tool"}, file, []ReleaseAsset{{Name: "SHA256SUMS", URL: "https://example.test/checksums"}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEd25519ValidatorAcceptsSignature(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	binary := []byte("signed binary")
	signature := ed25519.Sign(privateKey, binary)
	file, err := os.CreateTemp(t.TempDir(), "binary")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Write(binary); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return response(string(signature)), nil
	})}
	err = (Ed25519Validator{PublicKey: publicKey}).Validate(context.Background(), client, ReleaseAsset{Name: "tool_linux_amd64", URL: "https://example.test/tool"}, file, []ReleaseAsset{{Name: "tool_linux_amd64.sig", URL: "https://example.test/signature"}})
	if err != nil {
		t.Fatal(err)
	}
}
