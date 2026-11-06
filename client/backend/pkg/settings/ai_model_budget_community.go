//go:build community

package settings

import "context"

// Community has no Agent profile store or dependency on private profile types.
func aiModelProfileOverrides(context.Context, string, string, string) (int, int, error) {
	return 0, 0, nil
}
