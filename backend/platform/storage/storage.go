// Package storage keeps files outside the database, in any storage with an S3
// interface. A locked file cannot be changed or removed before its time, also
// not by an administrator of the storage.
package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Config struct {
	Endpoint, Bucket     string
	AccessKey, SecretKey string
	Plain                bool // no encryption on the way, only for test copies
	Tries                int  // for each request; 0 is what the library does
}

type Bucket struct {
	client *minio.Client
	name   string
}

// File is one saved file. Version tells it apart from a later file with the
// same name, which never replaces it.
type File struct {
	Name, Version string
	SHA256        []byte
	LockedUntil   time.Time
}

// ErrNotLocked: the storage took the file but does not protect it.
var ErrNotLocked = errors.New("the storage does not lock the file")

func Open(c Config) (*Bucket, error) {
	client, err := minio.New(c.Endpoint, &minio.Options{
		Creds: credentials.NewStaticV4(c.AccessKey, c.SecretKey, ""), Secure: !c.Plain, BucketLookup: minio.BucketLookupPath, MaxRetries: c.Tries})
	if err != nil {
		return nil, err
	}
	return &Bucket{client, c.Bucket}, nil
}

// MakeLocked makes the bucket, when it is not there yet. Locking can only be
// switched on now.
func (b *Bucket) MakeLocked(ctx context.Context) error {
	return b.make(ctx, minio.MakeBucketOptions{ObjectLocking: true})
}

func (b *Bucket) make(ctx context.Context, o minio.MakeBucketOptions) error {
	there, err := b.client.BucketExists(ctx, b.name)
	if err != nil || there {
		return err
	}
	return b.client.MakeBucket(ctx, b.name, o)
}

// Make makes a bucket whose files may be removed again, when it is not there
// yet. Then it saves, reads and removes a file, because a promise is not enough.
func (b *Bucket) Make(ctx context.Context) error {
	if err := b.make(ctx, minio.MakeBucketOptions{}); err != nil {
		return err
	}
	name := "test/" + rand.Text()
	if err := b.Save(ctx, name, []byte(name)); err != nil {
		return err
	}
	back, err := b.Load(ctx, name)
	if err == nil && string(back) != name {
		err = errors.New("storage: the file came back changed")
	}
	return errors.Join(err, b.Remove(ctx, name))
}

// ErrThere: a file with this name is there already.
var ErrThere = errors.New("storage: this file is there already")

// Save saves a small file whole. It never replaces another one.
func (b *Bucket) Save(ctx context.Context, name string, content []byte) error {
	o := minio.PutObjectOptions{ContentType: "application/octet-stream", SendContentMd5: true}
	o.SetMatchETagExcept("*")
	_, err := b.client.PutObject(ctx, b.name, name, bytes.NewReader(content), int64(len(content)), o)
	if minio.ToErrorResponse(err).Code == "PreconditionFailed" {
		return fmt.Errorf("%w: %s", ErrThere, name)
	}
	return err
}

// ErrMissing: the storage does not have this file.
var ErrMissing = errors.New("storage: this file is missing")

// Load reads a small file whole.
func (b *Bucket) Load(ctx context.Context, name string) ([]byte, error) {
	var out bytes.Buffer
	err := b.Read(ctx, File{Name: name}, &out)
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return nil, fmt.Errorf("%w: %s", ErrMissing, name)
	}
	return out.Bytes(), err
}

// Remove takes a file away. One that is not there is no mistake.
func (b *Bucket) Remove(ctx context.Context, name string) error {
	return b.client.RemoveObject(ctx, b.name, name, minio.RemoveObjectOptions{})
}

// SaveLocked saves what write writes and locks it. Then it asks the storage
// for the lock and reads the whole file back, because a promise is not enough.
func (b *Bucket) SaveLocked(ctx context.Context, name string, until time.Time, write func(io.Writer) error) (File, error) {
	until = until.UTC().Truncate(time.Second)
	reader, writer := io.Pipe()
	sent := sha256.New()
	go func() { writer.CloseWithError(write(io.MultiWriter(writer, sent))) }()
	info, err := b.client.PutObject(ctx, b.name, name, reader, -1, minio.PutObjectOptions{
		ContentType: "application/gzip", PartSize: 16 << 20, SendContentMd5: true,
		Mode: minio.Compliance, RetainUntilDate: until})
	reader.CloseWithError(err) // ends the writer when the storage gave up
	if err != nil {
		return File{}, err
	}
	f := File{Name: name, Version: info.VersionID, SHA256: sent.Sum(nil), LockedUntil: until}
	if err := b.Verify(ctx, f); err != nil {
		return File{}, err
	}
	return f, nil
}

// Verify checks that the file is still there, unchanged and locked.
func (b *Bucket) Verify(ctx context.Context, f File) error {
	mode, until, err := b.client.GetObjectRetention(ctx, b.name, f.Name, f.Version)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotLocked, err)
	}
	if f.Version == "" || mode == nil || *mode != minio.Compliance || until == nil || until.Before(f.LockedUntil) {
		return ErrNotLocked
	}
	h := sha256.New()
	if err := b.Read(ctx, f, h); err != nil {
		return err
	}
	if string(h.Sum(nil)) != string(f.SHA256) {
		return fmt.Errorf("storage: %s is not what was saved", f.Name)
	}
	return nil
}

func (b *Bucket) Read(ctx context.Context, f File, to io.Writer) error {
	object, err := b.client.GetObject(ctx, b.name, f.Name, minio.GetObjectOptions{VersionID: f.Version})
	if err != nil {
		return err
	}
	defer object.Close()
	_, err = io.Copy(to, object)
	return err
}

// Names lists the files whose names start with prefix.
func (b *Bucket) Names(ctx context.Context, prefix string) ([]string, error) {
	var names []string
	for o := range b.client.ListObjects(ctx, b.name, minio.ListObjectsOptions{Prefix: prefix, Recursive: true}) {
		if o.Err != nil {
			return nil, o.Err
		}
		names = append(names, o.Key)
	}
	return names, nil
}

// ErrRefused: the storage answers but does not know the key or the bucket.
var ErrRefused = errors.New("the storage refuses this access")

// Try saves a small file, reads it back and removes it.
func (b *Bucket) Try(ctx context.Context, name string) error {
	content := "a test of Binas Core"
	info, err := b.client.PutObject(ctx, b.name, name, strings.NewReader(content), int64(len(content)), minio.PutObjectOptions{ContentType: "text/plain"})
	if err != nil {
		if code := minio.ToErrorResponse(err).StatusCode; code >= 400 && code < 500 {
			return fmt.Errorf("%w: %w", ErrRefused, err)
		}
		return err
	}
	var back strings.Builder
	if err := b.Read(ctx, File{Name: name, Version: info.VersionID}, &back); err != nil {
		return err
	}
	if back.String() != content {
		return errors.New("storage: the file came back changed")
	}
	return b.client.RemoveObject(ctx, b.name, name, minio.RemoveObjectOptions{VersionID: info.VersionID})
}
