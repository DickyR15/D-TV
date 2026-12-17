# D-TV source module migration / 片源模組化

Candidate implementation, contract v1.

- Go owns episode identity, access decisions, network transport and player handoff.
- Reviewed bundled JS may return a JSON string or a fulfilled Promise of a JSON string. A pending or rejected Promise fails without host I/O.
- JS has no arbitrary fetch, filesystem, process, device signing, credential or decryption interface.
- Input script limit is 512 KiB; output 256 KiB; execution limit 2 s. These are not heap limits. Only reviewed code may run.
- Existing Hongguo module backend is the pilot contract. The supplied upstream source uses additional host interfaces and is not bundled or executed.
- Other source providers stay native. Existing highest-available-quality and MPV settings remain unchanged.
- Signed release verifier accepts only the exact SHA-256 of a bundled source module, with source binding and minimum version. It is a building block, not an automatic updater. No production signing key or downloaded executable module is installed.
- GitHub-hosted signed data-only provider compatibility settings remain the supported update mechanism across platforms, including iOS.
- Future: integrate an explicitly supported provider endpoint with a narrowly scoped Go transport; wire signed bundled-module selection and transactional last-known-good rollback; expand source providers after validation. Remote executable updates are disabled on iOS and not enabled on other platforms in this candidate.
- CI and real-device playback are separate acceptance gates. A successful build does not imply upstream playback works.

## Candidate update 2
- The native data callback can pass a single bounded JSON input to a reviewed module. The native caller owns context, authorization, transport and request identity. It is not a general fetch bridge. No production endpoint is registered.
- The bundled Hongguo manager supports signed version selection, an isolated offline fixture probe, atomic activation and retention of the previous working version on activation failure. It does not retry a denied playback request. It is not wired to live playback or a remote manifest yet.
- All other source providers remain unchanged. No automatic remote executable code update is enabled.

## Candidate update 3
- Bundled source_modules/hongguo_public_v1.js is invoked in the existing public-web fallback only after native episode-scope and unprotected-media checks pass. It orders the already approved candidates, while Go verifies exact URL/quality/duration correspondence and preserves headers and original transport metadata.
- If this local transform fails, the already approved native media is retained without another network request. A canceled request does not fall back. An upstream denial or absent public media never enters the module.
- The full supplied THL source, guest playback endpoint and signed remote module activation are still not integrated. This is a live public-media adapter, not a fix for anonymous empty responses. All other providers and player code remain unchanged.

## Candidate update 4
- Existing GitHub signed compatibility manifests may optionally select sourceModule: "native" or "bundled-v1" for hongguo and hanxiaoquan. Missing values retain the built-in default. Unknown modules, external URLs and unsupported providers are rejected. No new executable code is fetched.
- Hanxiaoquan detail description and remark selection uses a second bundled JS file. Go still owns HTML parsing, playlists, source identity, ad-text removal, truncation and playback. Invalid module results fall back to native metadata.
- The existing signed manifest is intentionally unchanged; to deploy a switch, increment manifestVersion, edit only the appropriate provider entry and use the existing authorized signing process. A fresh valid signed manifest is still required by the startup gate. The selector is separate from the experimental module manager; remote installation and automatic executable-code rollback are not enabled.
- Full anonymous Hongguo playback remains blocked on an independently confirmed supported playback interface. No access checks are relaxed. Other providers remain native.

## Candidate update 5
- Added reviewed metadata-only adapters for ikanbot and chaoliu; signed sourceModule selection supports both. Source text is deduplicated without changing order; invalid module output retains native metadata.
- Ikanbot recognizes additional explicit quality labels and does not misread long numeric IDs as resolution. Existing audio language grouping, HLS selection and playback transport are unchanged. No new playback URL cache is introduced: the existing five-minute detail cache is retained rather than extending unknown signed URL lifetimes to ten minutes.
- Chaoliu uses the same existing source and playback routes; only metadata assembly is changed. No age-gate, session or decryption changes.
- Hongguo public-scope diagnostics distinguish incompatible website video identifiers from duplicates without logging IDs or guessing correspondence. This does not resolve anonymous playback. No supplied third-party signing/decryption code is integrated.
- Existing signed manifest unchanged; remote selection of built-in modules remains possible via a new signed manifest version.

## Candidate update 6 — Hongguo only
- Added a user-initiated official series-page browser handoff on the Hongguo playback error panel. The exact numeric series identity is validated, no episode mapping is guessed, and no credentials or tokens are transferred. The website may require login. This is an optional external playback path, not restoration of in-app anonymous playback.
- Added support for a root loaderData JSON script in __NEXT_DATA__, based on the supplied module's public HTML parsing pattern. All existing public scope, identity and media checks remain in effect; malformed primary router data and duplicate script blocks are rejected.
- Full THL anonymous integration is not implemented: an independently confirmed supported playback interface is still missing. No signing, device-registration or media-decryption code from the supplied script is added. Other providers and player rendering settings are unchanged.

