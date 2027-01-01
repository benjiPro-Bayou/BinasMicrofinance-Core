package devices

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Start is what the app shows before anybody signs in.
func (m *Module) Start(ctx context.Context, i *program.Institution, _ struct{}) (out inside.PhoneStart, err error) {
	theme, err := organisation.Theme(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	rule, err := Rule(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	out = inside.PhoneStart{Name: theme.Name, Color: theme.Color, OldestApp: rule.OldestApp, Test: m.Messages.ShowsCodes()}
	if theme.Logo != nil {
		out.Logo = *theme.Logo
	}
	out.Languages, out.MainLanguage, err = languages(ctx, i.Pool)
	return out, err
}

// languages are the ones of the app. The main one is in it, or the first one
// takes its place.
func languages(ctx context.Context, q database.Querier) (list []inside.PhoneLanguage, main string, err error) {
	all, home, _, err := organisation.Languages(ctx, q)
	list = []inside.PhoneLanguage{}
	for _, l := range all {
		if l.ClientApp {
			list = append(list, inside.PhoneLanguage{Code: l.Code, Name: l.OwnName})
			if main == "" || l.Code == home {
				main = l.Code
			}
		}
	}
	return list, main, err
}

func ofApp(ctx context.Context, q database.Querier, code string) (bool, error) {
	if code == "" {
		return false, nil
	}
	list, _, err := languages(ctx, q)
	for _, l := range list {
		if l.Code == code {
			return true, err
		}
	}
	return false, err
}

// Speak sets the language in which the client gets messages.
func (m *Module) Speak(ctx context.Context, i *program.Institution, in inside.PhoneSpeaks) (out inside.PhoneDone, err error) {
	if known, err := ofApp(ctx, i.Pool, in.Language); err != nil {
		return out, err
	} else if !known {
		return out, httpapi.Wrong("language", "not_offered", "the app is not offered in this language")
	}
	me, err := session(ctx, i.Pool, in.Token)
	if err != nil {
		return out, err
	}
	k, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	// A change without anything new would be an empty line in the audit trail.
	if _, _, now, err := clients.Contact(ctx, i.Pool, k, me.client); err != nil || now == in.Language {
		return inside.PhoneDone{Done: err == nil}, err
	}
	err = m.Changes(ctx, i, in.Token, nil, "devices.own.language", func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
		return clients.Speak(ctx, tx, k, c, me.client, in.Language)
	})
	out.Done = err == nil
	return out, err
}
