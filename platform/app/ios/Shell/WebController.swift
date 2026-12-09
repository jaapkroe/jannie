import UIKit
import WebKit

// The WKWebView with the game's bundle (docs/app.md#ios). The bundle's files
// are served under the scheme jannie (jannie://<game>/), whose pages are a
// secure context; links elsewhere open in Safari. The page talks to the shell
// through the message handler kj: share, keep the screen on, what the shell
// is, and the App Store's subscription (Store); its replies come back as the
// promise of postMessage. The page may have the microphone and the camera
// for a call once the person allows them (requestMediaCapturePermissionFor).
final class WebController: UIViewController, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandlerWithReply {
    static let scheme = "jannie"
    // The page's process may end once more within this long of the last
    // start before the app gives up (a page that crashes at every load).
    static let crashWindow: TimeInterval = 10
    // The probe's launch argument (UITests): the page then shows on top
    // whether it may ask for the microphone and camera, as a call does: a
    // secure context with getUserMedia.
    static let probeMedia = "-probeMedia"
    static let probeMediaScript = """
        const p = document.createElement('p');
        p.textContent = `probe: secure ${isSecureContext}, getUserMedia ${typeof navigator.mediaDevices?.getUserMedia}`;
        p.style.cssText = 'position:fixed;top:0;left:0;right:0;z-index:2147483647;margin:0;background:#fff;color:#000;pointer-events:none';
        document.body.append(p);
        """
    private var web: WKWebView!
    private var lastGone: Date?

    override func loadView() {
        let config = WKWebViewConfiguration()
        config.setURLSchemeHandler(BundleFiles(), forURLScheme: Self.scheme)
        config.userContentController.addScriptMessageHandler(WeakHandler(self), contentWorld: .page, name: "kj")
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = []
        if ProcessInfo.processInfo.arguments.contains(Self.probeMedia) {
            config.userContentController.addUserScript(WKUserScript(source: Self.probeMediaScript,
                                                                    injectionTime: .atDocumentEnd, forMainFrameOnly: true))
        }
        web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = self
        web.uiDelegate = self
        web.isOpaque = false
        web.backgroundColor = Shell.background
        web.scrollView.backgroundColor = Shell.background
        web.scrollView.contentInsetAdjustmentBehavior = .never
        web.scrollView.bounces = false
        web.allowsBackForwardNavigationGestures = false
        #if DEBUG
        if #available(iOS 16.4, *) { web.isInspectable = true }
        #endif
        view = web
    }

    override func viewDidLoad() {
        super.viewDidLoad()
        NotificationCenter.default.addObserver(self, selector: #selector(savePath),
                                               name: UIApplication.didEnterBackgroundNotification, object: nil)
        if let url = URL(string: "\(Self.scheme)://\(Shell.game)\(savedPath())") {
            web.load(URLRequest(url: url))
        }
    }

    // The page's address as the app last left it, kept so that a page started
    // anew (iOS ended the app in the background) comes back to its room: at
    // /ABCD the page rejoins with its seat token, or says the game on the
    // engine is gone.
    private static let pathKey = "shell.path"

    // A room's address, the page at /ABCD.
    static func isRoom(_ path: String) -> Bool {
        path.range(of: "^/[A-Za-z]{4}/?$", options: .regularExpression) != nil
    }

    @objc private func savePath() {
        guard let url = web.url, url.scheme == Self.scheme else { return }
        UserDefaults.standard.set(Self.isRoom(url.path) ? url.path : "/", forKey: Self.pathKey)
    }

    private func savedPath() -> String {
        let path = UserDefaults.standard.string(forKey: Self.pathKey) ?? "/"
        return Self.isRoom(path) ? path : "/"
    }