## Candidate update 7 — local JavaScript import
- Admin-only Source Management screen can import and retain UTF-8 .js files up to 512 KiB in a separate local review directory, named by SHA-256, with a 16-file limit, metadata hints and deletion. Imports are never executed, automatically downloaded, or substituted for bundled providers. CatPawOpen/CommonJS recognition is a static hint, not a compatibility certification.
- The supplied THL hongguo module fits the size limit but is not an executable D-TV provider. No third-party source is committed, and no signing/decryption/network bridge is added. In-app anonymous playback remains unresolved.

## Candidate update 8 — Traditional Chinese and remote built-in selection
- Hongguo category display labels and bundled public adapter v2 use Taiwan Traditional Chinese. API keys, route identifiers and existing native playback checks are unchanged. The v2 adapter is an original D-TV data-only adapter, not the complete THL hongguo(2).js.
- Signed GitHub compatibility manifests may select native, bundled-v1 or bundled-v2 for Hongguo. Missing selection defaults to v2. A local module failure preserves the approved native result. Existing signed manifest bytes are unchanged; publishing a new selection requires a higher manifestVersion and the existing signing workflow. New executable module versions still require an app build. No arbitrary remote code loading is enabled.

## Candidate update 9 — CatPaw-style pilot
- Reviewed Goja adapter accepts CommonJS exports/spider methods and object, JSON-string or settled Promise results, with init, home, category, detail, search and play invocation tests using inert fixtures. This is a subset of the CatPawOpen calling convention, not the complete THL runtime.
- The bundled Hongguo catalogue adapter runs on native-validated official public catalogue entries and deduplicates exact IDs; Go preserves all native metadata and falls back if invalid. Existing signed native/bundled selection controls the adapter. No new network, HTML, account, signing, decryption or executable remote update capability is introduced.
- The complete supplied hongguo(3).js is not executed. The playback fixture only demonstrates a method result; it does not reach a real provider or establish successful playback. Existing SDK and MPV remain unchanged.

## Candidate update 10 — public page and play contract
- Existing native official public category fetch and HTML router parsing supply only native validated catalogue projections to the reviewed CatPaw module. IDs remain strings. No general-purpose JS fetch/HTML DOM bridge or new HTTP endpoint is installed.
- Existing public playback fallback now invokes CatPaw-style play only after explicit public scope, episode identity and unprotected media validation. Exact native URL and episode identity are required; the original native media and all variants remain the actual player input. An adapter failure cannot change access or request additional media.
- Clarified that the existing native THL-named request is not execution of the supplied JS. Full THL integration, independently authorized playback transport and real-device playback remain unverified. No anonymous access restoration is claimed.

## Candidate update 11 — generic offline CatPaw contract
- Decoupled shared runtime limits from Hongguo-specific constants; zero-argument calls now use an empty array. Added an independent built-in fixture covering home, category, detail, search and play, callable from the admin module import screen without provider traffic or media playback.
- Imported files remain inert. Static dependency hints are not a compatibility or safety verdict. The offline probe does not execute imports, open network/DOM bridges, add flutter_js or change the MPV player. No Hongguo-specific services are added. Full external module activation and playback are not implemented.

## Candidate update 12 — administrator direct-media lists
- Added a strictly declarative CommonJS-shaped JSON list (see direct-source-manifest.js). Imported lists can be opened from the admin import screen and explicitly selected direct HTTPS MP4/M3U8 entries are routed to the existing player through a separate repository. No arbitrary external JS execution, fetch bridge, headers, signing, credential or decryption support is added. Source IDs are not registered as native providers; this pilot does not integrate with main source tabs, history, downloads or favorites. Network access occurs only when the admin selects a video; media server behavior and redirects are governed by the existing player. Real playback still needs platform testing.

## Candidate update 13 — direct-list activation and home menu
- Administrator-only direct manifests have persistent profile-local enable/disable state; one active digest per manifest ID, with explicit confirmation when switching versions. Old files remain available for rollback. The homepage source selector exposes enabled manifests as separate menu entries, opening their direct-list screen without inserting them into native catalog, search, ranking or diagnostics. Incompatible executable JS remains inert and visibly labelled unsupported; no arbitrary script execution or Hongguo-specific host interface added. Deleting an active manifest disables it first. Access is rechecked before resolving playback. The management entry is now a labelled button.


## 1.0.10 candidate — 4K影視 and 可可影視

- Both providers are first-class general source entries. Existing source IDs, default ordering, permissions and all playback renderer settings are preserved. Administrative switches control the two new IDs independently; existing restricted user profiles retain their explicit grants.
- The supplied JS modules were examined only as markup/interface references (owner requested an independent D-TV implementation). No supplied JS, third-party signing material, browser verification, app-only playback, or executable host capability is bundled.
- The native public-page adapter supports catalog/search, posters, title details and episode identity; 可可影視 routes are grouped only for the same explicit episode index and label. Media is eligible only from the public video element or the site's explicit direct player data, on allow-listed HTTPS hosts. A fresh detail request binds the selected episode to its source before resolving. The 4K影視 signed playback API has not been integrated; content requiring that API or website verification will return an explicit unavailable message, not a fabricated URL. Resolution/quality is not guaranteed to be 4K.
- Automated tests use synthetic HTML and no third-party server or media. Real-site access, catalog template changes and actual playback on each device must be verified separately before release.
