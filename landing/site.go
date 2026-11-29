// Package landing holds seek's website: the landing page and the search UI
// are the same static files. They are embedded into the binary so that
// "seek serve" works offline, and the same directory deploys as-is to any
// static host.
package landing

import "embed"

//go:embed index.html styles.css app.js sample.js favicon.svg install.sh fonts
var FS embed.FS
