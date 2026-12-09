package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"rsg/internal/platform/task"
	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/security/audit"
	"rsg/internal/security/auth"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/scanner"
)

// ScanJob scans one image manifest of a repository (spec 030).
const ScanJob = "docker-scan"

const (
	scanTimeout = 30 * time.Minute
	maxReasons  = 10 // reasons kept in a 403 body and its audit entry
)

// Image config media types: other configs are artifacts, not images.
var imageConfigTypes = map[string]bool{
	"application/vnd.docker.container.image.v1+json": true,
	"application/vnd.oci.image.config.v1+json":       true,
}

type scanPayload struct {
	Repository string `json:"repository"`
	Digest     string `json:"digest"` // sha256 hex
}

// isImage reports whether a stored manifest is a single image (not an index).
func isImage(contentType string) bool {
	mt, _, _ := mime.ParseMediaType(contentType)
	return mt == MediaOCIManifest || mt == MediaDockerManifest
}

// QueueScan records a pending scan of the manifest hex in holder and queues
// the job, unless a scan is already recorded.
func (m *Module) QueueScan(ctx context.Context, holder *repo.Repository, hex string) error {
	if holder.Type == "group" {
		return nil
	}
	return pgx.BeginFunc(ctx, m.svc.Pool, func(tx pgx.Tx) error {
		claimed, err := scanner.Claim(ctx, tx, holder.ID, hex)
		if err != nil || !claimed {
			return err
		}
		return task.Enqueue(ctx, tx, ScanJob, scanPayload{holder.Name, hex})
	})
}

