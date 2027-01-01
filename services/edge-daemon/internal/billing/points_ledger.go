// Author: Sunil Jain, CyberinQ LLC
package billing

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"sync"
)

// AccountState describes the commercial status of a tenant's prepaid points balance.
type AccountState string

const (
	StateActive      AccountState = "ACTIVE"
	StateLowBalance  AccountState = "LOW_BALANCE"
	StateGraceActive AccountState = "GRACE_ACTIVE"
	StateExhausted   AccountState = "EXHAUSTED"
)

// EventType identifies how points are consumed.
type EventType string

const (
	EventPackagedGarment EventType = "CONSUME_PACKAGED_GARMENT"
	EventRFIDScan        EventType = "CONSUME_RFID_SCAN"
)

// PointsPolicy configures consumption rates, low-balance alerts, and the
// non-disruptive grace buffer so active sewing lines never halt mid-shift.
type PointsPolicy struct {
	LowAlertThreshold int64
	GracePoints       int64
	PerGarmentPoints  int64
	PerRFIDScanPoints int64
}

// ConsumptionResult summarizes a metered points deduction.
type ConsumptionResult struct {
	Duplicate     bool         `json:"duplicate"`
	Deducted      int64        `json:"deducted"`
	BalanceAfter  int64        `json:"balance_after"`
	State         AccountState `json:"state"`
	LowAlertFired bool         `json:"low_alert_fired"`
}

// PointsLedger is an idempotent, concurrency-safe prepaid points engine.
// Active shop-floor operations consume points down to -GracePoints; only new
// commercial admissions (new PO start, OB publish, bulk exports) block once
// the grace buffer is exhausted.
type PointsLedger struct {
	mu           sync.Mutex
	bank         *HardwareTokenBank
	policy       PointsPolicy
	seenEventIDs map[string]ConsumptionResult
	lastAlert    AccountState
}

// NewPointsLedger creates a prepaid points ledger backed by a HardwareTokenBank.
func NewPointsLedger(tenantID, plantID string, pubKey ed25519.PublicKey, initialPoints int64, policy PointsPolicy) *PointsLedger {
	if policy.LowAlertThreshold < 0 {
		policy.LowAlertThreshold = 0
	}
	if policy.GracePoints < 0 {
		policy.GracePoints = 0
	}
	if policy.PerGarmentPoints < 0 {
		policy.PerGarmentPoints = 0
	}
	if policy.PerRFIDScanPoints < 0 {
		policy.PerRFIDScanPoints = 0
	}
	bank := NewHardwareTokenBank(tenantID, plantID, pubKey)
	bank.mu.Lock()
	bank.balance = initialPoints
	bank.mu.Unlock()
	return &PointsLedger{
		bank:         bank,
		policy:       policy,
		seenEventIDs: make(map[string]ConsumptionResult),
		lastAlert:    classifyBalance(initialPoints, policy),
	}
}

func classifyBalance(balance int64, policy PointsPolicy) AccountState {
	switch {
	case balance <= -policy.GracePoints && policy.GracePoints > 0:
		return StateExhausted
	case balance <= 0 && policy.GracePoints == 0:
		return StateExhausted
	case balance <= 0:
		return StateGraceActive
	case balance <= policy.LowAlertThreshold:
		return StateLowBalance
	default:
		return StateActive
	}
}

// Balance returns the current points balance and state.
func (l *PointsLedger) Balance() (int64, AccountState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	bal := l.bank.GetBalance()
	return bal, classifyBalance(bal, l.policy)
}

// ConsumeEvent idempotently deducts points for a PACKAGED_GARMENT or RFID_SCAN event.
// Replaying the same idempotencyKey returns Duplicate=true without double-charging.
func (l *PointsLedger) ConsumeEvent(eventType EventType, idempotencyKey string, units int64) (ConsumptionResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if idempotencyKey == "" {
		return ConsumptionResult{}, errors.New("ERR_MISSING_IDEMPOTENCY_KEY")
	}
	if units <= 0 {
		return ConsumptionResult{}, errors.New("ERR_INVALID_UNITS: units must be positive")
	}
	if prev, ok := l.seenEventIDs[idempotencyKey]; ok {
		prev.Duplicate = true
		prev.Deducted = 0
		prev.LowAlertFired = false
		return prev, nil
	}

	var rate int64
	switch eventType {
	case EventPackagedGarment:
		rate = l.policy.PerGarmentPoints
	case EventRFIDScan:
		rate = l.policy.PerRFIDScanPoints
	default:
		return ConsumptionResult{}, fmt.Errorf("ERR_UNKNOWN_EVENT_TYPE: %s", eventType)
	}
	cost := rate * units

	l.bank.mu.Lock()
	newBal := l.bank.balance - cost
	if cost > 0 && newBal < -l.policy.GracePoints {
		bal := l.bank.balance
		l.bank.mu.Unlock()
		return ConsumptionResult{
			BalanceAfter: bal,
			State:        StateExhausted,
		}, fmt.Errorf("ERR_POINTS_EXHAUSTED: balance=%d grace=%d required=%d", bal, l.policy.GracePoints, cost)
	}
	l.bank.balance = newBal
	l.bank.mu.Unlock()

	state := classifyBalance(newBal, l.policy)
	alertFired := (state == StateLowBalance || state == StateGraceActive || state == StateExhausted) && state != l.lastAlert
	l.lastAlert = state

	res := ConsumptionResult{
		Deducted:      cost,
		BalanceAfter:  newBal,
		State:         state,
		LowAlertFired: alertFired,
	}
	l.seenEventIDs[idempotencyKey] = res
	return res, nil
}

// CheckCommercialAdmission gates new PO starts, OB publishes, and bulk exports.
// It returns an error only when the prepaid balance and grace buffer are exhausted.
func (l *PointsLedger) CheckCommercialAdmission() error {
	bal, state := l.Balance()
	if state == StateExhausted {
		return fmt.Errorf("ERR_RECHARGE_REQUIRED: prepaid points exhausted (balance=%d); recharge to admit new orders or exports", bal)
	}
	return nil
}

// RedeemVoucher verifies and applies an ed25519-signed offline top-up voucher,
// clearing any low-balance / exhausted alert state once balance recovers.
func (l *PointsLedger) RedeemVoucher(voucher string) (int64, AccountState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	bal, err := l.bank.RedeemVoucher(voucher)
	state := classifyBalance(bal, l.policy)
	if err == nil {
		l.lastAlert = state
	}
	return bal, state, err
}
