package docker

import (
	"context"
	"errors"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
	"rsg/internal/supplychain/scanner"
)

// ImageReport is the scan state of a tag or digest (spec 030).
type ImageReport struct {
	Repository string        `json:"repository"` // the leaf holding it
	Image      string        `json:"image"`
	Ref        string        `json:"ref"`
	Images     []ImageResult `json:"images"` // the image, or the stored children of an index
}

// ImageResult is one image manifest's scan and what the rules make of it.
type ImageResult struct {
	Digest    string              `json:"digest"`
	Status    string              `json:"status"` // pending | scanned | no-data | unsupported | failed
	OS        string              `json:"os"`
	EOSL      bool                `json:"eosl"` // end of life: the vendor no longer publishes fixes
	Packages  int                 `json:"packages"`
	ScannedAt *time.Time          `json:"scanned_at"`
	Error     string              `json:"error,omitempty"`
	Findings  []policy.ImageMatch `json:"findings"`
	Decision  policy.Decision     `json:"decision"`
}

// Report returns the scans of image:ref as seen through rp (a group reports
// the first member that holds it). Images without a scan get one queued.
func (m *Module) Report(ctx context.Context, rp *repo.Repository, image, ref string) (*ImageReport, error) {
	leaves, err := m.svc.Leaves(ctx, rp)
	if err != nil {
		return nil, err
	}
	path := "/" + image + "/manifests/" + ref
	for _, l := range leaves {
		_, err := m.svc.Assets.Get(ctx, l.ID, path)
		if errors.Is(err, asset.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		hexes, err := m.tagImages(ctx, l, image, path)
		if err != nil {
			return nil, err
		}
		out := &ImageReport{Repository: l.Name, Image: image, Ref: ref, Images: []ImageResult{}}
		for _, hex := range hexes {
			res, err := m.result(ctx, l, image, hex)
			if err != nil {
				return nil, err
			}
			out.Images = append(out.Images, *res)
		}
		return out, nil
	}
	return nil, format.ErrNotFound
}

func (m *Module) result(ctx context.Context, holder *repo.Repository, image, hex string) (*ImageResult, error) {
	res := &ImageResult{Digest: "sha256:" + hex, Status: scanner.Pending, Findings: []policy.ImageMatch{}, Decision: policy.Decision{Action: policy.Allow}}
	scan, err := scanner.Get(ctx, m.svc.Pool, holder.ID, hex)
	if err != nil {
		return nil, err
	}
	if scan == nil {
		return res, m.QueueScan(ctx, holder, hex)
	}
	res.Status, res.ScannedAt, res.Error = scan.Status, scan.ScannedAt, scan.Error
	if scan.Status != scanner.Scanned || scan.Result == nil {
		return res, nil
	}
	res.OS, res.EOSL, res.Packages = scan.Result.OS, scan.Result.EOSL, scan.Result.Packages
	ms := scanner.Matches(scan.Result)
	res.Findings = ms
	res.Decision, err = m.svc.Policy.CheckImage(ctx, format.Target(holder), image, ms)
	return res, err
}
