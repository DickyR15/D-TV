// Original public synthetic fixture only. The wire ID matches the current
// cache protocol for interoperability testing; no actual provider code or
// media is included. The signature uses a separate test-only public key.
// Never configure this endpoint or key as the production update trust anchor.
const index = {"release":"{\"schema\":1,\"kind\":\"private-source-cache\",\"id\":\"hongguo\",\"revision\":24,\"version\":\"fixture.https.1\",\"sha256\":\"fdcefac987c9737ab54d9465dd10c3a003b0c2a7d88e92cde1ea761aeba92ad6\"}","signature":"xMq4YbUpXOMA32wlj1i2mZXNkbeC+RV3YhC7VoOlUc2dsTMkjfQQZXN/FLm5dF9kh/YgL3QLr7Z62ibGSiqyBw=="};
const archive = {"release":"{\"schema\":1,\"kind\":\"private-source-cache\",\"id\":\"hongguo\",\"revision\":24,\"version\":\"fixture.https.1\",\"sha256\":\"fdcefac987c9737ab54d9465dd10c3a003b0c2a7d88e92cde1ea761aeba92ad6\"}","signature":"xMq4YbUpXOMA32wlj1i2mZXNkbeC+RV3YhC7VoOlUc2dsTMkjfQQZXN/FLm5dF9kh/YgL3QLr7Z62ibGSiqyBw==","script":"module.exports={home:()=>({class:[{type_id:\"fixture\",type_name:\"D-TV fixture\"}]}),homeVod:()=>({list:[{vod_id:\"demo\",vod_name:\"Demo\"}]})};"};
const info = {purpose: "synthetic D-TV update fixture", testOnly: true, publicKeyHex: "82e390734087ea72b0e5cb6a638c9a77d84fede4ed2a2b3216631153d31aa440"};
export default {
  async fetch(request) {
    const url = new URL(request.url);
    const headers = {"Content-Type":"application/json; charset=utf-8",
      "Cache-Control":"no-store", "X-Content-Type-Options":"nosniff"};
    if (request.method !== "GET" && request.method !== "HEAD") {
      return new Response(null, {status:405, headers:{...headers,Allow:"GET, HEAD"}});
    }
    let body;
    if (url.search) return new Response(null, {status:404,headers});
    switch (url.pathname) {
      case "/fixture-v1": body=info; break;
      case "/fixture-v1/release-index.json": body=index; break;
      case "/fixture-v1/release-24.json": body=archive;
        headers["Cache-Control"]="public, max-age=31536000, immutable"; break;
      default: return new Response(null,{status:404,headers});
    }
    return new Response(request.method==="HEAD"?null:JSON.stringify(body),{headers});
  }
};