    // The bundle's pages stay; any other address opens in Safari.
    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        guard let url = action.request.url else { return decisionHandler(.cancel) }
        if url.scheme == Self.scheme || url.scheme == "about" || url.scheme == "blob" {
            return decisionHandler(.allow)
        }
        UIApplication.shared.open(url)
        decisionHandler(.cancel)
    }

    // The page asks for the microphone or the camera (getUserMedia, after a
    // tap on Meebellen or the camera's switch): granted to the app's own
    // page, so WebKit asks no question of its own and iOS asks the person
    // once for the app, with the purpose in Info.plist (project.yml);
    // refused to any other origin or frame.
    func webView(_ webView: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin,
                 initiatedByFrame frame: WKFrameInfo, type: WKMediaCaptureType,
                 decisionHandler: @escaping (WKPermissionDecision) -> Void) {
        let own = frame.isMainFrame && origin.protocol == Self.scheme && origin.host == Shell.game && origin.port == 0
        decisionHandler(own ? .grant : .deny)
    }

    // The page's process ended (memory, or iOS reclaimed it in the
    // background): start again at its address, as after a reload, with the
    // screen free to sleep until the page asks again. A page whose process
    // ends again at once gets a message instead (an app does not quit
    // itself on iOS).
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        UIApplication.shared.isIdleTimerDisabled = false
        savePath()
        if let last = lastGone, Date().timeIntervalSince(last) < Self.crashWindow {
            let label = UILabel()
            label.text = "De app kan het spel nu niet laden. Sluit de app en open hem opnieuw."
            label.textColor = .white
            label.backgroundColor = Shell.background
            label.numberOfLines = 0
            label.textAlignment = .center
            label.font = .preferredFont(forTextStyle: .title3)
            view = label
            return
        }
        lastGone = Date()
        if let url = URL(string: "\(Self.scheme)://\(Shell.game)\(savedPath())") {
            webView.load(URLRequest(url: url))
        }
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        guard let m = message.body as? [String: Any], let op = m["op"] as? String else {
            return replyHandler(nil, nil)
        }
        switch op {
        case "hello":
            replyHandler(["platform": "ios", "store": "appstore", "version": Shell.version, "test": false], nil)
        case "plan", "buy", "restore":
            Task { @MainActor in
                let store = Store.shared
                let answer = op == "buy" ? await store.buy() : op == "restore" ? await store.restore() : await store.plan()
                replyHandler(answer, nil)
            }
        case "share":
            var items: [Any] = []
            if let text = m["text"] as? String, !text.isEmpty { items.append(text) }
            if let s = m["url"] as? String, let url = URL(string: s) { items.append(url) }
            let sheet = UIActivityViewController(activityItems: items, applicationActivities: nil)
            sheet.popoverPresentationController?.sourceView = view
            sheet.popoverPresentationController?.sourceRect = CGRect(x: view.bounds.midX, y: view.bounds.midY, width: 0, height: 0)
            present(sheet, animated: true)
            replyHandler(nil, nil)
        case "awake":
            UIApplication.shared.isIdleTimerDisabled = (m["on"] as? Bool) ?? false
            replyHandler(nil, nil)
        default:
            replyHandler(nil, nil)
        }
    }
}

// The message handler as WebKit holds it: weakly, so the controller and its
// page go when SwiftUI lets go of them.
final class WeakHandler: NSObject, WKScriptMessageHandlerWithReply {
    weak var target: WKScriptMessageHandlerWithReply?
    init(_ target: WKScriptMessageHandlerWithReply) { self.target = target }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        guard let target else { return replyHandler(nil, nil) }
        target.userContentController(controller, didReceive: message, replyHandler: replyHandler)
    }
}

// The bundle (the app's www folder) as the site: a room's address (/ABCD)
// is the page, so a reload in a room comes back to it.
final class BundleFiles: NSObject, WKURLSchemeHandler {
    private let root = Bundle.main.resourceURL!.appendingPathComponent("www").standardizedFileURL

    func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
        guard let url = task.request.url else { return }
        var path = url.path
        if path.isEmpty || path == "/" || WebController.isRoom(path) {
            path = "/index.html"
        }
        let file = root.appendingPathComponent(String(path.dropFirst())).standardizedFileURL
        guard file.path.hasPrefix(root.path + "/"), let data = try? Data(contentsOf: file) else {
            let missing = HTTPURLResponse(url: url, statusCode: 404, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "text/plain"])!
            task.didReceive(missing)
            task.didReceive(Data())
            task.didFinish()
            return
        }
        let headers = ["Content-Type": Self.mime(file.pathExtension), "Content-Length": String(data.count), "Cache-Control": "no-cache"]
        task.didReceive(HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: headers)!)
        task.didReceive(data)
        task.didFinish()
    }

    func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {}

    static func mime(_ ext: String) -> String {
        switch ext.lowercased() {
        case "html": return "text/html; charset=utf-8"
        case "js": return "text/javascript; charset=utf-8"
        case "css": return "text/css; charset=utf-8"
        case "svg": return "image/svg+xml"
        case "png": return "image/png"
        case "json": return "application/json"
        case "webmanifest": return "application/manifest+json"
        case "wasm": return "application/wasm"
        default: return "application/octet-stream"
        }
    }
}
