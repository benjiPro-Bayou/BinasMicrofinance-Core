// Package config reads the settings of a program from its environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Environment    string // dev, test, training or live
	Listen         string
	Release        string
	Drain          time.Duration
	MaxConnections int32
	Institutions   []Institution
}

// Institution has its own database. The address of the request decides which
// institution it is for.
type Institution struct {
	Code     string   `json:"code"`
	Hosts    []string `json:"hosts"`
	Database Database `json:"database"`
}

type Database struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Name         string `json:"name"`
	User         string `json:"user"`
	PasswordFile string `json:"password_file"`
	TLS          string `json:"tls"`
	TLSRootFile  string `json:"tls_root_file"`
}

// Load reads the settings and refuses unsafe ones instead of correcting them.
func Load(env func(string) string) (Config, error) {
	c := Config{
		Environment: env("BINAS_ENVIRONMENT"),
		Listen:      or(env("BINAS_LISTEN"), ":8080"),
		Release:     or(env("BINAS_RELEASE"), "development"),
	}
	switch c.Environment {
	case "dev", "test", "training", "live":
	default:
		return c, fmt.Errorf("BINAS_ENVIRONMENT is %q; it must be dev, test, training or live", c.Environment)
	}
	drain, err := time.ParseDuration(or(env("BINAS_DRAIN"), "5s"))
	if err != nil || drain < 0 {
		return c, errors.New("BINAS_DRAIN is not a length of time, such as 5s")
	}
	c.Drain = drain
	connections, err := strconv.Atoi(or(env("BINAS_MAX_CONNECTIONS"), "20"))
	if err != nil || connections < 2 || connections > 500 {
		return c, errors.New("BINAS_MAX_CONNECTIONS must be from 2 to 500")
	}
	c.MaxConnections = int32(connections)

	content, err := os.ReadFile(env("BINAS_INSTITUTIONS"))
	if err != nil {
		return c, fmt.Errorf("BINAS_INSTITUTIONS: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c.Institutions); err != nil {
		return c, fmt.Errorf("BINAS_INSTITUTIONS: %w", err)
	}
	return c, c.check()
}

func (c Config) check() error {
	if len(c.Institutions) == 0 {
		return errors.New("BINAS_INSTITUTIONS: there is no institution")
	}
	codes, hosts, databases := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, i := range c.Institutions {
		d := i.Database
		if i.Code == "" || d.Host == "" || d.Name == "" || d.User == "" || d.PasswordFile == "" || len(i.Hosts) == 0 {
			return fmt.Errorf("institution %q: code, hosts and database are needed", i.Code)
		}
		if codes[i.Code] {
			return fmt.Errorf("institution %q is there twice", i.Code)
		}
		codes[i.Code] = true
		for _, h := range i.Hosts {
			if h != strings.ToLower(h) || hosts[h] {
				return fmt.Errorf("institution %q: host %q is used twice or not in small letters", i.Code, h)
			}
			hosts[h] = true
		}
		where := fmt.Sprintf("%s:%d/%s", d.Host, d.Port, d.Name)
		if databases[where] {
			return fmt.Errorf("institution %q: every institution needs its own database", i.Code)
		}
		databases[where] = true
		if c.Environment == "live" && d.TLS != "verify-full" {
			return fmt.Errorf("institution %q: live needs an encrypted database connection (tls: verify-full)", i.Code)
		}
	}
	return nil
}

// URL reads the password at the moment it is needed, so it is never kept in
// the settings and never printed with them.
func (d Database) URL() (string, error) {
	password, err := os.ReadFile(d.PasswordFile)
	if err != nil {
		return "", fmt.Errorf("database password: %w", err)
	}
	port := d.Port
	if port == 0 {
		port = 5432
	}
	q := url.Values{"sslmode": {or(d.TLS, "verify-full")}}
	if d.TLSRootFile != "" {
		q.Set("sslrootcert", d.TLSRootFile)
	}
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(d.Host, strconv.Itoa(port)), Path: "/" + d.Name,
		User: url.UserPassword(d.User, strings.TrimSpace(string(password))), RawQuery: q.Encode()}
	return u.String(), nil
}

func or(value, other string) string {
	if value == "" {
		return other
	}
	return value
}
