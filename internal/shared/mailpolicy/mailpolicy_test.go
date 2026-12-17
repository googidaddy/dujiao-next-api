package mailpolicy

import (
	"testing"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestIsNonDeliverableEmail(t *testing.T) {
	cases := []struct {
		name  string
		email string
		want  bool
	}{
		{name: "internal warehouse bridge", email: "internal-sync-185101@system.local", want: true},
		{name: "internal warehouse uppercase with display name", email: "OUVG Bridge <INTERNAL-SYNC-185101@SYSTEM.LOCAL.>", want: true},
		{name: "internal sync prefix on custom domain", email: "internal-sync-test@185101.xyz", want: true},
		{name: "telegram placeholder login.local", email: "telegram_123456@login.local", want: true},
		{name: "generic .local domain", email: "service@cluster.local", want: true},
		{name: "generic .internal domain", email: "bot@svc.internal", want: true},
		{name: "rfc2606 .invalid domain", email: "probe@example.invalid", want: true},
		{name: "localhost domain", email: "root@localhost", want: true},
		{name: "subdomain.localhost", email: "dev@mail.localhost", want: true},
		{name: "real gmail buyer", email: "customer@gmail.com", want: false},
		{name: "domain containing local substring", email: "user@localshop.com", want: false},
		{name: "test suite example.com", email: "buyer@example.com", want: false},
		{name: "test suite example.test", email: "receiver@example.test", want: false},
		{name: "empty", email: "", want: false},
		{name: "malformed without at", email: "not-an-email", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsNonDeliverableEmail(tc.email); got != tc.want {
				t.Fatalf("IsNonDeliverableEmail(%q) = %v, want %v", tc.email, got, tc.want)
			}
			if got := IsReservedSystemEmail(tc.email); got != tc.want {
				t.Fatalf("IsReservedSystemEmail(%q) = %v, want %v", tc.email, got, tc.want)
			}
		})
	}
}

func TestOrderSnapshotMarkers(t *testing.T) {
	if !SnapshotMarksUpstreamAPIOrder(jsonmap.JSON{"upstream_api_order": true}) {
		t.Fatal("expected upstream_api_order=true to match")
	}
	if !SnapshotMarksUpstreamAPIOrder(jsonmap.JSON{"agent_price_source": "internal_warehouse"}) {
		t.Fatal("expected agent_price_source=internal_warehouse to match")
	}
	if SnapshotMarksUpstreamAPIOrder(jsonmap.JSON{"agent_workspace_order": true, "agent_price_source": "agent_tier"}) {
		t.Fatal("agent workspace order should not be treated as machine upstream API order")
	}
	if !SnapshotMarksAgentWorkspaceOrder(jsonmap.JSON{"agent_workspace_order": true}) {
		t.Fatal("expected agent_workspace_order=true to match")
	}
	if !IsAgentWorkspaceDownstreamRef("WEB-idem-12345", "") {
		t.Fatal("expected WEB-* without callback URL to be recognized as agent workspace ref")
	}
	if IsAgentWorkspaceDownstreamRef("WEB-idem-12345", "https://downstream.shop/api/v1/upstream/callback") {
		t.Fatal("ref with callback URL must not be treated as agent workspace ref")
	}
	if IsAgentWorkspaceDownstreamRef("DJ202612170001", "") {
		t.Fatal("machine API order without callback URL must not be treated as agent workspace ref")
	}
}
