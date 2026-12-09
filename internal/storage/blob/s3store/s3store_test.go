package s3store

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"rsg/internal/storage/blob/blobtest"
)

// newTestStore creates a unique bucket on the dev S3 server, removed with
// its objects at cleanup.
func newTestStore(t *testing.T, prefix string) (*Store, string) {
	t.Helper()
	cfg := Config{
		Endpoint:  os.Getenv("RSG_TEST_S3_ENDPOINT"),
		AccessKey: os.Getenv("RSG_TEST_S3_ACCESS_KEY"),
		SecretKey: os.Getenv("RSG_TEST_S3_SECRET_KEY"),
		Prefix:    prefix,
		PathStyle: true,
	}
	if cfg.Endpoint == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		t.Fatal("RSG_TEST_S3_ENDPOINT, RSG_TEST_S3_ACCESS_KEY, RSG_TEST_S3_SECRET_KEY must be set (scripts/lib/env.sh)")
	}
	cfg.Bucket = "rsg-test-" + strings.ToLower(rand.Text()[:12])
	tmp := t.TempDir()
	s, err := New(t.Context(), cfg, tmp)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &cfg.Bucket}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: &cfg.Bucket})
		for p.HasMorePages() {
			page, err := p.NextPage(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			for _, o := range page.Contents {
				if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &cfg.Bucket, Key: o.Key}); err != nil {
					t.Error(err)
				}
			}
		}
		if _, err := s.client.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: &cfg.Bucket}); err != nil {
			t.Error(err)
		}
	})
	return s, tmp
}

func TestStore(t *testing.T) {
	s, tmp := newTestStore(t, "pfx/")
	blobtest.Run(t, s, tmp)

	sha := blobtest.Put(t, s, []byte("layout"))
	if _, err := s.client.HeadObject(t.Context(), &s3.HeadObjectInput{
		Bucket: &s.bucket, Key: aws.String("pfx/blobs/" + sha[:2] + "/" + sha[2:4] + "/" + sha),
	}); err != nil {
		t.Fatalf("object not at the prefixed key: %v", err)
	}
}

// TestMultipart stores an object above the multipart threshold (16 MiB).
func TestMultipart(t *testing.T) {
	s, _ := newTestStore(t, "")
	data := make([]byte, 17<<20)
	rand.Read(data)
	sha := blobtest.Put(t, s, data)
	if got := blobtest.ReadAll(t, s, sha); !bytes.Equal(got, data) {
		t.Fatal("multipart object read back differs")
	}
}

type countingClient struct {
	gets atomic.Int32
}

func (c *countingClient) Do(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet {
		c.gets.Add(1)
	}
	return http.DefaultClient.Do(r)
}

// TestLazyReader checks the access pattern of http.ServeContent: seeking to
// the end and back must not download, and sequential reads use one GET.
func TestLazyReader(t *testing.T) {
	s, _ := newTestStore(t, "")
	data := []byte("0123456789abcdef")
	sha := blobtest.Put(t, s, data)

	c := &countingClient{}
	s.client = s3.New(s.client.Options(), func(o *s3.Options) { o.HTTPClient = c })
	r, _, err := s.Open(t.Context(), sha)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Seek(0, io.SeekEnd)
	r.Seek(0, io.SeekStart)
	if c.gets.Load() != 0 {
		t.Fatalf("Seek issued %d GETs", c.gets.Load())
	}
	buf := make([]byte, 4)
	io.ReadFull(r, buf)
	r.Seek(0, io.SeekCurrent)
	rest, err := io.ReadAll(r)
	if err != nil || string(buf)+string(rest) != string(data) {
		t.Fatalf("read %q%q, %v", buf, rest, err)
	}
	if n := c.gets.Load(); n != 1 {
		t.Fatalf("%d GETs, want 1", n)
	}
	r.Seek(8, io.SeekStart)
	io.ReadFull(r, buf)
	if string(buf) != "89ab" || c.gets.Load() != 2 {
		t.Fatalf("after Seek(8): %q, %d GETs", buf, c.gets.Load())
	}
}

func TestCheckMissingBucket(t *testing.T) {
	s, _ := newTestStore(t, "")
	s.bucket += "-missing"
	if err := s.Check(t.Context()); err == nil {
		t.Fatal("Check succeeded on a missing bucket")
	}
}
