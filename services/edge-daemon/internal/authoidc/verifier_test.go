// Author: Sunil Jain, CyberinQ LLC
package authoidc

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func signRS256JWT(t *testing.T, priv *rsa.PrivateKey, alg, kid string, payload map[string]any) string {
	t.Helper()
	hb, _ := json.Marshal(map[string]string{"alg": alg, "kid": kid, "typ": "JWT"})
	pb, _ := json.Marshal(payload)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	if alg == "none" {
		return input + "."
	}
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifierStrictRS256Checks(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa keygen: %v", err)
	}
	now := time.Unix(1800000000, 0)
	v := NewVerifier(VerifierConfig{
		Issuer:   "https://auth.empowerai.us/application/o/agiparel/",
		Audience: "agiparel-web",
		Now:      func() time.Time { return now },
	})
	v.SetStaticKeys(map[string]*rsa.PublicKey{"k1": &priv.PublicKey})

	base := map[string]any{
		"sub":         "user-1",
		"email":       "pm@factory.com",
		"tenant_id":   "T1",
		"factory_ids": []string{"FAC-01"},
		"groups":      []string{"PRODUCTION_MANAGER"},
		"iss":         "https://auth.empowerai.us/application/o/agiparel/",
		"aud":         "agiparel-web",
		"exp":         now.Add(10 * time.Minute).Unix(),
	}

	// Valid token succeeds.
	tok := signRS256JWT(t, priv, "RS256", "k1", base)
	p, err := v.VerifyToken(tok)
	if err != nil || !p.HasRole(RoleProductionManager) || !p.HasFactoryAccess("FAC-01") {
		t.Fatalf("expected valid principal, got p=%+v err=%v", p, err)
	}

	// alg:none rejected.
	if _, err := v.VerifyToken(signRS256JWT(t, priv, "none", "k1", base)); err == nil {
		t.Fatalf("alg:none must be rejected")
	}

	// Unknown kid rejected.
	if _, err := v.VerifyToken(signRS256JWT(t, priv, "RS256", "k-unknown", base)); err == nil {
		t.Fatalf("unknown kid must be rejected")
	}

	// Expired token rejected.
	exp := map[string]any{}
	for k, val := range base {
		exp[k] = val
	}
	exp["exp"] = now.Add(-1 * time.Second).Unix()
	if _, err := v.VerifyToken(signRS256JWT(t, priv, "RS256", "k1", exp)); err == nil {
		t.Fatalf("expired token must be rejected")
	}

	// Wrong issuer rejected.
	badIss := map[string]any{}
	for k, val := range base {
		badIss[k] = val
	}
	badIss["iss"] = "https://evil.example.com"
	if _, err := v.VerifyToken(signRS256JWT(t, priv, "RS256", "k1", badIss)); err == nil {
		t.Fatalf("wrong issuer must be rejected")
	}

	// Wrong audience rejected.
	badAud := map[string]any{}
	for k, val := range base {
		badAud[k] = val
	}
	badAud["aud"] = "other-app"
	if _, err := v.VerifyToken(signRS256JWT(t, priv, "RS256", "k1", badAud)); err == nil {
		t.Fatalf("wrong audience must be rejected")
	}
}
