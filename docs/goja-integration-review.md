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

## Cross-platform review build

CI 46902849954 verified eight actual 160x120 decoded PNG frames using headless MPV and a locally generated clear MP4 through the native loopback. All shared Go regression tests also passed. This is not an actual Hongguo episode test.

The review branch now triggers the existing shared Go/Flutter validation and Windows, Android, iOS, macOS artifact-only builds. The original release conditions and private module staging conditions remain unchanged; no release or private module bundle is published by this branch. No app version bump, tag, main merge, or private workflow change.

The owner-controlled pinned 1.0.9 module manifest was inspected in its original private repository. It declares API 1 and additional capabilities beyond the currently wired metadata and independently authorized clear-media adapters. Full upstream host compatibility and authorized App resolution remain unverified. The review build intentionally does not embed the private module or change access-control behavior. No private source, endpoint, credentials or signing implementation is included here.

## Windows field report: module availability diagnostics

The 2026-12-02 field report shows a missing private module and empty native anonymous response, independently of an EGL warning. Review artifacts intentionally omit private files. Report safe bundled/local availability and verification status at the existing offline probe and playback selection, without logging paths, contents, credentials or changing the resolver, access grants, private staging or digest pins. Tests distinguish absent files, incomplete pairs and rejected bytes. The existing Windows software fallback is retained because the report shows it activated and no verified media plan was available. Actual authorized module playback and complete host compatibility still require separate verification.

## Local module administration

An unlocked administrator with Hongguo source permission can open Settings > Hongguo module management. The screen reports the resolved application-support path and pinned pair verification, allows local file-picker installation of the exact authorized manifest and JS without overwriting existing files, and runs the existing offline categories probe. The picker reads via the platform bridge; no arbitrary script, private source, network grant, CI secret or distribution change. Desktop folder opening is available on Windows/macOS, while mobile uses picker/path copy. Full Host compatibility and live playback are not asserted; installer rejection tests are synthetic and positive installation requires the actual authorized pair.

## Host contract inventory and HTTP correctness

Reviewed static host member references in the pinned private module without copying private implementation. Added a fixed offline inventory of declared API 1 exports and available/unavailable Host members to the existing verified category probe and administrator UI. Presence is not a functional test; the offline VM never gains network, credential, cryptographic signing or media grants. Corrected the JSON-only HTTP HEAD response contract and reject late responses after cancellation; synthetic regression tests cover both and inventory isolation. Existing reserve, approved mirrors and clear playlist features remain restricted to independent native grants. No actual App resolution or private module distribution change. Full authorized end-to-end playback is still unverified.

## Bounded progress and approved media handoff hardening

Added invocation-local reportProgress(items) with array, item-count and call-count limits. Only aggregate counts are exposed in the existing offline report. Unvalidated JS rows never reach libraryProgressFunc, persistence or the catalog UI. Actual live catalog progress remains native-owned. Hardened finishMedia to reject malformed types before native verification and discard late verifier results after cancellation. Tests use local fixtures, with no new platform grants. Standard platform-independent cryptography can be tested separately, but no platform signing, protected media decryption or new credentials are enabled for this module; authorized live resolution remains unverified. Existing MPV Embed and synthetic clear-media handoff remain unchanged.

## Standalone standard crypto compatibility fixtures

Fix the reported gofmt-only failure in manifest_common_host.go. Add a test-only Goja host with standard hash, random-byte, and block-aligned AES-CBC primitives and known synthetic vectors, plus size and type rejection and production-provider isolation. CBC uses raw blocks, not an assumed upstream padding protocol; MD5 is included only for compatibility tests. No private script, platform request signature, protected-media decryption, or service access is enabled. The test fixture is not the production Hongguo Host; actual API authorization and real episode playback still require an independently supported authorized integration.

## JS-only playback routing

All shared Hongguo online playback requests and the compatibility resolver entry now require a verified Manifest module. Remove automatic SDK, legacy playback and public fallback after a module failure; retain independent public clear-media verification only when requested by the JS adapter. Missing module, denied episode, invocation error or canceled request stops playback without a second resolver. Existing downloaded local files are unaffected. The old SDK dependency remains compiled for existing metadata and isolated compatibility tests; no claim of full dependency removal. The review build still does not bundle private modules, and the module's App media host remains unavailable without a supported authorized integration. Therefore this change prevents undesired SDK playback but does not restore actual Hongguo episode playback. Tests cover missing-module no-network behavior at the common entry, failed JS without public fallback, protected episode and cancellation.

### JS-only regression alignment

CI 46969116756 failed two legacy device tests that expected SDK registration or fallback network requests despite the new JS-only dispatch. Replace those contradictory expectations with zero-request assertions for missing modules and failed JS invocation. No production playback change, no restored SDK or fallback. Full dependency removal and authorized live media resolution remain separate, incomplete tasks.

### Shared verified module context for episode preloading

The Flutter preload request now carries the same verified module snapshot as foreground resolution and handoff, and rejects an obsolete request if canceled while reading the module. Native playback attaches the verified module context for all three actions. A synthetic signed-module regression test checks preload, resolve, handoff, arbitrary-script rejection and unrelated source/action isolation. No SDK fallback, no network or media-protection capability expansion; authorized live Hongguo media resolution remains unimplemented.

### Public clear-media read host in the actual JS playback runtime

`resolveMedia` now receives a scoped `fetch` and `fetchText` broker for D-TV's own logical `https://dtv.invalid/api/v1/public-media/<series>/<video>` address. The logical endpoint is not a real network destination or an upstream API; the existing independently verified public-episode lookup owns every actual request. The broker returns only the normalized approved clear-media descriptor, not the provider response, credentials, or decryption material. `finishMedia` and the final native validator must match the same memoized result. Arbitrary endpoints, POST, custom headers, other episodes and protected media are rejected. The generated-media MPV regression now goes through the direct runtime and this read host instead of the pre-resolved offline adapter. This provides a live route for a module intentionally written for the D-TV public-clear-media contract; it does not implement the upstream private module's App API or establish that any live Hongguo episode can be played. The original private module and cloud deployment are unchanged.

### Verified public episode projection into the original direct-media contract

The private pinned module has a conventional direct-media branch that accepts a normal video URL. The previous production route passed an unresolved episode identifier to the module; the logical read host alone did not make the original module use it. The public-only path now verifies the exact selected episode using the existing official public-web scope checker, rejects invalid transport attributes, and supplies only that approved media to the verified module's `resolveMedia`. JS success remains mandatory; no native/SDK fallback, no expanded provider endpoint access, no media protection change. Tests cover the real dispatcher with synthetic official-page responses, module failure, untrusted scripts, and existing read-host contracts. This intentionally changes public-only resolution order and does not implement or claim success for the original App API, opaque mismatched episode IDs, or protected media. The private JS and release settings are unchanged.

### Public website numbered-link compatibility

User logs on 2026-12-04 show an opaque underscore-delimited episode identifier. The public detail page for series 7711774188112972825 explicitly links the first three episodes and uses the series-only route for episode one. For the verified module route, accept only a uniquely listed website identifier and exact visibly numbered official link within the explicitly declared public count, with matching selected App episode number and returned website series/episode identity. No decoding or guessing identifiers, no access outside the public scope, no protected media. The existing numeric route is unchanged. Tests use synthetic website identities and pages; the real raw player response remains unverified, so live playback is not established. No private module or deployment changes.
