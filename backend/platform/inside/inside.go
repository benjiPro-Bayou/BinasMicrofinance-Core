// Package inside is the door between the programs of Binas Core. It is not
// reachable from outside, and it opens only with a key from the Vault that two
// programs share for one institution.
package inside

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"binascore.local/backend/platform/program"
)

// maxContent is enough for a page of messages and for the file of a report.
const maxContent = 48 << 20

// Refusal is a no of the other program, with its reason.
type Refusal struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (r Refusal) Error() string { return r.Code + ": " + r.Message }

// ErrAway: the other program does not answer. The own work goes on without it.
var ErrAway = errors.New("inside: the other program does not answer")

// Keys reads the shared keys. The Vault holds "key" and, while a key is being
// changed, also the one before as "previous".
type Keys struct {
	// Name is the secret of one institution, for example inside-sample/core-message.
	Name func(institution string) string

	mu    sync.Mutex
	known map[string]held
}

type held struct {
	values map[string]string
	read   time.Time
}

// CoreMessage is the key between the core and the message program.
func CoreMessage() *Keys {
	return &Keys{Name: func(institution string) string { return "inside-" + institution + "/core-message" }}
}

// CoreReport is the key between the core and the report program.
func CoreReport() *Keys {
	return &Keys{Name: func(institution string) string { return "inside-" + institution + "/core-report" }}
}

func (k *Keys) of(ctx context.Context, i *program.Institution, atMost time.Duration) (map[string]string, error) {
	k.mu.Lock()
	h, known := k.known[i.Code]
	k.mu.Unlock()
	if known && time.Since(h.read) < atMost {
		return h.values, nil
	}
	values, err := i.Vault.Secret(ctx, k.Name(i.Code))
	if err != nil {
		if known { // a Vault that is away must not close this door
			return h.values, nil
		}
		return nil, err
	}
	if len(values["key"]) < 32 {
		return nil, errors.New("inside: the shared key is missing or too short")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.known == nil {
		k.known = map[string]held{}
	}
	k.known[i.Code] = held{values, time.Now()}
	return values, nil
}

func same(a, b string) bool {
	x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return b != "" && subtle.ConstantTimeCompare(x[:], y[:]) == 1
}

func (k *Keys) fits(ctx context.Context, i *program.Institution, given string) bool {
	// A key that does not fit may be a new one, so it is read again, but not
	// for every wrong try.
	for _, atMost := range []time.Duration{time.Minute, 2 * time.Second} {
		values, err := k.of(ctx, i, atMost)
		if err == nil && (same(given, values["key"]) || same(given, values["previous"])) {
			return true
		}
	}
	return false
}

// Door answers the other programs.
type Door struct {
	mux          *http.ServeMux
	institutions *program.Institutions
	keys         *Keys
	log          *slog.Logger
}

func NewDoor(all *program.Institutions, keys *Keys, log *slog.Logger) *Door {
	return &Door{http.NewServeMux(), all, keys, log}
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) { d.mux.ServeHTTP(w, r) }

// Handle adds one address, for example "POST /codes". Before it stands the
// code of the institution: /inside/sample/codes.
func Handle[In, Out any](d *Door, address string, do func(ctx context.Context, i *program.Institution, r *http.Request, in In) (Out, error)) {
	method, path, _ := strings.Cut(address, " ")
	d.mux.HandleFunc(method+" /inside/{institution}"+path, func(w http.ResponseWriter, r *http.Request) {
		answer := func(status int, content any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(content)
		}
		given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		i, known := d.institutions.ByCode(r.PathValue("institution"))
		if !known || !d.keys.fits(r.Context(), i, given) {
			d.log.Warn("the door stays closed", "alert", "inside_refused", "route", r.Pattern)
			answer(http.StatusUnauthorized, Refusal{Code: "closed", Message: "this key does not open the door"})
			return
		}
		var in In
		if r.Method != http.MethodGet {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxContent)).Decode(&in); err != nil {
				answer(http.StatusBadRequest, Refusal{Code: "not_readable", Message: "the content is not readable"})
				return
			}
		}
		out, err := do(r.Context(), i, r, in)
		var no Refusal
		switch {
		case errors.As(err, &no):
			answer(no.Status, no)
		case err != nil:
			d.log.Error("inside request failed", "route", r.Pattern, "institution", i.Code, "error", err.Error())
			answer(http.StatusInternalServerError, Refusal{Code: "program_error", Message: "something went wrong here"})
		default:
			answer(http.StatusOK, out)
		}
	})
}

// Other asks another program. After several failures it stops asking for a
// moment, so a slow program cannot pull down this one.
type Other struct {
	address string
	keys    *Keys

	mu     sync.Mutex
	http   *http.Client // made at the first question
	failed int
	rest   time.Time
}

const (
	failuresBeforeRest = 3
	restFor            = 5 * time.Second
)

func NewOther(address string, keys *Keys) *Other {
	return &Other{address: strings.TrimSuffix(address, "/"), keys: keys}
}

// client trusts the authority from the settings of this program, which are
// the same for every institution.
func (o *Other) client(i *program.Institution) *http.Client {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.http == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil // the programs stand in our own network
		transport.TLSClientConfig = i.Programs.Clone()
		o.http = &http.Client{Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	return o.http
}

// Ask sends one request. The context says how long to wait.
func Ask[Out any](ctx context.Context, o *Other, i *program.Institution, method, path string, in any) (Out, error) {
	var out Out
	o.mu.Lock()
	resting := time.Now().Before(o.rest)
	o.mu.Unlock()
	if o.address == "" || resting {
		return out, ErrAway
	}
	var err error
	for _, atMost := range []time.Duration{time.Minute, 0} {
		var keys map[string]string
		if keys, err = o.keys.of(ctx, i, atMost); err != nil {
			return out, err
		}
		err = o.send(ctx, o.client(i), method, "/inside/"+i.Code+path, keys["key"], in, &out)
		var no Refusal
		if !errors.As(err, &no) || no.Status != http.StatusUnauthorized {
			break // after a changed key, the newest one is read and tried once
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if errors.Is(err, ErrAway) {
		if o.failed++; o.failed >= failuresBeforeRest {
			o.rest = time.Now().Add(restFor)
		}
	} else {
		o.failed = 0
	}
	return out, err
}

func (o *Other) send(ctx context.Context, client *http.Client, method, path, key string, in, out any) error {
	var content io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		content = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, o.address+path, content)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+key)
	w, err := client.Do(r)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAway, err)
	}
	defer w.Body.Close()
	body := io.LimitReader(w.Body, maxContent)
	if w.StatusCode != http.StatusOK {
		no := Refusal{Status: w.StatusCode}
		if json.NewDecoder(body).Decode(&no) != nil || w.StatusCode >= 500 {
			return fmt.Errorf("%w: status %d", ErrAway, w.StatusCode)
		}
		return no
	}
	if err := json.NewDecoder(body).Decode(out); err != nil {
		return fmt.Errorf("%w: %w", ErrAway, err)
	}
	return nil
}
