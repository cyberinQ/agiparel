package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/attestation"
)

type v55StubDriver struct{}
type v55StubConn struct{}
type v55StubTx struct{}
type v55StubRows struct{ done bool }

func (v55StubDriver) Open(string) (driver.Conn, error) { return v55StubConn{}, nil }
type v55StubStmt struct{}

func (v55StubStmt) Close() error                                  { return nil }
func (v55StubStmt) NumInput() int                                 { return -1 }
func (v55StubStmt) Exec([]driver.Value) (driver.Result, error)    { return driver.RowsAffected(0), nil }
func (v55StubStmt) Query([]driver.Value) (driver.Rows, error)     { return &v55StubRows{}, nil }

func (v55StubConn) Prepare(string) (driver.Stmt, error) { return v55StubStmt{}, nil }
func (v55StubConn) Close() error                       { return nil }
func (v55StubConn) Begin() (driver.Tx, error) { return v55StubTx{}, nil }
func (v55StubConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return v55StubTx{}, nil
}
func (v55StubConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(0), nil
}
func (v55StubConn) QueryContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	return &v55StubRows{}, nil
}
func (v55StubTx) Commit() error   { return nil }
func (v55StubTx) Rollback() error { return nil }
func (r *v55StubRows) Columns() []string {
	return []string{"permitted"}
}
func (r *v55StubRows) Close() error { return nil }
func (r *v55StubRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = true
	return nil
}

var registerV55StubOnce sync.Once

