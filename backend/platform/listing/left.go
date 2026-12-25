package listing

import (
	"context"
	"fmt"

	"binascore.local/backend/platform/database"
)

// Left is something that still belongs to a record, such as the accounts of an
// office. From gives it, with the key of the record as $1.
type Left struct{ One, Many, From string }

// Count says in words how much of each is there, and leaves out what is not.
func Count(ctx context.Context, q database.Querier, record any, all ...Left) (out []string, err error) {
	for _, l := range all {
		var n int
		if err := q.QueryRow(ctx, fmt.Sprintf(`SELECT count(*) FROM (SELECT FROM %s LIMIT %d) x`, l.From, MostCounted), record).Scan(&n); err != nil {
			return nil, err
		}
		switch {
		case n == 0:
		case n == 1:
			out = append(out, "1 "+l.One)
		case n == MostCounted:
			out = append(out, fmt.Sprintf("more than %d %s", MostCounted-1, l.Many))
		default:
			out = append(out, fmt.Sprintf("%d %s", n, l.Many))
		}
	}
	return out, nil
}
