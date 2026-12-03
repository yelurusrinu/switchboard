// WhatsApp Web in a window of Dispatch (docs/PLAN-whatsapp.md).
//
// This file only LOOKS. The window is a normal WhatsApp Web page that the person signs in to and uses themselves. A
// reader script (whatsapp/reader.js, run in its own isolated script world) returns the text the page already shows
// and Dispatch posts it to the local server. Nothing here clicks, types, scrolls, opens a chat, marks anything read
// or sends: WhatsApp sees exactly what it would see if the person were looking at the window. That is the whole point:
// a personal number is not put at risk by software that does nothing a person looking would not do.

import AppKit
import WebKit

/// How often the page is looked at, and what the page state should be named. Kept apart from the window so the choices
/// can be tested without one (mac/test-whatsapp.sh).
enum WhatsAppReading {
    /// Looks per second while the window is on screen and while it is not.
    static let visibleEvery: TimeInterval = 5
    static let hiddenEvery: TimeInterval = 20

    /// A look is only posted when it says something new: the same text again is not sent, except as a heartbeat now and
    /// then so the server knows the window is alive.
    static let heartbeat: TimeInterval = 60

    /// The states the server understands. Anything else is treated as "loading" and never invented.
    static func state(from raw: Any?) -> String {
        guard let s = raw as? String else { return "loading" }
        return ["loading", "qr", "ready", "unsupported"].contains(s) ? s : "loading"
    }

    /// Whether to post this look. `last` is the previous posted text and when.
    static func shouldPost(json: String, last: (json: String, at: Date)?, now: Date) -> Bool {
        guard let last else { return true }
        if last.json != json { return true }
        return now.timeIntervalSince(last.at) >= heartbeat
    }

    /// Whether WhatsApp is connected, from the server's list of sources (`GET /api/v1/inbox/sources`-style JSON: an array
    /// of {source, connected}). Read quietly at start so a connected WhatsApp keeps being read after a restart, with no
    /// page open. Anything unreadable means "not connected": it never starts a window on a guess.
    static func isConnected(sourcesJSON: Data) -> Bool {
        guard let obj = try? JSONSerialization.jsonObject(with: sourcesJSON) as? [String: Any],
              let list = obj["sources"] as? [[String: Any]] else { return false }
        return list.contains { ($0["source"] as? String) == "whatsapp" && ($0["connected"] as? Bool) == true }
    }

    /// The one address a look may be posted to: this Mac's own server.
    static func endpoint(base: URL) -> URL? {
        guard let host = base.host, host == "127.0.0.1" || host == "localhost" else { return nil }
        return base.appendingPathComponent("api/v1/whatsapp/snapshot")
    }

    /// Whether a stored-data record belongs to WhatsApp. Forgetting removes only these, so on a Mac that cannot give the
    /// window a store of its own (macOS 13) it never touches the Dispatch page's data.
    static func isWhatsAppRecord(_ displayName: String) -> Bool {
        let n = displayName.lowercased()
        return n == "whatsapp.com" || n.hasSuffix(".whatsapp.com") || n == "whatsapp.net" || n.hasSuffix(".whatsapp.net")
    }

    /// Only whatsapp.com pages may be shown or read; any other address the page tries to go to opens in the browser.
    static func isWhatsAppHost(_ url: URL?) -> Bool {
        guard let host = url?.host?.lowercased() else { return false }
        return host == "web.whatsapp.com" || host.hasSuffix(".whatsapp.com") || host.hasSuffix(".whatsapp.net")
    }
}

/// "Load older messages": the one thing here that acts on the page, and only when the person pressed the button for one chat.
/// The decisions are kept apart from the window so they can be tested (mac/test-whatsapp.sh).
enum WhatsAppHistory {
    /// Never more than this many scroll steps, nor this long, whatever the person asked for. A few dozen messages need at most a
    /// handful of steps: opening a chat already draws the latest ones.
    static let maxSteps = 40
    static let maxSeconds: TimeInterval = 180
    /// A slow, uneven pause between steps (seconds), the way a person scrolls, never a burst.
    static let pause: ClosedRange<Double> = 2.0...4.0
    /// How long WhatsApp is given to draw the next batch after a scroll to the top.
    static let settle: TimeInterval = 1.5
    /// Tries (one a second) to open the chat from the list before giving up, and to find its conversation once it is open.
    static let openTries = 10
    static let scrollTries = 8

