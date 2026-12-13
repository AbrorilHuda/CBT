package migrations

import "embed"

// FS embeds all SQL migration files so the server runs as a single self-contained binary.
//
//go:embed *.sql
var FS embed.FS
