// Author: Sunil Jain, CyberinQ LLC — Unit tests for commercial bundle entitlements and route gating.
package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveEntitlementsTiersAndOverrides(t *testing.T) {
	base := resolveEntitlements("floor_rfid", "")
	if base.Bundle != "floor_rfid" {
		t.Fatalf("expected floor_rfid, got %s", base.Bundle)
	}
	if base.LockedRoutes["/cutting/sop2"] != "cutting_profit" {
		t.Fatalf("expected /cutting/sop2 locked to cutting_profit, got %q", base.LockedRoutes["/cutting/sop2"])
	}
	if base.LockedRoutes["/costing"] != "commercial" {
		t.Fatalf("expected /costing locked to commercial, got %q", base.LockedRoutes["/costing"])
	}

	// Add-on override unlocks /cutting/sop2 on top of floor_rfid
	custom := resolveEntitlements("floor_rfid", "mod_cutting_sop2")
	if _, stillLocked := custom.LockedRoutes["/cutting/sop2"]; stillLocked {
		t.Fatal("expected mod_cutting_sop2 override to unlock /cutting/sop2")
	}

	// Default (empty) resolves to enterprise with zero locked routes
	def := resolveEntitlements("", "")
	if def.Bundle != "enterprise" || len(def.LockedRoutes) != 0 {
		t.Fatalf("expected enterprise with 0 locked routes, got %s (%d locked)", def.Bundle, len(def.LockedRoutes))
	}
}

func TestEntitlementGateBlocksLockedRoute(t *testing.T) {
	t.Setenv("AGIPAREL_BUNDLE", "floor_rfid")
	t.Setenv("AGIPAREL_EXTRA_MODULES", "")

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	gated := entitlementGate(okHandler)

	// /sewing allowed in floor_rfid
	recAllow := httptest.NewRecorder()
	gated.ServeHTTP(recAllow, httptest.NewRequest(http.MethodGet, "/sewing", nil))
	if recAllow.Code != http.StatusOK {
		t.Fatalf("expected 200 for /sewing in floor_rfid, got %d", recAllow.Code)
	}

	// /cutting/sop2 blocked in floor_rfid
	recBlock := httptest.NewRecorder()
	gated.ServeHTTP(recBlock, httptest.NewRequest(http.MethodGet, "/cutting/sop2", nil))
	if recBlock.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for /cutting/sop2 in floor_rfid, got %d", recBlock.Code)
	}
}
