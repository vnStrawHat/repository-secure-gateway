package browse

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound means the addressed node holds nothing.
var ErrNotFound = errors.New("node not found")

type Download struct {
	TS       time.Time `json:"ts"`
	User     string    `json:"user"`
	ClientIP string    `json:"client_ip"`
}

// Detail is the detail pane. Folder levels fill the counts; a version adds
// downloads; a file adds its own fields, its downloads by day and recent
// downloads, and, in a proxy, when and with what the upstream confirmed it.
type Detail struct {
	Level          string     `json:"level"`
	Repository     string     `json:"repository,omitempty"`
	Names          int64      `json:"names"`
	Versions       int64      `json:"versions"`
	Files          int64      `json:"files"`
	Bytes          int64      `json:"bytes"`
	CreatedAt      *time.Time `json:"created_at,omitempty"`
	Downloads7d    int64      `json:"downloads_7d"`
	Downloads30d   int64      `json:"downloads_30d"`
	Downloads      int64      `json:"downloads"`
	LastDownloaded *time.Time `json:"last_downloaded,omitempty"`
	Path           string     `json:"path,omitempty"`
	Size           int64      `json:"size,omitempty"`
	ContentType    string     `json:"content_type,omitempty"`
	SHA256         string     `json:"sha256,omitempty"`
	BlobStore      string     `json:"blob_store,omitempty"`
	// BlobCreated is when the file's content was first written to its blob
	// store; BlobTouched when the same content was last written there again
	// (by this file, by another with the same bytes, or by a move).
	BlobCreated *time.Time `json:"blob_created,omitempty"`
	BlobTouched *time.Time `json:"blob_touched,omitempty"`
	Recent      []Download `json:"recent,omitempty"`
	// Daily counts the downloads of each of the last Days days, oldest first,
	// the last being today at the offset asked for (spec 069).
	Daily            []int64    `json:"daily,omitempty"`
	LastVerified     *time.Time `json:"last_verified,omitempty"`
	UpstreamETag     string     `json:"upstream_etag,omitempty"`
	UpstreamModified string     `json:"upstream_modified,omitempty"`
	// CanDelete is set by the API: the caller may delete this file.
	CanDelete bool `json:"can_delete,omitempty"`
}

// Days is the length of Detail.Daily.
const Days = 30

// downloads counts download_log rows matching cond ($1 is the id it compares to).
const downloads = `SELECT count(*) FILTER (WHERE ts > now() - interval '7 days'),
	count(*) FILTER (WHERE ts > now() - interval '30 days'), count(*), max(ts) FROM download_log WHERE `

// NodeDetail describes the node at (or the file at path, when path is set),
// within sc. offset, in minutes east of UTC, places the days of a file's
// downloads.
func NodeDetail(ctx context.Context, pool *pgxpool.Pool, leaves []int64, sc Scope, at At, path string, offset int) (*Detail, error) {
	switch {
	case path != "":
		return fileDetail(ctx, pool, leaves, sc, path, offset)
	case at.Version != "":
		d := &Detail{Level: "version"}
		var id int64
		err := pool.QueryRow(ctx, `SELECT c.id, p.name, c.created_at, count(a.id), coalesce(sum(a.size), 0)
			FROM component c JOIN repository p ON p.id = c.repo_id LEFT JOIN asset a ON a.component_id = c.id
			WHERE c.repo_id = ANY($1) AND c.namespace = $2 AND c.name = $3 AND c.version = $4 AND `+Visible("c", 5)+`
			GROUP BY c.id, p.name, c.created_at ORDER BY array_position($1, c.repo_id) LIMIT 1`,
			append([]any{leaves, at.Namespace, at.Name, at.Version}, sc.args()...)...).Scan(&id, &d.Repository, &d.CreatedAt, &d.Files, &d.Bytes)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		d.Versions = 1
		return d, pool.QueryRow(ctx, downloads+`component_id = $1`, id).Scan(&d.Downloads7d, &d.Downloads30d, &d.Downloads, &d.LastDownloaded)
	default:
		d := &Detail{Level: "namespace"}
		if at.Name != "" {
			d.Level = "name"
		}
		err := pool.QueryRow(ctx, `SELECT count(DISTINCT c.name), count(DISTINCT c.version), count(a.id), coalesce(sum(a.size), 0)
			FROM component c LEFT JOIN asset a ON a.component_id = c.id
			WHERE c.repo_id = ANY($1) AND c.namespace = $2 AND ($3 = '' OR c.name = $3) AND `+Visible("c", 4),
			append([]any{leaves, at.Namespace, at.Name}, sc.args()...)...).Scan(&d.Names, &d.Versions, &d.Files, &d.Bytes)
		if err == nil && d.Names == 0 {
			return nil, ErrNotFound
		}
		return d, err
	}
}

