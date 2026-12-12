import Flutter
import UIKit
import DuanjuCore
import CFNetwork
import AVKit
import AVFoundation
import WebKit

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate, AVPictureInPictureControllerDelegate {
  private var deviceChannel: FlutterMethodChannel?
  private var jsWorkerChannel: FlutterMethodChannel?
  private var jsWorker: DtvOfflineWebWorker?
  private var pipPlayer: AVPlayer?
  private var pipPlayerLayer: AVPlayerLayer?
  private var pipController: AVPictureInPictureController?
  private var pipHostView: UIView?
  private var pipPossibleObservation: NSKeyValueObservation?
  private var pipItemStatusObservation: NSKeyValueObservation?
  private var pipPrepareTimeout: DispatchWorkItem?
  private var pendingPipPrepareResult: FlutterResult?
  private var originalScreenBrightness: CGFloat?
  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    ZgjEnsureCoreLinked()
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    if let registrar = engineBridge.pluginRegistry.registrar(forPlugin: "DeviceSettings") {
      let workerChannel = FlutterMethodChannel(name: "duanju/js-worker", binaryMessenger: registrar.messenger())
      self.jsWorkerChannel = workerChannel
      workerChannel.setMethodCallHandler { [weak self] call, result in
        guard let self else { result(FlutterMethodNotImplemented); return }
        guard call.method == "evaluate" else { result(FlutterMethodNotImplemented); return }
        guard self.jsWorker == nil, let input = call.arguments as? String else {
          result(FlutterError(code: "JS_BUSY", message: "JS 工作程序忙碌或輸入無效", details: nil)); return
        }
        let worker = DtvOfflineWebWorker()
        self.jsWorker = worker
        worker.evaluate(input, fetch: { raw, reply in
          workerChannel.invokeMethod("httpFetch", arguments: raw) { value in
            reply(value as? String)
          }
        }) { [weak self] value in
          self?.jsWorker = nil
          result(value)
        }
      }
      let channel = FlutterMethodChannel(name: "duanju/device", binaryMessenger: registrar.messenger())
      self.deviceChannel = channel
      channel.setMethodCallHandler { [weak self] call, result in
        guard let self else { result(FlutterMethodNotImplemented); return }
        switch call.method {
        case "getBrightness":
          result(Double(self.activeMainScreen()?.brightness ?? 0.5))
        case "setBrightness":
          guard let args = call.arguments as? [String: Any],
                let raw = args["brightness"] as? NSNumber,
                let screen = self.activeMainScreen() else {
            result(FlutterError(code: "BRIGHTNESS_UNAVAILABLE", message: "無法取得 iPhone 螢幕亮度", details: nil))
            return
          }
          if self.originalScreenBrightness == nil {
            self.originalScreenBrightness = screen.brightness
          }
          screen.brightness = min(max(CGFloat(raw.doubleValue), 0.01), 1.0)
          result(true)
        case "resetBrightness":
          if let screen = self.activeMainScreen(), let original = self.originalScreenBrightness {
            screen.brightness = original
            self.originalScreenBrightness = nil
          }
          result(true)
        case "pictureInPictureStatus":
          result([
            "supported": AVPictureInPictureController.isPictureInPictureSupported(),
            "active": self.pipController?.isPictureInPictureActive ?? false
          ])
        case "preparePictureInPicture":
          self.preparePictureInPicture(arguments: call.arguments, result: result)
        case "enterPictureInPicture":
          guard let controller = self.pipController else {
            result(FlutterError(code: "PIP_NOT_PREPARED", message: "尚未準備 iOS 子母畫面", details: nil))
            return
          }
          guard controller.isPictureInPicturePossible else {
            result(FlutterError(code: "PIP_NOT_POSSIBLE", message: "目前影片尚未具備子母畫面條件", details: nil))
            return
          }
          controller.startPictureInPicture()
          result(["supported": true, "requested": true, "active": controller.isPictureInPictureActive])
        case "finishPictureInPicture":
          let positionMs = self.pipCurrentPositionMilliseconds()
          self.cleanupPictureInPicture()
          result(["positionMs": positionMs])
        case "cancelPictureInPicture":
          self.cleanupPictureInPicture()
          result(nil)
        case "systemAccentColor":
          func argb(_ style: UIUserInterfaceStyle) -> Int64? {
            let traits = UITraitCollection(userInterfaceStyle: style)
            let color = UIColor.systemBlue.resolvedColor(with: traits)
            var red: CGFloat = 0
            var green: CGFloat = 0
            var blue: CGFloat = 0
            var alpha: CGFloat = 0
            guard color.getRed(&red, green: &green, blue: &blue, alpha: &alpha) else {
              return nil
            }
            let a = UInt32((alpha * 255).rounded())
            let r = UInt32((red * 255).rounded())
            let g = UInt32((green * 255).rounded())
            let b = UInt32((blue * 255).rounded())
            return Int64((a << 24) | (r << 16) | (g << 8) | b)
          }
          guard let light = argb(.light), let dark = argb(.dark) else {
            result(nil)
            return
          }
          result(["light": light, "dark": dark])
        case "systemProxy":
          let settings = CFNetworkCopySystemProxySettings()?.takeRetainedValue() as? [String: Any] ?? [:]
          func address(_ prefix: String) -> String {
            guard (settings["\(prefix)Enable"] as? NSNumber)?.boolValue == true,
                  let host = settings["\(prefix)Proxy"] as? String,
                  let port = settings["\(prefix)Port"] as? NSNumber,
                  !host.isEmpty, port.intValue > 0 else { return "" }
            let name = host.contains(":") ? "[\(host)]" : host
            return "http://\(name):\(port.intValue)"
          }
          let http = address("HTTP")
          let https = address("HTTPS")
          result(["http": http, "https": https.isEmpty ? http : https,
                  "bypass": settings["ExceptionsList"] as? [String] ?? [],
                  "pac": (settings["ProxyAutoConfigEnable"] as? NSNumber)?.boolValue == true])
        case "openExternalUrl":
          guard
            let arguments = call.arguments as? [String: Any],
            let rawURL = arguments["url"] as? String,
            let url = URL(string: rawURL),
            let scheme = url.scheme?.lowercased(),
            (scheme == "https" || scheme == "http"),
            url.host != nil
          else {
            result(FlutterError(
              code: "invalid_url",
              message: "更新網址無效",
              details: nil
            ))
            return
          }
          DispatchQueue.main.async {
            UIApplication.shared.open(url, options: [:]) { opened in
              if opened {
                result(nil)
              } else {
                result(FlutterError(
                  code: "open_url_failed",
                  message: "無法開啟外部瀏覽器",
                  details: rawURL
                ))
              }
            }
          }
        default:
          result(FlutterMethodNotImplemented)
        }
      }
    }
  }
  private func activeMainScreen() -> UIScreen? {
    let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
    return scenes.first(where: { $0.activationState == .foregroundActive })?.screen
      ?? scenes.first?.screen
  }

  private func pipCurrentPositionMilliseconds() -> Int64 {
    guard let player = pipPlayer else { return 0 }
    let seconds = player.currentTime().seconds
    guard seconds.isFinite, seconds >= 0 else { return 0 }
    return Int64((seconds * 1000).rounded())
  }

  private func completePipPreparation(error: FlutterError? = nil) {
    guard let callback = pendingPipPrepareResult else { return }
    pendingPipPrepareResult = nil
    pipPrepareTimeout?.cancel()
    pipPrepareTimeout = nil
    if let error {
      callback(error)
    } else {
      callback(["possible": true])
    }
  }

  private func preparePictureInPicture(arguments: Any?, result: @escaping FlutterResult) {
    guard AVPictureInPictureController.isPictureInPictureSupported() else {
      result(FlutterError(code: "PIP_UNSUPPORTED", message: "此 iOS 裝置不支援系統子母畫面", details: nil))
      return
    }
    guard let args = arguments as? [String: Any],
          let rawURL = args["url"] as? String,
          let url = URL(string: rawURL),
          let scheme = url.scheme?.lowercased(),
          ["http", "https", "file"].contains(scheme) else {
      result(FlutterError(code: "PIP_INVALID_URL", message: "目前片源網址無法交給 iOS 原生播放器", details: nil))
      return
    }

    cleanupPictureInPicture()
    do {
      try AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
      try AVAudioSession.sharedInstance().setActive(true)
    } catch {
      result(FlutterError(code: "PIP_AUDIO_SESSION", message: error.localizedDescription, details: nil))
      return
    }

    let headers = args["headers"] as? [String: String] ?? [:]
    let assetOptions: [String: Any] = headers.isEmpty
      ? [:]
      : ["AVURLAssetHTTPHeaderFieldsKey": headers]
    let asset = AVURLAsset(url: url, options: assetOptions)
    let item = AVPlayerItem(asset: asset)
    let player = AVPlayer(playerItem: item)
    player.automaticallyWaitsToMinimizeStalling = true

    guard let windowScene = UIApplication.shared.connectedScenes
      .compactMap({ $0 as? UIWindowScene })
      .first(where: { $0.activationState == .foregroundActive }),
      let window = windowScene.windows.first(where: { $0.isKeyWindow }) ?? windowScene.windows.first else {
      result(FlutterError(code: "PIP_NO_WINDOW", message: "找不到目前的 iOS 視窗", details: nil))
      return
    }

    // Keep the proven minimal inline host. AVPlayerLayer obtains the actual
    // presentation dimensions from the media track; the host view's bounds
    // do not determine the PiP aspect ratio.
    let hostView = UIView(frame: CGRect(x: 1, y: 1, width: 2, height: 2))
    hostView.backgroundColor = .clear
    hostView.alpha = 0.01
    hostView.isUserInteractionEnabled = false
    window.addSubview(hostView)

    let layer = AVPlayerLayer(player: player)
    layer.frame = hostView.bounds
    layer.videoGravity = .resizeAspect
    hostView.layer.addSublayer(layer)

    guard let controller = AVPictureInPictureController(playerLayer: layer) else {
      hostView.removeFromSuperview()
      result(FlutterError(code: "PIP_CONTROLLER", message: "無法建立 iOS 子母畫面控制器", details: nil))
      return
    }
    controller.delegate = self
    if #available(iOS 14.2, *) {
      controller.canStartPictureInPictureAutomaticallyFromInline = args["autoStart"] as? Bool ?? false
    }

    pipPlayer = player
    pipPlayerLayer = layer
    pipController = controller
    pipHostView = hostView
    pendingPipPrepareResult = result

    pipPossibleObservation = controller.observe(\.isPictureInPicturePossible, options: [.initial, .new]) { [weak self] observed, _ in
      guard let self, observed.isPictureInPicturePossible else { return }
      DispatchQueue.main.async { self.completePipPreparation() }
    }
    pipItemStatusObservation = item.observe(\.status, options: [.initial, .new]) { [weak self] observed, _ in
      guard let self, observed.status == .failed else { return }
      DispatchQueue.main.async {
        self.completePipPreparation(error: FlutterError(
          code: "PIP_STREAM_UNSUPPORTED",
          message: observed.error?.localizedDescription ?? "iOS 原生播放器無法讀取此片源",
          details: nil
        ))
      }
    }

    let positionMs = max(0, args["positionMs"] as? Int64 ?? 0)
    let startTime = CMTime(value: positionMs, timescale: 1000)
    if positionMs > 0 {
      player.seek(to: startTime) { [weak player] _ in player?.play() }
    } else {
      player.play()
    }

    let timeout = DispatchWorkItem { [weak self] in
      guard let self, self.pendingPipPrepareResult != nil else { return }
      self.completePipPreparation(error: FlutterError(
        code: "PIP_PREPARE_TIMEOUT",
        message: "iOS 原生影片未能在期限內準備好子母畫面；此片源可能不相容",
        details: nil
      ))
    }
    pipPrepareTimeout = timeout
    DispatchQueue.main.asyncAfter(deadline: .now() + 10, execute: timeout)
  }

  private func cleanupPictureInPicture() {
    pendingPipPrepareResult = nil
    pipPrepareTimeout?.cancel()
    pipPrepareTimeout = nil
    pipPossibleObservation?.invalidate()
    pipPossibleObservation = nil
    pipItemStatusObservation?.invalidate()
    pipItemStatusObservation = nil
    if pipController?.isPictureInPictureActive == true {
      pipController?.stopPictureInPicture()
    }
    pipController?.delegate = nil
    pipController = nil
    pipPlayer?.pause()
    pipPlayer = nil
    pipPlayerLayer?.removeFromSuperlayer()
    pipPlayerLayer = nil
    pipHostView?.removeFromSuperview()
    pipHostView = nil
  }

  func pictureInPictureControllerDidStartPictureInPicture(_ pictureInPictureController: AVPictureInPictureController) {
    deviceChannel?.invokeMethod("pictureInPictureChanged", arguments: ["active": true])
  }

  func pictureInPictureControllerDidStopPictureInPicture(_ pictureInPictureController: AVPictureInPictureController) {
    let positionMs = pipCurrentPositionMilliseconds()
    pipPlayer?.pause()
    deviceChannel?.invokeMethod("pictureInPictureRestored", arguments: ["positionMs": positionMs])
  }

  func pictureInPictureController(
    _ pictureInPictureController: AVPictureInPictureController,
    restoreUserInterfaceForPictureInPictureStopWithCompletionHandler completionHandler: @escaping (Bool) -> Void
  ) {
    completionHandler(true)
  }

  func pictureInPictureController(
    _ pictureInPictureController: AVPictureInPictureController,
    failedToStartPictureInPictureWithError error: Error
  ) {
    deviceChannel?.invokeMethod("pictureInPictureError", arguments: error.localizedDescription)
  }

}


