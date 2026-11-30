#!/usr/bin/env python3
"""Run the packaged one-request JS helper with an offline media fixture."""
import json
import subprocess
import sys
from pathlib import Path

root = Path(__file__).resolve().parents[1]
script = (root / "native/core/source_modules/hongguo_public_v2.js").read_text(encoding="utf-8")
series_id, video_id = "7710822671759461438", "7710822671759461439"
data = {"seriesId": series_id, "videoId": video_id, "durationSeconds": 90,
        "streams": [{"url": "https://example.test/sample.mp4", "quality": 1080}]}
request = json.dumps({"script": script, "seriesId": series_id, "videoId": video_id,
                      "data": json.dumps(data)}).encode()
result = subprocess.run([sys.argv[1]], input=request, capture_output=True, timeout=10, check=True)
expected = dict(data, version=1, protected=False)
if json.loads(result.stdout) != expected:
    raise SystemExit("DTV JS worker offline fixture mismatch")
print("DTV JS worker offline fixture passed")

# Also exercise the actual CatPaw entry point packaged with the desktop
# application (rather than only the older resolveMedia interface).
fixture = """
module.exports = {
  init: async () => true,
  home: async (filter) => {
    if (filter !== false || typeof fetch !== 'undefined') throw Error('offline expected');
    return {class:[{type_id:'real-drama',type_name:'真人劇'},
      {type_id:'comic-drama',type_name:'漫劇'},{type_id:'ai-drama',type_name:'AI劇'}],filters:{}};
  }
};
"""
request = json.dumps({"script": fixture, "method": "home", "args": [False]}).encode()
result = subprocess.run([sys.argv[1]], input=request, capture_output=True, timeout=10, check=True)
home = json.loads(result.stdout)
if [row["type_id"] for row in home["class"]] != ["real-drama", "comic-drama", "ai-drama"]:
    raise SystemExit("DTV CatPaw offline home fixture mismatch")
print("DTV CatPaw offline home fixture passed")
