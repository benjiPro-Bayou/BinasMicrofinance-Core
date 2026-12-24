// Package certificate encrypts the connections between our own servers. Every
// server has a certificate from the authority of the institution, which is not
// one of the public authorities.
package certificate

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"sync"
	"time"
)

// Files are the files of one server. All may be empty in a test copy that
// runs on one machine.
type Files struct {
	Certificate, Key string
	// Authority holds the certificate of our own authority. Empty uses the
	// authorities of the machine.
	Authority string
}

// Server reads the certificate again when its file changes, so a new one works
// without a stop. A new file that is broken is not used: the old certificate
// goes on, and the alert about its last day stays.
func (f Files) Server() (*tls.Config, error) {
	k := &kept{files: f}
	if _, err := k.get(nil); err != nil {
		return nil, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: k.get}, nil
}

// Client trusts only our own authority.
func (f Files) Client() (*tls.Config, error) {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if f.Authority == "" {
		return c, nil
	}
	pem, err := os.ReadFile(f.Authority)
	if err != nil {
		return nil, err
	}
	c.RootCAs = x509.NewCertPool()
	if !c.RootCAs.AppendCertsFromPEM(pem) {
		return nil, errors.New("certificate: the file of the authority holds no certificate")
	}
	return c, nil
}

// Name is the first name in the certificate of this server.
func (f Files) Name() (string, error) {
	c, err := tls.LoadX509KeyPair(f.Certificate, f.Key)
	if err != nil {
		return "", err
	}
	if len(c.Leaf.DNSNames) == 0 {
		return "", errors.New("certificate: it holds no name")
	}
	return c.Leaf.DNSNames[0], nil
}

type kept struct {
	files Files

	mu      sync.Mutex
	current *tls.Certificate
	changed time.Time // of the file
	looked  time.Time
}

func (k *kept) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.current != nil && time.Since(k.looked) < time.Second {
		return k.current, nil
	}
	k.looked = time.Now()
	info, err := os.Stat(k.files.Certificate)
	if err == nil && (k.current == nil || !info.ModTime().Equal(k.changed)) {
		var c tls.Certificate
		// The key is written before the certificate. A half written pair does
		// not fit and is read again at the next look.
		if c, err = tls.LoadX509KeyPair(k.files.Certificate, k.files.Key); err == nil {
			k.current, k.changed = &c, info.ModTime()
		}
	}
	if k.current == nil {
		return nil, err
	}
	return k.current, nil
}