// A nonpersistent WebKit content process, not a separate iOS executable.
// Only explicit offline tests. No native host callbacks or account state.
private final class DtvOfflineWebWorker: NSObject, WKNavigationDelegate {
  // Detached template content stays inert: never attach parsed elements to
  // the worker document. Match the Goja subset and its resource limits.
  private static let offlineHTMLPrelude = #"""
  (function(){
    const parse=JSON.parse;
    JSON.parse=function(input,reviver){
      if(typeof input!=="string"||!/\d{15,}/.test(input))return parse(input,reviver);
      if(input.length>262144)throw Error("JSON input limit");
      // Validate before rewriting, so malformed numbers remain invalid JSON.
      parse(input);
      const rewritten=input.replace(/"(?:\\[\s\S]|[^"\\])*"|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/g,function(token){
        return /^-?[1-9]\d{14,}$/.test(token)?'"'+token+'"':token;
      });
      return parse(rewritten,reviver);
    };
  })();
  (function(){
    const bytes=new TextEncoder();
    let calls=0,total=0;
    function parse(raw){
      raw=String(raw||"");
      const size=bytes.encode(raw).length;
      total+=size;
      if(++calls>8||size>131072||total>262144)throw Error("HTML input limit");
      const template=document.createElement("template");
      template.innerHTML=raw;
      let count=0;
      function project(n,depth){
        if(++count>4096||depth>64)throw Error("HTML structure limit");
        if(n.nodeType===3)return {text:n.nodeValue||""};
        if(n.nodeType!==1&&n.nodeType!==11)return null;
        const tag=n.nodeType===11?"root":n.localName.toLowerCase();
        if(["script","style","template"].includes(tag))return null;
        const attrs=Object.create(null);
        if(n.attributes){
          if(n.attributes.length>64)throw Error("HTML attribute limit");
          for(const a of n.attributes)attrs[a.name.toLowerCase()]=a.value;
        }
        const children=[];
        for(const child of n.childNodes){const item=project(child,depth+1);if(item)children.push(item);}
        return {tag,attrs,children};
      }
      const root=project(template.content,0);
      if(bytes.encode(JSON.stringify(root)).length>524288)throw Error("HTML result limit");
      return wrap([root]);
    }
    const children=n=>n.children||[];
    const attrs=n=>n.attrs||{};
    const clean=s=>s.replace(/\s+/g," ").trim();
    function text(n){return n.tag?children(n).map(text).join(""):(n.text||"")}
    function matches(n,s){
      if(!n.tag||n.tag==="root")return false;
      const m=/^([a-zA-Z][\w-]*|\*)?(?:([.#])([\w-]+))?$/.exec(s);
      if(!m||!s)return false;
      if(m[1]&&m[1]!=="*"&&n.tag!==m[1].toLowerCase())return false;
      if(m[2]==="#")return attrs(n).id===m[3];
      if(m[2]===".")return (attrs(n).class||"").split(/\s+/).includes(m[3]);
      return true;
    }
    function find(roots,selector){
      if(typeof selector!=="string"||selector.length>256||!selector.trim())return [];
      const parts=selector.trim().split(/\s+/);
      if(parts.length>8)throw Error("selector too long");
      let list=roots;
      for(const part of parts){
        const found=new Set();
        function walk(n){for(const c of children(n)){if(matches(c,part))found.add(c);walk(c)}}
        for(const n of list)walk(n);
        list=Array.from(found);
      }
      return list;
    }
    function wrap(nodes){
      const result={
        length:nodes.length,
        text:()=>clean(nodes.map(text).join(" ")),
        attr:name=>nodes.length&&typeof name==="string"?(Object.prototype.hasOwnProperty.call(attrs(nodes[0]),name.toLowerCase())?attrs(nodes[0])[name.toLowerCase()]:""):"",
        find:selector=>wrap(find(nodes,selector)),
        eq:i=>wrap(Number.isInteger(i)&&i>=0&&i<nodes.length?[nodes[i]]:[]),
        first:()=>wrap(nodes.slice(0,1))
      };
      if(nodes.length===1){result.tag=nodes[0].tag;result.attrs=Object.assign(Object.create(null),attrs(nodes[0]));}
      for(let i=0;i<nodes.length;i++){
        const n=nodes[i];
        Object.defineProperty(result,i,{enumerable:true,get:()=>wrap([n])});
      }
      return result;
    }
    globalThis.html=Object.freeze({parse});
  })();
  """#

  private var fetchBridge: ((String, @escaping (String?) -> Void) -> Void)?
  private var networkEnabled = false
  private var webView: WKWebView?
  private var completion: ((Any?) -> Void)?
  private var request: [String: Any]?
  private var timer: DispatchWorkItem?

  func evaluate(_ input: String, fetch: @escaping (String, @escaping (String?) -> Void) -> Void, completion: @escaping (Any?) -> Void) {
    self.completion = completion
    guard input.utf8.count <= 1024 * 1024,
          let bytes = input.data(using: .utf8),
          let data = try? JSONSerialization.jsonObject(with: bytes) as? [String: Any],
          Set(data.keys).isSubset(of: Set(["script", "method", "args", "allowedHost", "publicPages"])),
          let script = data["script"] as? String, !script.isEmpty, script.utf8.count <= 512 * 1024,
          let method = data["method"] as? String, ["meta","feed","home","homeVod","category","detail","search","play","player","suggestions","rankingBoards","rankings","recommendations","seriesSeasons"].contains(method),
          let args = data["args"] as? [Any], args.count <= 4,
          let encodedArgs = try? JSONSerialization.data(withJSONObject: args), encodedArgs.count <= 64 * 1024 else {
      finish(nil); return
    }
    guard data["publicPages"] == nil || data["publicPages"] is [String: String],
          data["allowedHost"] == nil || data["allowedHost"] is String else { finish(nil); return }
    let publicPages = data["publicPages"] as? [String: String] ?? [:]
    guard publicPages.count <= 1, publicPages.isEmpty || method == "play",
          publicPages.allSatisfy({ entry in
            entry.key.range(of: #"^https://hongguoduanju\.com/player/[0-9]{10,}/[0-9]{10,}$"#, options: .regularExpression) != nil &&
            !entry.value.isEmpty && entry.value.utf8.count <= 32 * 1024
          }) else { finish(nil); return }
    let host = data["allowedHost"] as? String ?? ""
    guard host.isEmpty || (publicPages.isEmpty && host.utf8.count <= 253) else { finish(nil); return }
    guard !["meta","feed"].contains(method) || (host.isEmpty && publicPages.isEmpty) else { finish(nil); return }
    networkEnabled = !host.isEmpty
    fetchBridge = networkEnabled ? fetch : nil
    let offlineHTML = !networkEnabled && publicPages.isEmpty && method != "play" && method != "player"
    self.request = ["script": script, "method": method, "args": args, "publicPages": publicPages, "networkEnabled": networkEnabled,
                    "htmlPrelude": offlineHTML ? Self.offlineHTMLPrelude : ""]
    let timeout = DispatchWorkItem { [weak self] in self?.finish(nil) }
    self.timer = timeout
    // Offline WebKit setup has a separate bound; execution gets its own
    // two-second deadline once the isolated document is ready.
    DispatchQueue.main.asyncAfter(deadline: .now() + (networkEnabled ? 35 : 10), execute: timeout)
    // Block external resource loads in addition to the document CSP.
    let rules = #"[{"trigger":{"url-filter":"^https?://"},"action":{"type":"block"}}]"#
    WKContentRuleListStore.default().compileContentRuleList(forIdentifier: "dtv-offline-js-v1", encodedContentRuleList: rules) { [weak self] list, _ in
      DispatchQueue.main.async {
        guard let self, self.completion != nil, let list else { self?.finish(nil); return }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.userContentController.add(list)
        if self.networkEnabled, #available(iOS 14.0, *) {
          config.userContentController.addScriptMessageHandler(DtvHTTPMessageHandler(worker: self), contentWorld: .page, name: "dtvHTTP")
        }
        let view = WKWebView(frame: .zero, configuration: config)
        self.webView = view
        view.navigationDelegate = self
        view.loadHTMLString("<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; script-src 'unsafe-eval'; connect-src 'none'; frame-src 'none'; object-src 'none'; base-uri 'none'\">", baseURL: nil)
      }
    }
  }

  func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction,
               decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
    let url = navigationAction.request.url?.absoluteString
    decisionHandler(url == "about:blank" || url == nil ? .allow : .cancel)
  }

  func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
    guard self.webView === webView, let request, self.completion != nil else { return }
    self.request = nil
    if !networkEnabled {
      timer?.cancel()
      let executionTimeout = DispatchWorkItem { [weak self] in self?.finish(nil) }
      timer = executionTimeout
      DispatchQueue.main.asyncAfter(deadline: .now() + 2, execute: executionTimeout)
    }
    if #available(iOS 14.0, *) {
      let code = """
      const execute = new Function("method","args","publicPages","networkEnabled", "return (async function(){"
        + "var module={exports:{}};var exports=module.exports;"
        + "var XMLHttpRequest=undefined,WebSocket=undefined,RTCPeerConnection=undefined;"
        + "function dtvResponse(r,url){ const values=Object.create(null); for(const [name,value] of Object.entries(r.headers||{})){ if(typeof value==='string')values[String(name).toLowerCase()]=value; } const headers=Object.assign(Object.create(null),values); Object.defineProperties(headers,{ get:{value:n=>values[String(n).toLowerCase()]??null,enumerable:false}, has:{value:n=>Object.prototype.hasOwnProperty.call(values,String(n).toLowerCase()),enumerable:false}, entries:{value:()=>Object.entries(values)[Symbol.iterator](),enumerable:false}, keys:{value:()=>Object.keys(values)[Symbol.iterator](),enumerable:false}, values:{value:()=>Object.values(values)[Symbol.iterator](),enumerable:false}, forEach:{value:(fn,self)=>Object.entries(values).forEach(([k,v])=>fn.call(self,v,k,headers)),enumerable:false}, [Symbol.iterator]:{value:()=>Object.entries(values)[Symbol.iterator](),enumerable:false} }); return {status:r.status,ok:r.status>=200&&r.status<300,url:String(url),redirected:false,headers, text:async()=>r.body,json:async()=>JSON.parse(r.body)}; } function dtvProjectionOptions(opts){ if(!opts||typeof opts!=='object'||Array.isArray(opts))throw Error('unsupported fetch options'); if(Object.keys(opts).some(k=>!['method','headers','timeoutMs','redirect'].includes(k))||String(opts.method||'GET').toUpperCase()!=='GET')throw Error('public GET only'); if(opts.redirect!==undefined&&!['manual','error'].includes(opts.redirect))throw Error('redirect not approved'); if(opts.timeoutMs!==undefined&&(!Number.isFinite(opts.timeoutMs)||opts.timeoutMs<=0))throw Error('invalid timeout'); if(opts.headers!==undefined&&opts.headers!==null){ if(typeof opts.headers!=='object')throw Error('invalid headers'); const pairs=Array.isArray(opts.headers)?opts.headers:Object.entries(opts.headers); if(pairs.length>32||pairs.some(p=>!Array.isArray(p)||p.length!==2||typeof p[0]!=='string'||!['user-agent','referer','accept'].includes(p[0].toLowerCase())||typeof p[1]!=='string'||p[1].length>2048||/[\\\\r\\\\n\\\\x00]/.test(p[1])))throw Error('header not approved'); } }"
        + "var fetch=networkEnabled?async function(url,opts){opts=opts||{};if(typeof opts!=='object'||Array.isArray(opts)||Object.keys(opts).some(k=>!['method','headers','body','redirect','timeoutMs'].includes(k)))throw Error('unsupported fetch options');const raw=JSON.stringify({url:String(url),...opts});const r=JSON.parse(await window.webkit.messageHandlers.dtvHTTP.postMessage(raw));return dtvResponse(r,url);}:Object.keys(publicPages).length?async function(url,opts){opts=opts||{};dtvProjectionOptions(opts);if(!Object.prototype.hasOwnProperty.call(publicPages,String(url)))throw Error('public page not approved');return dtvResponse({status:200,headers:{'content-type':'text/html'},body:publicPages[String(url)]},url);}:undefined;globalThis.fetch=fetch;"
        + htmlPrelude + "\\n;" + script + "\\n;const candidates=[module.exports,module.exports&&module.exports.default,typeof spider==='undefined'?null:spider,globalThis];"
        + "if(method==='meta'){const value=typeof spider!=='undefined'&&spider&&spider.meta!=null?spider.meta:(typeof meta!=='undefined'?meta:(candidates.find(item=>item&&item.meta!=null)||{}).meta);if(!value||typeof value!=='object'||Array.isArray(value))throw Error('invalid metadata');return JSON.stringify(value);}"
        + "const names=({home:['home','homeContent'],homeVod:['homeVod','homeVideoContent'],category:['category','categoryContent'],detail:['detail','detailContent'],search:['search','searchContent'],play:['play','player','playerContent'],player:['player','play','playerContent']})[method]||[method];"
        + "let api=null,selected='';for(const name of names){api=candidates.find(x=>x&&typeof x[name]==='function');if(api){selected=name;break;}}"
        + "if(!api)throw Error('unsupported');"
        + "if(typeof api.init==='function'&&await api.init({})===false)throw Error('init');"
        + "if(selected==='detailContent'&&typeof args[0]==='string')args[0]=[args[0]];if(selected==='homeContent'&&args.length===0)args.push(true);"
        + "const value=await api[selected](...args);const raw=typeof value==='string'?value:JSON.stringify(value);"
        + "if(['meta','feed','home','homeVod','category','detail','search','play','player'].includes(method)){const envelope=JSON.parse(raw);if(!envelope||typeof envelope!=='object'||Array.isArray(envelope))throw Error('invalid result');}return raw;"
        + "})()");
      return await execute(method,args,publicPages,networkEnabled);
      """
      Task { @MainActor [weak self, weak webView] in
        guard let self, let webView, self.completion != nil else { return }
        do {
          let value = try await webView.callAsyncJavaScript(code, arguments: request, in: nil, contentWorld: .page)
          self.finish(value as? String)
        } catch {
          self.finish(nil)
        }
      }
    } else { finish(nil) }
  }

  fileprivate func requestHTTP(_ raw: String, reply: @escaping (Any?, String?) -> Void) {
    guard completion != nil, networkEnabled, raw.utf8.count <= 16 * 1024, let bridge = fetchBridge else {
      reply(nil, "HTTP bridge unavailable"); return
    }
    bridge(raw) { [weak self] value in
      guard let self, self.completion != nil, let value, value.utf8.count <= 512 * 1024 else {
        reply(nil, "HTTP request failed"); return
      }
      reply(value, nil)
    }
  }

  func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
    if self.webView === webView { finish(nil) }
  }

  func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
    if self.webView === webView { finish(nil) }
  }

  func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
    if self.webView === webView { finish(nil) }
  }
  private func finish(_ raw: String?) {
    guard let completion else { return }
    self.completion = nil
    timer?.cancel(); timer = nil
    request = nil
    if #available(iOS 14.0, *) {
      webView?.configuration.userContentController.removeScriptMessageHandler(forName: "dtvHTTP", contentWorld: .page)
    }
    fetchBridge = nil
    networkEnabled = false
    webView?.stopLoading(); webView?.navigationDelegate = nil; webView = nil
    if let raw, raw.utf8.count <= 256 * 1024,
       let data = raw.data(using: .utf8),
       (try? JSONSerialization.jsonObject(with: data, options: [.fragmentsAllowed])) != nil {
      completion(raw)
    } else { completion(FlutterError(code: "JS_WORKER_FAILED", message: "WebKit JS 執行失敗或逾時", details: nil)) }
  }
}

@available(iOS 14.0, *)
private final class DtvHTTPMessageHandler: NSObject, WKScriptMessageHandlerWithReply {
  weak var worker: DtvOfflineWebWorker?
  init(worker: DtvOfflineWebWorker) { self.worker = worker }
  func userContentController(_ userContentController: WKUserContentController,
                             didReceive message: WKScriptMessage,
                             replyHandler: @escaping (Any?, String?) -> Void) {
    guard message.frameInfo.isMainFrame, let worker, let raw = message.body as? String else {
      replyHandler(nil, "HTTP bridge unavailable"); return
    }
    worker.requestHTTP(raw, reply: replyHandler)
  }
}