    /// How a failed step is told to the person: not found in the list, pressed but it did not open, or no conversation drawn.
    static func failure(open: String?) -> String {
        switch open {
        case "nolist": return "nolist"
        case "notfound": return "notfound"
        case "opening": return "noopen"
        default: return "nochat"
        }
    }

    /// Why loading should stop now, or nil to go on. `kept` is how many messages of the open chat the server holds now, `target`
    /// how many the person asked for, `stalled` how many scrolls in a row brought nothing new while already at the top.
    static func stopReason(kept: Int?, target: Int, stalled: Int, steps: Int, elapsed: TimeInterval, needsPhone: Bool = false) -> String? {
        if let kept, kept >= target { return "reached" }
        // At the top, and WhatsApp offers to get older messages from the phone: nothing more can come by scrolling.
        if needsPhone { return "phone" }
        if stalled >= 3 { return "start" }
        if steps >= maxSteps || elapsed >= maxSeconds { return "limit" }
        return nil
    }

    /// After the chat has opened and been read once: nil to go on, or why to stop. Nothing stored (the count missing or zero) means
    /// Dispatch could not read this chat's messages: scrolling would only run to the top of the chat for nothing.
    static func firstLook(kept: Int?, target: Int) -> String? {
        guard let kept, kept > 0 else { return "noread" }
        return kept >= target ? "reached" : nil
    }

    /// The number of messages to load: what the person asked for, kept within 1 to 100.
    static func target(_ count: Int) -> Int { max(1, min(count, 100)) }

    /// How many messages of the open chat the server holds ("openCount"), from a snapshot reply.
    static func kept(fromReply data: Data?) -> Int? {
        guard let data, let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        return obj["openCount"] as? Int
    }
}

final class WhatsAppWindow: NSObject, WKNavigationDelegate, WKUIDelegate, NSWindowDelegate {
    static let shared = WhatsAppWindow()

    /// The server to post to, set once it is up.
    var base: URL?

    private var window: NSWindow?
    private var webView: WKWebView?
    private var timer: Timer?
    private var last: (json: String, at: Date)?
    private var reading = false
    /// Set by forget(): no look may start or post after the person disconnected, until the window is shown again.
    private var forgotten = false
    /// Loading older messages for one chat, when the person asked. nil at all other times.
    /// How many messages of the open chat the server held at the last look, told to the person when loading ends.
    private var lastKept: Int?
    private var needsPhone = false
    private var loading: (chat: String, target: Int, started: Date, steps: Int, stalled: Int, lastCount: Int, token: Int, misses: Int)?
    private var loadToken = 0
    /// Where progress is told to (the Dispatch page that asked).
    weak var historyPage: WKWebView?
    private let loaderWorld = WKContentWorld.world(name: "dispatch-whatsapp-loader")
    private var loaderSource: String = {
        let url = Bundle.main.url(forResource: "whatsapp-loader", withExtension: "js")
        return (url.flatMap { try? String(contentsOf: $0, encoding: .utf8) }) ?? ""
    }()
    /// Its own script world: the page's scripts cannot see the reader, and the reader cannot be reached from the page.
    private let world = WKContentWorld.world(name: "dispatch-whatsapp-reader")
    private var readerSource: String = {
        let url = Bundle.main.url(forResource: "whatsapp-reader", withExtension: "js")
        return (url.flatMap { try? String(contentsOf: $0, encoding: .utf8) }) ?? ""
    }()

    /// Called once the server is up. If WhatsApp was connected before, reading resumes in the background: the page keeps its
    /// sign-in, so no window is shown. Nothing is opened for a person who never connected it.
    func resumeIfConnected() {
        guard let base else { return }
        var comps = URLComponents(url: base.appendingPathComponent("api/v1/inbox/state"), resolvingAgainstBaseURL: false)
        comps?.queryItems = nil
        guard let url = comps?.url else { return }
        var req = URLRequest(url: url)
        req.timeoutInterval = 10
        URLSession.shared.dataTask(with: req) { [weak self] data, resp, _ in
            guard (resp as? HTTPURLResponse)?.statusCode == 200, let data, WhatsAppReading.isConnected(sourcesJSON: data) else { return }
            DispatchQueue.main.async { self?.startQuietly() }
        }.resume()
    }

