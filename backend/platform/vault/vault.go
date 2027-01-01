// Package vault talks to HashiCorp Vault. It gives a program its database
// passwords, opens its data keys and signs the audit trail. It uses only the
// few requests it needs, so all of them can be read here.
package vault

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"binascore.local/backend/platform/certificate"
)

type Config struct {
	// Address may name several servers of one Vault with a space between them.
	// When one does not answer, the next is asked.
	Address string
	// CAFile holds the certificate of our own authority. Empty uses the
	// authorities of the machine.
	CAFile string
	// RoleFile and SecretFile identify this program. They are the only secret
	// outside the Vault. A server gets its own, which works only from its own
	// address and is kept in memory, never on a disk.
	RoleFile, SecretFile string
	// Grace is how long money may still move when the Vault does not answer
	// (rule R33). After it, loaded keys still show data, but no money moves.
	Grace time.Duration
}

var (
	// ErrUnreachable: the Vault did not answer.
	ErrUnreachable = errors.New("the Vault does not answer")
	// ErrMoneyStopped is the answer of rule R33.
	ErrMoneyStopped = errors.New("money movements stopped because the Vault does not answer")
)

// Refused is an answer of the Vault that says no.
type Refused struct {
	Status int
	Path   string
}

func (r *Refused) Error() string { return fmt.Sprintf("the Vault refused %s: %d", r.Path, r.Status) }

type Client struct {
	cfg  Config
	http *http.Client
	log  *slog.Logger
	now  func() time.Time

	mu      sync.Mutex
	token   string
	renewAt time.Time
	contact time.Time
	session int // counts the sessions
	server  int // the one that answered last
}

// Open signs the program in. A program does not start without its Vault.
func Open(ctx context.Context, cfg Config, log *slog.Logger) (*Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // the Vault is always inside our own network
	transport.DialContext = (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 15 * time.Second}).DialContext
	var err error
	if transport.TLSClientConfig, err = (certificate.Files{Authority: cfg.CAFile}).Client(); err != nil {
		return nil, err
	}
	c := &Client{cfg: cfg, log: log, now: time.Now,
		http: &http.Client{Transport: transport, Timeout: 5 * time.Second}}
	return c, c.signIn(ctx)
}

func (c *Client) signIn(ctx context.Context) error {
	role, err := os.ReadFile(c.cfg.RoleFile)
	if err != nil {
		return err
	}
	secret, err := os.ReadFile(c.cfg.SecretFile)
	if err != nil {
		return err
	}
	var answer struct {
		Auth struct {
			Token string `json:"client_token"`
			TTL   int    `json:"lease_duration"`
		} `json:"auth"`
	}
	if err := c.send(ctx, "", "POST", "auth/approle/login", map[string]string{
		"role_id": strings.TrimSpace(string(role)), "secret_id": strings.TrimSpace(string(secret))}, &answer); err != nil {
		return err
	}
	c.keep(answer.Auth.Token, answer.Auth.TTL)
	return nil
}

func (c *Client) keep(token string, seconds int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
	c.session++
	c.renewAt = c.now().Add(time.Duration(seconds) * time.Second / 2)
}

// send asks the server that answered last, and the others when it is away. A
// request that is repeated this way makes at most one login or key too many,
// which nobody uses.
func (c *Client) send(ctx context.Context, token, method, path string, body, answer any) error {
	servers := strings.Fields(c.cfg.Address)
	if len(servers) == 0 {
		return ErrUnreachable
	}
	var err error
	for range servers {
		c.mu.Lock()
		server := c.server
		c.mu.Unlock()
		if err = c.sendTo(ctx, servers[server], token, method, path, body, answer); !errors.Is(err, ErrUnreachable) || ctx.Err() != nil {
			return err
		}
		c.mu.Lock()
		if c.server == server { // else another request has moved on already
			c.server = (server + 1) % len(servers)
		}
		c.mu.Unlock()
	}
	return err
}

