// Package selfupdate provides dependency-free self-update support for Go CLI
// applications that publish platform-specific binaries as GitHub releases.
//
// The package downloads a release asset into the directory of the running
// executable and replaces the executable only after the download and optional
// validation complete.
// Applications should publish one executable asset containing the platform and
// architecture in its name, for example app_v1.2.3_linux_amd64.
package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// DefaultRepository is the GitHub repository where this library is developed
// and published. Applications normally provide their own repository in Config.
const DefaultRepository = "sig9org/selfupdate-go"

// Config configures an Updater. Repository is required and must be in the
// owner/repository form used by GitHub. HTTPClient and Executable are optional;
// they are useful for tests and applications with custom networking or binary
// locations. GOOS and GOARCH default to the running platform.
type Config struct {
	Repository string
	HTTPClient *http.Client
	Executable string
	GOOS       string
	GOARCH     string
	Validator  Validator
}

// Updater checks GitHub releases and replaces an executable when a newer
// release is available.
type Updater struct {
	config Config
}

// New returns an updater for a GitHub repository.
func New(config Config) (*Updater, error) {
	config.Repository = strings.Trim(strings.TrimSpace(config.Repository), "/")
	parts := strings.Split(config.Repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("selfupdate: invalid GitHub repository %q", config.Repository)
	}
	if config.HTTPClient == nil {
		config.HTTPClient = http.DefaultClient
	}
	if config.GOOS == "" {
		config.GOOS = runtime.GOOS
	}
	if config.GOARCH == "" {
		config.GOARCH = runtime.GOARCH
	}
	return &Updater{config: config}, nil
}

// Result describes an update check. Updated is true only when the executable
// was replaced. LatestVersion is the release tag returned by GitHub.
type Result struct {
	Updated        bool
	CurrentVersion string
	LatestVersion  string
}

// Update checks the latest GitHub release and replaces the configured
// executable when it is newer than currentVersion. A blank currentVersion or
// the value "dev" always permits an update. Version comparison accepts the
// common v1.2.3 and 1.2.3 forms; unparseable versions are still downloadable.
func (u *Updater) Update(ctx context.Context, currentVersion string) (Result, error) {
	release, err := u.latestRelease(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("selfupdate: detect latest release: %w", err)
	}
	result := Result{CurrentVersion: currentVersion, LatestVersion: release.TagName}
	if newer, comparable := versionIsNewer(release.TagName, currentVersion); comparable && !newer {
		return result, nil
	}
	asset, err := release.asset(u.config.GOOS, u.config.GOARCH)
	if err != nil {
		return result, err
	}
	executable := u.config.Executable
	if executable == "" {
		executable, err = os.Executable()
		if err != nil {
			return result, fmt.Errorf("selfupdate: locate running executable: %w", err)
		}
	}
	if err := u.replaceExecutable(ctx, executable, asset, release.Assets); err != nil {
		return result, fmt.Errorf("selfupdate: update failed: %w", err)
	}
	result.Updated = true
	return result, nil
}

type release struct {
	TagName string         `json:"tag_name"`
	Assets  []ReleaseAsset `json:"assets"`
}

// ReleaseAsset identifies a file attached to a GitHub release.
type ReleaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

func (u *Updater) latestRelease(ctx context.Context) (release, error) {
	url := "https://api.github.com/repos/" + u.config.Repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := u.config.HTTPClient.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release{}, fmt.Errorf("GitHub returned status %s", resp.Status)
	}
	var result release
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return release{}, err
	}
	return result, nil
}

func (r release) asset(goos, goarch string) (ReleaseAsset, error) {
	platform := "_" + goos + "_" + goarch
	for _, candidate := range r.Assets {
		if strings.Contains(candidate.Name, platform) && candidate.URL != "" {
			return candidate, nil
		}
	}
	return ReleaseAsset{}, fmt.Errorf("selfupdate: no release asset for %s/%s", goos, goarch)
}

func (u *Updater) replaceExecutable(ctx context.Context, executable string, asset ReleaseAsset, assets []ReleaseAsset) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	resp, err := u.config.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned status %s", resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(executable), ".selfupdate-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		return err
	}
	if u.config.Validator != nil {
		if err := u.config.Validator.Validate(ctx, u.config.HTTPClient, asset, tmp, assets); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, executable)
}

func versionIsNewer(latest, current string) (newer, comparable bool) {
	l, lok := parseVersion(latest)
	c, cok := parseVersion(current)
	if !lok || !cok {
		return false, false
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i], true
		}
	}
	return false, true
}

func parseVersion(value string) ([3]int, bool) {
	var result [3]int
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	value = strings.SplitN(value, "+", 2)[0]
	value = strings.SplitN(value, "-", 2)[0]
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return result, false
	}
	for i, part := range parts {
		if part == "" {
			return result, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return result, false
		}
		result[i] = n
	}
	return result, true
}

// IsNotModified reports whether an update result means that the current
// executable was already at least as new as the latest release.
func (r Result) IsNotModified() bool { return !r.Updated && r.LatestVersion != "" }
