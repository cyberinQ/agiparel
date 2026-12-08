// Author: Sunil Jain, CyberinQ LLC
package web

import (
	"strings"
	"testing"
)

func TestOperationBulletinUIAssetsAndContract(t *testing.T) {
	htmlBytes, err := GetOperationBulletinHTML()
	if err != nil {
		t.Fatalf("GetOperationBulletinHTML failed: %v", err)
	}
	html := string(htmlBytes)

	requiredHTML := []string{
		"OPERATION BREAKDOWN",
		"MACHINERY REQUIREMENT",
		"MANUAL WORK",
		"SECTION BALANCE SUMMARY",
		"Basic Pitch Time",
		"Peak Target / Day",
		"Peak Pcs / Mc",
		"Bundle Alone",
		"Bundle + Bundle",
		"Single Pc",
		"Validate",
		"Print / Save PDF",
		"Export CSV",
		"Approve Bulletin",
		"Publish to Floor (Assigned OB)",
		"ob-floor-strip",
		"/static/operation_bulletin.css",
		"/static/operation_bulletin.js",
	}
	for _, tok := range requiredHTML {
		if !strings.Contains(html, tok) {
			t.Errorf("operation_bulletin.html missing required token %q", tok)
		}
	}

	// Verify shared navigation & Home link to OB Bulletin instead of legacy Floor tab.
	navBytes, err := staticFS.ReadFile("static/workspace_nav.js")
	if err != nil {
		t.Fatalf("read workspace_nav.js failed: %v", err)
	}
	if !strings.Contains(string(navBytes), `['/operation-bulletin', 'OB Bulletin']`) {
		t.Errorf("workspace_nav.js should link to OB Bulletin in top ops links")
	}
	portalBytes, err := staticFS.ReadFile("static/portal.html")
	if err != nil {
		t.Fatalf("read portal.html failed: %v", err)
	}
	if !strings.Contains(string(portalBytes), `href="/operation-bulletin">OB Bulletin</a>`) {
		t.Errorf("portal.html should link to OB Bulletin in top navigation")
	}

	// Zero-cost redaction guarantee: OB bulletin must not expose commercial FOB/CPM pricing fields.
	for _, forbidden := range []string{"FOB / pc", "Target Margin %", "ps-fob"} {
		if strings.Contains(html, forbidden) {
			t.Errorf("operation_bulletin.html must not expose commercial pricing token %q", forbidden)
		}
	}

	cssBytes, err := staticFS.ReadFile("static/operation_bulletin.css")
	if err != nil {
		t.Fatalf("read operation_bulletin.css failed: %v", err)
	}
	css := string(cssBytes)
	for _, tok := range []string{"@media print", "print-color-adjust: exact", ".ob-row-itable", ".ob-row-checker"} {
		if !strings.Contains(css, tok) {
			t.Errorf("operation_bulletin.css missing %q", tok)
		}
	}
}