    /// Shown when the person asks for it (Connect, or Open WhatsApp in the Inbox). Never opened on its own.
    func show() {
        forgotten = false
        if window == nil { build() }
        window?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        schedule()
    }

    /// Starts reading in the background when WhatsApp was connected before (the page keeps its sign-in, so no window is
    /// needed): the window is built but not shown.
    func startQuietly() {
        guard !forgotten else { return }
        if window == nil { build() }
        schedule()
    }

    func stop() {
        cancelOlder(reason: "stopped")
        timer?.invalidate()
        timer = nil
        window?.orderOut(nil)
    }

    /// Signs out of what this window remembers: the page's data is wiped (disconnecting WhatsApp).
    func forget(completion: @escaping () -> Void) {
        forgotten = true
        stop()
        let store = Self.dataStore()
        store.fetchDataRecords(ofTypes: WKWebsiteDataStore.allWebsiteDataTypes()) { all in
            // Only WhatsApp's own records, so the Dispatch page's login is never signed out by this.
            let records = all.filter { WhatsAppReading.isWhatsAppRecord($0.displayName) }
            store.removeData(ofTypes: WKWebsiteDataStore.allWebsiteDataTypes(), for: records) {
                self.webView = nil
                self.window = nil
                completion()
            }
        }
    }

    // MARK: building

    private static let storeID = UUID(uuidString: "6A1F5E0C-7D0B-4E55-9C4B-3D0E57A1C0DE")!

    /// Its own store where the system has them (macOS 14), so WhatsApp's sign-in is kept between launches and is not mixed
    /// with the Dispatch page's. On macOS 13 it is the app's persistent store: WhatsApp's data still sits under its own
    /// web address, apart from the Dispatch page's, and Forget removes only WhatsApp's records.
    private static func dataStore() -> WKWebsiteDataStore {
        if #available(macOS 14.0, *) { return WKWebsiteDataStore(forIdentifier: storeID) }
        return WKWebsiteDataStore.default()
    }

