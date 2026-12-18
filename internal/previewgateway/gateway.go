// Package previewgateway protects browser access to a cluster's preview Gateway.
package previewgateway

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/githubapp"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	prefix          = "/.well-known/heimdall-preview/"
	callback        = prefix + "callback"
	complete        = prefix + "complete"
	bindingCookie   = "__Host-heimdall-preview-login"
	sessionCookie   = "__Host-heimdall-preview-session"
	loginLifetime   = 5 * time.Minute
	handoffLifetime = 45 * time.Second
	sessionLifetime = time.Hour
)

type Viewer struct {
	ID    int64
	Login string
}

type Identity interface {
	LoginURL(redirect, state, challenge string) string
	Exchange(ctx context.Context, redirect, code, verifier string) (Viewer, error)
	CanView(ctx context.Context, repo githubapp.RepoRef, viewer Viewer) (bool, error)
}

type Target struct {
	Repository githubapp.RepoRef
	// ID changes when a hostname is reassigned to a different preview CR.
	ID string
}

// Resolver returns the unique current Ready preview for an exact hostname.
// An empty Target indicates an unknown or unavailable preview.
type Resolver interface {
	Resolve(context.Context, string) (Target, error)
}

type Options struct {
	BaseDomain, AuthHost string
	Upstream             *url.URL
	Key                  []byte
	Resolver             Resolver
	Identity             Identity
	// Transport is for the fixed internal Gateway origin.
	Transport http.RoundTripper
}

type Gateway struct {
	o     Options
	seal  cipher.AEAD
	proxy *httputil.ReverseProxy
	slots chan struct{}
}

func New(o Options) (*Gateway, error) {
	if !isDNS(o.BaseDomain) || !strings.Contains(o.BaseDomain, ".") ||
		!isPreviewHost(o.AuthHost, o.BaseDomain) || o.Resolver == nil || o.Identity == nil {
		return nil, errors.New("valid base domain, auth host, resolver and identity are required")
	}
	if o.Upstream == nil || (o.Upstream.Scheme != "http" && o.Upstream.Scheme != "https") ||
		o.Upstream.Hostname() == "" || o.Upstream.User != nil || o.Upstream.Opaque != "" ||
		o.Upstream.RawQuery != "" || o.Upstream.ForceQuery || o.Upstream.Fragment != "" ||
		(o.Upstream.Path != "" && o.Upstream.Path != "/") ||
		o.Upstream.Hostname() == o.BaseDomain || isPreviewHost(o.Upstream.Hostname(), o.BaseDomain) {
		return nil, errors.New("upstream must be a separate internal Gateway origin")
	}
	seal, err := newSeal(o.Key)
	if err != nil {
		return nil, err
	}
	g := &Gateway{o: o, seal: seal, slots: make(chan struct{}, 64)}
	g.proxy = &httputil.ReverseProxy{
		Transport: o.Transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(o.Upstream)
			p.Out.Host = p.In.Host
			p.Out.Header.Del("Forwarded")
			p.Out.Header.Del("X-Forwarded-For")
			p.Out.Header.Del("X-Real-IP")
			p.Out.Header.Set("X-Forwarded-Proto", "https")
			p.Out.Header.Set("X-Forwarded-Host", p.In.Host)
			p.Out.Header.Del("Cookie")
			for _, c := range p.In.Cookies() {
				if !reservedCookie(c.Name) {
					p.Out.AddCookie(c)
				}
			}
		},
		ModifyResponse: func(r *http.Response) error {
			// App responses cannot overwrite the gateway's session, or set
			// parent-domain cookies shared by other previews.
			cookies := r.Cookies()
			r.Header.Del("Set-Cookie")
			for _, c := range cookies {
				if !reservedCookie(c.Name) && c.Domain == "" {
					r.Header.Add("Set-Cookie", c.String())
				}
			}
			r.Header.Set("Cache-Control", "private, no-store")
			r.Header.Del("Clear-Site-Data")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Preview unavailable", http.StatusBadGateway)
		},
	}
	return g, nil
}

