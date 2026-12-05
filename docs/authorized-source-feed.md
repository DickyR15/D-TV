# Authorized source archive startup distribution

The client supports an opt-in HTTPS static distribution origin supplied
as the build variable DTV_AUTHORIZED_SOURCE_FEED_BASE. Leave it blank until
the publisher has an approved redistribution channel and rights to the
specific package. The repository remains private. No GitHub credential is
sent to the origin. This does not publish or transfer the private source.

The origin contract is a small release-index.json with the signed release
string and signature fields, followed by an immutable release-N.json for
revision N. Both are validated using the dedicated owner key. Only publish
packages independently authorized for distribution; signing a package
does not grant redistribution rights or media access. The installer does
not execute the downloaded source.

The native startup checks the index before the home screen, with a bounded
timeout; update failure does not prevent other sources from opening.
Unchanged revisions skip the archive request. Signed matching archives
can repair damaged regular cache files; lower revisions are refused.
Local cache remains inspectable without contacting the origin.

Developer-only private repository controls are disabled by default.
For a local owner test build only set DTV_DEVELOPER_PRIVATE_SOURCE_ACCESS=true
before both native and Flutter builds. No tokens are bundled. A normal build
does not read the saved GitHub token or expose the credential UI.
