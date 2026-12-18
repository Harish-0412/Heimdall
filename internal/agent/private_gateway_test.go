package agent

import (
	"strings"
	"testing"
)

func TestConnectedGatewayRequiresProtectedTopology(t *testing.T) {
	const source = "source:\n  type: api\n  controlPlane: {url: 'https://api.example.org', clusterID: test, authSecret: agent"
	const platform = "platform: {baseDomain: preview.example.com, gateway: {namespace: internal, name: previews, sectionName: http}}\n"
	for _, tc := range []struct{ doc, problem string }{
		{platform + source + "}\n", "privatePreviewGateway is required"},
		{minimalConfig + source + ", privatePreviewGateway: true}\n", "named internal Gateway listener"},
		{platform + source + ", privatePreviewGateway: true}\n", ""},
		{platform + source + ", privatePreviewGateway: true}\nadmission: {requirePolicy: false}\n", "enforced admission policy"},
		{minimalConfig + source + ", allowLocalHTTP: true}\n", ""},
	} {
		_, err := ParseConfig([]byte(tc.doc))
		if err == nil && tc.problem != "" || err != nil && (tc.problem == "" || !strings.Contains(err.Error(), tc.problem)) {
			t.Fatalf("expected %q, got %v", tc.problem, err)
		}
	}
}
