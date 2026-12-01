# Manifest API 1 持久化狀態（受控子集）

根據使用者提供 userdata.7z 的資料結構及 guoapp DEVELOPMENT.md 公開介面，實作 loadState(name)/saveState(name,value) 字串契約，限定 catalog namespace，API-1 獨立目錄 module-state/hongguo/api-1/catalog.json，16KiB、嚴格 schema、原子快取寫入、跨 VM / 重啟 / 同 API 模組升級保留。只儲存 short_play/comic_series/ai_series 的 offset、initialized、exhausted。拒絕裝置/安裝識別、註冊旗標、sessionId、pageSignature、未知欄位、路徑跳脫。沒有匯入原作者 provider-states.json。這不是原作者私有裝置工作階段的完整替代，不宣稱原 JS 呼叫狀態方法即可恢復 App 取流；現有公開媒體／MPV 路徑不變。測試為合成資料，未實機播放。
