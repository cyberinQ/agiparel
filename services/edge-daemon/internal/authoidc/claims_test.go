// Author: Sunil Jain, CyberinQ LLC
package authoidc

import "testing"

func TestMapClaimsAndRBAC(t *testing.T) {
	// Missing sub / tenant must fail closed.
	if _, err := MapClaimsToPrincipal(RawClaims{TenantID: "T1"}); err == nil {
		t.Fatalf("expected error on missing sub")
	}
	if _, err := MapClaimsToPrincipal(RawClaims{Sub: "u1"}); err == nil {
		t.Fatalf("expected error on missing tenant_id")
	}

	// Unknown group defaults strictly to VIEWER.
	v, err := MapClaimsToPrincipal(RawClaims{Sub: "u-viewer", Email: "V@Factory.com", TenantID: "T1", Groups: []string{"random-group"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(v.Roles) != 1 || v.Roles[0] != RoleViewer {
		t.Fatalf("expected VIEWER fallback, got %v", v.Roles)
	}
	if v.CanApproveOB("other-user") {
		t.Fatalf("viewer must not approve OB")
	}

	// Dual-role IE + PM must still be blocked from self-approval.
	dual, err := MapClaimsToPrincipal(RawClaims{
		Sub:        "u-dual",
		Email:      "Dual@Factory.com",
		TenantID:   "T1",
		FactoryIDs: []string{"fac-01"},
		Groups:     []string{"agiparel:IE", "PRODUCTION_MANAGER"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if dual.CanApproveOB("u-dual") || dual.CanApproveOB("dual@factory.com") {
		t.Fatalf("self-approval must be blocked for dual IE+PM")
	}
	if !dual.CanApproveOB("other-ie") {
		t.Fatalf("PM should approve another IE's bulletin")
	}
	if !dual.HasFactoryAccess("FAC-01") || dual.HasFactoryAccess("FAC-02") {
		t.Fatalf("factory scope enforcement failed: %v", dual.FactoryIDs)
	}

	// Wildcard factory access only allowed for SYSTEM_ADMIN.
	nonAdmin, _ := MapClaimsToPrincipal(RawClaims{Sub: "u-ie", TenantID: "T1", FactoryIDs: []string{"*"}, Groups: []string{"IE"}})
	if nonAdmin.HasFactoryAccess("FAC-99") {
		t.Fatalf("non-admin must not get wildcard factory access")
	}
	admin, _ := MapClaimsToPrincipal(RawClaims{Sub: "u-admin", TenantID: "T1", FactoryIDs: []string{"*"}, Groups: []string{"SYSTEM_ADMIN"}})
	if !admin.HasFactoryAccess("FAC-99") {
		t.Fatalf("SYSTEM_ADMIN should have wildcard factory access")
	}
}
