package clients

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which clients an office still has.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	return listing.Count(ctx, q, office,
		listing.Left{One: "client", Many: "clients", From: `clients.client WHERE office_id = $1 AND kind IN ('person', 'company') AND status IN ('pending', 'active')`},
		listing.Left{One: "group or center", Many: "groups and centers", From: `clients.client WHERE office_id = $1 AND kind IN ('group', 'center') AND status IN ('pending', 'active')`})
}
