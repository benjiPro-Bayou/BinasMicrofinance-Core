// Package guard stops an address that asks too often before anybody signed in.
// Thousands of phones of one company for mobile data can share an address, so
// the numbers are high, and who has a token is not counted. The narrow limits, for one phone and one client, are in the core.
package guard

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/httpapi"
)

const (
	window      = 10 * time.Minute
	mostAsked   = 30000
	mostRefused = 1000
)

var errSlow = httpapi.Problem{Status: http.StatusTooManyRequests, Code: "too_many_asked", Message: "too much came from this address; wait ten minutes"}

// Address is where a request comes from, as the entry in front says it.
func Address(r *http.Request) netip.Addr {
	if list := r.Header.Values("X-Forwarded-For"); len(list) > 0 {
		all := strings.Split(list[len(list)-1], ",")
		a, _ := netip.ParseAddr(strings.TrimSpace(all[len(all)-1]))
		return a.Unmap()
	}
	a, _ := netip.ParseAddrPort(r.RemoteAddr)
	return a.Addr().Unmap()
}

// key puts the whole network of a house with IPv6 together, because such a
// house has more addresses than anybody can count.
func key(a netip.Addr) []byte {
	text := a.String()
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			text = p.String()
		}
	}
	s := sha256.Sum256([]byte("binas-core client address\n" + text))
	return s[:]
}

// Enter counts one question, and refuses it when there were too many.
func Enter(ctx context.Context, pool *pgxpool.Pool, a netip.Addr) error {
	var times, refused int
	err := pool.QueryRow(ctx, `INSERT INTO guard.asked AS a (address, at, times) VALUES ($1, $2, 1) ON CONFLICT (address, at) DO UPDATE SET times = a.times + 1 RETURNING times, refused`,
		key(a), time.Now().Truncate(window)).Scan(&times, &refused)
	if err == nil && (times > mostAsked || refused >= mostRefused) {
		err = errSlow
	}
	return err
}

// Refused counts a question that got a no.
func Refused(ctx context.Context, pool *pgxpool.Pool, a netip.Addr) error {
	_, err := pool.Exec(ctx, `UPDATE guard.asked SET refused = refused + 1 WHERE address = $1 AND at = $2`, key(a), time.Now().Truncate(window))
	return err
}

// Forget deletes what is older than a day.
func Forget(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `DELETE FROM guard.asked WHERE at < now() - interval '1 day'`)
	return err
}
