// D-TV bundled public-media adapter, contract v1.
// Input comes exclusively from the native public-scope and media validator.
// No network requests, credentials, signing, decryption or URL rewriting.
async function resolveMedia(seriesId, videoId, raw) {
  const data = JSON.parse(raw);
  if (data.seriesId !== seriesId || data.videoId !== videoId ||
      !Array.isArray(data.streams) || !data.streams.length) {
    throw new Error("Invalid approved input");
  }
  const streams = data.streams.slice().sort((a, b) => b.quality - a.quality);
  return JSON.stringify({
    version: 1, seriesId, videoId, durationSeconds: data.durationSeconds,
    protected: false, streams
  });
}
