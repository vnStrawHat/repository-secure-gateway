package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

// TestAnonymousRegistryToken (spec 049): a registry token issued to an
// anonymous caller stops working when its repository closes to anonymous.
func TestAnonymousRegistryToken(t *testing.T) {
	e, _ := setup(t)
	code, out := e.admin("POST", "/api/v1/repositories", `{"name":"docker-anon","format":"docker","type":"hosted","blob_store":"file-default","anonymous":true}`)
	expect(t, code, 201, "create", out)
	res, err := http.Get(e.url + "/auth/token?service=rsg&scope=repository:docker-anon/app:pull")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("anonymous token: %v %v", res.Status, err)
	}
	var tok struct{ Token string }
	json.NewDecoder(res.Body).Decode(&tok)
	res.Body.Close()
	tags := func() int {
		req, _ := http.NewRequest("GET", e.url+"/v2/docker-anon/app/tags/list", nil)
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := tags(); c == 401 || c == 403 {
		t.Fatalf("anonymous pull while open: %d", c)
	}
	code, out = e.admin("GET", "/api/v1/repositories/docker-anon", "")
	expect(t, code, 200, "get", out)
	out["anonymous"] = false
	delete(out, "can_edit")
	b, _ := json.Marshal(out)
	code, out = e.admin("PUT", "/api/v1/repositories/docker-anon", string(b))
	expect(t, code, 200, "close", out)
	if c := tags(); c != 401 {
		t.Fatalf("anonymous token after closing: %d, want 401", c)
	}
}