func openV55StubTx(t *testing.T) *sql.Tx {
	t.Helper()
	registerV55StubOnce.Do(func() {
		sql.Register("v55_permit_stub", v55StubDriver{})
	})
	db, err := sql.Open("v55_permit_stub", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

func mintV55TestToken(t *testing.T, priv ed25519.PrivateKey, kid string, claims attestation.Claims) string {
	t.Helper()
	h, err := json.Marshal(map[string]string{
		"alg": "EdDSA",
		"typ": "JWT",
		"kid": kid,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	payload := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(b)
	sig := ed25519.Sign(priv, []byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestV55SignedActorGateEnforcesEd25519AndDevFallback(t *testing.T) {
	srv := &EdgeServer{}
	ctx := context.Background()

	// 1. Development mode (AGIPAREL_REQUIRE_SIGNED_ACTOR unset): uses fallback / header / dev_operator
	t.Setenv("ENV", "development")
	t.Setenv("AGIPAREL_REQUIRE_SIGNED_ACTOR", "")

	reqDev := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	actor, code, err := srv.authorizeV55Write(ctx, nil, reqDev, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note")
	if err != nil || code != http.StatusOK || actor != "spoofed_note" {
		t.Fatalf("dev fallback failed: actor=%q code=%d err=%v", actor, code, err)
	}

	reqHeader := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	reqHeader.Header.Set("X-Agiparel-Operator", "header_op")
	actor, code, err = srv.authorizeV55Write(ctx, nil, reqHeader, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "")
	if err != nil || code != http.StatusOK || actor != "header_op" {
		t.Fatalf("dev header fallback failed: actor=%q code=%d err=%v", actor, code, err)
	}

	// 2. Hardened mode: fails closed when Bearer token is missing
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGIPAREL_REQUIRE_SIGNED_ACTOR", "true")
	t.Setenv("AGIPAREL_IDP_ED25519_PUBLIC_KEY_B64", base64.RawURLEncoding.EncodeToString(pub))
	t.Setenv("AGIPAREL_IDP_KID", "v55-test-kid")
	t.Setenv("AGIPAREL_IDP_ISSUER", "https://idp.agiparel.local")
	t.Setenv("AGIPAREL_IDP_AUDIENCE", "agiparel-edge")

	reqNoBearer := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	if _, code, err := srv.authorizeV55Write(ctx, nil, reqNoBearer, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note"); err == nil || code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got code=%d err=%v", code, err)
	}

	now := time.Now().UTC()
	baseClaims := attestation.Claims{
		Issuer:      "https://idp.agiparel.local",
		Audience:    "agiparel-edge",
		Subject:     "verified_merchandiser_01",
		TenantID:    "T1",
		PlantID:     "P1",
		Action:      "orders.manage",
		Challenge:   "COSTING_DRAFT_V1",
		JWTID:       "jti-v55-001",
		IssuedAt:    now.Unix(),
		NotBefore:   now.Unix(),
		ExpiresAt:   now.Add(2 * time.Minute).Unix(),
		Roles:       []string{"merchandiser"},
		AuthMethods: []string{"fido2"},
	}

	// 3. Cross-tenant assertion rejected with 403
	wrongTenantClaims := baseClaims
	wrongTenantClaims.TenantID = "T2"
	reqWrongTenant := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	reqWrongTenant.Header.Set("Authorization", "Bearer "+mintV55TestToken(t, priv, "v55-test-kid", wrongTenantClaims))
	if _, code, err := srv.authorizeV55Write(ctx, nil, reqWrongTenant, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note"); err == nil || code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant assertion, got code=%d err=%v", code, err)
	}

	// 4. Password-only AMR rejected (requires fido2/webauthn strong auth)
	weakAuthClaims := baseClaims
	weakAuthClaims.AuthMethods = []string{"pwd"}
	reqWeakAuth := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	reqWeakAuth.Header.Set("Authorization", "Bearer "+mintV55TestToken(t, priv, "v55-test-kid", weakAuthClaims))
	if _, code, err := srv.authorizeV55Write(ctx, nil, reqWeakAuth, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note"); err == nil || code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for password-only amr, got code=%d err=%v", code, err)
	}

	// 5. Nil tx fails closed with 503 instead of panicking
	reqValid := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", nil)
	reqValid.Header.Set("Authorization", "Bearer "+mintV55TestToken(t, priv, "v55-test-kid", baseClaims))
	if _, code, err := srv.authorizeV55Write(ctx, nil, reqValid, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note"); err == nil || code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on nil tx, got code=%d err=%v", code, err)
	}

	// 6. Valid Ed25519 FIDO2 assertion with active tx resolves verified subject and overrides spoofed fallback
	tx := openV55StubTx(t)
	actor, code, err = srv.authorizeV55Write(ctx, tx, reqValid, "T1", "orders.manage", "merchandiser", "COSTING_DRAFT_V1", "spoofed_note")
	if err != nil || code != http.StatusOK || actor != "verified_merchandiser_01" {
		t.Fatalf("valid assertion failed: actor=%q code=%d err=%v", actor, code, err)
	}
}

func TestV55HTTPHandlerRoundTripGate(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGIPAREL_REQUIRE_SIGNED_ACTOR", "true")
	t.Setenv("AGIPAREL_TENANT_ID", "T1")
	t.Setenv("AGIPAREL_OPERATOR_TENANT", "T1")
	t.Setenv("AGIPAREL_CUT_SOP2_WRITES_ENABLED", "true")
	t.Setenv("AGIPAREL_IDP_ED25519_PUBLIC_KEY_B64", base64.RawURLEncoding.EncodeToString(pub))
	t.Setenv("AGIPAREL_IDP_KID", "v55-http-kid")
	t.Setenv("AGIPAREL_IDP_ISSUER", "https://idp.agiparel.local")
	t.Setenv("AGIPAREL_IDP_AUDIENCE", "agiparel-edge")

	registerV55StubOnce.Do(func() {
		sql.Register("v55_permit_stub", v55StubDriver{})
	})
	db, err := sql.Open("v55_permit_stub", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	srv := &EdgeServer{db: db}

	// 1. Cut-SOP-2 endpoint rejects unsigned POST with 401 before touching SQL queries
	sop2Body := `{"inspection_id":"11111111-1111-4111-8111-111111111111","roll_id":"ROLL-001","reason":"Valid QA supervisor override reason text","actor_note":"spoofed_user"}`
	reqSOP2NoAuth := httptest.NewRequest(http.MethodPost, "/api/v1/cutting/sop2/roll-override", strings.NewReader(sop2Body))
	reqSOP2NoAuth.Header.Set("Content-Type", "application/json")
	recSOP2 := httptest.NewRecorder()
	srv.handleSOP2RollOverride(recSOP2, reqSOP2NoAuth)
	if recSOP2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unsigned SOP-2 POST, got %d body=%s", recSOP2.Code, recSOP2.Body.String())
	}

	// 2. Costing endpoint rejects cross-tenant Ed25519 token with 403 at handler boundary
	now := time.Now().UTC()
	wrongTenantToken := mintV55TestToken(t, priv, "v55-http-kid", attestation.Claims{
		Issuer:      "https://idp.agiparel.local",
		Audience:    "agiparel-edge",
		Subject:     "merchandiser_t2",
		TenantID:    "T2",
		PlantID:     "P1",
		Action:      "orders.manage",
		Challenge:   "COSTING_DRAFT_V1",
		JWTID:       "jti-http-403",
		IssuedAt:    now.Unix(),
		NotBefore:   now.Unix(),
		ExpiresAt:   now.Add(2 * time.Minute).Unix(),
		Roles:       []string{"merchandiser"},
		AuthMethods: []string{"fido2"},
	})
	costingBody := `{"unit_id":"U1","buyer_id":"B1","style_id":"S1","po_ref":"PO-100","currency":"USD","order_date":"2026-11-01","requested_ship_date":"2026-12-15","tentative_confirmation_date":"2026-11-05","quote_valid_until":"2026-11-10","actor_id":"spoofed_merch"}`
	reqCostingWrongTenant := httptest.NewRequest(http.MethodPost, "/api/v1/costing/sheets", strings.NewReader(costingBody))
	reqCostingWrongTenant.Header.Set("Content-Type", "application/json")
	reqCostingWrongTenant.Header.Set("Authorization", "Bearer "+wrongTenantToken)
	recCosting := httptest.NewRecorder()
	srv.handleCostingSheetsV52(recCosting, reqCostingWrongTenant)
	if recCosting.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-tenant Costing POST, got %d body=%s", recCosting.Code, recCosting.Body.String())
	}
}
