package api_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"testing"

	"rsg/internal/platform/task"
)

func TestMoveBlobStore(t *testing.T) {
	e, _ := setup(t)
	ctx := context.Background()
	storePath, _ := json.Marshal(filepath.Join(e.dir, "s2"))
	code, out := e.admin("POST", "/api/v1/blob-stores", `{"name":"s2","type":"file","config":{"path":`+string(storePath)+`}}`)
	expect(t, code, 201, "store", out)
	for _, body := range []string{
		`{"name":"mvn-a","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`,
		`{"name":"mvn-b","format":"maven","type":"hosted","blob_store":"file-default","hosted":{"write_policy":"allow"}}`,
		`{"name":"mvn-g","format":"maven","type":"group","members":["mvn-a"]}`,
	} {
		code, out = e.admin("POST", "/api/v1/repositories", body)
		expect(t, code, 201, "repo", out)
	}
	put := func(repo, path, body string) {
		if code, out, _ := e.do("PUT", "/repo/"+repo+path, "admin", e.pw, body); code != 201 {
			t.Fatalf("put %s%s: %d %v", repo, path, code, out)
		}
	}
	// Same content in both repos: the move copies it, mvn-b keeps the original.
	put("mvn-a", "/com/acme/x/1.0/x-1.0.pom", "<project>shared</project>")
	put("mvn-b", "/com/acme/x/1.0/x-1.0.pom", "<project>shared</project>")
	put("mvn-a", "/com/acme/y/1.0/y-1.0.pom", "<project>only-a</project>")

	for _, c := range []struct {
		repo, body string
		want       int
	}{
		{"mvn-g", `{"blob_store":"s2"}`, 409},
		{"mvn-a", `{"blob_store":"file-default"}`, 409},
		{"mvn-a", `{"blob_store":"nope"}`, 404},
		{"mvn-a", `{"blob_store":"s2"}`, 200},
		{"mvn-a", `{"blob_store":"s2"}`, 200}, // resume while moving
		{"mvn-a", `{"blob_store":"file-default"}`, 409},
	} {
		code, out = e.admin("POST", "/api/v1/repositories/"+c.repo+"/move", c.body)
		expect(t, code, c.want, c.repo+" "+c.body, out)
	}
	if _, out = e.admin("GET", "/api/v1/repositories/mvn-a/move", ""); out["moving"] != true || out["remaining_files"] != 2.0 || out["blob_store"] != "s2" {
		t.Fatalf("progress: %v", out)
	}
	var jobs int
	e.pool.QueryRow(ctx, `SELECT count(*) FROM job WHERE type = 'repo-move-blobstore'`).Scan(&jobs)
	if job, _ := out["job"].(map[string]any); jobs != 1 || job["status"] != "queued" {
		t.Fatalf("resume while queued must not add a job: %d %v", jobs, out["job"])
	}
	// Reads work and new uploads land in the target while moving.
	if code, _, _ := e.do("GET", "/repo/mvn-a/com/acme/y/1.0/y-1.0.pom", "admin", e.pw, ""); code != 200 {
		t.Fatalf("read while moving: %d", code)
	}
	put("mvn-a", "/com/acme/z/1.0/z-1.0.pom", "<project>new</project>")

	if err := e.mover.Run(ctx, &task.Job{Payload: json.RawMessage(`{"repository":"mvn-a"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, out = e.admin("GET", "/api/v1/repositories/mvn-a/move", ""); out["moving"] != false || out["remaining_files"] != 0.0 {
		t.Fatalf("after run: %v", out)
	}
	var onS2, onDefault int
	e.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE s.name = 's2'), count(*) FILTER (WHERE s.name = 'file-default')
		FROM asset a JOIN repository r ON r.id = a.repo_id JOIN blob_store s ON s.id = a.store_id WHERE r.name = 'mvn-a'`).Scan(&onS2, &onDefault)
	if onS2 == 0 || onDefault != 0 {
		t.Fatalf("mvn-a assets: s2 %d, default %d", onS2, onDefault)
	}
	e.pool.QueryRow(ctx, `SELECT count(*) FROM asset a JOIN repository r ON r.id = a.repo_id JOIN blob_store s ON s.id = a.store_id
		WHERE r.name = 'mvn-b' AND s.name = 'file-default'`).Scan(&onDefault)
	if onDefault == 0 {
		t.Fatal("mvn-b must keep its assets in file-default")
	}
	for _, p := range []string{"/com/acme/x/1.0/x-1.0.pom", "/com/acme/y/1.0/y-1.0.pom", "/com/acme/z/1.0/z-1.0.pom"} {
		req, _ := http.NewRequest("GET", e.url+"/repo/mvn-a"+p, nil)
		req.SetBasicAuth("admin", e.pw)
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("read %s after move: %v %v", p, res, err)
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	// A second run has nothing to do.
	if err := e.mover.Run(ctx, &task.Job{Payload: json.RawMessage(`{"repository":"mvn-a"}`)}); err != nil {
		t.Fatal(err)
	}
	if _, out = e.admin("GET", "/api/v1/audit?action=repository.move", ""); len(out["list"].([]any)) != 2 {
		t.Fatalf("audit: %v", out)
	}
}
