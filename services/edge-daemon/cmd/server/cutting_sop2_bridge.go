// Author: Sunil Jain, CyberinQ LLC — Bridge between cutting lay drafts and SOP-2 frozen targets.
package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/cyberinq/agiparel/services/edge-daemon/internal/cutting"
)

func resolveSOP2CutLimits(ctx context.Context, tx *sql.Tx, tenant, intake string, buyer map[string]int64, buyerTotal int64) (map[string]int64, int64, bool, error) {
	allowed, total, frozen, err := cutting.ResolveCutLimits(ctx, tx, tenant, intake, buyer, buyerTotal)
	if errors.Is(err, cutting.ErrStaleSource) {
		return nil, 0, false, errors.New("FROZEN_TARGET_STALE_SOURCE_ORDER_CHANGE_CONTROL_REQUIRED")
	}
	return allowed, total, frozen, err
}
