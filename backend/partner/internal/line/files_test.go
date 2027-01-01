package line

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"binascore.local/backend/partner/internal/forms"
	"binascore.local/backend/platform/inside"
)

// fileServer is the server of a partner. It lives only in memory.
type fileServer struct {
	*sftp.Client
	visits atomic.Int32
}

func files(t *testing.T) (*fileServer, *Lines, inside.PartnerLine, Secret) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	host, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	c := &ssh.ServerConfig{
		PasswordCallback: func(m ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if m.User() != "binas" || string(password) != "p" {
				return nil, io.EOF
			}
			return nil, nil
		},
		PublicKeyCallback: func(m ssh.ConnMetadata, shown ssh.PublicKey) (*ssh.Permissions, error) {
			if m.User() != "binas" || string(shown.Marshal()) != string(host.PublicKey().Marshal()) {
				return nil, io.EOF
			}
			return nil, nil
		},
	}
	c.AddHostKey(host)
	disk := sftp.InMemHandler()
	serve := func(channel io.ReadWriteCloser) { _ = sftp.NewRequestServer(channel, disk).Serve() }
	s := &fileServer{}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			line, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				_, channels, requests, err := ssh.NewServerConn(line, c)
				if err != nil {
					return
				}
				s.visits.Add(1)
				go ssh.DiscardRequests(requests)
				for ask := range channels {
					channel, more, err := ask.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range more {
							_ = r.Reply(r.Type == "subsystem", nil)
						}
					}()
					go serve(channel)
				}
			}()
		}
	}()
	// The partner works on the same disk.
	ours, theirs := net.Pipe()
	go serve(theirs)
	if s.Client, err = sftp.NewClientPipe(ours, ours); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/bank", "/bank/in", "/bank/out"} {
		if err := s.Mkdir(name); err != nil {
			t.Fatal(err)
		}
	}
	secret := Secret{"user": "binas", "password": "p", "key": string(pem.EncodeToMemory(block))}
	l := New(here, func(context.Context, inside.PartnerLine) (Secret, error) { return secret, nil })
	return s, l, inside.PartnerLine{Code: "P", Type: "files", Address: "sftp://" + listener.Addr().String() + "/bank", SignIn: "password", WaitSeconds: 3,
		HostKey: string(ssh.MarshalAuthorizedKey(host.PublicKey()))}, secret
}

func (s *fileServer) has(t *testing.T, name string) string {
	t.Helper()
	f, err := s.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	content, _ := io.ReadAll(f)
	return string(content)
}

func (s *fileServer) put(t *testing.T, name, content string) {
	t.Helper()
	f, err := s.Create(name + ".new")
	if err != nil {
		t.Error(err)
		return
	}
	_, _ = io.WriteString(f, content)
	_ = f.Close()
	if err := s.Rename(name+".new", name); err != nil {
		t.Error(err)
	}
}

var (
	leave = inside.PartnerService{Service: "send", Path: "/in/{reference}.csv", AnswerPath: "/out/{reference}.csv",
		Fields: []inside.PartnerField{{Ours: "reference", Theirs: "ref"}, {Ours: "to_name", Theirs: "name"}},
		Reads:  []inside.PartnerRead{{What: "code", Theirs: "code"}}, Answers: []inside.PartnerAnswer{{Theirs: "00", Result: "paid"}, {Theirs: "14", Result: "failed"}}}
	asks = inside.PartnerService{Service: "status", Path: "/out/{first_reference}.csv", Reads: leave.Reads, Answers: leave.Answers}
)

