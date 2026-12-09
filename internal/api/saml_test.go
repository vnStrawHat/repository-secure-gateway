package api_test

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
)

const (
	samlP = "urn:oasis:names:tc:SAML:2.0:protocol"
	samlA = "urn:oasis:names:tc:SAML:2.0:assertion"
	idpID = "http://idp.test/entity"
)

func idpMetadata(cert []byte) string {
	return `<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="` + idpID + `">
<md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
<md:KeyDescriptor use="signing"><ds:KeyInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#"><ds:X509Data>
<ds:X509Certificate>` + base64.StdEncoding.EncodeToString(cert) + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>
<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="http://idp.test/sso"/>
</md:IDPSSODescriptor></md:EntityDescriptor>`
}

type samlCase struct {
	audience, destination, nameID string
	notOnOrAfter                  time.Time
	signAssertion                 bool // sign the assertion only, not the response
}

// samlResponse builds a response to request id, signed by ks (nil = unsigned).
func samlResponse(t *testing.T, ks dsig.X509KeyStore, acs, id string, c samlCase) *etree.Document {
	now := time.Now().UTC()
	ts := func(t time.Time) string { return t.Format(time.RFC3339) }
	doc := etree.NewDocument()
	resp := doc.CreateElement("samlp:Response")
	resp.CreateAttr("xmlns:samlp", samlP)
	resp.CreateAttr("xmlns:saml", samlA)
	resp.CreateAttr("ID", "_r"+id)
	resp.CreateAttr("Version", "2.0")
	resp.CreateAttr("IssueInstant", ts(now))
	resp.CreateAttr("Destination", c.destination)
	resp.CreateAttr("InResponseTo", id)
	resp.CreateElement("saml:Issuer").SetText(idpID)
	resp.CreateElement("samlp:Status").CreateElement("samlp:StatusCode").CreateAttr("Value", "urn:oasis:names:tc:SAML:2.0:status:Success")
	a := etree.NewElement("saml:Assertion")
	a.CreateAttr("xmlns:saml", samlA)
	a.CreateAttr("ID", "_a"+id)
	a.CreateAttr("Version", "2.0")
	a.CreateAttr("IssueInstant", ts(now))
	a.CreateElement("saml:Issuer").SetText(idpID)
	sub := a.CreateElement("saml:Subject")
	sub.CreateElement("saml:NameID").SetText(c.nameID)
	scd := sub.CreateElement("saml:SubjectConfirmation")
	scd.CreateAttr("Method", "urn:oasis:names:tc:SAML:2.0:cm:bearer")
	d := scd.CreateElement("saml:SubjectConfirmationData")
	d.CreateAttr("InResponseTo", id)
	d.CreateAttr("Recipient", acs)
	d.CreateAttr("NotOnOrAfter", ts(c.notOnOrAfter))
	cond := a.CreateElement("saml:Conditions")
	cond.CreateAttr("NotBefore", ts(now.Add(-time.Minute)))
	cond.CreateAttr("NotOnOrAfter", ts(c.notOnOrAfter))
	cond.CreateElement("saml:AudienceRestriction").CreateElement("saml:Audience").SetText(c.audience)
	as := a.CreateElement("saml:AttributeStatement")
	for k, vs := range map[string][]string{"email": {"erin@example.org"}, "groups": {"developers", "x"}} {
		at := as.CreateElement("saml:Attribute")
		at.CreateAttr("Name", k)
		for _, v := range vs {
			at.CreateElement("saml:AttributeValue").SetText(v)
		}
	}
	an := a.CreateElement("saml:AuthnStatement")
	an.CreateAttr("AuthnInstant", ts(now))
	an.CreateElement("saml:AuthnContext").CreateElement("saml:AuthnContextClassRef").SetText("urn:oasis:names:tc:SAML:2.0:ac:classes:Password")
	resp.AddChild(a)
	if ks != nil && c.signAssertion {
		// Exclusive canonicalization, as IdPs use for an assertion inside a response.
		ctx := dsig.NewDefaultSigningContext(ks)
		ctx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
		resp.RemoveChild(a)
		signed, err := ctx.SignEnveloped(a)
		if err != nil {
			t.Fatal(err)
		}
		resp.AddChild(signed)
	} else if ks != nil {
		signed, err := dsig.NewDefaultSigningContext(ks).SignEnveloped(resp)
		if err != nil {
			t.Fatal(err)
		}
		doc.SetRoot(signed)
	}
	return doc
}

func TestSAML(t *testing.T) {
	e, _ := setup(t)
	ks, other := dsig.RandomKeyStoreForTest(), dsig.RandomKeyStoreForTest()
	_, cert, _ := ks.GetKeyPair()
	code, out := e.admin("POST", "/api/v1/roles", `{"name":"devs","privileges":["repo-all-read"]}`)
	expect(t, code, 201, "role", out)
	body, _ := json.Marshal(map[string]any{"name": "corp", "type": "saml", "enabled": true,
		"config":   map[string]any{"idp_metadata": idpMetadata(cert), "display_name": "Corp SAML"},
		"mappings": []map[string]any{{"group": "developers", "roles": []string{"devs"}}}})
	code, out = e.admin("POST", "/api/v1/auth-providers", string(body))
	expect(t, code, 201, "provider", out)
	code, out = e.admin("POST", "/api/v1/auth-providers", `{"name":"bad","type":"saml","config":{"idp_metadata":"<x/>"}}`)
	expect(t, code, 422, "bad metadata", out)

	prefix := e.url + "/api/v1/auth/saml/corp"
	acs, entity := prefix+"/acs", prefix+"/metadata"
	res, err := http.Get(entity)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("metadata: %v %v", res, err)
	}
	md, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(md), acs) {
		t.Fatalf("metadata lacks ACS: %s", md)
	}

	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := func() (relay, id string) {
		res, err := noFollow.Get(prefix + "/start?return=/search")
		if err != nil {
			t.Fatal(err)
		}
		loc, _ := url.Parse(res.Header.Get("Location"))
		if res.StatusCode != 302 || loc.Host != "idp.test" {
			t.Fatalf("start: %d %s", res.StatusCode, loc)
		}
		raw, _ := base64.StdEncoding.DecodeString(loc.Query().Get("SAMLRequest"))
		xmlReq, _ := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
		doc := etree.NewDocument()
		if err := doc.ReadFromBytes(xmlReq); err != nil {
			t.Fatal(err)
		}
		return loc.Query().Get("RelayState"), doc.Root().SelectAttrValue("ID", "")
	}
	post := func(relay string, doc *etree.Document) (string, []*http.Cookie) {
		b, _ := doc.WriteToBytes()
		form := url.Values{"SAMLResponse": {base64.StdEncoding.EncodeToString(b)}, "RelayState": {relay}}
		// A cross-site form POST, as browsers send it.
		req, _ := http.NewRequest("POST", acs, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://idp.test")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		res, err := noFollow.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res.Header.Get("Location"), res.Cookies()
	}
	good := samlCase{audience: entity, destination: acs, nameID: "erin", notOnOrAfter: time.Now().Add(5 * time.Minute)}

	for _, c := range []struct {
		what string
		ks   dsig.X509KeyStore
		mod  func(*samlCase)
		edit func(*etree.Document)
		want string
	}{
		{"unsigned", nil, nil, nil, "response"},
		{"other key", other, nil, nil, "response"},
		{"altered after signing", ks, nil, func(d *etree.Document) {
			d.FindElement("//NameID").SetText("admin")
		}, "response"},
		{"wrong audience", ks, func(c *samlCase) { c.audience = "http://someone-else" }, nil, "audience"},
		{"expired", ks, func(c *samlCase) { c.notOnOrAfter = time.Now().Add(-time.Minute) }, nil, "expired"},
		{"wrong destination", ks, func(c *samlCase) { c.destination = "http://elsewhere/acs" }, nil, "response"},
	} {
		relay, id := start()
		sc := good
		if c.mod != nil {
			c.mod(&sc)
		}
		doc := samlResponse(t, c.ks, acs, id, sc)
		if c.edit != nil {
			c.edit(doc)
		}
		if loc, _ := post(relay, doc); !strings.HasPrefix(loc, "/sign-in?error=") || !strings.Contains(strings.ToLower(mustUnescape(loc)), c.want) {
			t.Fatalf("%s: %s", c.what, mustUnescape(loc))
		}
	}
	// A response to another request, and an unknown RelayState.
	relay, _ := start()
	if loc, _ := post(relay, samlResponse(t, ks, acs, "_not-ours", good)); !strings.Contains(mustUnescape(loc), "does not answer") {
		t.Fatalf("other request: %s", mustUnescape(loc))
	}
	if loc, _ := post("unknown", samlResponse(t, ks, acs, "_x", good)); !strings.Contains(mustUnescape(loc), "start again") {
		t.Fatalf("unknown relay: %s", mustUnescape(loc))
	}

	// Many IdPs sign only the assertion.
	relay, id := start()
	sc := good
	sc.signAssertion, sc.nameID = true, "frank"
	if loc, _ := post(relay, samlResponse(t, ks, acs, id, sc)); loc != "/search" {
		t.Fatalf("assertion-signed: %s", mustUnescape(loc))
	}

	relay, id = start()
	doc := samlResponse(t, ks, acs, id, good)
	loc, cookies := post(relay, doc)
	if loc != "/search" || len(cookies) == 0 || cookies[0].Name != "rsg_session" {
		t.Fatalf("success: %s %v", mustUnescape(loc), cookies)
	}
	if loc, _ := post(relay, doc); !strings.Contains(mustUnescape(loc), "already used") {
		t.Fatalf("replay: %s", mustUnescape(loc))
	}
	code, out = e.admin("GET", "/api/v1/users/erin", "")
	if code != 200 || out["source"] != "saml" || out["email"] != "erin@example.org" || len(out["managed_roles"].([]any)) != 1 {
		t.Fatalf("erin: %d %v", code, out)
	}
	if code, out, _ = e.do("GET", "/api/v1/auth/methods", "", "", ""); len(out["providers"].([]any)) != 1 {
		t.Fatalf("methods: %v", out)
	}
}
