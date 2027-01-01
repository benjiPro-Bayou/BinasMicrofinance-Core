// Package migrations holds the database changes of the program for clients. A
// file that was released is never edited; a new one is added.
package migrations

import (
	"embed"

	"binascore.local/backend/platform/database"
)

//go:embed *.sql
var files embed.FS

// Sets gives all steps of the program for clients in their order.
func Sets() []database.Set {
	return []database.Set{database.PlatformSet(), {Name: "client", Files: files}}
}