// A payment leaves one file, whole or not at all, and its answer is a file too.
func TestFiles(t *testing.T) {
	t.Parallel()
	s, l, to, secret := files(t)
	go func() {
		for s.has(t, "/bank/in/1.csv") == "" {
			time.Sleep(50 * time.Millisecond)
		}
		s.put(t, "/bank/out/1.csv", "\ufeffref,code\n1,00\n")
	}()
	values := forms.Values{"reference": "1", "to_name": "Almaz, \"A\"\nTesfaye"}
	expect(t, "with an answer", l.Send(t.Context(), to, leave, values), "paid ")
	if got := s.has(t, "/bank/in/1.csv"); got != "ref,name\n1,\"Almaz, \"\"A\"\"\nTesfaye\"\n" {
		t.Errorf("the file: %q", got)
	}
	// The same payment never leaves a second file, also not one with other content.
	expect(t, "again", l.Send(t.Context(), to, leave, forms.Values{"reference": "1"}), "unknown no_answer")
	if got := s.has(t, "/bank/in/1.csv"); !strings.Contains(got, "Almaz") {
		t.Errorf("the file was replaced: %q", got)
	}

	to.WaitSeconds, to.SignIn = 1, "key"
	// As it comes out of a field that joins all lines.
	secret["key"] = strings.ReplaceAll(secret["key"], "\n", "")
	expect(t, "no answer yet", l.Send(t.Context(), to, leave, forms.Values{"reference": "2"}), "unknown no_answer")
	if s.has(t, "/bank/in/2.csv") == "" {
		t.Error("the second file is not there")
	}
	ask := forms.Values{"first_reference": "2"}
	expect(t, "asked too early", l.Send(t.Context(), to, asks, ask), "unknown no_answer")
	s.put(t, "/bank/out/2.csv", "code\n14\n")
	expect(t, "asked later", l.Send(t.Context(), to, asks, ask), "failed ")
	s.put(t, "/bank/out/3.csv", "code\n00\n00\n")
	expect(t, "two answers in one file", l.Send(t.Context(), to, asks, forms.Values{"first_reference": "3"}), "unknown answer_unreadable")
	if list, _ := s.ReadDir("/bank/in"); len(list) != 2 {
		t.Errorf("%d files, and halves of files may not stay", len(list))
	}
	if content, err := l.Fetch(t.Context(), to, "/out/2.csv"); err != nil || string(content) != "code\n14\n" {
		t.Errorf("fetched: %q %v", content, err)
	}
	if _, err := l.Fetch(t.Context(), to, "/out/none.csv"); err != ErrNoFile {
		t.Errorf("a file that is not there: %v", err)
	}
	if _, err := l.Fetch(t.Context(), to, "/../other/2.csv"); Trouble(err) != WrongSetting {
		t.Errorf("another folder: %v", err)
	}
}

// Before the file has its name, the partner surely did not get it.
func TestFilesThatNeverLeft(t *testing.T) {
	t.Parallel()
	s, l, to, secret := files(t)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	shown, err := ssh.NewPublicKey(other)
	if err != nil {
		t.Fatal(err)
	}
	stranger, nobody := to, to
	stranger.HostKey = string(ssh.MarshalAuthorizedKey(shown))
	nobody.Address = "sftp://127.0.0.1:1"
	values := forms.Values{"reference": "1"}
	expect(t, "another server", l.Send(t.Context(), stranger, leave, values), "not_sent no_connection")
	if s.visits.Load() != 0 {
		t.Error("we signed in on a server that we do not know")
	}
	expect(t, "no server", l.Send(t.Context(), nobody, leave, values), "not_sent no_connection")
	away := leave
	away.Path = "/nowhere/{reference}.csv"
	out := l.Send(t.Context(), to, away, values)
	if out.Result == inside.ResultPaid || s.has(t, "/bank/in/1.csv") != "" {
		t.Errorf("a folder that is not there: %v", out)
	}
	// A value of a payment stays one name, whatever is in it.
	expect(t, "out of the folder", l.Send(t.Context(), to, leave, forms.Values{"reference": "../../1"}), "unknown no_answer")
	if list, _ := s.ReadDir("/bank/in"); len(list) != 1 || s.has(t, "/1.csv") != "" {
		t.Error("a payment left the folder of the partner")
	}
	secret["password"] = "wrong"
	expect(t, "a wrong password", l.Send(t.Context(), to, leave, values), "not_sent no_access")
}
