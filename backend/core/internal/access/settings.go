package access

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// firstRules are the approved ones, until somebody changes them.
var firstRules = coreapi.SecurityRules{
	Password: coreapi.PasswordRules{Shortest: 12, Number: true, Symbol: true, NotLast: 5, EndsAfterDays: 90, OwnCodeMinutes: 10, GivenCodeHours: 24},
	Tries:    5, LockedMinutes: 30, AppNeededFor: coreapi.SecurityRulesAppNeededForNobody,
	IdleMinutes: 15, LongestHours: 10, Sessions: 2, Networks: []coreapi.Network{}, NetworksFor: coreapi.SecurityRulesNetworksForEverybody, RequestsAMinute: 120, WrongAMinute: 10, ExportToldRows: 5000,
	WorkFrom: "07:00", WorkUntil: "19:00", ReviewMonths: 3, ReviewDays: 30,
}

// rules of one institution with what is needed to use them.
type rules struct {
	coreapi.SecurityRules
	version  int
	networks []netip.Prefix
	zone     *time.Location
	language string
	readAt   time.Time
}

func (r rules) today() day.Date {
	d, _ := day.Parse(time.Now().In(r.zone).Format(time.DateOnly))
	return d
}

// moment is a time as a message shows it.
func (r rules) moment(t time.Time) string { return t.In(r.zone).Format("2 Jan 2006, 15:04") }

func (r rules) allows(origin string) bool {
	return len(r.networks) == 0 || r.known(origin)
}

// known says whether an address is in a network of the institution.
func (r rules) known(origin string) bool {
	a, err := netip.ParseAddr(origin)
	for _, n := range r.networks {
		if err == nil && n.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

func parseNetwork(text string) (netip.Prefix, error) {
	if !strings.Contains(text, "/") {
		a, err := netip.ParseAddr(text)
		if err != nil {
			return netip.Prefix{}, err
		}
		return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
	}
	p, err := netip.ParsePrefix(text)
	return p.Masked(), err
}

func readRules(ctx context.Context, q database.Querier) (r rules, err error) {
	var saved []byte
	r.SecurityRules = firstRules
	err = q.QueryRow(ctx, `SELECT version, rules FROM access.security_setting`).Scan(&r.version, &saved)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	} else if err == nil {
		// A rule that a later release adds keeps its first value.
		err = json.Unmarshal(saved, &r.SecurityRules)
	}
	if err != nil {
		return r, err
	}
	for _, n := range r.Networks {
		p, err := parseNetwork(n.Range)
		if err != nil {
			return r, err
		}
		r.networks = append(r.networks, p)
	}
	_, language, zone, err := organisation.Languages(ctx, q)
	if err != nil {
		return r, err
	}
	r.language = language
	r.zone, err = time.LoadLocation(zone)
	r.readAt = time.Now()
	return r, err
}

// rules are asked at every request, so they stay in memory for some seconds.
func (m *Module) rules(ctx context.Context, i *program.Institution) (rules, error) {
	m.mu.Lock()
	r, known := m.known[i.Code]
	m.mu.Unlock()
	if known && time.Since(r.readAt) < 5*time.Second {
		return r, nil
	}
	r, err := readRules(ctx, i.Pool)
	if err == nil {
		m.mu.Lock()
		m.known[i.Code] = r
		m.mu.Unlock()
	}
	return r, err
}

// Forget makes changed rules count at once on this server.
func (m *Module) Forget(institution string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.known, institution)
}

func (m *Module) Settings(ctx context.Context, i *program.Institution, v Visitor) (coreapi.SecuritySettings, error) {
	r, err := readRules(ctx, i.Pool)
	if err != nil {
		return coreapi.SecuritySettings{}, err
	}
	s := coreapi.SecuritySettings{Version: r.version, Rules: r.SecurityRules, YourAddress: v.Origin}
	return s, i.Pool.QueryRow(ctx, `
		SELECT count(*), count(p.app), count(*) FILTER (WHERE p.locked_until > clock_timestamp()),
			(SELECT count(*) FROM access.session s WHERE s.ended_at IS NULL AND s.step <> 'code' AND s.ends_at > clock_timestamp()
				AND s.last_at > clock_timestamp() - make_interval(mins => $1))
		FROM access.user_account u JOIN access.proof p ON p.user_id = u.id WHERE u.status = 'active' AND u.kind = 'person'`, r.IdleMinutes).
		Scan(&s.Numbers.Users, &s.Numbers.WithApp, &s.Numbers.Locked, &s.Numbers.SignedIn)
}

func SaveSettings(ctx context.Context, tx pgx.Tx, c change.Record, v Visitor, in coreapi.SecuritySettingsInput) (int, error) {
	next := rules{SecurityRules: in.Rules}
	for n := range next.Networks {
		w := &next.Networks[n]
		at := "rules.networks." + strconv.Itoa(n) + "."
		if err := record.Texts(map[string]*string{at + "name": &w.Name}); err != nil {
			return 0, err
		}
		p, err := parseNetwork(strings.TrimSpace(w.Range))
		if err != nil {
			return 0, httpapi.Wrong(at+"range", "network_wrong", "write a network such as 10.1.0.0/16")
		}
		w.Range = p.String()
		next.networks = append(next.networks, p)
	}
	if next.WorkFrom >= next.WorkUntil {
		return 0, httpapi.Wrong("rules.work_until", "hours_wrong", "write hours like 07:00 and 19:00, the first one earlier")
	}
	if len(next.networks) == 0 {
		used := false
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM access.role WHERE known_network AND status = 'active')`).Scan(&used); err != nil {
			return 0, err
		}
		if used {
			return 0, httpapi.Wrong("rules.networks", "networks_used", "a role counts only in a network of the institution")
		}
	}
	if !next.allows(v.Origin) {
		return 0, httpapi.Wrong("rules.networks", "network_locks_out", "this list would shut you out")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "access.security_setting"}, in.Version, map[string]error{"security_setting_pkey": record.Changed},
		func() (*coreapi.SecurityRules, error) {
			r, err := readRules(ctx, tx)
			if r.version == 0 {
				return nil, err
			}
			return &r.SecurityRules, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO access.security_setting (rules, change_id, version) VALUES ($1, $2, $3 + 1)`, `
				UPDATE access.security_setting SET rules = $1, change_id = $2, version = version + 1 WHERE version = $3`, next.SecurityRules, c.ID)
		})
}