// Rescan queues a new scan of a manifest, whatever its state.
func (m *Module) Rescan(ctx context.Context, holder *repo.Repository, hex string) error {
	return pgx.BeginFunc(ctx, m.svc.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO image_scan (repo_id, digest, status) VALUES ($1, $2, 'pending')
			ON CONFLICT (repo_id, digest) DO UPDATE SET status = 'pending', error = ''`, holder.ID, hex); err != nil {
			return err
		}
		return task.Enqueue(ctx, tx, ScanJob, scanPayload{holder.Name, hex})
	})
}

// manifestAsset returns a manifest of holder whose content is hex (by tag
// or by digest) and the image it belongs to.
func (m *Module) manifestAsset(ctx context.Context, holder *repo.Repository, hex string) (*asset.Asset, string, error) {
	var path string
	err := m.svc.Pool.QueryRow(ctx, `SELECT path FROM asset WHERE repo_id = $1 AND sha256 = $2 AND path LIKE '/%/manifests/%'
		ORDER BY path LIKE '%/manifests/sha256:%' DESC LIMIT 1`, holder.ID, hex).Scan(&path)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", format.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	a, err := m.svc.Assets.Get(ctx, holder.ID, path)
	return a, strings.TrimPrefix(path[:strings.LastIndex(path, "/manifests/")], "/"), err
}

// RunScan is the ScanJob handler: it reads the image's layers (proxies fetch
// missing ones from upstream) and stores the inventory or the reason.
func (m *Module) RunScan(ctx context.Context, j *task.Job) error {
	var p scanPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeout)
	defer cancel()
	holder, err := m.svc.Repos.Get(ctx, p.Repository)
	if errors.Is(err, repo.ErrNotFound) {
		j.Logf("repository %s is gone", p.Repository)
		return nil
	}
	if err != nil {
		return err
	}
	ma, image, err := m.manifestAsset(ctx, holder, p.Digest)
	if errors.Is(err, format.ErrNotFound) { // removed since: nothing to scan
		_, err = m.svc.Pool.Exec(ctx, `DELETE FROM image_scan WHERE repo_id = $1 AND digest = $2`, holder.ID, p.Digest)
		j.Logf("%s@sha256:%s is no longer stored", p.Repository, p.Digest)
		return err
	}
	if err != nil {
		return err
	}
	res, scanErr := m.scan(ctx, holder, image, ma, p.Digest)
	if errors.Is(scanErr, errNotImage) {
		_, err = m.svc.Pool.Exec(ctx, `DELETE FROM image_scan WHERE repo_id = $1 AND digest = $2`, holder.ID, p.Digest)
		j.Logf("%s is an index, not an image", image)
		return err
	}
	if err := scanner.Save(context.WithoutCancel(ctx), m.svc.Pool, holder.ID, p.Digest, res, scanErr); err != nil {
		return err
	}
	if scanErr != nil {
		j.Logf("%s/%s@sha256:%s: %v", holder.Name, image, p.Digest, scanErr)
	} else {
		j.Logf("%s/%s@sha256:%s: %s, %d packages, %d findings", holder.Name, image, p.Digest, res.OS, res.Packages, len(res.Findings))
	}
	if m.OnScanned != nil {
		if err := m.OnScanned(context.WithoutCancel(ctx), holder.ID); err != nil {
			j.Logf("refreshing findings: %v", err)
		}
	}
	return nil
}

var errNotImage = errors.New("not an image manifest")

// scan checks that ma is an image and runs the scanner on it through this
// registry, with a pull-only token for that one image.
func (m *Module) scan(ctx context.Context, holder *repo.Repository, image string, ma *asset.Asset, hex string) (*scanner.Result, error) {
	rc, err := m.svc.Assets.Open(ctx, ma)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(io.LimitReader(rc, maxManifest+1))
	rc.Close()
	if err != nil {
		return nil, err
	}
	mf, err := ParseManifest(ma.ContentType, body)
	if err != nil {
		return nil, unsupported(err.Error())
	}
	if len(mf.Manifests) > 0 || !isImage(mf.MediaType) {
		return nil, errNotImage
	}
	if !imageConfigTypes[mf.ConfigMediaType] {
		return nil, unsupported("artifact with config " + mf.ConfigMediaType)
	}
	if m.Scanner == nil {
		return nil, errors.New("no image scanner configured")
	}
	now := m.now()
	tok, err := m.signer.Sign(Claims{Issuer: "rsg", Audience: "rsg", Subject: "system:image-scan", Gen: m.authn.Generation(),
		IssuedAt: now.Unix(), Expires: now.Add(scanTimeout + 5*time.Minute).Unix(), Scan: true,
		Access: []Access{{Type: "repository", Name: holder.Name + "/" + image, Actions: []string{"pull"}}}})
	if err != nil {
		return nil, err
	}
	return m.Scanner.Scan(ctx, scanner.Target{Host: m.ScanHost, Insecure: m.ScanInsecure, Token: tok,
		Ref: holder.Name + "/" + image + "@sha256:" + hex})
}

func unsupported(msg string) error { return fmt.Errorf("%w: %s", scanner.ErrUnsupported, msg) }

// checkImage applies the image rules to a pull of the image manifest a:
// a manifest without a scan gets one queued and is served meanwhile, as are
// images that are unsupported, failed or without a scanner database (030, 031).
func (m *Module) checkImage(r *http.Request, q *request, holder *repo.Repository, image string, a *asset.Asset) (policy.Decision, error) {
	allow := policy.Decision{Action: policy.Allow}
	if q.claims.Scan || holder.Type == "group" || !isImage(a.ContentType) {
		return allow, nil
	}
	ctx := r.Context()
	scan, err := scanner.Get(ctx, m.svc.Pool, holder.ID, a.SHA256)
	if err != nil {
		return allow, err
	}
	if scan == nil {
		return allow, m.QueueScan(context.WithoutCancel(ctx), holder, a.SHA256)
	}
	if scan.Status != scanner.Scanned || scan.Result == nil {
		return allow, nil
	}
	d, err := m.svc.Policy.CheckImage(ctx, format.Target(holder), image, scanner.Matches(scan.Result))
	if err != nil || d.Action == policy.Allow {
		return d, err
	}
	if n := len(d.Reasons); n > maxReasons {
		d.Reasons = append(d.Reasons[:maxReasons:maxReasons], fmt.Sprintf("and %d more", n-maxReasons))
	}
	ev := auth.AuditEntry(r, "policy."+d.Action, "image", holder.Format+":"+image+"@sha256:"+a.SHA256, map[string]any{
		"repository": holder.Name, "requested": q.Repo.Name, "image": image, "digest": "sha256:" + a.SHA256, "reasons": d.Reasons,
	})
	if err := audit.Write(context.WithoutCancel(ctx), m.svc.Pool, ev); err != nil {
		m.svc.Log.ErrorContext(ctx, "policy audit failed", "err", err)
	}
	return d, nil
}

// RescanJob queues a scan of every stored image after a scanner database
// update (spec 031).
const RescanJob = "docker-rescan-all"

// queueMissing queues a scan job for every image_scan row matching cond
// that has no queued or running job.
func (m *Module) queueMissing(ctx context.Context, cond string) (int, error) {
	tag, err := m.svc.Pool.Exec(ctx, `INSERT INTO job (type, payload, status)
		SELECT $1, jsonb_build_object('repository', r.name, 'digest', s.digest), 'queued'
		FROM image_scan s JOIN repository r ON r.id = s.repo_id
		WHERE `+cond+` AND NOT EXISTS (SELECT 1 FROM job j WHERE j.type = $1 AND j.status IN ('queued', 'running')
			AND j.payload->>'repository' = r.name AND j.payload->>'digest' = s.digest)`, ScanJob)
	return int(tag.RowsAffected()), err
}

// RescanAll is the RescanJob handler.
func (m *Module) RescanAll(ctx context.Context, j *task.Job) error {
	n, err := m.queueMissing(ctx, "true")
	j.Logf("scans queued: %d", n)
	return err
}

// RescanNoData queues the scans that found no scanner database, once one
// is present (a new database, or a new leader that downloaded it, spec 054).
func (m *Module) RescanNoData(ctx context.Context) (int, error) {
	return m.queueMissing(ctx, "s.status = 'no-data'")
}

// ResumeScans queues the pending scans that lost their job (an interrupted
// or failed job before it saved a result); called at startup.
func (m *Module) ResumeScans(ctx context.Context) error {
	n, err := m.queueMissing(ctx, "s.status = 'pending'")
	if n > 0 {
		m.svc.Log.Info("image scans resumed", "count", n)
	}
	return err
}
