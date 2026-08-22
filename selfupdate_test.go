package selfupdate

import (
	"context"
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
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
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
