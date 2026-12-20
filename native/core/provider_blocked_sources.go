package core

import (
	"context"
	"fmt"
)

// fetchBlockedSourceCatalog dispatches catalog/search for jable.tv,
// whose site blocks this build environment's egress (Cloudflare)
// while remaining reachable from Chen's home network, plus the
// 2026-12-20 general batch. Blocked responses surface as formal
// friendly errors; no verification wall or WAF is bypassed.
func (d *Downloader) fetchBlockedSourceCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	switch canonicalProviderSource(source) {
	case sourceJable:
		return d.fetchJableCatalog(ctx, page, category, query)
	case sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
		return d.fetchGeneralNewCatalog(ctx, source, page, category, query)
	default:
		return nil, false, fmt.Errorf("unsupported provider source: %s", source)
	}
}
