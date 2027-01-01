// Package config reads the settings of a program from its environment.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"binascore.local/backend/platform/certificate"
	"binascore.local/backend/platform/vault"
)

type Config struct {
	Environment    string // dev, test, training or live
	Listen         string
	Release        string
	Drain          time.Duration
	MaxConnections int32
	Institutions   []Institution
	Vault          vault.Config

	// InsideListen is where the other programs of Binas Core ask this one. The
	// entry does not lead there.
	InsideListen string
	// Certificate encrypts what this program answers and checks the programs
	// that it asks. Live does not answer without it.
	Certificate certificate.Files
	// Core, Message, Report and Partner are where the other programs answer.
	Core, Message, Report, Partner string
	// TestSender lets a copy without an SMS company show the code of a sign in
	// in its answer, so a tester can sign in by hand. Live never starts with it.
	TestSender bool
	// NightsByHand lets a copy play old weeks: a day ends only when a person
	// ends it. Never in a live copy.
	NightsByHand bool
	// Reachable are networks of our own that messages, hooks and payments may
	// be sent to, for example the mail server or the line of a partner. Others inside are refused.
	Reachable []netip.Prefix
}

// Institution has its own database, its own keys and its own storage. The
// address of the request decides which institution it is for.
type Institution struct {
	Code         string   `json:"code"`
	Hosts        []string `json:"hosts"`
	Database     Database `json:"database"`
	AuditStorage *Storage `json:"audit_storage"`
	// FileStorage keeps photos and papers. Each file is sealed before it goes.
	FileStorage *Storage `json:"file_storage"`
}

// Database has no user and no password: the Vault makes them.
type Database struct {
	// Host may name several servers with a comma between them. The program then
	// finds the one that is in charge by itself, also after a change.
	Host string `json:"host"`
	// Copy reads from a copy of the database and leaves the one in charge
	// alone. When there is no copy, it reads there after all.
	Copy        bool   `json:"copy"`
	Port        int    `json:"port"`
	Name        string `json:"name"`
	VaultRole   string `json:"vault_role"`
	TLS         string `json:"tls"`
	TLSRootFile string `json:"tls_root_file"`
}

// Storage is a bucket with an S3 interface.
type Storage struct {
	Endpoint string `json:"endpoint"`
	// Copy is the storage of the other site, with the same bucket and the same
	// access. Every photo and paper goes there too.
	Copy   string `json:"copy"`
	Bucket string `json:"bucket"`
	// Secret is the name in the Vault that holds access_key and secret_key.
	Secret string `json:"secret"`
	// Plain switches encryption off, for a test copy on one machine.
	Plain bool `json:"plain"`
	// KeepDays is how long nobody, no administrator either, can delete a file
	// of the audit trail.
	KeepDays int `json:"keep_days"`
}

