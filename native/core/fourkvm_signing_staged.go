package core

// fourkvmStagedSigningMaterial holds the base64-encoded 4K影視 site signing
// material staged at build time by scripts/stage_fourkvm_signing.py from a
// CI secret. The committed value is empty: without staging, fourkvm
// playback signing fails closed (catalog/search/detail still work) and a
// local pure_core/sources/.signing/fourkvm.json override can supply it.
// Never commit a real value here.
var fourkvmStagedSigningMaterial = ""
