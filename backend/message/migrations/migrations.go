// Package migrations holds the database changes of the message program. A file
// that was released is never edited; a new one is added.
package migrations

import (
	"embed"

	"binascore.local/backend/platform/database"
)

//go:embed *.sql
var files embed.FS

// Sets gives all steps of the message program in their order.
func Sets() []database.Set {
	return []database.Set{database.PlatformSet(), {Name: "message", Files: files}}
}
