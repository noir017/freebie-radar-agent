// Package guide embeds the review rules printed by `fradar guide`, so an agent
// that may only run fradar can still read them.
package guide

import _ "embed"

// Text is the review guide (Markdown).
//
//go:embed guide.md
var Text string