func fileDetail(ctx context.Context, pool *pgxpool.Pool, leaves []int64, sc Scope, path string, offset int) (*Detail, error) {
	d := &Detail{Level: "file", Files: 1}
	var id int64
	var kind string
	var verified time.Time
	var etag, modified string
	err := pool.QueryRow(ctx, `SELECT a.id, p.name, a.path, a.size, a.content_type, a.sha256, a.created_at, s.name,
			p.type, a.last_verified, a.upstream_etag, a.upstream_modified, b.created_at, b.last_touched
		FROM asset a JOIN repository p ON p.id = a.repo_id JOIN blob_store s ON s.id = a.store_id
		JOIN blob b ON b.store_id = a.store_id AND b.sha256 = a.sha256
		WHERE a.repo_id = ANY($1) AND a.path = $2 AND `+fileVisible("a", 3)+` ORDER BY array_position($1, a.repo_id) LIMIT 1`,
		append([]any{leaves, path}, sc.args()...)...).
		Scan(&id, &d.Repository, &d.Path, &d.Size, &d.ContentType, &d.SHA256, &d.CreatedAt, &d.BlobStore, &kind, &verified, &etag, &modified, &d.BlobCreated, &d.BlobTouched)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.Bytes = d.Size
	if kind == "proxy" {
		d.LastVerified, d.UpstreamETag, d.UpstreamModified = &verified, etag, modified
	}
	if d.Daily, err = daily(ctx, pool, id, offset); err != nil {
		return nil, err
	}
	if err := pool.QueryRow(ctx, downloads+`asset_id = $1`, id).Scan(&d.Downloads7d, &d.Downloads30d, &d.Downloads, &d.LastDownloaded); err != nil {
		return nil, err
	}
	rows, _ := pool.Query(ctx, `SELECT l.ts, coalesce(u.username, 'anonymous'), l.client_ip FROM download_log l
		LEFT JOIN users u ON u.id = l.user_id WHERE l.asset_id = $1 ORDER BY l.ts DESC LIMIT 10`, id)
	d.Recent, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Download, error) {
		var x Download
		return x, row.Scan(&x.TS, &x.User, &x.ClientIP)
	})
	return d, err
}

// daily counts an asset's downloads per day over the last Days days, in the
// wall time offset minutes east of UTC. The bound on ts lets the planner skip
// the older partitions.
func daily(ctx context.Context, pool *pgxpool.Pool, assetID int64, offset int) ([]int64, error) {
	out := make([]int64, Days)
	rows, _ := pool.Query(ctx, `SELECT (now() AT TIME ZONE 'UTC' + make_interval(mins => $2))::date
			- (ts AT TIME ZONE 'UTC' + make_interval(mins => $2))::date, count(*)
		FROM download_log WHERE asset_id = $1 AND ts > now() - make_interval(days => $3) GROUP BY 1`, assetID, offset, Days+1)
	var ago int
	var n int64
	_, err := pgx.ForEachRow(rows, []any{&ago, &n}, func() error {
		if ago >= 0 && ago < Days {
			out[Days-1-ago] = n
		}
		return nil
	})
	return out, err
}
