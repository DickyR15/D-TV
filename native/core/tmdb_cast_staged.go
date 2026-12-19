package core

// tmdbStagedAPIKeyMaterial holds the base64-encoded TMDB API credential
// (v3 API key or API read access token) staged at build time by
// scripts/stage_private_hongguo.py from hongguo/tmdb-api-key.json in the
// private checkout. The committed value is empty: without staging the
// detail page simply omits the TMDB cast row and everything else works
// (fail closed). The credential is used only inside this native layer;
// it is never sent to JS modules, Dart, or logs.
// Never commit a real value here.
var tmdbStagedAPIKeyMaterial = ""
