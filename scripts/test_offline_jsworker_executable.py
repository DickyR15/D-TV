"""Validate a compiled worker with synthetic offline data only."""
import json
import os
from pathlib import Path
import subprocess

worker = Path(os.environ["RUNNER_TEMP"]) / "DTV-JSWorker.exe"


def invoke(method, script, args=None, *, succeeds=True):
    payload = json.dumps({
        "script": script, "method": method, "args": args or [],
    }, ensure_ascii=False).encode("utf-8")
    result = subprocess.run(
        [str(worker)], input=payload, capture_output=True, timeout=8,
        check=False,
    )
    if not succeeds:
        if result.returncode == 0 or result.stdout:
            raise AssertionError(f"{method}: invalid request accepted")
        return
    if result.returncode != 0:
        raise AssertionError(f"{method}: worker failed ({result.returncode})")
    return json.loads(result.stdout.decode("utf-8"))


fixture = """
const spider = {
  meta:{id:"offline-fixture",version:"1.0.0"},
  init:async function(){this.ready=true;return true},
  home:async function(){
    const doc=html.parse('<article class="card"><h2>測試 &amp; 劇集</h2></article>');
    const id=JSON.parse('{"id":7711774188112972825}').id;
    return {class:[{type_id:id,type_name:doc.find("article.card h2").text()}],
      ready:this.ready,network:typeof fetch};
  },
  detail:async id=>({vod:{vod_id:id,vod_name:"測試"}})
};
"""
assert invoke("meta", fixture) == {"id": "offline-fixture", "version": "1.0.0"}
assert invoke("home", fixture) == {
    "class": [{"type_id": "7711774188112972825", "type_name": "測試 & 劇集"}],
    "ready": True, "network": "undefined",
}
assert invoke("detail", fixture, ["7711774188112972825"]) == {
    "vod": {"vod_id": "7711774188112972825", "vod_name": "測試"},
}
invoke("home", "module.exports.home=()=>new Promise(()=>{})", succeeds=False)
invoke("home", 'module.exports.home=()=>fetch("https://example.invalid")', succeeds=False)
invoke("home", "module.exports={init:()=>false,home:()=>({})}", succeeds=False)
print("Windows executable: offline meta, HTML, long IDs, Promise, detail and error guards passed")
