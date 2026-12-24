// Package outside makes the connections that leave our network: to an SMS
// company, a mail server or a hook. The address comes from a screen, so it is
// checked at the moment of the connection. Without that, a hook could be
// pointed at our own servers.
package outside

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// ErrInside: the address is one of our own networks and is not allowed.
var ErrInside = errors.New("this address is inside our own network and is not in BINAS_REACHABLE")

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func inside(a netip.Addr) bool {
	return !a.IsGlobalUnicast() || a.IsPrivate() ||
		slices.ContainsFunc(special, func(p netip.Prefix) bool { return p.Contains(a) })
}

// Dialer opens connections to the outside and to the networks in reachable.
func Dialer(reachable []netip.Prefix) *net.Dialer {
	return &net.Dialer{Timeout: 5 * time.Second,
		// This runs after the name was looked up, with the real address, so a
		// name that changes its address between two looks does not help.
		ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			a := to.Addr().Unmap().WithZone("")
			if inside(a) && !slices.ContainsFunc(reachable, func(p netip.Prefix) bool { return p.Contains(a) }) {
				return ErrInside
			}
			return nil
		}}
}

// Client follows no redirect, because that could lead anywhere.
func Client(reachable []netip.Prefix, timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // a proxy would connect for us, past the check above
	transport.DialContext = Dialer(reachable).DialContext
	return &http.Client{Transport: transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
