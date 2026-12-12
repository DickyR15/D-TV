package core

import "context"

// Explicit user-requested offline preview only; never run during import or scan.
// No host I/O. Goja has stack and interrupt limits, but no hard heap quota.
func previewCustomSource(ctx context.Context, script string) (map[string]any, error) {
	raw, err := callReviewedCatPaw(ctx, script, "home", nil, nil)
	if err != nil {
		return nil, err
	}
	return map[string]any{"json": raw}, nil
}