// Load reads the settings of a program and refuses unsafe ones instead of
// correcting them.
func Load(env func(string) string, program string) (Config, error) {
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

	grace, err := time.ParseDuration(or(env("BINAS_VAULT_GRACE"), "15m"))
	// Shorter than the life of a database login, so that money stops first.
	if err != nil || grace < time.Minute || grace > 25*time.Minute {
		return c, errors.New("BINAS_VAULT_GRACE must be from 1m to 25m")
	}
	c.Vault = vault.Config{Address: env("BINAS_VAULT_ADDRESS"), CAFile: env("BINAS_VAULT_CA"),
		RoleFile: env("BINAS_VAULT_ROLE_FILE"), SecretFile: env("BINAS_VAULT_SECRET_FILE"), Grace: grace}
	if c.Vault.Address == "" || c.Vault.RoleFile == "" || c.Vault.SecretFile == "" {
		return c, errors.New("BINAS_VAULT_ADDRESS, BINAS_VAULT_ROLE_FILE and BINAS_VAULT_SECRET_FILE are needed")
	}
	for _, address := range strings.Fields(c.Vault.Address) {
		if c.Environment == "live" && !strings.HasPrefix(address, "https://") {
			return c, errors.New("live needs an encrypted connection to the Vault (https)")
		}
	}
	c.Certificate = certificate.Files{Certificate: env("BINAS_CERTIFICATE"), Key: env("BINAS_CERTIFICATE_KEY"), Authority: env("BINAS_AUTHORITY")}
	if (c.Certificate.Certificate == "") != (c.Certificate.Key == "") {
		return c, errors.New("BINAS_CERTIFICATE and BINAS_CERTIFICATE_KEY belong together")
	}

	c.InsideListen = or(env("BINAS_INSIDE_LISTEN"), ":8081")
	c.Core, c.Message, c.Report, c.Partner = env("BINAS_CORE_ADDRESS"), env("BINAS_MESSAGE_ADDRESS"), env("BINAS_REPORT_ADDRESS"), env("BINAS_PARTNER_ADDRESS")
	for _, address := range []string{c.Core, c.Message, c.Report, c.Partner} {
		if c.Environment == "live" && address != "" && !strings.HasPrefix(address, "https://") {
			return c, errors.New("live needs encrypted connections between the programs (https)")
		}
	}
	for name, set := range map[string]*bool{"BINAS_TEST_SENDER": &c.TestSender, "BINAS_NIGHTS_BY_HAND": &c.NightsByHand} {
		switch env(name) {
		case "", "off":
		case "on":
			*set = true
		default:
			return c, fmt.Errorf("%s must be on or off", name)
		}
	}
	if c.TestSender && c.Environment == "live" {
		return c, errors.New("live does not start with BINAS_TEST_SENDER: it shows the code of every sign in")
	}
	if c.NightsByHand && c.Environment == "live" {
		return c, errors.New("live does not start with BINAS_NIGHTS_BY_HAND: its days end by themselves")
	}
	for _, text := range strings.Fields(env("BINAS_REACHABLE")) {
		network, err := netip.ParsePrefix(text)
		if err != nil {
			return c, errors.New("BINAS_REACHABLE is a list of networks, such as 10.2.0.0/16")
		}
		c.Reachable = append(c.Reachable, network)
	}

	content, err := os.ReadFile(env("BINAS_INSTITUTIONS"))
	if err != nil {
		return c, fmt.Errorf("BINAS_INSTITUTIONS: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(content)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c.Institutions); err != nil {
		return c, fmt.Errorf("BINAS_INSTITUTIONS: %w", err)
	}
	return c, c.check(program)
}

func (c Config) check(program string) error {
	if len(c.Institutions) == 0 {
		return errors.New("BINAS_INSTITUTIONS: there is no institution")
	}
	codes, hosts, databases := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, i := range c.Institutions {
		d := i.Database
		if i.Code == "" || d.Host == "" || d.Name == "" || d.VaultRole == "" {
			return fmt.Errorf("institution %q: code and database are needed", i.Code)
		}
		if (program == "core" || program == "client") && len(i.Hosts) == 0 {
			return fmt.Errorf("institution %q: hosts are needed", i.Code)
		}
		if codes[i.Code] {
			return fmt.Errorf("institution %q is there twice", i.Code)
		}
		codes[i.Code] = true
		// Only the report program reads and never writes.
		if d.Copy && program != "report" {
			return fmt.Errorf("institution %q: only the report program can work with a copy of the database", i.Code)
		}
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
		if st := i.AuditStorage; st != nil && (st.Endpoint == "" || st.Bucket == "" || st.Secret == "" || st.KeepDays < 1 || st.Copy != "") {
			return fmt.Errorf("institution %q: audit_storage needs endpoint, bucket, secret and keep_days, and no copy", i.Code)
		} else if program == "core" && c.Environment == "live" && (st == nil || st.Plain || st.KeepDays < 1827) {
			return fmt.Errorf("institution %q: live needs audit_storage, encrypted, for at least 1827 days", i.Code)
		}
		if st := i.FileStorage; st != nil && (st.Endpoint == "" || st.Bucket == "" || st.Secret == "" || st.KeepDays != 0 || st.Copy == st.Endpoint) {
			return fmt.Errorf("institution %q: file_storage needs endpoint, bucket and secret, a copy somewhere else, and no keep_days", i.Code)
		} else if st != nil && i.AuditStorage != nil && st.Endpoint == i.AuditStorage.Endpoint && st.Bucket == i.AuditStorage.Bucket {
			return fmt.Errorf("institution %q: papers and the audit trail need a bucket each", i.Code)
		} else if program == "core" && c.Environment == "live" && (st == nil || st.Plain) {
			return fmt.Errorf("institution %q: live needs file_storage, encrypted", i.Code)
		}
	}
	return nil
}

// InCharge is the same database, but always the server that takes changes.
func (d Database) InCharge() Database {
	d.Copy = false
	return d
}

// URL is the address of the database, without a user or password.
func (d Database) URL() string {
	port := d.Port
	if port == 0 {
		port = 5432
	}
	var hosts []string
	for host := range strings.SplitSeq(d.Host, ",") {
		hosts = append(hosts, net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port)))
	}
	q := url.Values{"sslmode": {or(d.TLS, "verify-full")}}
	switch {
	case d.Copy:
		q.Set("target_session_attrs", "prefer-standby")
	case len(hosts) > 1:
		q.Set("target_session_attrs", "read-write")
	}
	if d.TLSRootFile != "" {
		q.Set("sslrootcert", d.TLSRootFile)
	}
	u := url.URL{Scheme: "postgres", Host: strings.Join(hosts, ","), Path: "/" + d.Name, RawQuery: q.Encode()}
	return u.String()
}

func or(value, other string) string {
	if value == "" {
		return other
	}
	return value
}
