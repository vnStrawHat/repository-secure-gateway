package pypi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"rsg/internal/repository/format"
	"rsg/internal/repository/repo"
	"rsg/internal/storage/asset"
	"rsg/internal/storage/blob"
)

// Rebuild makes a hosted repository's project pages match its stored files
// (spec 050): files without an entry are added (name, sha256, size and
// upload time from the stored asset, requires-python from the file's core
// metadata), entries without a file dropped, a missing page created and one
// without files deleted. Entries already listed are kept as they are
// (requires-python, yanked). A page whose blob is missing or that does not
// parse is recreated like a missing one (spec 051); other storage errors
// fail the job. With a content check (spec 052) a file whose content is
// missing counts as not stored. A proxy drops its
// cached root index names, so the next request parses the stored copy again.
func Rebuild(ctx context.Context, svc *format.Services, rp *repo.Repository, opt format.RebuildOptions, logf func(string, ...any)) error {
	switch rp.Type {
	case "proxy":
		dropRoots(rp.ID)
		logf("dropped the root index names parsed from the stored copy")
		return nil
	case "hosted":
	default:
		return fmt.Errorf("pypi: a %s repository has no index to rebuild", rp.Type)
	}
	// ponytail: the seen set holds every project name of the repository;
	// page over distinct names in SQL if repositories outgrow memory.
	seen := map[string]bool{}
	var added, dropped, created int
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, "/", after, 1000)
		if err != nil {
			return err
		}
		for _, a := range page {
			project := projectOf(a.Path)
			if project == "" || seen[project] {
				continue
			}
			seen[project] = true
			add, drop, made, err := rebuildProject(ctx, svc, rp, project, opt, logf)
			if err != nil {
				return fmt.Errorf("%s: %w", project, err)
			}
			added, dropped = added+add, dropped+drop
			if made {
				created++
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	logf("%d projects checked, %d entries added, %d entries dropped, %d indexes created", len(seen), added, dropped, created)
	return nil
}

// projectOf is the project of a stored path: /simple/<project>/ or
// /packages/<project>/<file>; "" for anything else.
func projectOf(path string) string {
	if rest, ok := strings.CutPrefix(path, "/simple/"); ok {
		if p, ok := strings.CutSuffix(rest, "/"); ok && !strings.Contains(p, "/") {
			return p
		}
		return ""
	}
	if rest, ok := strings.CutPrefix(path, "/packages/"); ok {
		if p, file, ok := strings.Cut(rest, "/"); ok && file != "" {
			return p
		}
	}
	return ""
}

// rebuildProject reconciles one project page under the upload lock.
func rebuildProject(ctx context.Context, svc *format.Services, rp *repo.Repository, project string, opt format.RebuildOptions, logf func(string, ...any)) (added, dropped int, created bool, err error) {
	defer locks.Lock(strconv.FormatInt(rp.ID, 10) + "/" + project)()
	path := "/simple/" + project + "/"
	dir := "/packages/" + project + "/"
	files := map[string]*asset.Asset{}
	for after := ""; ; {
		page, err := svc.Assets.List(ctx, rp.ID, dir, after, 1000)
		if err != nil {
			return 0, 0, false, err
		}
		for _, a := range page {
			name := strings.TrimPrefix(a.Path, dir)
			switch {
			case strings.Contains(name, "/"):
			case opt.IsMissing(ctx, a.Path):
				logf("%s/%s: content missing; not listed", project, name)
			default:
				files[name] = a
			}
		}
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}

	var pg *Page
	stored := false // a page asset exists, readable or not
	cur, err := svc.Assets.Get(ctx, rp.ID, path)
	switch {
	case errors.Is(err, asset.ErrNotFound):
	case err != nil:
		return 0, 0, false, err
	default:
		stored = true
		b, err := svc.ReadAll(ctx, cur)
		if err == nil {
			pg, err = Parse(cur.ContentType, b, project)
		} else if !errors.Is(err, blob.ErrNotFound) {
			return 0, 0, false, err // transient: never overwrite
		}
		if err != nil {
			logf("%s: unreadable project page (%v); treated as missing", project, err)
		}
	}
	if len(files) == 0 {
		if !stored {
			return 0, 0, false, nil
		}
		if pg != nil {
			dropped = len(pg.Files)
		}
		return 0, dropped, false, svc.DeleteIfStored(ctx, rp.ID, path)
	}
	created = pg == nil
	if created {
		pg = &Page{Name: project}
	}
	n := len(pg.Files)
	pg.Files = slices.DeleteFunc(pg.Files, func(f File) bool { return files[f.Filename] == nil })
	dropped = n - len(pg.Files)
	listed := map[string]bool{}
	for _, f := range pg.Files {
		listed[f.Filename] = true
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if listed[name] {
			continue
		}
		a := files[name]
		rpy, err := requiresPython(ctx, svc, a, name)
		if errors.Is(err, blob.ErrNotFound) {
			logf("%s/%s: content missing; listed without requires-python", project, name)
		} else if err != nil {
			return 0, 0, false, fmt.Errorf("%s: %w", name, err)
		}
		pg.Files = append(pg.Files, File{Filename: name, URL: name, Hashes: map[string]string{"sha256": a.SHA256},
			RequiresPython: rpy, UploadTime: a.CreatedAt.UTC().Format(time.RFC3339), Size: a.Size})
		added++
	}
	if !created && added == 0 && dropped == 0 {
		return 0, 0, false, nil
	}
	doc := pg.JSON(func(f File) string { return f.Filename })
	_, err = svc.Store(ctx, rp, path, "metadata", jsonType, nil, bytes.NewReader(doc))
	return added, dropped, created, err
}
