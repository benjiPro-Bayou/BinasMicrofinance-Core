package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
)

var ctx = context.Background()

func bucket(t *testing.T) *Bucket {
	t.Helper()
	endpoint := os.Getenv("TEST_STORAGE")
	if endpoint == "" {
		t.Fatal("TEST_STORAGE is not set; run the tests with: make test")
	}
	b, err := Open(Config{Endpoint: endpoint, Bucket: "t" + uuid.NewString(), AccessKey: "test", SecretKey: "testtest", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func text(s string) func(io.Writer) error {
	return func(w io.Writer) error { _, err := io.WriteString(w, s); return err }
}

func TestALockedFileStays(t *testing.T) {
	b := bucket(t)
	if err := b.MakeLocked(ctx); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(48 * time.Hour)
	first, err := b.SaveLocked(ctx, "audit/one", until, text("first"))
	if err != nil {
		t.Fatal(err)
	}
	// The test signs in as the administrator of the storage.
	if err := b.client.RemoveObject(ctx, b.name, "audit/one", minio.RemoveObjectOptions{VersionID: first.Version, GovernanceBypass: true}); err == nil {
		t.Error("the administrator removed a locked file")
	}
	sooner, mode := time.Now().Add(time.Hour), minio.Compliance
	if err := b.client.PutObjectRetention(ctx, b.name, "audit/one", minio.PutObjectRetentionOptions{
		VersionID: first.Version, Mode: &mode, RetainUntilDate: &sooner, GovernanceBypass: true}); err == nil {
		t.Error("the administrator made the lock shorter")
	}
	second, err := b.SaveLocked(ctx, "audit/one", until, text("second"))
	if err != nil {
		t.Fatal(err)
	}
	// Removing without a version only hides the name; both files stay.
	_ = b.client.RemoveObject(ctx, b.name, "audit/one", minio.RemoveObjectOptions{})
	for want, f := range map[string]File{"first": first, "second": second} {
		var got strings.Builder
		if err := b.Read(ctx, f, &got); err != nil || got.String() != want {
			t.Errorf("%s: %q, %v", want, got.String(), err)
		}
		if err := b.Verify(ctx, f); err != nil {
			t.Errorf("%s: %v", want, err)
		}
	}
	wrong := first
	wrong.SHA256 = make([]byte, 32)
	if err := b.Verify(ctx, wrong); err == nil {
		t.Error("a file that differs from the note was accepted")
	}
}

func TestAStorageWithoutLockIsRefused(t *testing.T) {
	b := bucket(t)
	if err := b.client.MakeBucket(ctx, b.name, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SaveLocked(ctx, "x", time.Now().Add(time.Hour), text("x")); err == nil {
		t.Error("a file without a lock was accepted")
	}
}

func TestAFileThatStopsHalfwayIsNotSaved(t *testing.T) {
	b := bucket(t)
	if err := b.MakeLocked(ctx); err != nil {
		t.Fatal(err)
	}
	broken := errors.New("broken")
	if _, err := b.SaveLocked(ctx, "x", time.Now().Add(time.Hour), func(w io.Writer) error {
		_, _ = io.WriteString(w, "half")
		return broken
	}); !errors.Is(err, broken) {
		t.Errorf("error: %v", err)
	}
	if names, err := b.Names(ctx, ""); err != nil || len(names) != 0 {
		t.Errorf("saved %v, %v", names, err)
	}
}

func TestAPlainFile(t *testing.T) {
	b := bucket(t)
	if err := b.Make(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(ctx, "a/b", []byte("photo")); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(ctx, "a/b", []byte("other")); err == nil {
		t.Error("a file replaced another one")
	}
	if got, err := b.Load(ctx, "a/b"); err != nil || string(got) != "photo" {
		t.Errorf("%q, %v", got, err)
	}
	for range 2 {
		if err := b.Remove(ctx, "a/b"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Load(ctx, "a/b"); !errors.Is(err, ErrMissing) {
		t.Errorf("after it was removed: %v", err)
	}
}
