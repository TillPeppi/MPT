// Package db enthält die SQL-Migrationen (goose) und die Abfragen für sqlc.
package db

import "embed"

// Migrations sind in das Binary eingebettet, damit das Deployment keine SQL-Dateien braucht.
//
//go:embed migrations/*.sql
var Migrations embed.FS
