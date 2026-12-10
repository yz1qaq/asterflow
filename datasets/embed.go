// Package datasets exposes the same examples used by the classroom and its smoke test.
package datasets

import "embed"

//go:embed backend/*.jsonl frontend/*.json
var Files embed.FS
