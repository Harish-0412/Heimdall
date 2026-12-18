package githubapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReviewerRequiresExplicitCollaboratorAndStableUserID(t *testing.T) {
	for _, tc := range []struct {
		name, level        string
		collaboratorStatus int
		viewer             int64
		allow, fail        bool
	}{
		{"reader", "read", 204, 41, true, false},
		{"maintainer", "maintain", 204, 41, true, false},
		{"public non-collaborator", "read", 404, 41, false, false},
		{"revoked", "none", 204, 41, false, false},
		{"renamed account", "read", 204, 73, false, false},
		{"provider error", "read", 500, 41, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/app/installations/9/access_tokens":
					var in struct {
						Repositories []int64 `json:"repository_ids"`
						Permissions  map[string]string
					}
					if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Repositories) != 1 || in.Repositories[0] != 7 ||
						len(in.Permissions) != 1 || in.Permissions["metadata"] != "read" {
						t.Error("unsafe GitHub installation permission scope")
					}
					_, _ = w.Write([]byte(`{"token":"t","repositories":[{"id":7}],"permissions":{"metadata":"read"}}`))
				case r.Header.Get("Authorization") != "Bearer t":
					t.Error("GitHub did not get the installation token")
					w.WriteHeader(401)
				case r.URL.Path == "/repos/team/app/collaborators/reviewer":
					w.WriteHeader(tc.collaboratorStatus)
				case strings.HasSuffix(r.URL.Path, "/reviewer/permission"):
					_ = json.NewEncoder(w).Encode(map[string]any{"permission": tc.level, "user": map[string]int64{"id": 41}})
				default:
					w.WriteHeader(404)
				}
			})
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			app, err := NewClient(ClientOptions{AppID: 1, PrivateKey: privateKey(t), BaseURL: server.URL, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			allowed, err := app.IsReviewer(t.Context(), RepoRef{FullName: "team/app", InstallationID: 9, RepositoryID: 7}, "reviewer", tc.viewer)
			if allowed != tc.allow || (err != nil) != tc.fail {
				t.Fatalf("allowed=%v err=%v", allowed, err)
			}
		})
	}
}
