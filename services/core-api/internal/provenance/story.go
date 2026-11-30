package provenance

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type ProvenanceStory struct {
	ProtocolVersion           string                 `json:"protocol_version"`
	GarmentID                 string                 `json:"garment_id"`
	TenantID                  string                 `json:"tenant_id"`
	PlantID                   string                 `json:"plant_id"`
	OriginFabricSKU           string                 `json:"origin_fabric_sku"`
	ShadeBand                 string                 `json:"shade_band"`
	SourceOrderHash           string                 `json:"source_order_hash"`
	ColorCode                 string                 `json:"color_code"`
	SizeCode                  string                 `json:"size_code"`
	MarkerPosition            int                    `json:"marker_position"`
	PlyNumber                 int                    `json:"ply_number"`
	OperationsCompleted       int                    `json:"operations_completed"`
	PseudonymizedCraftspeople int                    `json:"pseudonymized_craftspeople_count"`
	QCReleased                bool                   `json:"qc_released"`
	CartonCode                string                 `json:"carton_code"`
	StatutoryCompliance       map[string]interface{} `json:"statutory_compliance"`
	ExportedAt                time.Time              `json:"exported_at"`
}

type StoryService struct {
	db         *sql.DB
	signingKey ed25519.PrivateKey
}

func NewStoryService(db *sql.DB, privKey ...ed25519.PrivateKey) *StoryService {
	var key ed25519.PrivateKey
	if len(privKey) > 0 && len(privKey[0]) == ed25519.PrivateKeySize {
		key = privKey[0]
	} else if rawHex := strings.TrimSpace(os.Getenv("PROVENANCE_ED25519_PRIVATE_KEY_HEX")); rawHex != "" {
		if b, err := hex.DecodeString(rawHex); err == nil {
			switch len(b) {
			case ed25519.SeedSize:
				key = ed25519.NewKeyFromSeed(b)
			case ed25519.PrivateKeySize:
				key = ed25519.PrivateKey(b)
			}
		}
	}
	return &StoryService{db: db, signingKey: key}
}

func (s *StoryService) SignDigest(hashHex string) (string, error) {
	if len(s.signingKey) != ed25519.PrivateKeySize {
		return "", errors.New("ERR_PROVENANCE_SIGNING_KEY_REQUIRED: valid 32-byte or 64-byte Ed25519 private key not configured")
	}
	sig := ed25519.Sign(s.signingKey, []byte("AGIPAREL_PROVENANCE_V45:"+hashHex))
	return hex.EncodeToString(sig), nil
}

func VerifyStorySignature(pubKey ed25519.PublicKey, hashHex, sigHex string) bool {
	if len(pubKey) != ed25519.PublicKeySize {
		return false
	}
	sig, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pubKey, []byte("AGIPAREL_PROVENANCE_V45:"+hashHex), sig)
}

func (s *StoryService) GenerateAndSignStory(ctx context.Context, tenantID, plantID, garmentID, epcHex, signer string) (*ProvenanceStory, string, error) {
	var rawJSON []byte
	query := `SELECT export_garment_story_provenance_v45($1, $2, $3::uuid)`
	if err := s.db.QueryRowContext(ctx, query, tenantID, plantID, garmentID).Scan(&rawJSON); err != nil {
		return nil, "", fmt.Errorf("ERR_EXPORT_PROVENANCE: %w", err)
	}

	var story ProvenanceStory
	if err := json.Unmarshal(rawJSON, &story); err != nil {
		return nil, "", fmt.Errorf("ERR_UNMARSHAL_STORY: %w", err)
	}

	h := sha256.Sum256(rawJSON)
	hashHex := hex.EncodeToString(h[:])
	sigHex, err := s.SignDigest(hashHex)
	if err != nil {
		return nil, "", err
	}

	insertQuery := `
		INSERT INTO public.garment_provenance_stories_v45
		(tenant_id, plant_id, garment_id, epc_hex, story_payload, payload_sha256, signed_by, signature_hex)
		VALUES ($1, $2, $3::uuid, $4, $5, $6, $7, $8)
		ON CONFLICT (tenant_id, garment_id) DO UPDATE SET
			story_payload = EXCLUDED.story_payload,
			payload_sha256 = EXCLUDED.payload_sha256,
			signed_by = EXCLUDED.signed_by,
			signature_hex = EXCLUDED.signature_hex,
			generated_at = clock_timestamp()`

	if _, err := s.db.ExecContext(ctx, insertQuery, tenantID, plantID, garmentID, epcHex, rawJSON, hashHex, signer, sigHex); err != nil {
		return nil, "", fmt.Errorf("ERR_PERSIST_STORY: %w", err)
	}

	return &story, hashHex, nil
}
