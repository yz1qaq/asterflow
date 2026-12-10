// Package study serves the portable classroom included in the release binary.
package study

import "embed"

//go:embed site
var Files embed.FS
