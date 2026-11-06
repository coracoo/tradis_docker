//go:build community

package api

import (
	"context"
	"dockerpanel/backend/pkg/database"
)

func resolveEditionSystemMetricIdentity(ctx context.Context, environment string) (database.SystemMetricIdentity, bool, error) {
	return localMetricHistoryIdentity(ctx, environment)
}
