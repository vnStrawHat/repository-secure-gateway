// Package s3store is a blob.Store on an S3-compatible object store.
package s3store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	tm "github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"rsg/internal/storage/blob"
)

// Config is the S3 store configuration with plain-text secrets (the caller
// unseals them).
type Config struct {
	Endpoint  string // empty = AWS
	Region    string
	Bucket    string
	Prefix    string
	PathStyle bool
	AccessKey string
	SecretKey string
}

// Store keeps objects at <prefix>blobs/ab/cd/<sha256> in one bucket.
type Store struct {
	client   *s3.Client
	uploader *tm.Client
	bucket   string
	prefix   string
	tmpDir   string
}

var _ blob.Store = (*Store)(nil)

// New builds the client. It does not contact the server; use Check for that.
func New(ctx context.Context, cfg Config, tmpDir string) (*Store, error) {
	if cfg.Bucket == "" {
		return nil, errors.New("s3store: bucket is required")
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	client := s3.New(s3.Options{
		Region:       region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle,
		// S3-compatible servers often reject the default flexible checksums.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
	})
	uploader := tm.New(client, func(o *tm.Options) {
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	return &Store{client: client, uploader: uploader, bucket: cfg.Bucket, prefix: cfg.Prefix, tmpDir: tmpDir}, nil
}

func (s *Store) key(sha string) *string { return aws.String(s.prefix + blob.Key(sha)) }

func isNotFound(err error) bool {
	var re *awshttp.ResponseError
	return errors.As(err, &re) && re.HTTPStatusCode() == 404
}

// head returns the object size, or blob.ErrNotFound.
func (s *Store) head(ctx context.Context, sha string) (int64, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: s.key(sha)})
	if isNotFound(err) {
		return 0, blob.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return aws.ToInt64(out.ContentLength), nil
}

func (s *Store) Create(ctx context.Context) (blob.TempWriter, error) {
	t, err := blob.NewLocalTemp(s.tmpDir)
	if err != nil {
		return nil, err
	}
	return &tempWriter{LocalTemp: t, s: s}, nil
}

type tempWriter struct {
	*blob.LocalTemp
	s *Store
}

// Commit uploads the temp file unless the object exists already, then
// removes the temp file.
func (w *tempWriter) Commit(ctx context.Context) error {
	tmp, err := w.Path()
	if err != nil {
		return err
	}
	sha, _ := w.Sum()
	_, err = w.s.head(ctx, sha)
	if errors.Is(err, blob.ErrNotFound) {
		err = w.s.upload(ctx, sha, tmp)
	}
	if err != nil {
		return err
	}
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	w.Done()
	return nil
}

func (s *Store) upload(ctx context.Context, sha, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = s.uploader.UploadObject(ctx, &tm.UploadObjectInput{Bucket: &s.bucket, Key: s.key(sha), Body: f})
	return err
}

func (s *Store) Open(ctx context.Context, sha string) (io.ReadSeekCloser, int64, error) {
	size, err := s.head(ctx, sha)
	if err != nil {
		return nil, 0, err
	}
	return &reader{ctx: ctx, s: s, key: s.key(sha), size: size}, size, nil
}

func (s *Store) Exists(ctx context.Context, sha string) (bool, error) {
	_, err := s.head(ctx, sha)
	if errors.Is(err, blob.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) Delete(ctx context.Context, sha string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: s.key(sha)})
	if isNotFound(err) {
		return nil
	}
	return err
}

// Check verifies the bucket is reachable with the configured credentials.
func (s *Store) Check(ctx context.Context) error {
	if _, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &s.bucket}); err != nil {
		return fmt.Errorf("bucket %s: %w", s.bucket, err)
	}
	return nil
}

// reader is a lazy seeker: Seek only moves the offset; the next Read opens a
// ranged GetObject from there and keeps streaming until the next Seek.
type reader struct {
	ctx       context.Context
	s         *Store
	key       *string
	size, off int64
	body      io.ReadCloser
}

func (r *reader) Read(p []byte) (int, error) {
	if r.off >= r.size {
		return 0, io.EOF
	}
	if r.body == nil {
		out, err := r.s.client.GetObject(r.ctx, &s3.GetObjectInput{
			Bucket: &r.s.bucket,
			Key:    r.key,
			Range:  aws.String(fmt.Sprintf("bytes=%d-", r.off)),
		})
		if err != nil {
			return 0, err
		}
		r.body = out.Body
	}
	n, err := r.body.Read(p)
	r.off += int64(n)
	if err == io.EOF && r.off < r.size {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func (r *reader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.off
	case io.SeekEnd:
		offset += r.size
	}
	if offset < 0 {
		return 0, errors.New("s3store: negative seek offset")
	}
	if offset != r.off {
		r.closeBody()
		r.off = offset
	}
	return offset, nil
}

func (r *reader) Close() error {
	r.closeBody()
	return nil
}

func (r *reader) closeBody() {
	if r.body != nil {
		r.body.Close()
		r.body = nil
	}
}
