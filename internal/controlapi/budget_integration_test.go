//go:build integration

package controlapi

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
	"github.com/heimdall-dev/heimdall/internal/usage"
)

func TestBudgetHTTPScopesVersioningAndRequiredFields(t *testing.T) {
	f := storetest.New(t)
	api := New(f.Store, Options{})
	issue := func(p domain.Principal, role string) string {
		cred, err := f.Store.IssueCredential(t.Context(), p, domain.CredentialInput{ActorID: p.ActorID, Role: role, Kind: "user", TTL: time.Hour})
		if err != nil {
			t.Fatal(err)
		}
		return cred.Token
	}
	admin, member, viewer, other := issue(f.Principal, "admin"), issue(f.Principal, "member"), issue(f.Principal, "viewer"), issue(f.Other, "admin")
	send := func(want int, method, path, token, body string) []byte {
		t.Helper()
		w := apiRequest(t, api, method, path, token, body, nil)
		if w.Code != want {
			t.Fatalf("%s %s returned %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	send(401, "GET", "/v1/usage", "", "")
	send(400, "GET", "/v1/usage?month=2020-13", viewer, "")
	send(400, "GET", "/v1/usage?month=9999-12", member, "")
	var b usage.Budget
	if err := json.Unmarshal(send(200, "GET", "/v1/budget", viewer, ""), &b); err != nil {
		t.Fatal(err)
	}
	b.Mode, b.MonthlyLimitCents, b.Rates.Storage = usage.Enforce, 950, 12_345
	data, _ := json.Marshal(b)
	body := string(data)
	send(403, "PUT", "/v1/budget", member, body)
	send(403, "PUT", "/v1/budget", viewer, body)
	send(400, "PUT", "/v1/budget", admin, strings.Replace(body, `"cpuMicrosPerCoreHour":0,`, "", 1))
	send(400, "PUT", "/v1/budget", admin, strings.Replace(body, `"cpuMicrosPerCoreHour":0`, `"cpuMicrosPerCoreHour":null`, 1))
	send(400, "PUT", "/v1/budget", admin, strings.Replace(body, `"alertPercent":80`, `"alertPercent":130`, 1))
	send(200, "PUT", "/v1/budget", admin, body)
	if conflict := send(409, "PUT", "/v1/budget", admin, body); !strings.Contains(string(conflict), "budget or quotas changed") {
		t.Fatalf("missing budget conflict guidance: %s", conflict)
	}
	for _, tc := range []struct {
		token string
		edit  bool
		cents int64
	}{{viewer, false, 950}, {member, false, 950}, {admin, true, 950}, {other, true, 0}} {
		var report usage.Report
		if err := json.Unmarshal(send(200, "GET", "/v1/usage", tc.token, ""), &report); err != nil || report.CanEdit != tc.edit || report.Budget.MonthlyLimitCents != tc.cents || report.Items == nil {
			t.Fatalf("invalid tenant cost report %+v %v", report, err)
		}
	}
}
