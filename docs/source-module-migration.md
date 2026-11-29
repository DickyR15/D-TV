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
