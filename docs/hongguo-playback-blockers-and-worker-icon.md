# 紅果播放介接狀態與 Windows 圖示建置修正

2026-12-01 第三階段共用 Go／Flutter 驗證通過，Windows 建置在 worker 的 ICO 群組與原始 ICO 目錄比較失敗。改為比對每個尺寸和實際影像 payload；忽略資源編譯器可能正規化的 planes、bit depth 等提示欄位，仍拒絕不同尺寸、內容及缺少圖示。新增測試，實機 PE 資源驗證仍必須通過才能封裝。

現有紅果非官方 SDK 回應 HTTP 200 空正文；App API 尚未取得有效授權回應。官方抖音短劇媒資管理的 OpenAPI 文件涉及經授權內容管理，並非紅果整站片庫播放 API。沒有確認可供 D-TV 使用的正式播放工作階段契約，不新增模擬裝置、簽章或其他替代授權方式。保持現有 access status、冷卻、公開分集檢查和原始 JS 的明文媒體轉接。未宣稱完整 resolveMedia 或紅果 App API 播放已修復。
