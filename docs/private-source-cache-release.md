# Private source cache release (owner-only)

This is a signed archive, not a playback grant. It does not activate scripts.
Use an authorized copy of the source. Keep the Ed25519 signing private key
offline; the tool requires the existing D-TV trusted public key to match.
A repository read-only token is unrelated to the signing key.

From the D-TV checkout, run locally (example paths, revision must increase):

```sh
cd native
go run ./cmd/private-source-release -script /path/to/hongguo.js -key /private/path/owner-key.pem -revision 24 -version 1.1.0-dev.23 -out /path/to/release.json
```

The key is a PKCS8 Ed25519 PEM file. Upload only the resulting release.json
to hongguo/release.json in the private repository. Do not upload or print the
private key, do not publish the source archive publicly, and do not store
the signing key in the application. Original script bytes are retained.
A missing signing key or mismatched key is a hard failure, not a reason to
generate a substitute trusted key. The app retains verified archive revisions.

In D-TV, an unlocked administrator may check the private source cache and
opt in to storing a repository-scoped Contents: read token via the operating
system secure storage. Successful authenticated downloads are required before
saving a newly entered token. Clearing the stored token does not revoke it
at GitHub or erase cache files. Apple Keychain access depends on the signing
and provisioning of the actual installed app; test on each target platform.
