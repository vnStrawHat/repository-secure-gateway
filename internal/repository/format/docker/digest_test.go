package docker_test

import (
	"context"
	"fmt"
	"testing"

	"rsg/internal/storage/asset"
	"rsg/internal/supplychain/policy"
)

// onlyTag allows one version (a whitelist listing one tag) and blocks the rest.
type onlyTag string

func (o onlyTag) Check(_ context.Context, _ policy.Target, c asset.Coord) (policy.Decision, error) {
	if c.Version == string(o) {
		return policy.Decision{Action: policy.Allow}, nil
	}
	return policy.Decision{Action: policy.Block, Reasons: []string{"not in the whitelist"}}, nil
}

func (onlyTag) CheckImage(context.Context, policy.Target, string, []policy.ImageMatch) (policy.Decision, error) {
	return policy.Decision{Action: policy.Allow}, nil
}

func (o onlyTag) Filter(ctx context.Context, t policy.Target, _, _ string, vs []string) (map[string]policy.Decision, error) {
	out := map[string]policy.Decision{}
	for _, v := range vs {
		out[v], _ = o.Check(ctx, t, asset.Coord{Version: v})
	}
	return out, nil
}

const indexType = "application/vnd.oci.image.index.v1+json"

func index(children ...string) string {
	s := `{"schemaVersion":2,"mediaType":"` + indexType + `","manifests":[`
	for i, c := range children {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprintf(`{"mediaType":%q,"digest":%q,"size":%d,"platform":{"architecture":"amd64","os":"linux"}}`, ociType, digest(c), len(c))
	}
	return s + "]}"
}

// TestDigestPolicy: a manifest by digest passes only through a tag the policy
// allows, directly or as a child of the tag's index (spec 034).
func TestDigestPolicy(t *testing.T) {
	e := setup(t)
	tok := e.token("repository:docker-hosted/demo/app:pull,push")
	base := "/v2/docker-hosted/demo/app/"
	for _, b := range []string{"cfgA", "cfgB", "cfgC", "cfgD", "layer"} {
		e.want(tok, "POST", base+"blobs/uploads/?digest="+digest(b), b, 201)
	}
	pA, pB, pC, pD := manifest("cfgA", "layer"), manifest("cfgB", "layer"), manifest("cfgC", "layer"), manifest("cfgD", "layer")
	for _, m := range []string{pA, pB, pC} {
		e.want(tok, "PUT", base+"manifests/"+digest(m), m, 201, "Content-Type", ociType)
	}
	i1, i2 := index(pA), index(pB)
	e.want(tok, "PUT", base+"manifests/1", i1, 201, "Content-Type", indexType)
	e.want(tok, "PUT", base+"manifests/2", i2, 201, "Content-Type", indexType)
	e.want(tok, "PUT", base+"manifests/1-single", pD, 201, "Content-Type", ociType)

	e.Svc.Policy = onlyTag("1")
	e.want(tok, "GET", base+"manifests/1", "", 200)
	e.want(tok, "GET", base+"manifests/"+digest(i1), "", 200) // the tag's own digest
	e.want(tok, "GET", base+"manifests/"+digest(pA), "", 200) // a platform of the allowed index
	e.want(tok, "HEAD", base+"manifests/"+digest(pA), "", 200)
	e.want(tok, "GET", base+"manifests/2", "", 403)
	e.want(tok, "GET", base+"manifests/"+digest(i2), "", 403) // another tag's index
	e.want(tok, "GET", base+"manifests/"+digest(pB), "", 403) // its platform
	e.want(tok, "HEAD", base+"manifests/"+digest(pB), "", 403)
	e.want(tok, "GET", base+"manifests/"+digest(pC), "", 403) // untagged
	e.want(tok, "GET", base+"manifests/"+digest(pD), "", 403) // a tag the policy blocks
	if n := e.Count(`SELECT count(*) FROM audit_log WHERE action = 'policy.block' AND details->>'version' LIKE 'sha256:%'`); n != 5 {
		t.Fatalf("digest block audit rows: %d, want 5", n)
	}

	// The digest itself may be listed (an image allowed for all tags, or a pin).
	e.Svc.Policy = onlyTag(digest(pC))
	e.want(tok, "GET", base+"manifests/"+digest(pC), "", 200)
}

// TestDigestPolicyProxy: through a proxy and its group, a multi-arch pull of
// an allowed tag reaches its platform manifest by digest; once the tag is
// not allowed, neither is the digest (spec 034).
func TestDigestPolicyProxy(t *testing.T) {
	e := setup(t)
	tok := e.token("repository:docker-public/lib/multi:pull", "repository:docker-proxy/lib/multi:pull")
	child := digest(manifest("up-config", "up-layer"))
	e.Svc.Policy = onlyTag("2")
	for _, r := range []string{"docker-public", "docker-proxy"} {
		e.want(tok, "GET", "/v2/"+r+"/lib/multi/manifests/2", "", 200)
		e.want(tok, "GET", "/v2/"+r+"/lib/multi/manifests/"+child, "", 200)
		e.want(tok, "HEAD", "/v2/"+r+"/lib/multi/manifests/"+child, "", 200)
	}
	e.Svc.Policy = onlyTag("9")
	for _, r := range []string{"docker-public", "docker-proxy"} {
		e.want(tok, "GET", "/v2/"+r+"/lib/multi/manifests/2", "", 403)
		e.want(tok, "GET", "/v2/"+r+"/lib/multi/manifests/"+child, "", 403)
	}
}
