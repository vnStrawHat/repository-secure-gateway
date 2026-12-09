// Package stores maps blob_store rows to Store implementations.
package stores

import (
	"context"
	"encoding/json"
	"fmt"

	"rsg/internal/security/secret"
	"rsg/internal/storage/blob"
	"rsg/internal/storage/blob/filestore"
	"rsg/internal/storage/blob/s3store"
)

type fileConfig struct {
	Path string `json:"path"`
}

type s3Config struct {
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	PathStyle bool   `json:"path_style"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"` // sealed
}

// Opener returns a blob.Opener; box decrypts sealed secrets, tmpDir holds
// temp copies for every store.
func Opener(box *secret.Box, tmpDir string) blob.Opener {
	return func(ctx context.Context, typ string, raw json.RawMessage) (blob.Store, error) {
		switch typ {
		case "file":
			var c fileConfig
			if err := json.Unmarshal(raw, &c); err != nil || c.Path == "" {
				return nil, fmt.Errorf("file config: path required (%v)", err)
			}
			return filestore.New(c.Path)
		case "s3":
			var c s3Config
			if err := json.Unmarshal(raw, &c); err != nil {
				return nil, fmt.Errorf("s3 config: %w", err)
			}
			sk, err := box.Open(c.SecretKey)
			if err != nil {
				return nil, err
			}
			return s3store.New(ctx, s3store.Config{
				Endpoint: c.Endpoint, Region: c.Region, Bucket: c.Bucket, Prefix: c.Prefix,
				PathStyle: c.PathStyle, AccessKey: c.AccessKey, SecretKey: sk,
			}, tmpDir)
		}
		return nil, fmt.Errorf("unknown blob store type %q", typ)
	}
}