    private func build() {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = Self.dataStore()
        // WhatsApp Web refuses an unrecognised browser ("works with Safari 15+"). This says what this is: WebKit, as Safari is.
        config.applicationNameForUserAgent = "Version/17.0 Safari/605.1.15"
        // Throttling hidden pages to a crawl is what makes a window that is not on screen stop noticing messages.
        config.preferences.setValue(false, forKey: "pageVisibilityBasedProcessSuppressionEnabled")
        if !readerSource.isEmpty {
            config.userContentController.addUserScript(
                WKUserScript(source: readerSource, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: world))
        }
        // Only defines two functions. Nothing calls them until the person presses "Load older messages" for a chat.
        if !loaderSource.isEmpty {
            config.userContentController.addUserScript(
                WKUserScript(source: loaderSource, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: loaderWorld))
        }
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: 1100, height: 760), configuration: config)
        view.navigationDelegate = self
        view.uiDelegate = self
        if #available(macOS 13.3, *) { view.isInspectable = true }
        let w = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1100, height: 760),
            styleMask: [.titled, .closable, .miniaturizable, .resizable],
            backing: .buffered, defer: false)
        w.title = "WhatsApp (read by Dispatch)"
        w.contentView = view
        w.isReleasedWhenClosed = false
        w.delegate = self
        w.setFrameAutosaveName("DispatchWhatsAppWindow")
        w.center()
        window = w
        webView = view
        view.load(URLRequest(url: URL(string: "https://web.whatsapp.com/")!))
        startDevLoop()
    }

    // The red button hides the window and keeps reading, instead of ending the sign-in.
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        sender.orderOut(nil)
        return false
    }

    // MARK: reading

    private func schedule() {
        timer?.invalidate()
        let visible = window?.isVisible ?? false
        let every = visible ? WhatsAppReading.visibleEvery : WhatsAppReading.hiddenEvery
        timer = Timer.scheduledTimer(withTimeInterval: every, repeats: true) { [weak self] _ in self?.look() }
        timer?.tolerance = every / 4
    }

    func windowDidChangeOcclusionState(_ notification: Notification) { schedule() }
    func windowDidMiniaturize(_ notification: Notification) { schedule() }
    func windowDidDeminiaturize(_ notification: Notification) { schedule() }

    private func look() {
        guard !forgotten, !reading, let webView, let base, let endpoint = WhatsAppReading.endpoint(base: base) else { return }
        guard WhatsAppReading.isWhatsAppHost(webView.url) else { return }
        reading = true
        // The reader returns a value; it does nothing else.
        webView.callAsyncJavaScript(
            "return typeof window.__dispatchWhatsAppRead === 'function' ? JSON.stringify(window.__dispatchWhatsAppRead()) : null",
            arguments: [:], in: nil, in: world
        ) { [weak self] result in
            guard let self else { return }
            self.reading = false
            guard !self.forgotten, case .success(let value) = result, let json = value as? String, !json.isEmpty else { return }
            self.post(json: json, to: endpoint)
        }
    }

    // MARK: dev loop (off unless the person creates ~/.jcode-manager/dev/ENABLED)
    //
    // So the reader and loader can be fixed against the live page without a release for every try. While the marker file exists,
    // reader.js and loader.js in that folder replace the built-in ones the moment they change (symlink them to the repo), and a
    // wa-probe.js there is run once on the page whenever it changes, its result written to wa-probe.out.json. Only a program
    // running as this user can write those files, which can already do anything this app can. Nothing here exists without the marker.
    private static var devDir: URL { FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".jcode-manager/dev") }
    static var devEnabled: Bool { FileManager.default.fileExists(atPath: devDir.appendingPathComponent("ENABLED").path) }
    private var devTimer: Timer?
    private var devStamps: [String: Date] = [:]

    private func startDevLoop() {
        devTimer?.invalidate()
        devTimer = nil
        guard Self.devEnabled else { return }
        devTimer = Timer.scheduledTimer(withTimeInterval: 1.5, repeats: true) { [weak self] _ in self?.devTick() }
    }

    /// The file's contents when it changed since last looked at (nil when unchanged, missing or unreadable).
    private func devChanged(_ name: String) -> String? {
        // Resolved first: a symlink's own modification date never changes when the file it points to is edited.
        let url = Self.devDir.appendingPathComponent(name).resolvingSymlinksInPath()
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: url.path), let at = attrs[.modificationDate] as? Date else { return nil }
        if devStamps[name] == at { return nil }
        devStamps[name] = at
        return try? String(contentsOf: url, encoding: .utf8)
    }

    private func devTick() {
        guard Self.devEnabled, let webView else { return }
        if let src = devChanged("reader.js") {
            webView.evaluateJavaScript(src, in: nil, in: world) { _ in }
            NSLog("WhatsApp dev: reader.js reloaded")
        }
        if let src = devChanged("loader.js") {
            webView.evaluateJavaScript(src, in: nil, in: loaderWorld) { _ in }
            NSLog("WhatsApp dev: loader.js reloaded")
        }
        // wa-probe.js runs in the reader's world; wa-probe-loader.js in the loader's (the two cannot see each other).
        for (file, outFile, w) in [("wa-probe.js", "wa-probe.out.json", world), ("wa-probe-loader.js", "wa-probe-loader.out.json", loaderWorld)] {
            guard let probe = devChanged(file) else { continue }
            let out = Self.devDir.appendingPathComponent(outFile)
            webView.callAsyncJavaScript(probe, arguments: [:], in: nil, in: w) { result in
                var text: String
                switch result {
                case .success(let v):
                    let wrapped: [String: Any] = ["v": v]
                    if JSONSerialization.isValidJSONObject(wrapped), let d = try? JSONSerialization.data(withJSONObject: wrapped, options: [.prettyPrinted, .sortedKeys]) {
                        text = String(data: d, encoding: .utf8) ?? "\(v)"
                    } else { text = "\(v)" }
                case .failure(let e): text = "ERROR: \(e)"
                }
                try? text.write(to: out, atomically: true, encoding: .utf8)
            }
        }
    }

    // MARK: loading older messages (only when asked, one chat, slow steps, stops on its own)

    /// Loads the last `count` messages of `chat`. The window is NOT brought to the front: it works in the background, and the
    /// person can stop it from the Inbox.
    func loadOlder(chat: String, count: Int, page: WKWebView?) {
        guard loading == nil, !chat.isEmpty else { return }
        historyPage = page
        forgotten = false
        startQuietly()
        loadToken += 1
        loading = (chat, WhatsAppHistory.target(count), Date(), 0, 0, 0, loadToken, 0)
        lastKept = nil
        needsPhone = false
        tell("running", reason: "")
        openChat(chat, tries: 0, token: loadToken)
    }

    /// Stops at once (the person pressed Stop, closed the connection, or WhatsApp was stopped).
    func cancelOlder(reason: String) {
        guard loading != nil else { return }
        finishLoading(reason)
    }

    private func finishLoading(_ reason: String) {
        // A failure carries what the page looked like (structure only, no message text), so a wrong guess about WhatsApp's markup
        // can be seen instead of guessed at.
        if ["noopen", "nochat", "noscroll", "notfound", "noread"].contains(reason), let webView {
            webView.callAsyncJavaScript("return window.__dispatchWhatsAppLoader ? window.__dispatchWhatsAppLoader.why() : null",
                                        arguments: [:], in: nil, in: loaderWorld) { [weak self] result in
                let detail = (try? result.get()) as? String ?? ""
                self?.loading = nil
                self?.tell("done", reason: reason, detail: detail)
            }
            return
        }
        loading = nil
        tell(reason == "stopped" ? "stopped" : "done", reason: reason)
    }

    private func tell(_ state: String, reason: String, detail: String = "") {
        var body: [String: Any] = ["state": state, "reason": reason, "detail": detail]
        if let l = loading { body["chat"] = l.chat; body["steps"] = l.steps; body["asked"] = l.target }
        if let k = lastKept { body["kept"] = k }
        guard let data = try? JSONSerialization.data(withJSONObject: body), let json = String(data: data, encoding: .utf8) else { return }
        historyPage?.evaluateJavaScript("window.dispatchEvent(new CustomEvent('whatsapp-history', { detail: \(json) }))")
    }

    private func still(_ token: Int) -> Bool { !forgotten && loading?.token == token }

    private func openChat(_ chat: String, tries: Int, token: Int) {
        guard still(token), let webView else { return }
        webView.callAsyncJavaScript("return window.__dispatchWhatsAppLoader ? window.__dispatchWhatsAppLoader.open(name) : 'noscript'",
                                    arguments: ["name": chat], in: nil, in: loaderWorld) { [weak self] result in
            guard let self, self.still(token) else { return }
            let r = (try? result.get()) as? String ?? "noscript"
            if r == "open" { self.afterOpen(token: token); return }
            // Not in the list: nothing was pressed, so more tries would only wait. The list not being there yet (the page is
            // still loading) and "opening" (pressed) are given time.
            if r == "notfound" || r == "noscript" {
                if tries >= 2 { self.finishLoading(WhatsAppHistory.failure(open: r)); return }
            } else if tries + 1 >= WhatsAppHistory.openTries { self.finishLoading(WhatsAppHistory.failure(open: r)); return }
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { self.openChat(chat, tries: tries + 1, token: token) }
        }
    }

    /// The chat is open: WhatsApp has drawn its latest messages. Give it a moment, read them, and only scroll if that is not enough.
    private func afterOpen(token: Int) {
        DispatchQueue.main.asyncAfter(deadline: .now() + WhatsAppHistory.settle) {
            self.lookNow { kept in
                guard self.still(token), let l = self.loading else { return }
                self.lastKept = kept
                self.tell("running", reason: "")
                if let why = WhatsAppHistory.firstLook(kept: kept, target: l.target) {
                    self.finishLoading(why); return
                }
                self.scrollStep(token: token)
            }
        }
    }

    private func scrollStep(token: Int) {
        guard still(token), let webView else { return }
        webView.callAsyncJavaScript("return window.__dispatchWhatsAppLoader ? JSON.stringify(window.__dispatchWhatsAppLoader.up()) : null",
                                    arguments: [:], in: nil, in: loaderWorld) { [weak self] result in
            guard let self, self.still(token), var l = self.loading else { return }
            guard let s = (try? result.get()) as? String, let d = s.data(using: .utf8),
                  let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any], (o["ok"] as? Bool) == true else {
                // The chat is open but its messages are not drawn yet: wait a little, then say so.
                l.misses += 1
                self.loading = l
                if l.misses >= WhatsAppHistory.scrollTries { self.finishLoading("noscroll"); return }
                DispatchQueue.main.asyncAfter(deadline: .now() + 1) { self.scrollStep(token: token) }
                return
            }
            let count = o["messages"] as? Int ?? 0
            let atTop = o["atTop"] as? Bool ?? false
            self.needsPhone = atTop && (o["phone"] as? Bool ?? false)
            l.stalled = (atTop && count <= l.lastCount) ? l.stalled + 1 : 0
            l.lastCount = count
            l.steps += 1
            self.loading = l
            // Give WhatsApp a moment to draw the older batch, then look (the same read as always) and ask how far back it goes.
            DispatchQueue.main.asyncAfter(deadline: .now() + WhatsAppHistory.settle) {
                self.lookNow { kept in
                    guard self.still(token), let l = self.loading else { return }
                    self.lastKept = kept
                    self.tell("running", reason: "")
                    if let why = WhatsAppHistory.stopReason(kept: kept, target: l.target, stalled: l.stalled, steps: l.steps, elapsed: Date().timeIntervalSince(l.started), needsPhone: self.needsPhone) {
                        self.finishLoading(why); return
                    }
                    let wait = Double.random(in: WhatsAppHistory.pause)
                    DispatchQueue.main.asyncAfter(deadline: .now() + wait) { self.scrollStep(token: token) }
                }
            }
        }
    }

    /// One look now, posted whatever it says, answering with how many messages of the open chat are kept (nil when unknown).
    private func lookNow(_ done: @escaping (Int?) -> Void) {
        guard let webView, let base, let endpoint = WhatsAppReading.endpoint(base: base) else { done(nil); return }
        webView.callAsyncJavaScript(
            "return typeof window.__dispatchWhatsAppRead === 'function' ? JSON.stringify(window.__dispatchWhatsAppRead()) : null",
            arguments: [:], in: nil, in: world
        ) { result in
            guard case .success(let value) = result, let json = value as? String, !json.isEmpty else { done(nil); return }
            var req = URLRequest(url: endpoint)
            req.httpMethod = "POST"
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = json.data(using: .utf8)
            req.timeoutInterval = 10
            URLSession.shared.dataTask(with: req) { data, _, _ in
                DispatchQueue.main.async { done(WhatsAppHistory.kept(fromReply: data)) }
            }.resume()
        }
    }

    private func post(json: String, to url: URL) {
        let now = Date()
        guard WhatsAppReading.shouldPost(json: json, last: last, now: now) else { return }
        var req = URLRequest(url: url)
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = json.data(using: .utf8)
        req.timeoutInterval = 10
        URLSession.shared.dataTask(with: req) { [weak self] _, resp, _ in
            // Remembered only when the server took it, so a failed post is tried again next time.
            if (resp as? HTTPURLResponse)?.statusCode == 200 {
                DispatchQueue.main.async { self?.last = (json, now) }
            }
        }.resume()
    }

    // MARK: navigation: only WhatsApp stays in this window

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        if WhatsAppReading.isWhatsAppHost(action.request.url) || action.request.url?.scheme == "about" || action.request.url?.scheme == "blob" {
            decisionHandler(.allow)
            return
        }
        // A link out of a chat opens in the browser, not in this window.
        if let url = action.request.url, action.navigationType == .linkActivated { NSWorkspace.shared.open(url) }
        decisionHandler(.cancel)
    }

    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let url = action.request.url { NSWorkspace.shared.open(url) }
        return nil
    }
}
