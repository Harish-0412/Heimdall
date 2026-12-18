package previewgateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestGitHubCodeExchangeDoesNotForwardTokens(t *testing.T) {
	const redirect = "https://" + auth + callback
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("client_secret") != "fixture-secret" ||
				r.Form.Get("code_verifier") != "server-only-verifier" || r.Form.Get("code") != "oauth-code" ||
				r.Form.Get("redirect_uri") != redirect || r.Header.Get("Accept") != "application/json" {
				t.Error("incorrect OAuth code exchange")
			}
			_, _ = w.Write([]byte(`{"access_token":"provider-access","token_type":"bearer","refresh_token":"ignored"}`))
		case "/user":
			if r.Header.Get("Authorization") != "Bearer provider-access" {
				t.Error("missing GitHub access token")
			}
			_, _ = w.Write([]byte(`{"id":41,"login":"reviewer","type":"User"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()

	g := &GitHub{clientID: "client-id", clientSecret: "fixture-secret", loginOrigin: server.URL, apiOrigin: server.URL, client: server.Client()}
	login, err := url.Parse(g.LoginURL(redirect, "state", "challenge"))
	if err != nil {
		t.Fatal(err)
	}
	query := login.Query()
	if query.Get("redirect_uri") != redirect || query.Get("state") != "state" || query.Get("code_challenge_method") != "S256" ||
		query.Get("code_challenge") != "challenge" || query.Has("scope") || query.Has("client_secret") {
		t.Fatal("invalid GitHub authorization request", login)
	}
	viewer, err := g.Exchange(t.Context(), redirect, "oauth-code", "server-only-verifier")
	if err != nil || viewer != (Viewer{ID: 41, Login: "reviewer"}) {
		t.Fatalf("unexpected user %+v %v", viewer, err)
	}
}
