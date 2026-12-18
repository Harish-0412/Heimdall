package previewgateway

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/githubapp"
)

const (
	base      = "preview.example.test"
	auth      = "signin." + base
	aliceHost = "pr-41." + base
	bobHost   = "pr-42." + base
)

type targets map[string]Target

func (r targets) Resolve(_ context.Context, host string) (Target, error) {
	return r[host], nil
}

type identity struct {
	allowed        bool
	err            error
	authorizedRepo githubapp.RepoRef
	challenge      string
}

func (i *identity) LoginURL(_ string, state, challenge string) string {
	i.challenge = challenge
	return "https://github.example/authorize?state=" + url.QueryEscape(state)
}
func (i *identity) Exchange(_ context.Context, redirect, code, verifier string) (Viewer, error) {
	if redirect != "https://"+auth+callback || code != "provider-code" || i.challenge != pkce(verifier) {
		return Viewer{}, errors.New("invalid exchange")
	}
	return Viewer{ID: 81, Login: "reviewer"}, nil
}
func (i *identity) CanView(_ context.Context, repo githubapp.RepoRef, viewer Viewer) (bool, error) {
	return i.allowed && repo == i.authorizedRepo && viewer.Login == "reviewer" && viewer.ID == 81, i.err
}

func TestBrowserAuthorizationAndProxyBoundary(t *testing.T) {
	alice := githubapp.RepoRef{FullName: "team/alice", RepositoryID: 101, InstallationID: 31}
	bob := githubapp.RepoRef{FullName: "team/bob", RepositoryID: 102, InstallationID: 31}
	destinations := targets{aliceHost: {Repository: alice, ID: "alice-uid"}, bobHost: {Repository: bob, ID: "bob-uid"}}
	provider := &identity{allowed: true, authorizedRepo: alice}
	var backendCalls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		backendCalls.Add(1)
		if r.Host != aliceHost || r.Header.Get("X-Forwarded-Proto") != "https" ||
			r.Header.Get("X-Forwarded-Host") != aliceHost || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" ||
			strings.Contains(r.Header.Get("Cookie"), "heimdall-preview") || !strings.Contains(r.Header.Get("Cookie"), "app=retained") ||
			r.URL.RequestURI() != "/orders?q=1" {
			t.Errorf("incorrect upstream request for %s", r.Host)
		}
		http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "from-app", Path: "/", Secure: true})
		http.SetCookie(w, &http.Cookie{Name: "parent", Value: "bad", Domain: base, Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "ok", Path: "/"})
		w.Header().Set("Cache-Control", "public, max-age=500")
		w.Header().Set("Clear-Site-Data", `"cookies"`)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(backend.Close)
	upstream, _ := url.Parse(backend.URL)
	options := Options{BaseDomain: base, AuthHost: auth, Upstream: upstream, Key: bytes.Repeat([]byte{12}, 32),
		Identity: provider, Resolver: destinations}
	g, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	// A different replica can accept state, handoff and session from the same shared key.
	another, err := New(options)
	if err != nil {
		t.Fatal(err)
	}
	request := func(handler http.Handler, method, host, path string, cookies ...*http.Cookie) *http.Response {
		t.Helper()
		r := httptest.NewRequest(method, "https://"+host+path, nil)
		r.Header.Set("Forwarded", "host=bad.example")
		r.Header.Set("X-Forwarded-Host", "bad.example")
		r.Header.Set("X-Forwarded-For", "127.0.0.99")
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result()
	}
	want := func(r *http.Response, code int) {
		t.Helper()
		defer r.Body.Close()
		if r.StatusCode != code {
			body, _ := io.ReadAll(r.Body)
			t.Fatalf("want %d, got %d: %s", code, r.StatusCode, body)
		}
	}
	signIn := func(host string) (*http.Cookie, string) {
		t.Helper()
		first := request(g, "GET", host, "/orders?q=1")
		want(first, 303)
		location, _ := first.Location()
		state := location.Query().Get("state")
		cookies := first.Cookies()
		if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" ||
			cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Path != "/" || state == "" {
			t.Fatal("login cookie or state is unsafe")
		}
		callbackQuery := "?state=" + url.QueryEscape(state) + "&code=provider-code"
		want(request(another, "GET", auth, callback+callbackQuery+"w"), 401)
		reply := request(another, "GET", auth, callback+callbackQuery)
		want(reply, 303)
		resume, _ := reply.Location()
		if resume.Host != host || resume.Path != complete || resume.Query().Get("ticket") == "" {
			t.Fatal("invalid return location", resume)
		}
		return cookies[0], resume.RequestURI()
	}
	want(request(g, "GET", "unknown."+base, "/"), 404)
	want(request(g, "GET", "pr-41."+base+".evil", "/"), 404)
	want(request(g, "POST", aliceHost, "/orders"), 401)
	binding, finish := signIn(aliceHost)
	want(request(g, "GET", aliceHost, finish), 401)
	want(request(g, "GET", bobHost, finish, binding), 401)
	deniedBinding, deniedFinish := signIn(bobHost)
	want(request(g, "GET", bobHost, deniedFinish, deniedBinding), 403)

	got := request(g, "GET", aliceHost, finish, binding)
	want(got, 303)
	if got.Header.Get("Location") != "/orders?q=1" {
		t.Fatal("lost requested location")
	}
	var session *http.Cookie
	for _, c := range got.Cookies() {
		if c.Name == sessionCookie {
			session = c
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly || session.Domain != "" {
		t.Fatal("unsafe session cookie")
	}
	want(request(g, "GET", bobHost, "/orders?q=1", session), 303)
	proxy := request(another, "GET", aliceHost, "/orders?q=1", session, &http.Cookie{Name: "app", Value: "retained"})
	want(proxy, 200)
	if proxy.Header.Get("Cache-Control") != "private, no-store" || len(proxy.Cookies()) != 1 || proxy.Cookies()[0].Name != "app" ||
		proxy.Header.Get("Clear-Site-Data") != "" {
		t.Fatal("upstream could change gateway session or caching")
	}
	cross := httptest.NewRequest("POST", "https://"+aliceHost+"/orders?q=1", nil)
	cross.Header.Set("Origin", "https://"+bobHost)
	cross.AddCookie(session)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, cross)
	want(w.Result(), 403)

	provider.allowed = false
	want(request(g, "GET", aliceHost, "/orders?q=1", session), 403)
	provider.allowed = true
	provider.err = errors.New("GitHub unavailable")
	want(request(g, "GET", aliceHost, "/orders?q=1", session), 503)
	provider.err = nil
	destinations[aliceHost] = Target{Repository: alice, ID: "replacement-uid"}
	want(request(g, "GET", aliceHost, "/orders?q=1", session), 303)
	delete(destinations, aliceHost)
	want(request(g, "GET", aliceHost, "/orders?q=1", session), 404)
	if backendCalls.Load() != 1 {
		t.Fatalf("authorization bypass forwarded %d requests", backendCalls.Load())
	}
}

func TestGatewayRejectsUnsafeRedirectsAndExpiredState(t *testing.T) {
	for _, path := range []string{"//foreign.example", "/%2Fforeign.example", "/%5Cforeign.example", "/\\foreign.example", "https://foreign.example", "/bad\nheader"} {
		if safePath(path) {
			t.Errorf("unsafe location %q", path)
		}
	}
	upstream, _ := url.Parse("http://internal.heimdall.svc.cluster.local")
	g, err := New(Options{BaseDomain: base, AuthHost: auth, Upstream: upstream, Key: bytes.Repeat([]byte{54}, 32), Identity: &identity{}, Resolver: targets{}})
	if err != nil {
		t.Fatal(err)
	}
	old := g.pack("state", loginState{Host: aliceHost, Path: "/", Expiry: time.Now().Add(-time.Minute)})
	req := httptest.NewRequest("GET", "https://"+auth+callback+"?code=provider-code&state="+old, nil)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, req)
	if w.Code != 400 {
		t.Fatalf("expired state returned %d", w.Code)
	}
	var state loginState
	if g.unseal("session", old, &state) || g.unseal("state", old[:len(old)-3]+strings.Repeat("?", 3), &state) {
		t.Fatal("claims type confusion or tampering")
	}
}
