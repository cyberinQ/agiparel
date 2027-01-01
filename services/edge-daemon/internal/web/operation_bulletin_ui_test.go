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
		"Workstation ID",
		"Workstation Description",
		"Operator Allocation",
		"Single Bundle",
		"Bundle + Bundle",
		"Bundle to Single",
		"Single Pc",
		"Validate",
		"Print / PDF",
		"Export CSV",
		"Approve &amp; Lock",
		"Release to Floor",
		"ob-floating-save-dock",
		"Save WIP",
		"ob-validity-hero",
		"ob-floor-strip",
		"/static/operation_bulletin.css",
		"/static/operation_bulletin.js",
	}
	for _, tok := range requiredHTML {
		if !strings.Contains(html, tok) {
			t.Errorf("operation_bulletin.html missing required token %q", tok)
		}
	}

	// Verify shared navigation & Home link to OB Bulletin and unified operational workspace suite.
	navBytes, err := staticFS.ReadFile("static/workspace_nav.js")
	if err != nil {
		t.Fatalf("read workspace_nav.js failed: %v", err)
	}
	for _, tok := range []string{
		`['/operation-bulletin', 'OB Bulletin']`,
		`['/costing', 'Costing']`,
		`['/rfid-tags', 'RFID Pool']`,
		`['/ceo', 'CEO Tower']`,
		`ag-chapter-jump`,
		`ag-nav-user-pill`,
	} {
		if !strings.Contains(string(navBytes), tok) {
			t.Errorf("workspace_nav.js missing unified nav token %q", tok)
		}
	}
	portalBytes, err := staticFS.ReadFile("static/portal.html")
	if err != nil {
		t.Fatalf("read portal.html failed: %v", err)
	}
	for _, tok := range []string{
		`href="/operation-bulletin">OB Bulletin</a>`,
		`href="/costing">Costing</a>`,
		`href="/rfid-tags">RFID Pool</a>`,
		`href="/ceo">CEO Tower</a>`,
	} {
		if !strings.Contains(string(portalBytes), tok) {
			t.Errorf("portal.html missing unified nav link %q", tok)
		}
	}
	for _, opPage := range []string{"operation_bulletin.html", "costing.html", "ceo_dashboard.html", "rfid_lifecycle.html", "cutting_sop2.html", "factory_commissioning.html", "factory_operator_station.html"} {
		b, rErr := staticFS.ReadFile("static/" + opPage)
		if rErr != nil {
			t.Fatalf("read %s failed: %v", opPage, rErr)
		}
		if !strings.Contains(string(b), `src="/static/workspace_nav.js"`) {
			t.Errorf("%s must load unified workspace_nav.js", opPage)
		}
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
