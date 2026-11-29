// D-TV 內建紅果公開影片資料模組 v2（台灣繁體中文）。
// 只處理 Go 已驗證的公開影片候選資料，不提供網路或授權介面。
async function resolveMedia(seriesId, videoId, raw) {
  const data = JSON.parse(raw);
  if (data.seriesId !== seriesId || data.videoId !== videoId ||
      !Array.isArray(data.streams) || !data.streams.length) {
    throw new Error("公開影片資料無效");
  }
  // 同畫質保留原線路順序，未知畫質不任意提升。
  const streams = data.streams.map((stream, index) => ({stream, index}))
    .sort((a, b) => b.stream.quality - a.stream.quality || a.index - b.index)
    .map(item => item.stream);
  return JSON.stringify({
    version: 1, seriesId, videoId, durationSeconds: data.durationSeconds,
    protected: false, streams
  });
}
