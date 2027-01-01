// Author: Sunil Jain, CyberinQ LLC
package billing

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"testing"
)

func signTestVoucher(priv ed25519.PrivateKey, tenant, plant string, credits int64, nonce string) string {
	claim := fmt.Sprintf("%s:%s:%d:%s", tenant, plant, credits, nonce)
	sig := ed25519.Sign(priv, []byte(claim))
	return fmt.Sprintf("%s:%s", claim, base64.RawURLEncoding.EncodeToString(sig))
}

func TestPointsLedgerLifecycleAndIdempotency(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("keygen: %v", err)
	}
	l := NewPointsLedger("T1", "FAC-01", pub, 100, PointsPolicy{
		LowAlertThreshold: 40,
		GracePoints:       20,
		PerGarmentPoints:  10,
		PerRFIDScanPoints: 1,
	})

	// 1. Normal garment consumption (100 -> 60).
	res, err := l.ConsumeEvent(EventPackagedGarment, "pkg-1", 4)
	if err != nil || res.BalanceAfter != 60 || res.State != StateActive || res.LowAlertFired {
		t.Fatalf("unexpected normal consume: res=%+v err=%v", res, err)
	}

	// 2. Idempotent replay must NOT double-charge.
	dup, err := l.ConsumeEvent(EventPackagedGarment, "pkg-1", 4)
	if err != nil || !dup.Duplicate || dup.Deducted != 0 || dup.BalanceAfter != 60 {
		t.Fatalf("expected duplicate no-op, got res=%+v err=%v", dup, err)
	}

	// 3. Drop into LOW_BALANCE (60 -> 30) and fire alert once.
	res, err = l.ConsumeEvent(EventPackagedGarment, "pkg-2", 3)
	if err != nil || res.BalanceAfter != 30 || res.State != StateLowBalance || !res.LowAlertFired {
		t.Fatalf("expected low-balance alert, got res=%+v err=%v", res, err)
	}
	res, err = l.ConsumeEvent(EventRFIDScan, "scan-1", 5)
	if err != nil || res.BalanceAfter != 25 || res.LowAlertFired {
		t.Fatalf("alert should not re-fire in same state, got res=%+v err=%v", res, err)
	}

	// 4. Grace buffer keeps active floor running (25 -> -5), commercial admission still allowed.
	res, err = l.ConsumeEvent(EventPackagedGarment, "pkg-3", 3)
	if err != nil || res.BalanceAfter != -5 || res.State != StateGraceActive || !res.LowAlertFired {
		t.Fatalf("expected grace active, got res=%+v err=%v", res, err)
	}
	if err := l.CheckCommercialAdmission(); err != nil {
		t.Fatalf("grace buffer should allow admission, got %v", err)
	}

	// 5. Exhaust grace buffer (-5 -> -20 -> EXHAUSTED blocks next admission & consume).
	res, err = l.ConsumeEvent(EventPackagedGarment, "pkg-4", 2)
	if err == nil || res.State != StateExhausted {
		t.Fatalf("expected exhaustion error beyond grace buffer, got res=%+v err=%v", res, err)
	}

	// 6. Top up via signed Ed25519 voucher restores ACTIVE state; replay fails.
	v := signTestVoucher(priv, "T1", "FAC-01", 200, "nonce-2027-0001")
	bal, st, err := l.RedeemVoucher(v)
	if err != nil || bal != 195 || st != StateActive {
		t.Fatalf("expected voucher recharge to 195 ACTIVE, got bal=%d st=%s err=%v", bal, st, err)
	}
	if _, _, err := l.RedeemVoucher(v); err == nil {
		t.Fatalf("expected replay rejection")
	}
}
