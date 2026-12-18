package previewgateway

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/heimdall-dev/heimdall/internal/githubapp"
	"golang.org/x/sync/singleflight"
)

const permissionsTTL = 15 * time.Second

var githubLogin = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}$")

type permissionKey struct {
	repo githubapp.RepoRef
	user Viewer
}

type permissionEntry struct {
	allowed bool
	expiry  time.Time
}

type GitHub struct {
	clientID, clientSecret string
	loginOrigin, apiOrigin string
	client                 *http.Client
	app                    *githubapp.Client
	mu                     sync.Mutex
	cached                 map[permissionKey]permissionEntry
	requests               singleflight.Group
}

func NewGitHub(clientID, clientSecret string, app *githubapp.Client) (*GitHub, error) {
	if strings.TrimSpace(clientID) == "" || strings.TrimSpace(clientSecret) == "" || app == nil {
		return nil, errors.New("OAuth client ID, secret and GitHub App credentials are required")
	}
	return &GitHub{
		clientID: clientID, clientSecret: clientSecret, app: app,
		loginOrigin: "https://github.com", apiOrigin: "https://api.github.com",
		cached: make(map[permissionKey]permissionEntry),
		client: &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}, nil
}

func (g *GitHub) LoginURL(redirect, state, challenge string) string {
	params := url.Values{
		"client_id": {g.clientID}, "redirect_uri": {redirect}, "state": {state},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"},
	}
	return g.loginOrigin + "/login/oauth/authorize?" + params.Encode()
}

func (g *GitHub) Exchange(ctx context.Context, redirect, code, verifier string) (Viewer, error) {
	params := url.Values{
		"client_id": {g.clientID}, "client_secret": {g.clientSecret}, "redirect_uri": {redirect},
		"code": {code}, "code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.loginOrigin+"/login/oauth/access_token", strings.NewReader(params.Encode()))
	if err != nil {
		return Viewer{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		Access string `json:"access_token"`
		Type   string `json:"token_type"`
	}
	if err = g.json(req, &token); err != nil || token.Type != "bearer" || token.Access == "" || len(token.Access) > 1024 ||
		strings.ContainsAny(token.Access, " \t\r\n") {
		return Viewer{}, errors.New("GitHub rejected the OAuth code")
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, g.apiOrigin+"/user", nil)
	if err != nil {
		return Viewer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token.Access)
	var user struct {
		Viewer
		Type string
	}
	if err = g.json(req, &user); err != nil || user.Type != "User" || user.ID <= 0 || !githubLogin.MatchString(user.Login) {
		return Viewer{}, errors.New("GitHub did not return a valid user")
	}
	return user.Viewer, nil
}

func (g *GitHub) json(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("GitHub request failed")
	}
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return errors.New("GitHub response invalid")
	}
	return nil
}

func (g *GitHub) CanView(ctx context.Context, repo githubapp.RepoRef, viewer Viewer) (bool, error) {
	if viewer.ID <= 0 || !githubLogin.MatchString(viewer.Login) {
		return false, nil
	}
	key := permissionKey{repo, viewer}
	g.mu.Lock()
	entry := g.cached[key]
	g.mu.Unlock()
	if time.Now().Before(entry.expiry) {
		return entry.allowed, nil
	}
	// Coalesce requests for assets on the same page. The cache keys include
	// immutable installation, repository and user IDs. Never cache errors.
	cacheKey, _ := json.Marshal(keyForPermission{repo, viewer})
	res := g.requests.DoChan(string(cacheKey), func() (any, error) {
		g.mu.Lock()
		entry := g.cached[key]
		g.mu.Unlock()
		if time.Now().Before(entry.expiry) {
			return entry.allowed, nil
		}
		check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 7*time.Second)
		defer cancel()
		allowed, err := g.app.IsReviewer(check, repo, viewer.Login, viewer.ID)
		if err != nil {
			return false, err
		}
		g.mu.Lock()
		if len(g.cached) >= 4096 {
			clear(g.cached)
		}
		g.cached[key] = permissionEntry{allowed: allowed, expiry: time.Now().Add(permissionsTTL)}
		g.mu.Unlock()
		return allowed, nil
	})
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case result := <-res:
		if result.Err != nil {
			return false, result.Err
		}
		return result.Val.(bool), nil
	}
}

type keyForPermission struct {
	Repo   githubapp.RepoRef
	Viewer Viewer
}

func newSeal(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("session key must contain exactly 32 random bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}
