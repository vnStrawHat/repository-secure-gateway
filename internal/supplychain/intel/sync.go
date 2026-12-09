package intel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	neturl "net/url"
	"strings"
)

// SyncPayload is the payload of an intel-sync job: the task's config, or a
// manual request for one ecosystem.
type SyncPayload struct {
	Source    string `json:"source"`
	Ecosystem string `json:"ecosystem,omitempty"`
}

// Sync downloads <base_url>/<Ecosystem>/all.zip for each requested ecosystem
// through the outbound settings and loads it, skipping files identical to
// the last good load. It returns the first error after trying them all.
func (s *Service) Sync(ctx context.Context, p SyncPayload, logf func(string, ...any)) error {
	src, err := s.source(ctx, p.Source)
	if err != nil {
		return err
	}
	ecos := allEcosystems
	if p.Ecosystem != "" {
		if !known(p.Ecosystem) {
			return ErrNotEcosystem
		}
		if !s.Enabled(p.Ecosystem) {
			return ErrDisabled
		}
		ecos = []string{p.Ecosystem}
	}
	var first error
	for _, eco := range ecos {
		if p.Ecosystem == "" && (!s.Enabled(eco) || IsDistro(eco) && !s.named(ctx, eco)) { // spec 047; 046: Ubuntu alone is 900 MB
			continue
		}
		if err := s.syncOne(ctx, src, eco, logf); err != nil {
			logf("%s: %v", eco, err)
			if first == nil {
				first = err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return first
}

func (s *Service) syncOne(ctx context.Context, src *Source, eco string, logf func(string, ...any)) error {
	url := strings.TrimSuffix(src.BaseURL, "/") + "/" + neturl.PathEscape(eco) + "/all.zip"
	path, sha, err := s.download(ctx, url, eco)
	if err != nil {
		s.recordFailure(ctx, src.ID, eco, err)
		return err
	}
	defer s.removeTemp(path)
	var last string
	err = s.pool.QueryRow(ctx, `SELECT file_sha256 FROM intel_snapshot WHERE source_id = $1 AND ecosystem = $2 AND status = 'ok'
		ORDER BY id DESC LIMIT 1`, src.ID, eco).Scan(&last)
	if err == nil && last == sha {
		logf("%s: unchanged", eco)
		return nil
	}
	snap, err := s.Load(ctx, src.ID, eco, path, sha)
	if err == nil {
		logf("%s: %d records (+%d ~%d -%d)", eco, snap.Records, snap.Added, snap.Updated, snap.Removed)
	}
	return err
}

func (s *Service) download(ctx context.Context, url, eco string) (string, string, error) {
	hc, err := s.client()
	if err != nil {
		return "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "rsg")
	resp, err := hc.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GET %s: status %d", url, resp.StatusCode)
	}
	path, sha, err := s.spool(resp.Body, eco)
	if errors.Is(err, ErrTooLarge) {
		err = fmt.Errorf("GET %s: %w", url, err)
	}
	return path, sha, err
}

// recordFailure stores a failed snapshot for errors before Load runs.
func (s *Service) recordFailure(ctx context.Context, sourceID int64, eco string, cause error) {
	if _, err := s.pool.Exec(context.WithoutCancel(ctx), `INSERT INTO intel_snapshot (source_id, ecosystem, status, error)
		VALUES ($1, $2, 'failed', $3)`, sourceID, eco, cause.Error()); err != nil {
		s.log.Error("intel: recording failed sync", "err", err)
	}
}
