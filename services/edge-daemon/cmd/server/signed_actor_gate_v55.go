package main

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/cyberinq/agiparel/services/edge-daemon/pkg/attestation"
)

func v55SignedActorRequired() bool {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("AGIPAREL_REQUIRE_SIGNED_ACTOR")), "true") {
		return true
	}
	env := strings.TrimSpace(os.Getenv("ENV"))
	return env == "production" || env == "staging"
}

func v55AttestationVerifier() (*attestation.Verifier, error) {
	pub, err := attestation.DecodePublicKey(os.Getenv("AGIPAREL_IDP_ED25519_PUBLIC_KEY_B64"))
	if err != nil {
		return nil, errors.New("ERR_V55_IDP_PUBLIC_KEY_INVALID")
	}
	kid := strings.TrimSpace(os.Getenv("AGIPAREL_IDP_KID"))
	issuer := strings.TrimSpace(os.Getenv("AGIPAREL_IDP_ISSUER"))
	audience := strings.TrimSpace(os.Getenv("AGIPAREL_IDP_AUDIENCE"))
	if kid == "" || issuer == "" || audience == "" {
		return nil, errors.New("ERR_V55_IDP_CONFIG_INCOMPLETE")
	}
	return &attestation.Verifier{
		PublicKeys:  map[string]ed25519.PublicKey{kid: pub},
		Issuer:      issuer,
		Audience:    audience,
		MaxLifetime: 5 * time.Minute,
	}, nil
}

func (s *EdgeServer) authorizeV55Write(
	ctx context.Context,
	tx *sql.Tx,
	r *http.Request,
	tenant string,
	permission string,
	role string,
	challenge string,
	fallbackActor string,
) (string, int, error) {
	if !v55SignedActorRequired() {
		actor := strings.TrimSpace(fallbackActor)
		if actor == "" {
			actor = strings.TrimSpace(r.Header.Get("X-Agiparel-Operator"))
		}
		if actor == "" {
			actor = "dev_operator"
		}
		return actor, http.StatusOK, nil
	}

	verifier, err := v55AttestationVerifier()
	if err != nil {
		return "", http.StatusServiceUnavailable, err
	}

	token, err := bearer(r)
	if err != nil {
		return "", http.StatusUnauthorized, errors.New("ERR_V55_SIGNED_BEARER_REQUIRED")
	}

	claims, err := verifier.Verify(token, permission, challenge, role, true)
	if err != nil {
		return "", http.StatusUnauthorized, errors.New("ERR_V55_INVALID_SIGNED_ASSERTION")
	}
	if !validChapterActor(claims) || claims.TenantID != tenant {
		return "", http.StatusForbidden, errors.New("ERR_V55_TENANT_OR_ACTOR_SCOPE_MISMATCH")
	}
	if permission != "" {
		if tx == nil {
			return "", http.StatusServiceUnavailable, errors.New("ERR_V55_DB_TX_REQUIRED")
		}
		if err := workforceChapterRequire(ctx, tx, claims, permission); err != nil {
			return "", http.StatusForbidden, errors.New("ERR_V55_WORKFORCE_GRANT_REQUIRED")
		}
	}
	return claims.Subject, http.StatusOK, nil
}
