// Package db holds the SQL migrations embedded into the palla binary.
package db

import "embed"

//go:embed migrations/*.sql
var Migrations embed.FS
