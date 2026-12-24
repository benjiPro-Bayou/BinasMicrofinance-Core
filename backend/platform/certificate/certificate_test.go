package certificate_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"binascore.local/backend/platform/certificate"
)

type authority struct {
	certificate *x509.Certificate
	key         *ecdsa.PrivateKey
}

func newAuthority(t *testing.T) authority {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, c, c, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	c, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return authority{c, key}
}

func write(t *testing.T, file, kind string, content []byte) {
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: content}), 0o600); err != nil {
		t.Fatal(err)
	}
}

// give writes a new certificate for a name into the files.
func (a authority) give(t *testing.T, f certificate.Files, name string, serial int64) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(serial), DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}, a.certificate, key.Public(), a.key)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write(t, f.Key, "PRIVATE KEY", secret)
	write(t, f.Certificate, "CERTIFICATE", der)
	moment := time.Now().Add(time.Duration(serial) * time.Second) // the clock of a file is coarse
	if err := os.Chtimes(f.Certificate, moment, moment); err != nil {
		t.Fatal(err)
	}
}

func TestCertificates(t *testing.T) {
	folder := t.TempDir()
	f := certificate.Files{Certificate: filepath.Join(folder, "c.pem"), Key: filepath.Join(folder, "k.pem"), Authority: filepath.Join(folder, "a.pem")}
	if _, err := f.Server(); err == nil {
		t.Fatal("a server without its files started")
	}
	ours, other := newAuthority(t), newAuthority(t)
	write(t, f.Authority, "CERTIFICATE", ours.certificate.Raw)
	ours.give(t, f, "core.test", 2)
	server, err := f.Server()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", server)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			c, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) { _, _ = io.WriteString(c, "x"); c.Close() }(c)
		}
	}()
	ask := func(name string) (int64, error) {
		client, err := f.Client()
		if err != nil {
			t.Fatal(err)
		}
		client.ServerName = name
		c, err := tls.Dial("tcp", listener.Addr().String(), client)
		if err != nil {
			return 0, err
		}
		defer c.Close()
		return c.ConnectionState().PeerCertificates[0].SerialNumber.Int64(), nil
	}
	if n, err := ask("core.test"); n != 2 || err != nil {
		t.Errorf("the first certificate: %d, %v", n, err)
	}
	if _, err := ask("message.test"); err == nil {
		t.Error("the certificate of another server was accepted")
	}
	if name, err := f.Name(); name != "core.test" || err != nil {
		t.Errorf("name: %q, %v", name, err)
	}

	// A new certificate works without a stop, a broken file changes nothing.
	ours.give(t, f, "core.test", 3)
	time.Sleep(1100 * time.Millisecond)
	if n, err := ask("core.test"); n != 3 || err != nil {
		t.Errorf("the new certificate: %d, %v", n, err)
	}
	if err := os.WriteFile(f.Certificate, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if n, err := ask("core.test"); n != 3 || err != nil {
		t.Errorf("after a broken file: %d, %v", n, err)
	}
	other.give(t, f, "core.test", 9)
	time.Sleep(1100 * time.Millisecond)
	if _, err := ask("core.test"); err == nil {
		t.Error("a certificate of another authority was accepted")
	}
}
