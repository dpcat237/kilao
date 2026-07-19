// Package migrations embeds order-svc's SQL schema migrations so they ship
// inside the binary. The embed lives here, beside the .sql files, because
// //go:embed cannot reach a parent directory; cmd/server passes FS to
// db.Migrate at startup.
package migrations

import "embed"

// FS holds the embedded golang-migrate up/down SQL files.
//
//go:embed *.sql
var FS embed.FS
