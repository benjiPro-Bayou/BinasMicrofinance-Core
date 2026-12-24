package vault

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// This file is for the screen "Secrets vault": how the Vault is doing, and
// the changes of secrets and keys. Nothing here gives a value of a secret to
// the caller.

// Health is what the Vault says about itself.
type Health struct {
	Version string `json:"version"`
	Sealed  bool   `json:"sealed"`
	// Parts of the key exist, and Needed of them open the Vault.
	Parts  int `json:"n"`
	Needed int `json:"t"`
}

func (c *Client) Health(ctx context.Context) (h Health, err error) {
	return h, c.send(ctx, "", "GET", "sys/seal-status", nil, &h)
}

// Grace is how long money still moves without an answer.
func (c *Client) Grace() time.Duration { return c.cfg.Grace }

func notThere(err error) bool {
	var no *Refused
	return errors.As(err, &no) && no.Status == http.StatusNotFound
}

// ErrThere: something is at this place already.
var ErrThere = errors.New("vault: this place is taken")

// Put saves a secret at a new place. It never writes over another one.
func (c *Client) Put(ctx context.Context, place string, values map[string]string) error {
	err := c.write(ctx, place, 0, values)
	var no *Refused
	if errors.As(err, &no) && (no.Status == http.StatusBadRequest || no.Status == http.StatusForbidden) {
		if _, there, look := c.SavedAt(ctx, place); look == nil && there {
			return ErrThere
		}
	}
	return err
}

func (c *Client) write(ctx context.Context, place string, over int, values map[string]string) error {
	return c.call(ctx, "POST", "secret/data/"+place, map[string]any{"options": map[string]int{"cas": over}, "data": values}, nil)
}

// SavedAt says whether a secret is there and since when it has its value.
func (c *Client) SavedAt(ctx context.Context, place string) (at time.Time, there bool, err error) {
	var a struct {
		Data struct {
			Current  json.Number `json:"current_version"`
			Versions map[string]struct {
				Made time.Time `json:"created_time"`
			} `json:"versions"`
		} `json:"data"`
	}
	err = c.call(ctx, "GET", "secret/metadata/"+place, nil, &a)
	if notThere(err) {
		return at, false, nil
	}
	v, there := a.Data.Versions[a.Data.Current.String()]
	return v.Made, there, err
}

// Remove takes a secret out for good, with everything it was before.
func (c *Client) Remove(ctx context.Context, place string) error {
	return c.call(ctx, "DELETE", "secret/metadata/"+place, nil, nil)
}

// RenewDoor makes a new key between two programs. The old one stays beside it
// as "previous", so that no request is refused while both take it over.
func (c *Client) RenewDoor(ctx context.Context, place string) error {
	return c.changeDoor(ctx, place, func(now map[string]string) map[string]string {
		key := make([]byte, 32)
		_, _ = rand.Read(key) // never fails
		return map[string]string{"key": base64.StdEncoding.EncodeToString(key), "previous": now["key"]}
	})
}

// SettleDoor takes the previous key away.
func (c *Client) SettleDoor(ctx context.Context, place string) error {
	return c.changeDoor(ctx, place, func(now map[string]string) map[string]string {
		if now["previous"] == "" {
			return nil
		}
		return map[string]string{"key": now["key"]}
	})
}

func (c *Client) changeDoor(ctx context.Context, place string, next func(map[string]string) map[string]string) error {
	var a struct {
		Data struct {
			Data map[string]string `json:"data"`
			Meta struct {
				Version int `json:"version"`
			} `json:"metadata"`
		} `json:"data"`
	}
	if err := c.call(ctx, "GET", "secret/data/"+place, nil, &a); err != nil {
		return err
	}
	if values := next(a.Data.Data); values != nil {
		return c.write(ctx, place, a.Data.Meta.Version, values)
	}
	return nil
}

// KeyState says how old a key is, never what it is.
type KeyState struct {
	Version int
	Made    time.Time     // the newest version
	Every   time.Duration // it changes by itself; 0 means never
}

func (c *Client) KeyState(ctx context.Context, key string) (s KeyState, err error) {
	var a struct {
		Data struct {
			Latest json.Number                `json:"latest_version"`
			Every  int64                      `json:"auto_rotate_period"`
			Keys   map[string]json.RawMessage `json:"keys"`
		} `json:"data"`
	}
	if err := c.call(ctx, "GET", "transit/keys/"+key, nil, &a); err != nil {
		return s, err
	}
	latest, err := a.Data.Latest.Int64()
	if err != nil {
		return s, err
	}
	s.Version, s.Every = int(latest), time.Duration(a.Data.Every)*time.Second
	// A key for closing has the seconds here, a key for signing more.
	var seconds int64
	var full struct {
		Made time.Time `json:"creation_time"`
	}
	newest := a.Data.Keys[a.Data.Latest.String()]
	if json.Unmarshal(newest, &seconds) == nil {
		s.Made = time.Unix(seconds, 0)
		return s, nil
	}
	err = json.Unmarshal(newest, &full)
	s.Made = full.Made
	return s, err
}

// Rotate adds a new version of a key. What older ones closed or signed still
// opens and still fits.
func (c *Client) Rotate(ctx context.Context, key string) error {
	return c.call(ctx, "POST", "transit/keys/"+key+"/rotate", map[string]string{}, nil)
}

// Rule is one line of a policy: a place in the Vault and what may be done.
type Rule struct {
	Path string
	May  []string
}

var ruleForm = regexp.MustCompile(`(?m)^\s*path\s+"([^"]+)"\s*\{\s*capabilities\s*=\s*\[([^\]]*)\]`)

// ReadRules reads the policies as we write them, see deploy/vault/policies.
func ReadRules(policy string) (list []Rule) {
	for _, m := range ruleForm.FindAllStringSubmatch(policy, -1) {
		r := Rule{Path: m[1]}
		for may := range strings.SplitSeq(m[2], ",") {
			if may = strings.Trim(strings.TrimSpace(may), `"`); may != "" {
				r.May = append(r.May, may)
			}
		}
		list = append(list, r)
	}
	return list
}

// Access is what one program may do in the Vault.
type Access struct {
	Rules   []Rule
	Session time.Duration // one sign in lasts so long
	Bound   bool          // it works only from known addresses
}

// Access of a program, for example "core-sample-app". False when the Vault
// does not know it.
func (c *Client) Access(ctx context.Context, name string) (a Access, there bool, err error) {
	var policy struct {
		Data struct {
			Policy string `json:"policy"`
		} `json:"data"`
	}
	var role struct {
		Data struct {
			TTL   int64    `json:"token_ttl"`
			Bound []string `json:"secret_id_bound_cidrs"`
		} `json:"data"`
	}
	for path, answer := range map[string]any{"sys/policies/acl/" + name: &policy, "auth/approle/role/" + name: &role} {
		if err := c.call(ctx, "GET", path, nil, answer); notThere(err) {
			return a, false, nil
		} else if err != nil {
			return a, false, err
		}
	}
	return Access{ReadRules(policy.Data.Policy), time.Duration(role.Data.TTL) * time.Second, len(role.Data.Bound) > 0}, true, nil
}

// BackupAt is when the last good backup of the Vault was made. The script of
// the backup writes it down.
func (c *Client) BackupAt(ctx context.Context) (at time.Time, there bool, err error) {
	values, err := c.Secret(ctx, "system/vault-backup")
	if notThere(err) {
		return at, false, nil
	}
	if err != nil {
		return at, false, err
	}
	at, err = time.Parse(time.RFC3339, values["at"])
	return at, err == nil, err
}