func (c *Client) sendTo(ctx context.Context, server, token, method, path string, body, answer any) error {
	var content io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		content = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(server, "/")+"/v1/"+path, content)
	if err != nil {
		return err
	}
	r.Header.Set("X-Vault-Request", "true")
	if token != "" {
		r.Header.Set("X-Vault-Token", token)
	}
	w, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer w.Body.Close()
	// A sealed Vault answers 503, one that waits in reserve 429, 472 or 473.
	if w.StatusCode >= 500 || w.StatusCode == 429 || w.StatusCode == 472 || w.StatusCode == 473 {
		return fmt.Errorf("%w: status %d", ErrUnreachable, w.StatusCode)
	}
	if w.StatusCode >= 300 {
		return &Refused{w.StatusCode, path} // the text of the answer can hold what was sent
	}
	c.mu.Lock()
	c.contact = c.now()
	c.mu.Unlock()
	if answer == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(w.Body, 4<<20)).Decode(answer)
}

// call sends a request as this program and signs in again when the Vault has
// ended its session.
func (c *Client) call(ctx context.Context, method, path string, body, answer any) error {
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	err := c.send(ctx, token, method, path, body, answer)
	var refused *Refused
	if !errors.As(err, &refused) || refused.Status != http.StatusForbidden {
		return err
	}
	if err := c.signIn(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	token = c.token
	c.mu.Unlock()
	return c.send(ctx, token, method, path, body, answer)
}

// Run keeps the session alive and notices when the Vault goes away. It ends
// with the context.
func (c *Client) Run(ctx context.Context) {
	every := time.NewTicker(10 * time.Second)
	defer every.Stop()
	away := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		err := c.look(ctx)
		if (err != nil) != away && ctx.Err() == nil {
			away = err != nil
			if away {
				c.log.Error("the Vault does not answer", "alert", "vault_unreachable", "error", err.Error())
			} else {
				c.log.Info("the Vault answers again")
			}
		}
	}
}

func (c *Client) look(ctx context.Context) error {
	c.mu.Lock()
	renew := c.now().After(c.renewAt)
	c.mu.Unlock()
	if !renew {
		return c.call(ctx, "GET", "auth/token/lookup-self", nil, nil)
	}
	return c.signIn(ctx)
}

// Contact is when the Vault last answered.
func (c *Client) Contact() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.contact
}

// MoneyAllowed is asked before every money movement.
func (c *Client) MoneyAllowed() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Sub(c.contact) > c.cfg.Grace {
		return ErrMoneyStopped
	}
	return nil
}

// OpenKey opens a data key that is saved, closed, in our database.
func (c *Client) OpenKey(ctx context.Context, key, closed string) ([]byte, error) {
	var a struct {
		Data struct {
			Plaintext []byte `json:"plaintext"`
		} `json:"data"`
	}
	if err := c.call(ctx, "POST", "transit/decrypt/"+key, map[string]string{"ciphertext": closed}, &a); err != nil {
		return nil, err
	}
	return a.Data.Plaintext, nil
}

// NewKey makes a data key of 256 bits. The first result is for memory, the
// second is closed and can be saved.
func (c *Client) NewKey(ctx context.Context, key string) (open []byte, closed string, err error) {
	var a struct {
		Data struct {
			Plaintext  []byte `json:"plaintext"`
			Ciphertext string `json:"ciphertext"`
		} `json:"data"`
	}
	err = c.call(ctx, "POST", "transit/datakey/plaintext/"+key, map[string]int{"bits": 256}, &a)
	return a.Data.Plaintext, a.Data.Ciphertext, err
}

// Sign signs with a key that never leaves the Vault. The answer has the form
// "vault:v1:<signature>".
func (c *Client) Sign(ctx context.Context, key string, content []byte) (string, error) {
	var a struct {
		Data struct {
			Signature string `json:"signature"`
		} `json:"data"`
	}
	err := c.call(ctx, "POST", "transit/sign/"+key,
		map[string]string{"input": base64.StdEncoding.EncodeToString(content)}, &a)
	return a.Data.Signature, err
}