func reservedCookie(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), "__host-heimdall-preview-")
}

func isDNS(host string) bool {
	return len(host) > 0 && len(validation.IsDNS1123Subdomain(host)) == 0
}

func isPreviewHost(host, domain string) bool {
	label, ok := strings.CutSuffix(host, "."+domain)
	return ok && len(validation.IsDNS1123Label(label)) == 0
}

type loginState struct {
	Host, Path, Binding, Verifier string
	Target                        Target
	Expiry                        time.Time
}

type handoff struct {
	State  loginState
	Viewer Viewer
	Expiry time.Time
}

type session struct {
	Host   string
	Target Target
	Viewer Viewer
	Expiry time.Time
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	host := strings.ToLower(r.Host)
	if !isPreviewHost(host, g.o.BaseDomain) || r.Host != host {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodConnect {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	select {
	case g.slots <- struct{}{}:
	default:
		http.Error(w, "Preview authorization busy", http.StatusServiceUnavailable)
		return
	}
	// Release the authorization slot before proxying, including for streams.
	release := true
	defer func() {
		if release {
			<-g.slots
		}
	}()
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if host == g.o.AuthHost {
		if r.Method == http.MethodGet && r.URL.Path == callback {
			g.finishLogin(ctx, w, r)
		} else {
			http.NotFound(w, r)
		}
		return
	}

	if r.Method == http.MethodGet && r.URL.Path == complete {
		g.acceptLogin(ctx, w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	target, ok := g.target(ctx, w, host)
	if !ok {
		return
	}

	var s session
	if !g.unseal("session", cookie(r, sessionCookie), &s) ||
		s.Host != host || s.Target != target || !s.Expiry.After(time.Now()) {
		if r.Method != http.MethodGet || r.Header.Get("Upgrade") != "" {
			http.Error(w, "Open the preview in a browser to sign in", http.StatusUnauthorized)
			return
		}
		g.startLogin(w, r, target)
		return
	}
	if !g.authorize(ctx, w, target, s.Viewer) {
		return
	}
	// Sibling preview hosts share a site. SameSite cookies alone cannot
	// protect unsafe requests from a different preview's JavaScript.
	if origin := r.Header.Get("Origin"); origin != "" && origin != "https://"+host &&
		(r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "") {
		http.Error(w, "Cross-origin preview action denied", http.StatusForbidden)
		return
	}
	<-g.slots
	release = false
	g.proxy.ServeHTTP(w, r)
}

func (g *Gateway) target(ctx context.Context, w http.ResponseWriter, host string) (Target, bool) {
	target, err := g.o.Resolver.Resolve(ctx, host)
	switch {
	case err != nil:
		http.Error(w, "Preview authorization unavailable", http.StatusServiceUnavailable)
	case target.ID == "":
		http.Error(w, "Preview unavailable", http.StatusNotFound)
	default:
		return target, true
	}
	return Target{}, false
}

func (g *Gateway) authorize(ctx context.Context, w http.ResponseWriter, target Target, viewer Viewer) bool {
	allowed, err := g.o.Identity.CanView(ctx, target.Repository, viewer)
	if err != nil {
		http.Error(w, "Repository authorization unavailable", http.StatusServiceUnavailable)
		return false
	}
	if !allowed {
		http.Error(w, "Repository access required", http.StatusForbidden)
	}
	return allowed
}

func (g *Gateway) callbackURL() string { return "https://" + g.o.AuthHost + callback }

func (g *Gateway) startLogin(w http.ResponseWriter, r *http.Request, target Target) {
	// The return path is captured by the gateway and stays on this origin.
	path := r.URL.RequestURI()
	if !safePath(path) {
		http.Error(w, "Invalid preview URL", http.StatusBadRequest)
		return
	}
	binding, verifier := rand.Text(), rand.Text()+rand.Text()
	state := loginState{Host: r.Host, Path: path, Binding: bindingDigest(binding), Verifier: verifier, Target: target, Expiry: time.Now().Add(loginLifetime)}
	setCookie(w, bindingCookie, binding, loginLifetime)
	http.Redirect(w, r, g.o.Identity.LoginURL(g.callbackURL(), g.pack("state", state), pkce(verifier)), http.StatusSeeOther)
}

func (g *Gateway) finishLogin(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var state loginState
	code := query.Get("code")
	if len(query["state"]) != 1 || len(query["code"]) != 1 || code == "" || len(code) > 1024 ||
		!g.unseal("state", query.Get("state"), &state) || !state.Expiry.After(time.Now()) ||
		!isPreviewHost(state.Host, g.o.BaseDomain) || state.Host == g.o.AuthHost || !safePath(state.Path) {
		http.Error(w, "Invalid or expired sign-in", http.StatusBadRequest)
		return
	}
	target, ok := g.target(ctx, w, state.Host)
	if !ok {
		return
	}
	if target != state.Target {
		http.Error(w, "Preview changed. Open its current link to retry sign-in.", http.StatusConflict)
		return
	}
	viewer, err := g.o.Identity.Exchange(ctx, g.callbackURL(), code, state.Verifier)
	if err != nil {
		http.Error(w, "GitHub sign-in failed. Reopen the preview to try again.", http.StatusUnauthorized)
		return
	}
	// The browser on the preview hostname must prove it started the flow.
	// Carry a short-lived encrypted handoff. GitHub tokens do not leave the
	// exchange or enter the preview hostname.
	state.Verifier = ""
	h := g.pack("handoff", handoff{State: state, Viewer: viewer, Expiry: time.Now().Add(handoffLifetime)})
	http.Redirect(w, r, "https://"+state.Host+complete+"?ticket="+url.QueryEscape(h), http.StatusSeeOther)
}

func (g *Gateway) acceptLogin(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var h handoff
	if !g.unseal("handoff", r.URL.Query().Get("ticket"), &h) || !h.Expiry.After(time.Now()) ||
		h.State.Host != r.Host || !safePath(h.State.Path) || subtle.ConstantTimeCompare([]byte(h.State.Binding),
		[]byte(bindingDigest(cookie(r, bindingCookie)))) != 1 {
		http.Error(w, "Invalid or expired sign-in", http.StatusUnauthorized)
		return
	}
	setCookie(w, bindingCookie, "", -time.Second)
	target, ok := g.target(ctx, w, r.Host)
	if !ok {
		return
	}
	if h.State.Target != target {
		http.Error(w, "Preview changed. Open its current link to retry sign-in.", http.StatusConflict)
		return
	}
	if !g.authorize(ctx, w, target, h.Viewer) {
		return
	}
	setCookie(w, sessionCookie, g.pack("session", session{Host: r.Host, Target: target, Viewer: h.Viewer, Expiry: time.Now().Add(sessionLifetime)}), sessionLifetime)
	http.Redirect(w, r, h.State.Path, http.StatusSeeOther)
}

func safePath(path string) bool {
	return len(path) > 0 && len(path) <= 1200 && path[0] == '/' &&
		!strings.HasPrefix(path, "//") && !strings.ContainsAny(path, "\\\r\n\t") &&
		!strings.HasPrefix(strings.ToLower(path), "/%2f") &&
		!strings.HasPrefix(strings.ToLower(path), "/%5c")
}

func cookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

func setCookie(w http.ResponseWriter, name, value string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: int(ttl / time.Second)})
}

func encode(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }
func bindingDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return encode(digest[:])
}

func pkce(verifier string) string { return bindingDigest(verifier) }

func (g *Gateway) pack(kind string, value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		panic("invalid gateway claims")
	}
	return encode(g.seal.Seal(nil, nil, data, []byte(kind)))
}

func (g *Gateway) unseal(kind, token string, value any) bool {
	if token == "" || len(token) > 4096 {
		return false
	}
	ciphertext, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	plain, err := g.seal.Open(nil, nil, ciphertext, []byte(kind))
	return err == nil && json.Unmarshal(plain, value) == nil
}
