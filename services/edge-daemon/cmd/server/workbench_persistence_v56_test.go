// Author: Sunil Jain, CyberinQ LLC — Tests for workbench persistence & entitlement summary endpoints.
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkbenchEntitlementSummaryEndpoint(t *testing.T) {
	t.Setenv("AGIPAREL_BUNDLE", "cutting_profit")
	t.Setenv("AGIPAREL_EXTRA_MODULES", "")

	mux := http.NewServeMux()
	registerWorkbenchRoutesV56(mux, &EdgeServer{})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/entitlement-summary", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload["bundle"] != "cutting_profit" {
		t.Fatalf("expected cutting_profit bundle, got %v", payload["bundle"])
	}
}
