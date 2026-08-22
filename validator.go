package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Validator verifies a downloaded release asset before it replaces the
// running executable. Implementations must not modify file. The file is
// positioned at the beginning when Validate is called.
type Validator interface {
	Validate(ctx context.Context, client *http.Client, asset ReleaseAsset, file io.ReadSeeker, assets []ReleaseAsset) error
}

// SHA256Validator verifies an asset using a checksum file from the same
// GitHub release. By default, the release asset named "checksums.txt" is
// used. It may contain entries for multiple binaries. Set AssetName to use a
// different fixed filename such as "SHA256SUMS". AssetSuffix is retained for
// compatibility and uses the old per-binary naming scheme when AssetName is
// empty. The matching line must contain the SHA-256 digest followed by the
// exact binary name, for example: "<64 hex characters>  tool_linux_amd64".
type SHA256Validator struct {
	AssetName   string
	AssetSuffix string
}

// Validate implements Validator.
func (v SHA256Validator) Validate(ctx context.Context, client *http.Client, asset ReleaseAsset, file io.ReadSeeker, assets []ReleaseAsset) error {
	validationAssetName := v.AssetName
	if validationAssetName == "" && v.AssetSuffix != "" {
		validationAssetName = asset.Name + v.AssetSuffix
	}
	if validationAssetName == "" {
		validationAssetName = "checksums.txt"
	}
	checksumAsset, err := findValidationAssetName(validationAssetName, assets)
	if err != nil {
		return err
	}
	contents, err := downloadValidationAsset(ctx, client, checksumAsset)
	if err != nil {
		return err
	}
	want, err := parseChecksum(contents, asset.Name)
	if err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("selfupdate: rewind binary for checksum: %w", err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("selfupdate: calculate SHA-256: %w", err)
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("selfupdate: SHA-256 mismatch for %q", asset.Name)
	}
	return nil
}

// Ed25519Validator verifies an asset using a detached Ed25519 signature from
// the same GitHub release. The signature asset must be named exactly
// asset.Name plus SigSuffix. Signatures may be raw 64-byte Ed25519 signatures
// or standard-base64 encoded signatures.
type Ed25519Validator struct {
	PublicKey ed25519.PublicKey
	SigSuffix string
}

// Validate implements Validator.
func (v Ed25519Validator) Validate(ctx context.Context, client *http.Client, asset ReleaseAsset, file io.ReadSeeker, assets []ReleaseAsset) error {
	if len(v.PublicKey) != ed25519.PublicKeySize {
		return fmt.Errorf("selfupdate: invalid Ed25519 public key length %d", len(v.PublicKey))
	}
	suffix := v.SigSuffix
	if suffix == "" {
		suffix = ".sig"
	}
	signatureAsset, err := findValidationAssetName(asset.Name+suffix, assets)
	if err != nil {
		return err
	}
	signature, err := downloadValidationAsset(ctx, client, signatureAsset)
	if err != nil {
		return err
	}
	signature = decodeSignature(signature)
	if len(signature) != ed25519.SignatureSize {
		return fmt.Errorf("selfupdate: invalid Ed25519 signature length %d", len(signature))
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("selfupdate: rewind binary for signature: %w", err)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return fmt.Errorf("selfupdate: read binary for signature: %w", err)
	}
	if !ed25519.Verify(v.PublicKey, data, signature) {
		return fmt.Errorf("selfupdate: Ed25519 signature mismatch for %q", asset.Name)
	}
	return nil
}

func findValidationAssetName(want string, assets []ReleaseAsset) (ReleaseAsset, error) {
	for _, candidate := range assets {
		if candidate.Name == want && candidate.URL != "" {
			return candidate, nil
		}
	}
	return ReleaseAsset{}, fmt.Errorf("selfupdate: validation asset %q is missing", want)
}

func downloadValidationAsset(ctx context.Context, client *http.Client, asset ReleaseAsset) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: download validation asset %q: %w", asset.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("selfupdate: validation asset %q returned status %s", asset.Name, resp.Status)
	}
	contents, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("selfupdate: read validation asset %q: %w", asset.Name, err)
	}
	return contents, nil
}

func parseChecksum(contents []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(contents), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == assetName && len(fields[0]) == sha256.Size*2 {
			if _, err := hex.DecodeString(fields[0]); err == nil {
				return strings.ToLower(fields[0]), nil
			}
		}
	}
	return "", fmt.Errorf("selfupdate: checksum file does not contain a valid entry for %q", assetName)
}

func decodeSignature(signature []byte) []byte {
	trimmed := strings.TrimSpace(string(signature))
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
		return decoded
	}
	return signature
}

var _ Validator = SHA256Validator{}
var _ Validator = Ed25519Validator{}
