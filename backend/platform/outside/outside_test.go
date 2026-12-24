package outside

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestOwnServersAreNotReachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "/", http.StatusFound)
		}
	}))
	defer server.Close()
	port := server.URL[strings.LastIndex(server.URL, ":"):]
	closed := Client(nil, time.Second)
	for _, host := range []string{"127.0.0.1", "localhost", "[::ffff:127.0.0.1]", "0.0.0.0"} {
		if _, err := closed.Get("http://" + host + port); !errors.Is(err, ErrInside) {
			t.Errorf("%s: %v", host, err)
		}
	}
	open := Client([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}, time.Second)
	w, err := open.Get(server.URL + "/away")
	if err != nil {
		t.Fatal(err)
	}
	w.Body.Close()
	if w.StatusCode != http.StatusFound {
		t.Errorf("a redirect was followed: %d", w.StatusCode)
	}
}

func TestWhatIsInside(t *testing.T) {
	for address, want := range map[string]bool{
		"10.1.2.3": true, "172.16.0.1": true, "192.168.1.1": true, "169.254.169.254": true, "127.0.0.1": true, "100.64.0.1": true,
		"fd00::1": true, "fe80::1": true, "::1": true, "224.0.0.1": true, "64:ff9b::a00:1": true,
		"8.8.8.8": false, "196.188.0.1": false, "2606:4700::1111": false,
	} {
		if inside(netip.MustParseAddr(address)) != want {
			t.Errorf("%s: want %v", address, want)
		}
	}
}
