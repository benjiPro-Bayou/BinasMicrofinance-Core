// Package migrations holds the database changes of the core program. A file
// that was released is never edited; a new one is added. Each file must also
// work with the release before it, because both run together for a moment.
package migrations

import (
	"embed"

	"binascore.local/backend/platform/database"
)

//go:embed *.sql
var files embed.FS

// Sets gives all steps of the core program in their order.
func Sets() []database.Set {
	return []database.Set{database.PlatformSet(), {Name: "core", Files: files}}
}
