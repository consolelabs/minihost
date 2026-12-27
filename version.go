// Package minihost says the version of the product. The file VERSION is the one place for it: build.sh, release.sh and the CLI read it.
package minihost

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var file string

// Version is MAJOR.MINOR.PATCH, such as 1.0.0.
var Version = strings.TrimSpace(file)
