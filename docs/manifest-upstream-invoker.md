# Upstream CommonJS invocation migration

Source: https://github.com/Xanerix/guoapp/blob/6cf9e52934dfb268c85ab70bfafd95d4d8245f3b/native/core/module_script.go (GPL-3.0).

Port the upstream moduleInvoker contract (export binding, method receiver, JSON arguments, undefined-to-null, synchronous results) to the existing D-TV runtime. Preserve D-TV's thenable rejection and per-call host capabilities. Use the same invoker for JS-first playback, offline playback verification, generic metadata and offline categories. Regression tests cover this binding, arguments, missing exports, async rejection and cancellation.

Not a full upstream provider registry or host migration. No new network grants, session credentials, signing or decryption capabilities. Does not restore full Hongguo App playback.
