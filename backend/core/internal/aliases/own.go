package aliases

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// The names here are for the client alone. No page of staff reads them, the
// audit trail does not have them, and the database keeps them sealed.
const (
	ownNamePlace       = "aliases.own_name.name"
	receiverPlace      = "aliases.receiver.name"
	receiverAboutPlace = "aliases.receiver.about"
)

const receiversMost = 200

// Own gives a client the private names of accounts and receivers.
func Own(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID) (out inside.OwnNames, err error) {
	out.Accounts, out.Receivers = map[uuid.UUID]string{}, []inside.Receiver{}
	rows, err := q.Query(ctx, `SELECT account_id, name FROM aliases.own_name WHERE client_id = $1`, client)
	if err != nil {
		return out, err
	}
	type line struct {
		ID          uuid.UUID
		Name, About []byte
	}
	named, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l line, err error) { return l, r.Scan(&l.ID, &l.Name) })
	if err != nil {
		return out, err
	}
	for _, l := range named {
		t, err := k.Open(ctx, ownNamePlace, client.String()+l.ID.String(), l.Name)
		if err != nil {
			return out, err
		}
		out.Accounts[l.ID] = t.Reveal()
	}
	if rows, err = q.Query(ctx, `SELECT id, name, about FROM aliases.receiver WHERE client_id = $1 ORDER BY id`, client); err != nil {
		return out, err
	}
	saved, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l line, err error) { return l, r.Scan(&l.ID, &l.Name, &l.About) })
	if err != nil {
		return out, err
	}
	for _, l := range saved {
		name, err := k.Open(ctx, receiverPlace, l.ID.String(), l.Name)
		if err != nil {
			return out, err
		}
		about, err := k.Open(ctx, receiverAboutPlace, l.ID.String(), l.About)
		if err != nil {
			return out, err
		}
		r := inside.Receiver{}
		if err := json.Unmarshal([]byte(about.Reveal()), &r); err != nil {
			return out, err
		}
		r.ID, r.Name = l.ID, name.Reveal()
		out.Receivers = append(out.Receivers, r)
	}
	return out, nil
}

// NameAccount gives an own account a name, or takes it away with an empty one.
func NameAccount(ctx context.Context, tx pgx.Tx, k *personal.Keys, client, account uuid.UUID, name string) error {
	if name == "" {
		_, err := tx.Exec(ctx, `DELETE FROM aliases.own_name WHERE client_id = $1 AND account_id = $2`, client, account)
		return err
	}
	if err := nameFits(&name); err != nil {
		return err
	}
	own, err := accounts.Alone(ctx, tx, client)
	if err != nil {
		return err
	}
	for _, b := range own {
		if b.ID == account {
			sealed, err := k.Seal(ownNamePlace, client.String()+account.String(), personal.New(name))
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO aliases.own_name (client_id, account_id, name) VALUES ($1, $2, $3) ON CONFLICT (client_id, account_id) DO UPDATE SET name = excluded.name`, client, account, sealed)
			return err
		}
	}
	return record.NotFound
}

func nameFits(name *string) error {
	if err := record.Texts(map[string]*string{"name": name}); err != nil {
		return err
	}
	if len([]rune(*name)) > 40 {
		return httpapi.Wrong("name", "too_long", "a name has at most 40 signs")
	}
	return nil
}

// SaveReceiver keeps somebody who gets money again. The same receiver gets the
// new name.
func SaveReceiver(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, r inside.Receiver) (uuid.UUID, error) {
	if err := nameFits(&r.Name); err != nil {
		return uuid.Nil, err
	}
	if (r.Alias == "") == (r.Number == "") || len(r.Alias) > 200 || len(r.Number) > 60 || len(r.Shown) > 200 {
		return uuid.Nil, httpapi.Wrong("alias", "field_wrong", "a receiver has an alias or an account number")
	}
	same := k.SearchValue(receiverAboutPlace, r.Alias+"\n"+r.Bank.String()+"\n"+r.Number)
	name := r.Name
	r.Name, r.ID = "", uuid.Nil
	about, err := json.Marshal(r)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310108, hashtext($1::text))`, client.String()); err != nil {
		return uuid.Nil, err
	}
	var id *uuid.UUID
	var many int
	if err := tx.QueryRow(ctx, `SELECT (SELECT id FROM aliases.receiver WHERE client_id = $1 AND same = $2), (SELECT count(*) FROM aliases.receiver WHERE client_id = $1)`, client, same).Scan(&id, &many); err != nil {
		return uuid.Nil, err
	}
	if id == nil {
		if many >= receiversMost {
			return uuid.Nil, problem("receivers_most", "so many receivers cannot be kept; take one out first")
		}
		key, err := uuid.NewV7()
		if err != nil {
			return uuid.Nil, err
		}
		id = &key
	}
	sealedName, err := k.Seal(receiverPlace, id.String(), personal.New(name))
	if err != nil {
		return uuid.Nil, err
	}
	sealedAbout, err := k.Seal(receiverAboutPlace, id.String(), personal.New(string(about)))
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO aliases.receiver (id, client_id, name, about, same) VALUES ($1, $2, $3, $4, $5) ON CONFLICT (client_id, same) DO UPDATE SET name = excluded.name`, *id, client, sealedName, sealedAbout, same)
	return *id, err
}

// RemoveReceiver forgets one.
func RemoveReceiver(ctx context.Context, tx pgx.Tx, client, id uuid.UUID) error {
	done, err := tx.Exec(ctx, `DELETE FROM aliases.receiver WHERE id = $1 AND client_id = $2`, id, client)
	if err == nil && done.RowsAffected() == 0 {
		err = record.NotFound
	}
	return err
}
