// Package schema holds the published schemas, for the code that checks its output against them.
package schema

import _ "embed"

// Feed is schema/feed.schema.json.
//
//go:embed feed.schema.json
var Feed []byte
