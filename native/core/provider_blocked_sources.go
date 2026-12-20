package core

import (
	"context"
	"fmt"
)

// fetchBlockedSourceCatalog dispatches catalog/search for the three
// sources whose sites block this build environment's egress
// (ddys.io 低端影視 Cloudflare, 4kcz.com 廠長資源 SafeLine WAF,
// jable.tv Cloudflare) while remaining reachable from Chen's home
// network. Adapters are implemented from cached/indexed/third-party
// evidence; playback is pending Chen's device verification. Blocked
// responses surface as formal friendly errors; no verification wall
// or WAF is bypassed.
func (d *Downloader) fetchBlockedSourceCatalog(ctx context.Context, source string, page int, category, query string) ([]Drama, bool, error) {
	switch canonicalProviderSource(source) {
	case sourceDDYS:
		return d.fetchDDYSCatalog(ctx, page, category, query)
	case sourceCZ:
		return d.fetchCZCatalog(ctx, page, category, query)
	case sourceJable:
		return d.fetchJableCatalog(ctx, page, category, query)
	case sourcePPNix, sourceSA, sourceDDMF, sourceHaopian, sourceJuchangTV:
		return d.fetchGeneralNewCatalog(ctx, source, page, category, query)
	default:
		return nil, false, fmt.Errorf("unsupported provider source: %s", source)
	}
}
