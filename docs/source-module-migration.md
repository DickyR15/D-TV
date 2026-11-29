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
