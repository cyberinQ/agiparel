package rfid

import "testing"

func TestSentinelErrorsAndHelpers(t *testing.T) {
	if nonEmpty("  ", "FALLBACK") != "FALLBACK" {
		t.Fatal("nonEmpty did not return fallback")
	}
	if nonEmpty("  VAL ", "FALLBACK") != "VAL" {
		t.Fatal("nonEmpty did not trim value")
	}
	if ErrTagNotFound == nil || ErrTagNotUnused == nil || ErrUnsupportedAction == nil {
		t.Fatal("sentinel errors must be non-nil")
	}
}
