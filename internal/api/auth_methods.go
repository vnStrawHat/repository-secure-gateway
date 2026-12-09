package api

import (
	"errors"
	"net/http"
	"net/url"

	"rsg/internal/platform/httpjson"
	"rsg/internal/repository/format"
	"rsg/internal/security/auth"
	"rsg/internal/security/external"
)

const oidcCookie = "rsg_oidc"

// listMethods is public: the sign-in page shows a button per provider.
func (a *API) listMethods(w http.ResponseWriter, r *http.Request) {
	out, err := a.external.Methods(r.Context())
	if err != nil {
		a.internal(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, map[string]any{"providers": out})
}

func oidcRedirect(r *http.Request) string {
	return format.BaseURL(r) + "/api/v1/auth/oidc/" + url.PathEscape(r.PathValue("name")) + "/callback"
}

func (a *API) oidcStart(w http.ResponseWriter, r *http.Request) {
	to, cookie, err := a.external.OIDCStart(r.Context(), r.PathValue("name"), oidcRedirect(r), r.URL.Query().Get("return"))
	if err != nil {
		a.signInFailed(w, r, "", err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: cookie, Path: "/api/v1/auth/oidc/", MaxAge: 600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: auth.Secure(r)})
	http.Redirect(w, r, to, http.StatusFound)
}

func (a *API) oidcCallback(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Path: "/api/v1/auth/oidc/", MaxAge: -1, HttpOnly: true})
	q := r.URL.Query()
	if e := q.Get("error"); e != "" { // the issuer refused (user cancelled, client misconfigured)
		a.signInFailed(w, r, "", external.Rejected(errors.New("the identity provider answered "+e+" "+q.Get("error_description"))))
		return
	}
	c, _ := r.Cookie(oidcCookie)
	val := ""
	if c != nil {
		val = c.Value
	}
	uid, user, ret, err := a.external.OIDCCallback(r.Context(), r.PathValue("name"), oidcRedirect(r), val, q.Get("state"), q.Get("code"))
	if err != nil {
		a.signInFailed(w, r, user, err)
		return
	}
	if err := a.auth.StartSession(w, r, uid, user, map[string]any{"provider": r.PathValue("name")}); err != nil {
		a.signInFailed(w, r, user, err)
		return
	}
	http.Redirect(w, r, ret, http.StatusFound)
}

// signInFailed audits and sends the browser back to the sign-in page with a
// short message; provider failures (not refusals) are logged and shown generically.
func (a *API) signInFailed(w http.ResponseWriter, r *http.Request, user string, err error) {
	msg := "sign-in failed; see the server log"
	if errors.Is(err, external.ErrRejected) {
		msg = external.Reason(err)
	} else {
		a.log.WarnContext(r.Context(), "external sign-in failed", "provider", r.PathValue("name"), "err", err)
	}
	a.auth.AuditFailure(r, user, map[string]any{"provider": r.PathValue("name"), "reason": msg})
	http.Redirect(w, r, "/sign-in?error="+url.QueryEscape(msg), http.StatusFound)
}

func (a *API) samlStart(w http.ResponseWriter, r *http.Request) {
	to, err := a.external.SAMLStart(r.Context(), r.PathValue("name"), format.BaseURL(r), r.URL.Query().Get("return"))
	if err != nil {
		a.signInFailed(w, r, "", err)
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// samlACS receives the IdP's cross-site form POST: it is mounted without the
// API's cross-origin protection and authenticates nothing but the response.
func (a *API) samlACS(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		a.signInFailed(w, r, "", external.Rejected(errors.New("unreadable response")))
		return
	}
	uid, user, ret, err := a.external.SAMLACS(r.Context(), r.PathValue("name"), format.BaseURL(r), r.PostForm.Get("RelayState"), r.PostForm.Get("SAMLResponse"))
	if err != nil {
		a.signInFailed(w, r, user, err)
		return
	}
	if err := a.auth.StartSession(w, r, uid, user, map[string]any{"provider": r.PathValue("name")}); err != nil {
		a.signInFailed(w, r, user, err)
		return
	}
	http.Redirect(w, r, ret, http.StatusSeeOther)
}

func (a *API) samlMetadata(w http.ResponseWriter, r *http.Request) {
	md, err := a.external.SAMLMetadata(r.Context(), r.PathValue("name"), format.BaseURL(r))
	if errors.Is(err, external.ErrNotFound) {
		httpjson.Error(w, http.StatusNotFound, "no enabled SAML provider of this name", nil)
		return
	}
	if err != nil {
		a.internal(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Write(md)
}
