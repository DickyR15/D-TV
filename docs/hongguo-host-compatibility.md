# hongguo_no_login.js 宿主對應

範圍：D-TV 的 CatPaw 呼叫約定、標準 Fetch 子集、資料格式；不以實際播放成功作為本次驗收。
- 原始 JS 的 play(flag,id,flags) 讀取 seriesId、quality；D-TV 現在傳遞兩者（未指定畫質時不強制）。
- 原始 JS 使用 fetch(...,{method,headers,body,redirect,timeoutMs}) 及 response.headers.get；統一 Goja 與 iOS WebKit 的回應標頭大小寫、get/has、keys/values/entries/forEach/iterator、url/redirected。
- iOS globalThis.fetch 與區域 fetch 使用同一受控宿主（離線時 undefined），外部網路仍由 CSP、規則及 broker 隔離。
- 已驗證公開網頁 projection 接受 manual/error 轉址選項及一般 HeadersInit record/pairs；不跟隨轉址，不增加公開主機、請求方法、簽章或憑證允許範圍。
- 新增純合成回歸測試。未修改指定原始 JS、其他片源或 MPV Embed；未接入未驗證的紅果專屬 App API。
