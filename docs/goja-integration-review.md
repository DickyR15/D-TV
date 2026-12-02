# Goja integration review

Base: 40cdc886897e0620aa61549869b106ab6f9b550d. Review branch only.

The uploaded complete archive contains an unintegrated provider registry, loader, and host bridge. V3 fixes type aliases and VM interruption in that experimental implementation; it does not complete or validate media access or the new host. This commit ports only the reviewed signed-file reader and six negative/positive test cases from the uploaded code, plus a synthetic signed module test using the existing real goja runtime. It does not activate an additional provider, load untrusted scripts, change existing cloud signing format, or change playback. The CI workflow builds and tests native packages without publishing releases or using private module secrets.

Remaining: upstream registry lifecycle and host compatibility, signed loader activation, authorized playback integration, full runtime playback verification. No claim of Hongguo playback restoration.

## Verified registry lifecycle

The production cloud module state now uses a per-engine verified registry, retaining the full signed manifest. The existing verified cache and remote loader register into this one registry, and the existing context selection reads the same snapshot. Added real goja fixture coverage for update, rollback, tamper rejection and old/new context isolation. No new network or playback capability, no alternate signature format activated. Full upstream Provider interface and module host are still pending.

## Shared Provider export boundary

The existing category probe, ranking, metadata host and two approved-media adapters now invoke the same API 1 export contract. It checks argument arity, result size, null and JSON validity while preserving the existing operation-specific host grants and final native identity/authorization checks. Real goja fixtures cover each method, invalid arguments, oversized results and absence of a network host in an offline VM. This is an invocation layer, not a full upstream provider or App media host.

## Shared common host utilities

Install catalogContext, isKnown, maxPages, retries and bounded cancellation-aware sleep in the existing runtime, with native context/config passed through existing module selection and playback refresh. Remove the duplicate HTTP-host utility definitions. No new fetch grants, credential exposure, or change to native retry policy. Real Goja tests cover catalog flags, source-scoped membership, settings bounds, offline capability isolation and cancellation. This is not the complete upstream host; no platform signing, media access or playback behavior is added.

## Host response and cache lifecycle

Use an engine-owned bounded metadata cache with exact selected-script matching and existing digest/input scopes. Pass the cache through existing native module and playback refresh context. Normalize the existing public read response with an empty headers map rather than inventing upstream headers, and retain cancellation or missing-transport failures without replaying the request. Tests use signed synthetic modules and real goja, no external platform requests. Existing native media verification and MPV paths are unchanged.

## Approved-media handoff

Both existing public-clear-media adapters now install the same finishMedia contract with native URL and referer validation. The CI test uses a signed synthetic module and locally generated clear media, verifies native loopback Range delivery, session release and module snapshot isolation, and runs actual headless MPV on a generated MP4. This verifies only the existing authorized-media handoff; it does not implement the upstream App resolution or demonstrate actual Hongguo episode playback.