// PublicKeys gives all versions of a signing key. With them anybody can check
// a signature, also without the Vault.
type PublicKeys map[int]ed25519.PublicKey

func (c *Client) PublicKeys(ctx context.Context, key string) (PublicKeys, error) {
	var a struct {
		Data struct {
			Keys map[string]struct {
				PublicKey []byte `json:"public_key"`
			} `json:"keys"`
		} `json:"data"`
	}
	if err := c.call(ctx, "GET", "transit/keys/"+key, nil, &a); err != nil {
		return nil, err
	}
	keys := PublicKeys{}
	for version, k := range a.Data.Keys {
		n, err := strconv.Atoi(version)
		if err != nil || len(k.PublicKey) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("vault: %s is not a signing key", key)
		}
		keys[n] = k.PublicKey
	}
	return keys, nil
}

func (k PublicKeys) Verify(content []byte, signature string) bool {
	parts := strings.Split(signature, ":")
	if len(parts) != 3 || parts[0] != "vault" || !strings.HasPrefix(parts[1], "v") {
		return false
	}
	version, err := strconv.Atoi(parts[1][1:])
	if err != nil {
		return false
	}
	s, err := base64.StdEncoding.DecodeString(parts[2])
	key, known := k[version]
	return err == nil && known && ed25519.Verify(key, content, s)
}

// Secret reads a named secret, such as the access to the file storage. It is
// read again each time, so a change works without a restart.
func (c *Client) Secret(ctx context.Context, name string) (map[string]string, error) {
	var a struct {
		Data struct {
			Data map[string]string `json:"data"`
		} `json:"data"`
	}
	err := c.call(ctx, "GET", "secret/data/"+name, nil, &a)
	return a.Data.Data, err
}

// Login is a database user that the Vault made for this program. It ends by
// itself.
type Login struct{ User, Password string }

// DatabaseLogins hands out the current login of one database role. The Vault
// makes a new one long before the old one ends, so the password changes all
// the time and nothing has to stop for it.
type DatabaseLogins struct {
	client *Client
	role   string

	mu      sync.Mutex
	login   Login
	session int       // the session that asked for it
	renewAt time.Time // take a new one after this
	endsAt  time.Time
}

func (c *Client) DatabaseLogins(role string) *DatabaseLogins {
	return &DatabaseLogins{client: c, role: role}
}

func (d *DatabaseLogins) Current(ctx context.Context) (Login, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.client.now()
	d.client.mu.Lock()
	session := d.client.session
	d.client.mu.Unlock()
	// The Vault ends a login together with the session that asked for it,
	// before its own time. So each new session takes a new login, while the
	// connections with the old one still have half an hour to finish.
	if session == d.session && now.Before(d.renewAt) {
		return d.login, nil
	}
	var a struct {
		Data struct {
			User     string `json:"username"`
			Password string `json:"password"`
		} `json:"data"`
		TTL int `json:"lease_duration"`
	}
	err := d.client.call(ctx, "GET", "database/creds/"+d.role, nil, &a)
	if err != nil {
		if errors.Is(err, ErrUnreachable) && now.Before(d.endsAt) {
			return d.login, nil // the old one still works
		}
		return Login{}, err
	}
	ttl := time.Duration(a.TTL) * time.Second
	d.login, d.session = Login{a.Data.User, a.Data.Password}, session
	d.renewAt, d.endsAt = now.Add(ttl/2), now.Add(ttl)
	return d.login, nil
}

// Forget makes the next Current ask for a new login, for example after the
// database refused this one.
func (d *DatabaseLogins) Forget() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.renewAt, d.endsAt = time.Time{}, time.Time{}
}
