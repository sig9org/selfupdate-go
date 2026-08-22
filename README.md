# selfupdate-go

[![Go Reference](https://pkg.go.dev/badge/github.com/sig9org/selfupdate-go.svg)](https://pkg.go.dev/github.com/sig9org/selfupdate-go)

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

See the [Go Reference documentation](https://pkg.go.dev/github.com/sig9org/selfupdate-go)
for the complete API and configuration details.

## License

Copyright (c) sig9org. Licensed under the MIT License.
