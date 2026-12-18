// Package snippet embeds the browser snippet served at GET /s.js.
package snippet

import _ "embed"

// JS is the source of s.js. It is served as is: no build step.
//
//go:embed s.js
var JS []byte
