package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/monitoring"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// Start is what a new, empty database needs before the first start. A file
// for Ethiopia is in deploy/start; another country is another file.
type Start struct {
	organisation.Start
	Ledger      ledger.Start      `json:"ledger"`
	Numbers     numbers.Start     `json:"numbers"`
	Rules       products.Start    `json:"rules"`
	Reports     reports.Start     `json:"reports"`
	Watch       watch.Start       `json:"watch_lists"`
	Counter     counter.Start     `json:"counter"`
	Remittances remittances.Start `json:"remittances"`
	Monitoring  monitoring.Start  `json:"monitoring"`
	Authority   authority.Start   `json:"authority"`
}

// ReadStart reads a start file and refuses a field it does not know.
func ReadStart(r io.Reader) (s Start, err error) {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return s, fmt.Errorf("start file: %w", err)
	}
	if len(s.Levels) == 0 {
		return s, errors.New("start file: it needs at least one office level")
	}
	return s, nil
}

// Install fills an empty database. It runs as the owner of the database, once.
func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start) error {
	if err := organisation.Install(ctx, tx, date, s.Start); err != nil {
		return err
	}
	if err := ledger.Install(ctx, tx, date, s.Ledger); err != nil {
		return err
	}
	offices, err := organisation.OpenOffices(ctx, tx)
	if err != nil {
		return err
	}
	if err := numbers.Install(ctx, tx, date, s.Numbers, offices); err != nil {
		return err
	}
	if err := products.Install(ctx, tx, date, s.Rules); err != nil {
		return err
	}
	c, err := change.OnServer(ctx, tx, "watch.list.save", date, change.Installation)
	if err != nil {
		return err
	}
	if err := watch.Install(ctx, tx, c, s.Watch); err != nil {
		return err
	}
	if c, err = change.OnServer(ctx, tx, "counter.rule.save", date, change.Installation); err != nil {
		return err
	}
	if err := counter.Install(ctx, tx, c, s.Counter); err != nil {
		return err
	}
	if c, err = change.OnServer(ctx, tx, "remittances.rule.save", date, change.Installation); err != nil {
		return err
	}
	if err := remittances.Install(ctx, tx, c, s.Remittances); err != nil {
		return err
	}
	if c, err = change.OnServer(ctx, tx, "monitoring.rule.save", date, change.Installation); err != nil {
		return err
	}
	if err := monitoring.Install(ctx, tx, c, s.Monitoring); err != nil {
		return err
	}
	if err := reports.Install(ctx, tx, date, s.Reports); err != nil {
		return err
	}
	if c, err = change.OnServer(ctx, tx, "authority.form.save", date, change.Installation); err != nil {
		return err
	}
	return authority.Install(ctx, tx, c, s.Authority)
}
