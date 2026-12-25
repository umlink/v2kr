package web

import "embed"

// distFS holds the built front end. The committed bundle keeps `go build` and
// `go test` working without Node; CI rebuilds it from web/ before packaging.
//
//go:embed all:dist
var distFS embed.FS
