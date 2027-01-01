package line

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"binascore.local/backend/partner/internal/forms"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/outside"
)

// maxFile is the largest daily file that is fetched. The core takes no more.
const maxFile = 20 << 20

// ErrNoFile: the partner did not leave this file yet.
var ErrNoFile = errors.New("line: the file is not there")

// folder is the server of a partner where files lie.
type folder struct {
	*sftp.Client
	base  string
	close func()
}

// open signs in on the server for files. Only the server whose key is in the
// settings is trusted, because nobody could ask at the first connection.
func (l *Lines) open(ctx context.Context, to inside.PartnerLine, secret Secret) (*folder, error) {
	u, err := url.Parse(to.Address)
	if err != nil || u.Scheme != "sftp" {
		return nil, errAddress
	}
	known, _, _, _, err := ssh.ParseAuthorizedKey([]byte(to.HostKey))
	if err != nil {
		return nil, errAddress
	}
	c := &ssh.ClientConfig{User: secret["user"], HostKeyCallback: ssh.FixedHostKey(known), HostKeyAlgorithms: algorithms(known)}
	switch {
	case secret["user"] == "":
		return nil, errAccess
	case to.SignIn == "password" && secret["password"] != "":
		c.Auth = []ssh.AuthMethod{ssh.Password(secret["password"])}
	case to.SignIn == "key":
		key, err := ssh.ParsePrivateKey([]byte(secret["key"]))
		if err != nil {
			return nil, errAccess
		}
		c.Auth = []ssh.AuthMethod{ssh.PublicKeys(key)}
	default:
		return nil, errAccess
	}
	port := u.Port()
	if port == "" {
		port = "22"
	}
	line, err := outside.Dialer(l.reachable).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, err
	}
	// Whoever waits for this server gives up at the same moment.
	stop := context.AfterFunc(ctx, func() { _ = line.Close() })
	safe, channels, requests, err := ssh.NewClientConn(line, u.Host, c)
	if err != nil {
		stop()
		_ = line.Close()
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, errAccess
		}
		return nil, err
	}
	client, err := sftp.NewClient(ssh.NewClient(safe, channels, requests))
	if err != nil {
		stop()
		_ = safe.Close()
		return nil, err
	}
	// Only the connection is closed. A polite end would wait for the partner.
	return &folder{Client: client, base: u.Path, close: func() { stop(); _ = safe.Close() }}, nil
}

// algorithms keeps the server from showing another kind of key than the known one.
func algorithms(known ssh.PublicKey) []string {
	if known.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{known.Type()}
}

// at gives the place of a file. No value of a payment may lead to another folder.
func (f *folder) at(name string) (string, error) {
	if !strings.HasPrefix(name, "/") || path.Clean(name) != name || name == "/" {
		return "", errAddress
	}
	return path.Join("/", f.base, name), nil
}

func (f *folder) read(name string, most int64) ([]byte, error) {
	name, err := f.at(name)
	if err != nil {
		return nil, err
	}
	file, err := f.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoFile
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, most+1))
	if err == nil && int64(len(content)) > most {
		err = errors.New("line: the file is too long")
	}
	return content, err
}

// leave writes a file under another name first, so that the partner never reads
// half of it. The last step gives it its name, and only from then on the
// partner can have it. A file that is there already is never replaced.
func (f *folder) leave(name string, content []byte) (sent bool, err error) {
	if name, err = f.at(name); err != nil {
		return false, err
	}
	if _, err := f.Lstat(name); err == nil {
		return true, errors.New("line: this file was left before")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	half := name + ".part"
	file, err := f.Create(half)
	if err != nil {
		return false, err
	}
	_, err = file.Write(content)
	if err := errors.Join(err, file.Close()); err != nil {
		return false, err
	}
	return true, f.Rename(half, name)
}

// files leaves the file of a payment and waits for the answer, or reads what
// the partner left.
func (l *Lines) files(ctx context.Context, to inside.PartnerLine, secret Secret, s inside.PartnerService, m, answer forms.Message) (body []byte, sent bool, err error) {
	f, err := l.open(ctx, to, secret)
	if err != nil {
		return nil, false, err
	}
	defer f.close()
	if !forms.Leaves(s.Service) {
		body, err = f.read(m.Path, maxAnswer)
		return body, true, err
	}
	if sent, err = f.leave(m.Path, m.Body); err != nil {
		return nil, sent, err
	}
	if answer.Path == "" {
		return nil, true, ErrNoFile
	}
	for {
		if body, err = f.read(answer.Path, maxAnswer); !errors.Is(err, ErrNoFile) {
			return body, true, err
		}
		select {
		case <-ctx.Done():
			return nil, true, ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

// Fetch reads a file of the day that the partner left for us.
func (l *Lines) Fetch(ctx context.Context, to inside.PartnerLine, name string) ([]byte, error) {
	secret, err := l.secret(ctx, to)
	if err != nil {
		return nil, errAccess
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	f, err := l.open(ctx, to, secret)
	if err != nil {
		return nil, err
	}
	defer f.close()
	return f.read(name, maxFile)
}

// Trouble is the short word for an error of Fetch.
func Trouble(err error) string {
	switch {
	case errors.Is(err, errAccess):
		return NoAccess
	case errors.Is(err, errAddress):
		return WrongSetting
	}
	return NoConnection
}
