// Author: Sunil Jain, CyberinQ LLC
package authoidc

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// VerifierConfig configures strict RS256 OIDC JWT validation for Authentik / BYO-IdP.
type VerifierConfig struct {
	Issuer   string
	Audience string
	JWKSURL  string
	CacheTTL time.Duration
	Now      func() time.Time
}

type jwkDoc struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type jwtPayload struct {
	RawClaims
	Iss string          `json:"iss"`
	Aud json.RawMessage `json:"aud"`
	Exp int64           `json:"exp"`
	Nbf int64           `json:"nbf"`
}

// Verifier validates RS256 OIDC Bearer tokens and resolves them to a canonical Principal.
type Verifier struct {
	cfg      VerifierConfig
	mu       sync.RWMutex
	keys     map[string]*rsa.PublicKey
	fetched  time.Time
	httpCli  *http.Client
	nowFunc  func() time.Time
	cacheTTL time.Duration
}

// NewVerifier creates an OIDC RS256 JWT verifier.
func NewVerifier(cfg VerifierConfig) *Verifier {
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Verifier{
		cfg:      cfg,
		keys:     make(map[string]*rsa.PublicKey),
		httpCli:  &http.Client{Timeout: 8 * time.Second},
		nowFunc:  now,
		cacheTTL: ttl,
	}
}

// SetStaticKeys installs RSA public keys directly (useful for tests or pinned deployments).
func (v *Verifier) SetStaticKeys(keys map[string]*rsa.PublicKey) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.keys = keys
	v.fetched = v.nowFunc()
}

func (v *Verifier) keyForKID(kid string) (*rsa.PublicKey, error) {
	v.mu.RLock()
	k, ok := v.keys[kid]
	fresh := !v.fetched.IsZero() && v.nowFunc().Sub(v.fetched) < v.cacheTTL
	v.mu.RUnlock()
	if ok && fresh {
		return k, nil
	}
	if v.cfg.JWKSURL == "" {
		if ok {
			return k, nil
		}
		return nil, errors.New("ERR_OIDC_UNKNOWN_KID")
	}
	if err := v.refreshJWKS(); err != nil {
		if ok {
			return k, nil
		}
		return nil, err
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	k, ok = v.keys[kid]
	if !ok {
		return nil, errors.New("ERR_OIDC_UNKNOWN_KID")
	}
	return k, nil
}

func (v *Verifier) refreshJWKS() error {
	resp, err := v.httpCli.Get(v.cfg.JWKSURL)
	if err != nil {
		return fmt.Errorf("ERR_OIDC_JWKS_FETCH: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ERR_OIDC_JWKS_STATUS: %d", resp.StatusCode)
	}
	var doc jwkDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return fmt.Errorf("ERR_OIDC_JWKS_DECODE: %w", err)
	}
	parsed := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, k := range doc.Keys {
		if strings.ToUpper(k.Kty) != "RSA" || k.N == "" || k.E == "" {
			continue
		}
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		eVal := 0
		for _, b := range eb {
			eVal = (eVal << 8) | int(b)
		}
		if eVal < 3 {
			continue
		}
		parsed[k.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nb),
			E: eVal,
		}
	}
	v.mu.Lock()
	v.keys = parsed
	v.fetched = v.nowFunc()
	v.mu.Unlock()
	return nil
}

func audienceMatches(raw json.RawMessage, expected string) bool {
	if expected == "" {
		return true
	}
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return single == expected
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		for _, item := range list {
			if item == expected {
				return true
			}
		}
	}
	return false
}

// VerifyToken verifies an RS256 OIDC JWT string and returns the mapped Principal.
func (v *Verifier) VerifyToken(token string) (Principal, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return Principal{}, errors.New("ERR_OIDC_MALFORMED_TOKEN")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Principal{}, errors.New("ERR_OIDC_BAD_HEADER")
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return Principal{}, errors.New("ERR_OIDC_BAD_HEADER")
	}
	// Strictly require RS256 to block alg:none and symmetric HMAC confusion attacks.
	if hdr.Alg != "RS256" {
		return Principal{}, errors.New("ERR_OIDC_UNSUPPORTED_ALG")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Principal{}, errors.New("ERR_OIDC_BAD_SIGNATURE")
	}
	pub, err := v.keyForKID(hdr.Kid)
	if err != nil {
		return Principal{}, err
	}
	signingInput := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(signingInput))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sigBytes); err != nil {
		return Principal{}, errors.New("ERR_OIDC_SIGNATURE_INVALID")
	}
	payBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Principal{}, errors.New("ERR_OIDC_BAD_PAYLOAD")
	}
	var pay jwtPayload
	if err := json.Unmarshal(payBytes, &pay); err != nil {
		return Principal{}, errors.New("ERR_OIDC_BAD_PAYLOAD")
	}
	nowUnix := v.nowFunc().Unix()
	if pay.Exp == 0 || nowUnix >= pay.Exp {
		return Principal{}, errors.New("ERR_OIDC_TOKEN_EXPIRED")
	}
	if pay.Nbf > 0 && nowUnix < pay.Nbf {
		return Principal{}, errors.New("ERR_OIDC_TOKEN_NOT_YET_VALID")
	}
	if v.cfg.Issuer != "" && strings.TrimRight(pay.Iss, "/") != strings.TrimRight(v.cfg.Issuer, "/") {
		return Principal{}, errors.New("ERR_OIDC_ISSUER_MISMATCH")
	}
	if !audienceMatches(pay.Aud, v.cfg.Audience) {
		return Principal{}, errors.New("ERR_OIDC_AUDIENCE_MISMATCH")
	}
	return MapClaimsToPrincipal(pay.RawClaims)
}
