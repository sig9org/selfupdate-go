<p align="center">
  <img src="https://raw.githubusercontent.com/sig9org/selfupdate-go/main/assets/logo.webp" alt="selfupdate-go">
</p>

# selfupdate-go

[![Go Reference](https://pkg.go.dev/badge/github.com/sig9org/selfupdate-go.svg)](https://pkg.go.dev/github.com/sig9org/selfupdate-go)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

`selfupdate-go` is a dependency-free Go library for adding self-update support
to CLI tools that publish platform-specific binaries as GitHub release assets.
It uses the GitHub REST API and the Go standard library only; the update core
does not depend on `go-selfupdate` or a semantic-versioning package.

## Usage

```go
updater, err := selfupdate.New(selfupdate.Config{
	Repository: "acme/my-tool",
})
if err != nil {
	return err
}

result, err := updater.Update(ctx, version)
if err != nil {
	return err
}
if result.Updated {
	fmt.Printf("updated to %s\n", result.LatestVersion)
}
```

The release must contain an executable asset whose name includes
`_<GOOS>_<GOARCH>`, such as `my-tool_v1.2.3_linux_amd64` or
`my-tool_v1.2.3_windows_amd64.exe`. The asset is downloaded beside the
running executable and replaces it after the download succeeds.

## Checksum and signature verification

Validation is optional. A SHA-256 checksum can be required with a precisely
matching release asset:

```go
updater, err := selfupdate.New(selfupdate.Config{
	Repository: "acme/my-tool",
	Validator: selfupdate.SHA256Validator{
		AssetName: "checksums.txt", // this is the default
	},
})
```

The default `checksums.txt` may contain entries for every platform binary. For
`my-tool_v1.2.3_linux_amd64`, it must contain a line such as:

```text
<64 hexadecimal SHA-256 characters>  my-tool_v1.2.3_linux_amd64
```

Ed25519 detached signatures are also supported. Embed or otherwise pin the
trusted public key in the application:

```go
updater, err := selfupdate.New(selfupdate.Config{
	Repository: "acme/my-tool",
	Validator: selfupdate.Ed25519Validator{
		PublicKey: embeddedPublicKey,
		SigSuffix: ".sig", // defaults to .sig
	},
})
```

The signature asset must be named exactly `<binary>.sig` and contain either a
raw 64-byte Ed25519 signature or its standard base64 representation. Missing
or invalid validation assets cause the update to fail, and the existing
executable is not replaced. Checksum and signature files hosted in the same
GitHub release protect against accidental corruption and some tampering, but
they do not provide independent trust if the release publisher and all of its
assets are compromised. A pinned public key provides that independent trust
for Ed25519 verification.

## Preparing verification assets for a release

Create the verification files from the exact binaries that will be uploaded.
Do not rebuild or modify the binaries after creating these files.

By default, create one aggregate `checksums.txt` file. Append one line for
each binary using the same command on GNU/Linux and macOS:

```bash
: > checksums.txt
for binary in my-tool_v1.2.3_linux_amd64 my-tool_v1.2.3_darwin_arm64; do
  openssl dgst -sha256 -r "$binary" |
    awk '{sub(/^\*/, "", $2); print $1 "  " $2}' >> checksums.txt
done
```

The resulting file is uploaded as:

```text
checksums.txt
```

The file must contain the digest and the exact binary filename, separated by
whitespace:

```text
0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  my-tool_v1.2.3_linux_amd64
```

Set `AssetName` when the release uses another aggregate checksum filename:

```go
selfupdate.SHA256Validator{AssetName: "SHA256SUMS"}
// or
selfupdate.SHA256Validator{AssetName: "my-tool_v1.2.3_checksums.txt"}
```

For compatibility with older releases, `AssetSuffix` can be used instead.
For example, `AssetSuffix: ".sha256"` looks for a separate
`<binary>.sha256` asset. `AssetName` takes precedence when both fields are
set.

To create an Ed25519 signature, use a trusted signing environment and keep the
private key offline. Generate the key pair once with
`ed25519.GenerateKey(rand.Reader)`, store the raw 64-byte private key securely,
and embed the corresponding raw 32-byte public key in the application. The
following small Go program signs one binary and writes the raw 64-byte
signature expected by `Ed25519Validator`:

```go
package main

import (
	"crypto/ed25519"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: sign <private-key-file> <binary> <signature>")
		os.Exit(2)
	}
	privateKey, err := os.ReadFile(os.Args[1])
	if err != nil || len(privateKey) != ed25519.PrivateKeySize {
		panic("private key must be a raw 64-byte Ed25519 key")
	}
	binary, err := os.ReadFile(os.Args[2])
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(os.Args[3], ed25519.Sign(ed25519.PrivateKey(privateKey), binary), 0o644); err != nil {
		panic(err)
	}
}
```

Generate and protect the raw private key once, then distribute only the
corresponding raw 32-byte public key to applications. The application should
embed that public key in its source code or build artifact; it must not fetch
the key from the GitHub release. Sign every platform-specific binary and name
the signature file exactly `<binary>.sig`, for example:

```text
my-tool_v1.2.3_linux_amd64
checksums.txt
my-tool_v1.2.3_linux_amd64.sig
```

Finally, upload the binary and its verification files to the same GitHub
Release. With the GitHub CLI, an example upload is:

```bash
gh release upload v1.2.3 \
  my-tool_v1.2.3_linux_amd64 \
  checksums.txt \
  my-tool_v1.2.3_linux_amd64.sig
```

Repeat the process for every supported `GOOS/GOARCH` combination. The
checksum and signature must be generated before upload from the exact files
being published.

See the [Go Reference documentation](https://pkg.go.dev/github.com/sig9org/selfupdate-go)
for the complete API and configuration details.

## License

Copyright (c) sig9org. Licensed under the MIT License.
