package repo

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// check fills defaults into r, resolves its blob store and members, and adds
// every field problem to fields. It returns the member ids in order. id is the
// repository's own id (0 on create). Only database failures are returned.
func (s *Store) check(ctx context.Context, tx pgx.Tx, r *Repository, id int64, fields map[string]string) ([]int64, error) {
	if !namePattern.MatchString(r.Name) {
		fields["name"] = "must match " + namePattern.String()
	}
	if !slices.Contains(Formats, r.Format) {
		fields["format"] = "must be one of " + strings.Join(Formats, ", ")
	}
	switch r.Type {
	case "hosted", "proxy", "group":
	default:
		fields["type"] = "must be hosted, proxy or group"
	}
	if r.Format == "go" && r.Type == "hosted" {
		fields["type"] = "go repositories cannot be hosted"
	}

	// Sections belong to one type each.
	if r.Type != "proxy" && r.Proxy != nil {
		fields["proxy"] = "only for proxy repositories"
	}
	if r.Type != "hosted" && r.Hosted != nil {
		fields["hosted"] = "only for hosted repositories"
	}
	if r.Type != "group" && len(r.Members) > 0 {
		fields["members"] = "only for group repositories"
	}

	if r.Type == "proxy" {
		if r.Proxy == nil {
			r.Proxy = &Proxy{}
		}
		p := r.Proxy
		for _, t := range []struct {
			v     *int
			def   int
			field string
		}{{&p.ContentTTLMinutes, 1440, "content_ttl_minutes"}, {&p.MetadataTTLMinutes, 30, "metadata_ttl_minutes"}, {&p.NegativeTTLMinutes, 60, "negative_ttl_minutes"}} {
			if *t.v == 0 {
				*t.v = t.def
			}
			if *t.v < -1 {
				fields["proxy."+t.field] = "must be -1 (never) or more"
			}
		}
		if u, err := url.Parse(p.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fields["proxy.url"] = "must be an absolute http(s) URL"
		}
		if p.PathFilter != nil {
			p.PathFilter.validate("proxy.path_filter", fields)
		}
	}
	if r.Type == "hosted" {
		if r.Hosted == nil {
			r.Hosted = &Hosted{}
		}
		h := r.Hosted
		if h.WritePolicy == "" {
			h.WritePolicy = "allow_once"
		}
		if !slices.Contains([]string{"allow", "allow_once", "deny"}, h.WritePolicy) {
			fields["hosted.write_policy"] = "must be allow, allow_once or deny"
		}
		if r.Format == "maven" {
			if h.VersionPolicy == "" {
				h.VersionPolicy = "release"
			}
			if !slices.Contains([]string{"release", "snapshot", "mixed"}, h.VersionPolicy) {
				fields["hosted.version_policy"] = "must be release, snapshot or mixed"
			}
		} else if h.VersionPolicy != "" {
			fields["hosted.version_policy"] = "only for maven repositories"
		}
	}

	checkApt(r, fields)
	checkIntel(r, fields)
	if err := checkSigning(ctx, tx, r, fields); err != nil {
		return nil, err
	}

	r.BlobStoreID = 0
	if r.Type == "group" {
		if r.BlobStore != "" {
			fields["blob_store"] = "groups have no blob store"
		}
	} else if r.BlobStore == "" {
		fields["blob_store"] = "required"
	} else {
		err := tx.QueryRow(ctx, `SELECT id FROM blob_store WHERE name = $1`, r.BlobStore).Scan(&r.BlobStoreID)
		if errors.Is(err, pgx.ErrNoRows) {
			fields["blob_store"] = "no such blob store"
		} else if err != nil {
			return nil, err
		}
	}

	if r.Type != "group" || len(r.Members) == 0 {
		return nil, nil
	}
	// Serialize group writes so two concurrent updates cannot form a cycle.
	if _, err := tx.Exec(ctx, `LOCK TABLE group_member IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return nil, err
	}
	type member struct {
		id     int64
		format string
	}
	known := map[string]member{}
	rows, err := tx.Query(ctx, `SELECT name, id, format FROM repository WHERE name = ANY($1)`, r.Members)
	if err != nil {
		return nil, err
	}
	var n string
	var m member
	if _, err := pgx.ForEachRow(rows, []any{&n, &m.id, &m.format}, func() error { known[n] = m; return nil }); err != nil {
		return nil, err
	}
	// Groups that contain this group, directly or through other groups.
	containers := map[string]bool{}
	if id != 0 {
		rows, err := tx.Query(ctx, `WITH RECURSIVE up(id) AS (
				SELECT group_id FROM group_member WHERE member_id = $1
				UNION SELECT gm.group_id FROM group_member gm JOIN up ON gm.member_id = up.id)
			SELECT r.name FROM up JOIN repository r ON r.id = up.id`, id)
		if err != nil {
			return nil, err
		}
		if _, err := pgx.ForEachRow(rows, []any{&n}, func() error { containers[n] = true; return nil }); err != nil {
			return nil, err
		}
	}
	ids := make([]int64, len(r.Members))
	seen := map[string]bool{}
	for i, name := range r.Members {
		f := fmt.Sprintf("members[%d]", i)
		m, ok := known[name]
		switch {
		case name == r.Name:
			fields[f] = "a group cannot contain itself"
		case seen[name]:
			fields[f] = "listed twice"
		case !ok:
			fields[f] = "no such repository"
		case m.format != r.Format:
			fields[f] = "has format " + m.format
		case containers[name]:
			fields[f] = "contains this group (cycle)"
		}
		seen[name] = true
		ids[i] = m.id
	}
	return ids, nil
}
