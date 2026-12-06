package cutting

import "testing"

func TestSentinelErrors(t *testing.T) {
	if ErrStaleSource.Error() != "FROZEN_TARGET_STALE_SOURCE_ORDER_CHANGE_CONTROL_REQUIRED" {
		t.Fatalf("unexpected stale source error: %v", ErrStaleSource)
	}
}
