// Author: Sunil Jain, CyberinQ LLC
package main

import (
	"testing"
)

func TestAlignToCartonMultiple(t *testing.T) {
	cases := []struct {
		name        string
		raw         int64
		pcsPerCtn   int64
		wantAligned int64
		wantDropped int64
	}{
		{"exact multiple", 240, 24, 240, 0},
		{"partial remainder dropped", 250, 24, 240, 10},
		{"below one carton never over-allocates", 10, 24, 0, 10},
		{"zero delta", 0, 24, 0, 0},
		{"negative delta untouched", -12, 24, -12, 0},
		{"single piece carton", 17, 1, 17, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotAligned, gotDropped := alignToCartonMultiple(tc.raw, tc.pcsPerCtn)
			if gotAligned != tc.wantAligned || gotDropped != tc.wantDropped {
				t.Fatalf("alignToCartonMultiple(%d, %d) = (%d, %d), want (%d, %d)",
					tc.raw, tc.pcsPerCtn, gotAligned, gotDropped, tc.wantAligned, tc.wantDropped)
			}
			if tc.raw > 0 && gotDropped < 0 {
				t.Fatalf("dropped remainder must never be negative: %d", gotDropped)
			}
		})
	}
}
