package organisation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

const startColor = "#1f5fbf"

// Theme is open to everybody, because the sign in page shows it.
func Theme(ctx context.Context, q database.Querier) (coreapi.Theme, error) {
	t := coreapi.Theme{Color: startColor}
	i, err := store.Institution(ctx, q)
	if err != nil {
		return t, err
	}
	t.Name = i.Name
	err = q.QueryRow(ctx, `SELECT color, logo, version FROM organisation.theme`).Scan(&t.Color, &t.Logo, &t.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return t, err
}

// themeKept is what the audit trail keeps: the picture itself is too large.
type themeKept struct {
	Version int    `json:"version"`
	Color   string `json:"color"`
	Logo    string `json:"logo,omitempty"`
}

func SaveTheme(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.ThemeInput) (int, error) {
	in.Color = strings.ToLower(in.Color)
	if in.Logo != nil && !isPicture(*in.Logo) {
		return 0, httpapi.Wrong("logo", "picture_wrong", "this is not a PNG, JPEG or WebP picture")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.theme"}, in.Version, func() (*themeKept, error) {
		t, err := Theme(ctx, tx)
		if err != nil || t.Version == 0 {
			return nil, err
		}
		k := themeKept{Version: t.Version, Color: t.Color}
		if t.Logo != nil {
			sum := sha256.Sum256([]byte(*t.Logo))
			k.Logo = "picture " + hex.EncodeToString(sum[:6])
		}
		return &k, nil
	}, func() error {
		return record.Write(ctx, tx, in.Version, `INSERT INTO organisation.theme (color, logo, change_id, version) VALUES ($1, $2, $3, $4 + 1)`,
			`UPDATE organisation.theme SET color = $1, logo = $2, change_id = $3, version = version + 1 WHERE version = $4`, in.Color, in.Logo, c.ID)
	})
}

// isPicture looks at the first bytes: the browser must not get anything else
// under the name of a picture.
func isPicture(address string) bool {
	kind, text, _ := strings.Cut(strings.TrimPrefix(address, "data:image/"), ";base64,")
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(b) < 12 {
		return false
	}
	switch kind {
	case "png":
		return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	case "jpeg":
		return bytes.HasPrefix(b, []byte("\xff\xd8\xff"))
	case "webp":
		return bytes.HasPrefix(b, []byte("RIFF")) && string(b[8:12]) == "WEBP"
	}
	return false
}
