// Dispatch, as a native macOS application.
//
// The app is a thin native shell around the existing Go server: it starts the
// embedded `equal-work-manager` binary on a free loopback port, waits for its health
// endpoint, and shows the UI in a WKWebView. Quitting the app stops the server
// it started; jcode sessions themselves keep running, exactly as on the CLI.

import AppKit
import UserNotifications
import WebKit
import CoreAudio
import AVFoundation
import ApplicationServices
import CoreGraphics
import Vision

// MARK: - Server supervision

/// Receives clicks on banners delivered through the deprecated centre.
///
/// The modern `UNUserNotificationCenter` reports a click to its typed
/// delegate, but the deprecated `NSUserNotificationCenter` used on an ad-hoc
/// signed build reports to an untyped one, and its protocol is unavailable to
/// Swift. The two selectors below are the whole contract: one says a banner
/// was clicked, the other overrides macOS's refusal to show a banner while the
/// app it belongs to is frontmost. Declared `@objc` so the runtime can find
/// them by name, since nothing here conforms to a compile-time protocol.
final class LegacyNotificationDelegate: NSObject {
    // The selector names are pinned, because Swift would otherwise mangle them
    // to `userNotificationCenter:didActivate:` and the runtime looks for the
    // Objective-C spelling. A near-miss is silent: the centre simply never
    // calls a method it cannot find.
    @objc(userNotificationCenter:didActivateNotification:)
    func userNotificationCenter(_ center: AnyObject, didActivate notification: AnyObject) {
        let userInfo = (notification as? NSObject)?.value(forKey: "userInfo") as? [String: Any]
        let id = userInfo?["jcodeId"] as? String ?? ""
        MainWindowController.openSession(id: id, tag: userInfo?["jcodeTag"] as? String ?? "")
    }

    /// Shows the banner even when the app is already frontmost.
    ///
    /// A turn finishing is worth seeing while a different session is on screen,
    /// and a banner fired from the app's own Test Notification menu item would
    /// otherwise never appear and look broken. This mirrors what the modern
    /// path's `willPresent` already does.
    @objc(userNotificationCenter:shouldPresentNotification:)
    func userNotificationCenter(_ center: AnyObject,
                                shouldPresent notification: AnyObject) -> Bool {
        return true
    }
}

/// The single delegate instance, retained for the app's lifetime.
///
/// `NSUserNotificationCenter` holds its delegate weakly, so a fresh object per
/// banner would be released before the user could click it and the click would
/// be dropped.
let legacyDelegate = LegacyNotificationDelegate()

/// Runs the embedded Go server for the lifetime of the app.
final class ServerProcess {
    private let process = Process()
    private(set) var port: UInt16 = 0
    private(set) var logURL: URL

    enum StartError: LocalizedError {
        case binaryMissing
        case noFreePort
        case didNotBecomeHealthy(String)

        var errorDescription: String? {
            switch self {
            case .binaryMissing:
                return "The equal-work-manager server binary is missing from the application bundle."
            case .noFreePort:
                return "Could not reserve a local port for the Manager server."
            case .didNotBecomeHealthy(let detail):
                return "The Manager server did not start.\n\n\(detail)"
            }
        }
    }

    init() {
        let dir = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Logs/JcodeManager", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        logURL = dir.appendingPathComponent("server.log")
    }

    var baseURL: URL { URL(string: "http://127.0.0.1:\(port)/")! }

    func start() throws {
        guard let binary = Bundle.main.url(forAuxiliaryExecutable: "equal-work-manager")
            ?? Bundle.main.resourceURL?.appendingPathComponent("equal-work-manager"),
              FileManager.default.isExecutableFile(atPath: binary.path)
        else { throw StartError.binaryMissing }

        // A stable port, remembered across launches. The bearer token lives in
        // the web view's localStorage, which is scoped to the origin, so a
        // fresh random port every launch silently threw the login away. The
        // remembered port is reused whenever it is still free, and only a
        // genuine conflict moves the app somewhere else.
        port = Self.stablePort()

        process.executableURL = binary
        /**
         * No password on this machine.
         *
         * The server is ours: we picked the port, bound it to loopback, and
         * started it for the one person sitting here. A sign-in screen in front
         * of that guards nothing, since anyone who can run this app can already
         * read its database and jcode's own credentials.
         *
         * The server checks the address itself and refuses the flag on anything
         * routable, so the pairing below is not the only thing keeping this
         * closed; see LoopbackOnly in the backend.
         */
        process.arguments = ["-addr", "127.0.0.1:\(port)", "-local-trust"]
        process.environment = Self.childEnvironment()

        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        if let handle = try? FileHandle(forWritingTo: logURL) {
            handle.truncateFile(atOffset: 0)
            process.standardOutput = handle
            process.standardError = handle
        }

        try process.run()
    }

    func stop() {
        guard process.isRunning else { return }
        // SIGTERM is the graceful path the server already handles.
        process.terminate()
        let deadline = Date().addingTimeInterval(5)
        while process.isRunning && Date() < deadline {
            Thread.sleep(forTimeInterval: 0.05)
        }
        if process.isRunning { kill(process.processIdentifier, SIGKILL) }
    }

    /// Blocks until the server answers `/api/v1/health`, or gives up.
    func waitUntilHealthy(timeout: TimeInterval = 30) -> Result<Void, StartError> {
        let health = baseURL.appendingPathComponent("api/v1/health")
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if !process.isRunning {
                return .failure(.didNotBecomeHealthy(tailOfLog()))
            }
            var request = URLRequest(url: health)
            request.timeoutInterval = 2
            let semaphore = DispatchSemaphore(value: 0)
            var ok = false
            URLSession.shared.dataTask(with: request) { _, response, _ in
                ok = (response as? HTTPURLResponse)?.statusCode == 200
                semaphore.signal()
            }.resume()
            _ = semaphore.wait(timeout: .now() + 3)
            if ok { return .success(()) }
            Thread.sleep(forTimeInterval: 0.15)
        }
        return .failure(.didNotBecomeHealthy(tailOfLog()))
    }

    func tailOfLog(lines: Int = 12) -> String {
        guard let text = try? String(contentsOf: logURL, encoding: .utf8) else {
            return "No server output was captured (\(logURL.path))."
        }
        return text.split(separator: "\n").suffix(lines).joined(separator: "\n")
    }

    /// GUI apps inherit a minimal PATH, so `jcode` would not be found without this.
    private static func childEnvironment() -> [String: String] {
        // Not what launched the app: see ChildEnvironment (a launcher's TMPDIR broke the jcode helper's socket path).
        var env = ChildEnvironment.clean(ProcessInfo.processInfo.environment, userTemp: ChildEnvironment.systemUserTemp())
        let home = FileManager.default.homeDirectoryForCurrentUser.path
        let extras = [
            "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin",
            "\(home)/.local/bin", "\(home)/bin", "\(home)/go/bin",
            "\(home)/.bun/bin", "\(home)/.cargo/bin",
        ]
        var path = env["PATH"].map { $0.split(separator: ":").map(String.init) } ?? []
        for dir in extras where !path.contains(dir) { path.append(dir) }
        env["PATH"] = path.joined(separator: ":")
        // The hub to sign in to at first open, from the app's Info.plist (see backend/internal/hubclient).
        if env["JCM_HUB_DOMAIN"] == nil, let hub = Bundle.main.object(forInfoDictionaryKey: "DispatchHubDomain") as? String, !hub.isEmpty {
            env["JCM_HUB_DOMAIN"] = hub
        }
        return env
    }

    /// The port the app last used, if it is still free, otherwise a new one.
    ///
    /// Keeping the origin stable is what makes the login survive a restart.
    private static let portDefaultsKey = "ServerPort"

    private static func stablePort() -> UInt16 {
        let remembered = UInt16(exactly: UserDefaults.standard.integer(forKey: portDefaultsKey) as Int) ?? 0
        if remembered >= 1024, isPortFree(remembered) { return remembered }

        // Falls back to a fixed default before asking the kernel, so the very
        // first launch also lands somewhere predictable.
        let preferred: UInt16 = 7788
        if isPortFree(preferred) {
            UserDefaults.standard.set(Int(preferred), forKey: portDefaultsKey)
            return preferred
        }
        /*
         * Busy this once (another dev server): use a free port for this run,
         * but do not remember it. The origin is where the page keeps its
         * preferences (notifications on, the chosen pet, filters), so moving
         * home for good on a clash is what silently turned notifications off:
         * each new port was a fresh, empty origin.
         */
        if remembered >= 1024 {
            MainWindowController.note("port \(remembered) busy; using a temporary one for this run")
        }
        return (try? reserveFreePort()) ?? preferred
    }

    /// True when nothing is listening on the loopback port.
    private static func isPortFree(_ port: UInt16) -> Bool {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return false }
        defer { close(fd) }
        // As the server binds (Go sets SO_REUSEADDR): without it a port just
        // freed by a restart, still in TIME_WAIT, reads as busy, and the app
        // moved to a temporary port (a fresh origin, so no preferences).
        var yes: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &yes, socklen_t(MemoryLayout<Int32>.size))
        var addr = sockaddr_in()
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = port.bigEndian
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        let result = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        return result == 0
    }

    /// Asks the kernel for an unused loopback port, then releases it.
    private static func reserveFreePort() throws -> UInt16 {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw StartError.noFreePort }
        defer { close(fd) }
        var addr = sockaddr_in()
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = 0
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        var bound = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard bound == 0 else { throw StartError.noFreePort }
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        bound = withUnsafeMutablePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                getsockname(fd, $0, &len)
            }
        }
        guard bound == 0 else { throw StartError.noFreePort }
        return UInt16(bigEndian: addr.sin_port)
    }
}

// MARK: - Window

/// A transparent strip over the top of the web view that behaves like a
/// titlebar: drag to move, double-click to zoom.
///
/// WKWebView consumes mouse events and ignores `-webkit-app-region: drag`, so a
/// window whose content runs under the titlebar cannot otherwise be moved. This
/// view sits above the web view and hit-tests against the rectangles of the
/// header's own interactive elements, which the page publishes over a script
/// message. Anything on a control falls through to the page; anything on empty
/// header space drags the window.
final class TitlebarDragView: NSView {
    /// Interactive rectangles, in this view's coordinates, that must pass
    /// through to the page rather than drag the window.
    var passthroughRects: [NSRect] = []

    override func hitTest(_ point: NSPoint) -> NSView? {
        let local = convert(point, from: superview)
        guard bounds.contains(local) else { return nil }
        for rect in passthroughRects where rect.contains(local) { return nil }
        return self
    }

    override func mouseDown(with event: NSEvent) {
        guard let window else { return }
        // Matches the system titlebar: a double-click honours the user's
        // "double-click title bar to" setting, which defaults to zoom.
        if event.clickCount == 2 {
            let action = UserDefaults.standard.string(forKey: "AppleActionOnDoubleClick")
            if action == "Minimize" { window.miniaturize(nil) } else { window.performZoom(nil) }
            return
        }
        window.performDrag(with: event)
    }
}

final class MainWindowController: NSWindowController, WKNavigationDelegate, WKUIDelegate,
                                  WKScriptMessageHandler, UNUserNotificationCenterDelegate,
                                  WKDownloadDelegate {
    let webView: WKWebView
    private let dragView = TitlebarDragView()
    /// Height of the web app's header, in points, as reported by the page.
    private var headerHeight: CGFloat = 44
    /// The traffic lights' stock frames, captured once before any offset is
    /// applied. `layoutTrafficLights` is re-run on every titlebar bridge
    /// message (about once a second, plus whenever the header changes), so
    /// without a fixed baseline each call would add the offset again on top
    /// of the last and the buttons would drift off the window.
    private var stockButtonFrames: [NSWindow.ButtonType: NSRect] = [:]

    /// Where the traffic lights sit, measured from the content view's top-left.
    ///
    /// Chosen to match the stock inset plus the nudge this app has always
    /// applied, so the window looks as it did before the buttons were adopted.
    private let trafficLightInsetX: CGFloat = 12
    private let trafficLightInsetY: CGFloat = 18

    /// The one live window, so a notification click can reach the page.
    ///
    /// A banner outlives the call that created it and arrives with no context
    /// beyond its userInfo, and the deprecated centre's delegate is a bare
    /// object rather than something the controller can be passed to. The app is
    /// single-window by construction, so there is exactly one right answer.
    private(set) static weak var shared: MainWindowController?

    init(url: URL) {
        let config = WKWebViewConfiguration()
        // Persistent, deliberately: localStorage is where the login token
        // lives, so an ephemeral store would sign the user out on every launch.
        config.websiteDataStore = .default()
        Self.dropStaleAssetCache()
        config.preferences.setValue(true, forKey: "developerExtrasEnabled")
        webView = WKWebView(frame: .zero, configuration: config)
        webView.setValue(false, forKey: "drawsBackground")
        // Pinch to zoom on the trackpad, as in Safari (⌘+ / ⌘− in View too).
        webView.allowsMagnification = true
        if #available(macOS 13.3, *) { webView.isInspectable = true }

        // The web app's own header acts as the titlebar, so the content runs
        // full height and only the traffic lights are native. Dragging is
        // restored by TitlebarDragView, since the web view cannot provide it.
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 1280, height: 840),
            styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
            backing: .buffered,
            defer: false)
        window.title = "Dispatch"
        window.titlebarAppearsTransparent = true
        window.titleVisibility = .hidden
        window.minSize = NSSize(width: 900, height: 600)
        window.setFrameAutosaveName("JcodeManagerMainWindow")

        let container = NSView(frame: NSRect(x: 0, y: 0, width: 1280, height: 840))
        webView.frame = container.bounds
        webView.autoresizingMask = [.width, .height]
        container.addSubview(webView)
        container.addSubview(dragView)
        window.contentView = container
        super.init(window: window)

        // Registered through `webView.configuration`, not the local `config`:
        // WKWebView copies its configuration at init, so the original is inert.
        let content = webView.configuration.userContentController
        content.add(self, name: "titlebar")
        content.addUserScript(
            WKUserScript(source: Self.titlebarBridge,
                         injectionTime: .atDocumentStart,
                         forMainFrameOnly: true))

        // WKWebView implements no Web Notification API at all, so the page's
        // feature check failed and the UI could only ever report that
        // notifications were blocked. The shim below supplies the small part of
        // the API the app uses and forwards each banner to macOS.
        content.add(self, name: "notify")
        // The chosen pet is the Dock icon (the page renders it to a PNG).
        content.add(self, name: "appIcon")
        // Self-update (ROADMAP M2): the server has swapped the .app in place;
        // restart into it. No quit question: the user just asked for this.
        content.add(self, name: "relaunch")
        // The context strip's folder chip (ROADMAP T7): reveal the session's
        // folder in Finder. Only an existing directory is opened, so the page
        // cannot use this to launch arbitrary files or apps.
        content.add(self, name: "openPath")
        // The new-agent box's "choose a folder": the Mac's own dialog, answering through window.__dispatchFolderChosen.
        content.add(self, name: "chooseFolder")
        content.add(self, name: "openApps")
        content.add(self, name: "whatsapp")
        // Meetings: the page says when recording starts and stops (menu-bar dot).
        content.add(self, name: "meetingState")
        // Copilot answers, shown in the floating pet.
        content.add(self, name: "petBubble")
        // ⌘J and "open the assistant" in this window: the pet is the assistant.
        content.add(self, name: "petChat")
        // Meeting notes: hear the call's own audio as "Them" (CallAudio).
        content.add(self, name: "callAudio")
        content.addUserScript(
            WKUserScript(source: Self.notificationBridge,
                         injectionTime: .atDocumentStart,
                         forMainFrameOnly: true))

        webView.navigationDelegate = self
        webView.uiDelegate = self
        // Clicking a banner must open the session it is about, which means the
        // click has to travel back into the page that created it.
        UNUserNotificationCenter.current().delegate = self
        Self.shared = self
        restoreZoom()
        webView.load(URLRequest(url: url))
        window.center()
        layoutDragView()
        layoutTrafficLights()
    }

    required init?(coder: NSCoder) { fatalError("unsupported") }

    /// Clears the web view's asset cache when a new build is installed.
    ///
    /// The UI is served from the app's own embedded assets, so after an upgrade
    /// WKWebView will happily keep serving the previous bundle from disk and
    /// the app looks like it did not update at all. Reload does not help: the
    /// cache is what reload reads.
    ///
    /// Only caches are removed, never cookies or local storage, so the saved
    /// login survives. The key is the server binary's modification date, which
    /// changes exactly when a new build is installed.
    private static func dropStaleAssetCache() {
        let binary = Bundle.main.bundleURL.appendingPathComponent("Contents/MacOS/equal-work-manager")
        let stamp = (try? FileManager.default.attributesOfItem(atPath: binary.path)[.modificationDate])
            .flatMap { $0 as? Date }
            .map { String($0.timeIntervalSince1970) } ?? "unknown"

        let key = "InstalledBuildStamp"
        guard UserDefaults.standard.string(forKey: key) != stamp else { return }
        UserDefaults.standard.set(stamp, forKey: key)

        WKWebsiteDataStore.default().removeData(
            ofTypes: [WKWebsiteDataTypeDiskCache, WKWebsiteDataTypeMemoryCache],
            modifiedSince: .distantPast) {}
    }

    func reload() { webView.reload() }

    /// Page zoom (text and everything with it), 50% to 300%, remembered.
    private static let zoomKey = "pageZoom"
    func setZoom(by step: CGFloat) { setZoom(to: webView.pageZoom + step) }
    func setZoom(to value: CGFloat) {
        let z = min(3, max(0.5, (value * 10).rounded() / 10))
        webView.pageZoom = z
        UserDefaults.standard.set(Double(z), forKey: Self.zoomKey)
    }
    func restoreZoom() {
        let saved = UserDefaults.standard.double(forKey: Self.zoomKey)
        if saved >= 0.5 && saved <= 3 { webView.pageZoom = CGFloat(saved) }
    }

    /// Keeps the drag strip pinned across the top of the content.
    private func layoutDragView() {
        guard let container = window?.contentView else { return }
        dragView.frame = NSRect(x: 0,
                                y: container.bounds.height - headerHeight,
                                width: container.bounds.width,
                                height: headerHeight)
        dragView.autoresizingMask = [.width, .minYMargin]
    }

    /// Nudges the traffic lights down and right of macOS's default position.
    ///
    /// `fullSizeContentView` puts them at the stock titlebar's own inset (about
    /// 20pt from the left, vertically centred in a ~28pt strip), which sits
    /// nearly flush with the sidebar's rounded top-left corner once the web
    /// header supplies its own chrome underneath. The offset below buys a
    /// little breathing room on both axes without touching AppKit's own button
    /// sizing or spacing between the three.
    ///
    /// Re-run after `zoom`/full screen: those transitions reset AppKit's own
    /// button frames, which would otherwise silently undo this.
    ///
    /// Skipped entirely in full screen. There the buttons belong to the
    /// auto-hiding titlebar overlay rather than to our content view, and
    /// AppKit positions them within a strip it owns and reveals on hover.
    /// Offsetting them there pushed them outside that strip, so the window had
    /// no visible close, minimise or zoom at all: the only way out was the
    /// menu or a keyboard shortcut. The stock frames are restored on the way
    /// in so the buttons are where AppKit expects, and the offset is reapplied
    /// on the way back out by the bridge's own polling.
    /// Mirrors the full-screen state into the window and the page.
    ///
    /// The traffic lights stay in the header either way, so the reserved
    /// gutter does not change and no stylesheet reads this today. It is still
    /// published because full screen is otherwise invisible to the page, and
    /// the alternative when something does need it is inferring it from the
    /// viewport, which is a guess that an external display gets wrong.
    /// Re-place the window chrome this app positions itself.
    ///
    /// Both the drag strip and the traffic lights are measured from the
    /// content view, so both are stale the moment it changes size.
    func relayoutChrome() {
        layoutDragView()
        layoutTrafficLights()
    }

    func setFullScreen(_ on: Bool) {
        // The buttons stay in the content view in both modes, so there is
        // nothing to hand back here; see layoutTrafficLights. Full screen
        // still changes the content view's height, which is what the layout
        // is measured from.
        layoutTrafficLights()
        let js = "document.documentElement.toggleAttribute('data-native-fullscreen', \(on));"
        webView.evaluateJavaScript(js)
    }

    private func layoutTrafficLights() {
        guard let window else { return }

        let types: [NSWindow.ButtonType] = [.closeButton, .miniaturizeButton, .zoomButton]

        // Adopted in every mode, not only full screen.
        //
        // While a button stays in AppKit's titlebar, AppKit owns its frame and
        // restores it during a live resize. This method then re-applied the
        // offset on the next bridge tick, so a drag on the window edge showed
        // the lights jumping between the two positions for as long as the drag
        // lasted. Owning the buttons outright is what ends that argument;
        // there is no second writer left to disagree with.
        adoptTrafficLights()

        guard let container = window.contentView else { return }

        for type in types {
            guard let button = window.standardWindowButton(type) else { continue }
            // The first sighting of a button is AppKit's own frame, which is
            // where its size and horizontal spacing come from. Recorded once:
            // later calls must offset from that, not from wherever this method
            // last left it.
            let stock = stockButtonFrames[type] ?? button.frame
            stockButtonFrames[type] = stock

            // Measured from the top of the content view in both modes. The
            // content view runs under the titlebar (`fullSizeContentView`), so
            // one formula serves the window and full screen alike, and the
            // stock y, which is relative to a titlebar the buttons no longer
            // live in, is not consulted at all.
            button.frame = NSRect(x: stock.origin.x + trafficLightInsetX,
                                  y: container.bounds.height - stock.height - trafficLightInsetY,
                                  width: stock.width,
                                  height: stock.height)
        }
    }

    /// Moves the traffic lights into the content view, in every mode.
    ///
    /// Two reasons, one per mode. In full screen macOS puts them in an
    /// auto-hiding overlay titlebar that slides down only when the pointer
    /// reaches the top edge, which is right for an app whose content starts
    /// below a titlebar and wrong here, where the window's header *is* the
    /// titlebar: the buttons vanished from the one place they belong, and when
    /// the overlay did appear it dropped them on top of the filters row.
    ///
    /// In a window the problem is ownership. While they sit in AppKit's
    /// titlebar, AppKit restores their frames during a live resize and this
    /// app re-offsets them on the next tick, so dragging a window edge made
    /// them jump between the two positions for the length of the drag.
    ///
    /// Re-parenting settles both: there is one writer, and it is this file.
    /// They keep working because they are the same NSButton instances, still
    /// wired to the window.
    private func adoptTrafficLights() {
        guard let window, let container = window.contentView else { return }
        for type: NSWindow.ButtonType in [.closeButton, .miniaturizeButton, .zoomButton] {
            guard let button = window.standardWindowButton(type) else { continue }
            // Ordering matters. `addSubview(_:positioned:relativeTo:)` is what
            // keeps these above the web view, which is added first and would
            // otherwise paint over them, and it re-adds the button every time.
            // Setting the mask before that call meant the re-add discarded it,
            // which is how the buttons ended up at the bottom of the window on
            // resize: with no mask they kept a fixed distance from the content
            // view's bottom edge, and growing the window carried them down
            // with it.
            if button.superview !== container {
                button.removeFromSuperview()
            }
            container.addSubview(button, positioned: .above, relativeTo: nil)
            // Held against the top edge, like the drag strip above them: the
            // frame below is measured from the content view's height, so the
            // bottom margin is the one that must flex.
            button.autoresizingMask = [.minYMargin]
        }
    }

    /// Publishes the header's height and the rectangles of its controls.
    ///
    /// Rects are re-read on resize and whenever the header's contents change,
    /// so buttons that appear later (a reconnect pill, a notification badge)
    /// are clickable rather than swallowed by the drag strip.
    /// "Open in" targets (ROADMAP S6), by bundle id. The page names a key;
    /// only these apps can be launched, and only with a folder.
    static let openInApps: [String: String] = [
        "vscode": "com.microsoft.VSCode",
        "cursor": "com.todesktop.230313mzl4w4u92",
        "zed": "dev.zed.Zed",
        "terminal": "com.apple.Terminal",
        "iterm": "com.googlecode.iterm2",
        "ghostty": "com.mitchellh.ghostty",
        "warp": "dev.warp.Warp-Stable",
    ]

    private static let titlebarBridge = """
    (function () {
      // Tells the stylesheet to leave room for the traffic lights. Only the
      // native shell injects this script, so browsers are unaffected.
      document.documentElement.setAttribute('data-native-titlebar', '');
      var post = function () {
        var header = document.querySelector('[data-titlebar]') || document.querySelector('header');
        if (!header) return;
        var box = header.getBoundingClientRect();
        var rects = [];
        // A dialog (image viewer, preferences, a confirm) is on top of
        // everything: while one is open the whole strip lets clicks through,
        // or a close button that sits in the top band is swallowed as a
        // window drag and the dialog cannot be closed.
        var covering = Array.prototype.some.call(document.querySelectorAll('[role="dialog"]'), function (d) {
          var r = d.getBoundingClientRect();
          return r.width > 0 && r.top < box.bottom;
        });
        // Also a full-screen backdrop behind a centred dialog: clicking it
        // closes the dialog, so it must reach the page too.
        if (covering || document.querySelector('[role="dialog"][aria-modal="true"]')) {
          rects.push({ x: 0, y: 0, width: window.innerWidth, height: box.bottom });
        }
        // The drag strip spans the *whole window width* at this height, not
        // just the sidebar `header` measures: the main column has its own
        // session header (Choose model, the overflow menu) sitting in the
        // same band once the sidebar and main column became independent
        // full-height panes. Scanning only inside `header` left every
        // control outside the sidebar uncollected, so the strip silently
        // swallowed clicks on them instead of passing the click through.
        // Scanning the whole document and keeping only what actually
        // overlaps the strip's vertical band covers both.
        document.querySelectorAll(
          // [role="tab"]: inactive session tabs use tabindex=-1 (roving
          // focus), and without this a click on one became a window drag.
          // [data-passthrough]: a whole row whose empty space must click through (the Inbox list's title row while the
          // message drawer is open: a click there closes the drawer, and was swallowed as a window drag).
          'button, a, input, select, textarea, [role="button"], [role="tab"], [tabindex]:not([tabindex="-1"]), [data-passthrough]'
        ).forEach(function (el) {
          var r = el.getBoundingClientRect();
          if (r.width > 0 && r.height > 0 && r.top < box.bottom && r.bottom > 0) {
            rects.push({ x: r.left, y: r.top, width: r.width, height: r.height });
          }
        });
        // Only when something changed. Every message makes AppKit re-lay out
        // the drag strip and the traffic lights on the main thread, and this
        // used to fire once per keystroke (typing mutates the textarea, which
        // the observer below saw) plus once a second, sending the same rects
        // each time. That native work landing mid-typing was felt as jitter
        // no web-side profile could show.
        var key = box.bottom + '|' + rects.map(function (r) {
          return r.x + ',' + r.y + ',' + r.width + ',' + r.height;
        }).join(';');
        if (key === lastKey) return;
        lastKey = key;
        window.webkit.messageHandlers.titlebar.postMessage({ height: box.bottom, rects: rects });
      };
      var lastKey = '';
      // Coalesced to one pass per frame, and never while a text field is
      // taking keystrokes: the header's controls do not move because someone
      // typed. The pass runs shortly after typing pauses instead.
      var pending = false;
      var typingUntil = 0;
      var schedule = function () {
        if (pending) return;
        pending = true;
        var wait = typingUntil - Date.now();
        var run = function () { requestAnimationFrame(function () { pending = false; post(); }); };
        if (wait > 0) setTimeout(run, wait); else run();
      };
      document.addEventListener('input', function () { typingUntil = Date.now() + 400; }, true);
      schedule();
      window.addEventListener('resize', schedule);
      // Observes <body>, not <html>: the attribute set above lives on <html>
      // and observing it there would retrigger this observer forever.
      var observe = function () {
        if (!document.body) return;
        new MutationObserver(function (records) {
          // Text typed into a field is not a layout change for the header.
          for (var i = 0; i < records.length; i++) {
            var target = records[i].target;
            var el = target.nodeType === 1 ? target : target.parentElement;
            if (!el || (el.tagName !== 'TEXTAREA' && el.tagName !== 'INPUT')) { schedule(); return; }
          }
        }).observe(document.body, {
          subtree: true, childList: true, attributes: true
        });
        schedule();
      };
      if (document.body) observe();
      else document.addEventListener('DOMContentLoaded', observe);
      // Still polled, because AppKit resets the traffic lights on zoom and
      // full-screen transitions without telling anyone. Skipped while typing,
      // and a no-op when nothing moved (see lastKey), so the resend below is
      // what reapplies the offset after such a transition.
      setInterval(function () {
        if (Date.now() < typingUntil) return;
        lastKey = '';
        post();
      }, 1000);
    })();
    """

    /// A minimal `window.Notification` backed by macOS notifications.
    ///
    /// WKWebView ships no Web Notification API, so the app's feature check
    /// failed and the UI could only ever say notifications were blocked. Only
    /// what the app uses is implemented: the constructor, `permission`,
    /// `requestPermission`, `close`, and an `onclick` the native side calls
    /// when a banner is clicked.
    ///
    /// Permission reports granted because the real decision belongs to macOS,
    /// which asks once and remembers. A second page-level switch over the same
    /// thing could only contradict it.
    private static let notificationBridge = """
    (function () {
      var handlers = {};
      var nextId = 1;

      function Notification(title, options) {
        options = options || {};
        this.title = title;
        this.body = options.body || '';
        this.tag = options.tag || '';
        this._id = String(nextId++);
        handlers[this._id] = this;
        window.webkit.messageHandlers.notify.postMessage({
          id: this._id,
          title: String(title),
          body: String(this.body),
          tag: String(this.tag)
        });
      }

      Notification.prototype.close = function () { delete handlers[this._id]; };
      Notification.permission = 'granted';
      Notification.requestPermission = function (callback) {
        if (callback) callback('granted');
        return Promise.resolve('granted');
      };

      window.__jcodeNotificationClicked = function (id, tag) {
        var banner = handlers[id];
        if (banner && typeof banner.onclick === 'function') return banner.onclick();
        // The page was reloaded since the banner was shown, so it no longer holds
        // it. An Inbox banner's tag names its message: open that.
        var m = /^dispatch-inbox:(.+)$/.exec(tag || '');
        if (m && window.__openInboxItem) window.__openInboxItem(m[1]);
      };

      window.Notification = Notification;
    })();
    """

    // Links to anything outside the local server open in the user's browser.
    func webView(_ webView: WKWebView,
                 decidePolicyFor navigationAction: WKNavigationAction,
                 decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
        // `<a download>` from the page, e.g. a transcript export. Checked first:
        // its blob: URL has no host, so the rule below would hand it to the
        // system browser, which cannot read another process's blob.
        if navigationAction.shouldPerformDownload {
            return decisionHandler(.download)
        }
        guard let url = navigationAction.request.url else { return decisionHandler(.allow) }
        let isLocal = url.host == "127.0.0.1" || url.host == "localhost" || url.scheme == "about"
        if isLocal { decisionHandler(.allow) } else {
            NSWorkspace.shared.open(url)
            decisionHandler(.cancel)
        }
    }

    // MARK: Downloads

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction,
                 didBecome download: WKDownload) {
        download.delegate = self
    }

    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse,
                 didBecome download: WKDownload) {
        download.delegate = self
    }

    /// Asks where to save, as every Mac app does, starting in Downloads with
    /// the name the page suggested. Cancelling the panel cancels the download.
    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse,
                  suggestedFilename: String, completionHandler: @escaping (URL?) -> Void) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = suggestedFilename
        panel.directoryURL = FileManager.default.urls(for: .downloadsDirectory, in: .userDomainMask).first
        panel.canCreateDirectories = true
        guard let window else { return completionHandler(nil) }
        panel.beginSheetModal(for: window) { result in
            guard result == .OK, let url = panel.url else { return completionHandler(nil) }
            // WKDownload refuses to overwrite; the panel already asked the user.
            try? FileManager.default.removeItem(at: url)
            completionHandler(url)
        }
    }

    func webView(_ webView: WKWebView,
                 createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction,
                 windowFeatures: WKWindowFeatures) -> WKWebView? {
        if let url = navigationAction.request.url { NSWorkspace.shared.open(url) }
        return nil
    }

    /// Grants the microphone to our own page, for dictation.
    ///
    /// WKWebView denies capture unless the host app decides, and there is no
    /// in-page prompt to fall back on, so without this the composer's mic
    /// reports "access refused" with nothing the user can do about it. The
    /// grant is narrow: audio only, and only for the local Manager origin.
    /// macOS still asks for its own microphone permission the first time.
    @available(macOS 12.0, *)
    func webView(_ webView: WKWebView,
                 requestMediaCapturePermissionFor origin: WKSecurityOrigin,
                 initiatedByFrame frame: WKFrameInfo,
                 type: WKMediaCaptureType,
                 decisionHandler: @escaping (WKPermissionDecision) -> Void) {
        let isLocal = origin.host == "127.0.0.1" || origin.host == "localhost"
        decisionHandler(isLocal && type == .microphone ? .grant : .deny)
    }

    // MARK: Notifications

    /// Shows a banner through macOS on the page's behalf.
    ///
    /// Authorization is requested lazily, on the first banner, so the app does
    /// not ask for a permission the user may never want. macOS suppresses
    /// banners while the app is frontmost, which is the behaviour a user
    /// expects and matches what the web notification would have done.
    private func deliverNotification(_ payload: [String: Any]) {
        let title = payload["title"] as? String ?? "Dispatch"
        let body = payload["body"] as? String ?? ""
        let id = payload["id"] as? String ?? ""
        let tag = payload["tag"] as? String ?? ""

        // UNUserNotificationCenter is the modern API and the one to use for a
        // released build, but it refuses an ad-hoc signed bundle outright:
        // requestAuthorization returns "Notifications are not allowed for this
        // application" every time, with no prompt the user could accept.
        // Verified by tracing the whole path; the page fires, the handler
        // receives, and macOS declines at the last step.
        //
        // NSUserNotification is deprecated but has no such requirement, so a
        // locally built app can still notify. It is tried second because the
        // modern path should win as soon as the app is properly signed.
        if #available(macOS 10.14, *), Bundle.main.bundleIdentifier != nil {
            // Exactly one of the two paths must run. getNotificationSettings has
            // been observed never calling back for an ad-hoc signed bundle, so
            // without the timeout below a banner could be lost in silence.
            var handled = false
            let once = { (work: () -> Void) in
                guard !handled else { return }
                handled = true
                work()
            }
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) {
                once { Self.deliverLegacy(title: title, body: body, id: id, tag: tag) }
            }

            let center = UNUserNotificationCenter.current()
            center.getNotificationSettings { settings in
                DispatchQueue.main.async {
                if settings.authorizationStatus == .authorized {
                    let content = UNMutableNotificationContent()
                    content.title = title
                    content.body = body
                    content.userInfo = ["jcodeId": payload["id"] as? String ?? "", "jcodeTag": payload["tag"] as? String ?? ""]
                    once {
                        center.add(UNNotificationRequest(
                            identifier: payload["id"] as? String ?? UUID().uuidString,
                            content: content,
                            trigger: nil))
                        Self.note("modern authorized title=\(title)")
                    }
                    return
                }
                if settings.authorizationStatus == .notDetermined {
                    // Ask once. A signed build gets a real prompt; an ad-hoc one
                    // is refused, and the fallback below covers it either way.
                    center.requestAuthorization(options: [.alert, .sound]) { _, _ in }
                }
                once { Self.deliverLegacy(title: title, body: body, id: id, tag: tag) }
                }
            }
            return
        }
        Self.deliverLegacy(title: title, body: body, id: id, tag: tag)
    }

    /// Records a delivery attempt, for when no banner appears.
    ///
    /// There is no callback that reports a suppressed banner, so the log says
    /// which path ran and leaves the rest to the notification settings.
    static func note(_ line: String) {
        let url = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Logs/JcodeManager/notifications.log")
        let text = "\(Date()) \(line)\n"
        if let handle = try? FileHandle(forWritingTo: url) {
            handle.seekToEndOfFile()
            handle.write(text.data(using: .utf8)!)
            try? handle.close()
        } else {
            try? text.write(to: url, atomically: true, encoding: .utf8)
        }
    }

    /// The deprecated delivery path, which works without a Developer ID.
    ///
    /// Routed through NSUserNotificationCenter rather than an `osascript` shell
    /// out: the banner is then attributed to this app rather than to Script
    /// Editor, so it carries the right name and icon.
    ///
    /// Called through the Objective-C runtime rather than the typed Swift API.
    /// `NSUserNotification` is a real, working class on every macOS version this
    /// app targets; it is only its Swift *type* that is marked unavailable for
    /// compile-time reference. Going through `NSClassFromString` and
    /// `perform(_:with:)` never writes that type name down, so nothing here is
    /// a statically deprecated reference and the compiler has nothing to warn
    /// about. This is not a way around the deprecation, it is a way to keep
    /// using the class without pretending the call site itself is deprecated
    /// code (marking the whole function `@available(deprecated:)` instead just
    /// pushes the same warning onto every caller).
    private static func deliverLegacy(title: String, body: String, id: String, tag: String = "") {
        guard let notificationClass = NSClassFromString("NSUserNotification") as? NSObject.Type,
            let centerClass = NSClassFromString("NSUserNotificationCenter") as? NSObject.Type
        else {
            note("legacy unavailable title=\(title)")
            return
        }

        let notification = notificationClass.init()
        notification.setValue(title, forKey: "title")
        notification.setValue(body, forKey: "informativeText")
        // The session this banner is about, carried so a click can open it.
        // userInfo is the only field that survives the trip through the
        // notification centre, and without it a clicked banner had nothing to
        // identify and so did nothing at all.
        notification.setValue(["jcodeId": id, "jcodeTag": tag], forKey: "userInfo")

        let defaultCenterSelector = NSSelectorFromString("defaultUserNotificationCenter")
        guard centerClass.responds(to: defaultCenterSelector),
            let unmanagedCenter = centerClass.perform(defaultCenterSelector)
        else {
            note("legacy center unavailable title=\(title)")
            return
        }
        let center = unmanagedCenter.takeUnretainedValue()

        // A delivered banner is only clickable if someone is listening. The
        // deprecated centre reports clicks to its delegate, and macOS asks the
        // delegate whether to show a banner the app itself is frontmost for.
        center.setValue(legacyDelegate, forKey: "delegate")

        let deliverSelector = NSSelectorFromString("deliverNotification:")
        guard center.responds(to: deliverSelector) else {
            note("legacy deliver unavailable title=\(title)")
            return
        }
        _ = center.perform(deliverSelector, with: notification)

        // Whether it actually arrived is not something the app can observe, so
        // this records what was attempted. Focus, Do Not Disturb, and an
        // unregistered bundle all swallow a banner without an error.
        let delivered = (center.value(forKey: "deliveredNotifications") as? [Any])?.count ?? 0
        note("legacy delivered=\(delivered) title=\(title)")
    }

    /// Shows banners even while the app is frontmost.
    ///
    /// macOS suppresses them by default, which is usually right and wrong here:
    /// a turn finishing is worth seeing while you are reading a different
    /// session in the same window, and a test fired from the app's own menu
    /// would otherwise be invisible and look broken.
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                willPresent notification: UNNotification,
                                withCompletionHandler completionHandler:
                                    @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .list])
    }

    /// Routes a clicked banner back to the page, which knows which session it
    /// belongs to and how to open it.
    func userNotificationCenter(_ center: UNUserNotificationCenter,
                                didReceive response: UNNotificationResponse,
                                withCompletionHandler completionHandler: @escaping () -> Void) {
        let info = response.notification.request.content.userInfo
        let id = info["jcodeId"] as? String ?? ""
        Self.openSession(id: id, tag: info["jcodeTag"] as? String ?? "")
        completionHandler()
    }

    /// Brings the app forward and tells the page which session was clicked.
    ///
    /// Shared by both delivery paths. The page owns the routing, because it is
    /// the side that knows a session id maps to a URL and which pane to open;
    /// the shell only knows a banner was clicked.
    static func openSession(id: String, tag: String = "") {
        DispatchQueue.main.async {
            guard let controller = shared else { return }
            controller.window?.makeKeyAndOrderFront(nil)
            NSApp.activate(ignoringOtherApps: true)
            // Single quotes would break out of the string literal below, and a
            // session id never contains one.
            let escaped = id.replacingOccurrences(of: "'", with: "")
            // The banner's tag too (an Inbox banner's names its message): the page
            // forgets its banners when it reloads, and a click after that still
            // has to open the message.
            let escapedTag = tag.replacingOccurrences(of: "'", with: "").replacingOccurrences(of: "\\", with: "")
            controller.webView.evaluateJavaScript(
                "window.__jcodeNotificationClicked && window.__jcodeNotificationClicked('\(escaped)', '\(escapedTag)')")
        }
    }

    // MARK: Titlebar geometry from the page

    /// Names of the sessions currently running, asked of the page.
    ///
    /// The query runs in the web view rather than in Swift because the bearer
    /// token lives in the page's localStorage; duplicating auth in the shell
    /// would mean a second copy of the credential to keep correct.
    func runningSessions(completion: @escaping ([String]) -> Void) {
        // The body is the async function, not an IIFE inside one:
        // callAsyncJavaScript awaits the script itself, and a self-invoking
        // async function would hand back an unawaited Promise, which fails the
        // cast below and makes every session look idle.
        let script = """
        try {
          const token = window.localStorage.getItem('jcode-manager.token');
          const res = await fetch('/api/v1/sessions?limit=200', {
            headers: token ? { Authorization: 'Bearer ' + token } : {}
          });
          if (!res.ok) return [];
          const body = await res.json();
          // Filtered here rather than by query: a name is `title` or
          // `displayName`, never `name`, so the obvious field yields nothing.
          return (body.items || [])
            .filter((s) => s.state === 'RUNNING')
            .map((s) => s.title || s.displayName || s.sessionId || 'Untitled session');
        } catch (e) {
          return [];
        }
        """

        // A page that never answers must not wedge the quit. Whichever comes
        // first wins, and the guard only ever loses the session list, never the
        // ability to quit.
        var answered = false
        let reply: ([String]) -> Void = { names in
            guard !answered else { return }
            answered = true
            completion(names)
        }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2) { reply([]) }

        webView.callAsyncJavaScript(script, in: nil, in: .page) { result in
            if case .success(let value) = result, let names = value as? [String] {
                reply(names)
            } else {
                reply([])
            }
        }
    }

    /// `<input type="file">` in the page: Import session's "Choose an exported
    /// transcript", attachments. WKWebView shows no picker on its own; without
    /// this delegate method a click on a file input silently did nothing in
    /// the app while working in every browser.
    /// `window.confirm()` from the page. WKWebView has no dialog of its own
    /// and answers "no" when the app does not provide one, so every confirmed
    /// action (Disconnect, Mark all done, Delete schedule) silently did nothing.
    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping (Bool) -> Void) {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: "OK")
        alert.addButton(withTitle: "Cancel")
        if let window = webView.window {
            alert.beginSheetModal(for: window) { completionHandler($0 == .alertFirstButtonReturn) }
        } else {
            completionHandler(alert.runModal() == .alertFirstButtonReturn)
        }
    }

    /// `window.alert()`, for the same reason.
    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo, completionHandler: @escaping () -> Void) {
        let alert = NSAlert()
        alert.messageText = message
        alert.addButton(withTitle: "OK")
        if let window = webView.window {
            alert.beginSheetModal(for: window) { _ in completionHandler() }
        } else {
            alert.runModal()
            completionHandler()
        }
    }

    func webView(_ webView: WKWebView, runOpenPanelWith parameters: WKOpenPanelParameters,
                 initiatedByFrame frame: WKFrameInfo,
                 completionHandler: @escaping ([URL]?) -> Void) {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = parameters.allowsDirectories
        panel.allowsMultipleSelection = parameters.allowsMultipleSelection
        panel.resolvesAliases = true
        if let window = webView.window {
            panel.beginSheetModal(for: window) { response in
                completionHandler(response == .OK ? panel.urls : nil)
            }
        } else {
            completionHandler(panel.runModal() == .OK ? panel.urls : nil)
        }
    }

    func userContentController(_ controller: WKUserContentController,
                               didReceive message: WKScriptMessage) {
        if message.name == "notify" {
            deliverNotification(message.body as? [String: Any] ?? [:])
            return
        }
        if message.name == "callAudio" {
            let on = (message.body as? [String: Any])?["on"] as? Bool ?? false
            DispatchQueue.main.async { on ? CallAudio.shared.start() : CallAudio.shared.stop() }
            return
        }
        if message.name == "petChat" {
            let voice = (message.body as? [String: Any])?["voice"] as? Bool ?? false
            FloatingPetPanel.shared.openChat(voice: voice)
            return
        }
        if message.name == "petBubble" {
            let text = (message.body as? [String: Any])?["text"] as? String ?? ""
            if !text.isEmpty {
                if !FloatingPetPanel.shared.isVisible { FloatingPetPanel.shared.show() }
                FloatingPetPanel.shared.setState(recording: true, bubble: String(text.prefix(400)))
            }
            return
        }
        if message.name == "meetingState" {
            let body = message.body as? [String: Any] ?? [:]
            let rec = body["recording"] as? Bool ?? false
            CallWatcher.shared.dispatchRecording = rec
            MeetingBar.shared.update(recording: rec, title: body["title"] as? String ?? "")
            FloatingPetPanel.shared.setState(recording: rec, bubble: nil)
            return
        }
        if message.name == "relaunch" {
            // The update may have renamed the bundle (Work Manager.app →
            // Dispatch.app, beside it): open whichever is there now.
            var app = Bundle.main.bundlePath
            if !FileManager.default.fileExists(atPath: app) {
                let renamed = (app as NSString).deletingLastPathComponent + "/Dispatch.app"
                if FileManager.default.fileExists(atPath: renamed) { app = renamed }
            }
            Self.note("relaunch: restarting into the updated app at \(app)")
            // A detached shell waits for this process to exit, then opens the
            // app again (now the new bundle on disk).
            let pid = ProcessInfo.processInfo.processIdentifier
            let sh = Process()
            sh.executableURL = URL(fileURLWithPath: "/bin/sh")
            sh.arguments = ["-c", "while kill -0 \(pid) 2>/dev/null; do sleep 0.2; done; sleep 0.5; /usr/bin/open \"$0\"", app]
            try? sh.run()
            (NSApp.delegate as? AppDelegate)?.quitWithoutAsking()
            return
        }
        if message.name == "appIcon" {
            // A data: PNG only, and bounded: this sets the Dock icon, nothing else.
            guard let body = message.body as? [String: Any],
                  let png = body["png"] as? String,
                  png.hasPrefix("data:image/png;base64,"), png.count < 4_000_000,
                  let data = Data(base64Encoded: String(png.dropFirst("data:image/png;base64,".count))),
                  let image = NSImage(data: data)
            else { return }
            NSApp.applicationIconImage = image
            return
        }
        if message.name == "chooseFolder" {
            let start = (message.body as? [String: Any])?["start"] as? String ?? ""
            let panel = NSOpenPanel()
            panel.canChooseFiles = false
            panel.canChooseDirectories = true
            panel.canCreateDirectories = true
            panel.allowsMultipleSelection = false
            panel.prompt = "Choose"
            panel.message = "Choose the folder this agent works in"
            if start.hasPrefix("/") { panel.directoryURL = URL(fileURLWithPath: start) }
            let done: (String) -> Void = { path in
                // JSON-encoded, so a quote or backslash in a folder name cannot break out of the script.
                let data = (try? JSONSerialization.data(withJSONObject: [path])) ?? Data("[\"\"]".utf8)
                let arr = String(data: data, encoding: .utf8) ?? "[\"\"]"
                message.webView?.evaluateJavaScript("window.__dispatchFolderChosen && window.__dispatchFolderChosen(\(arr)[0])")
            }
            if let window = message.webView?.window {
                panel.beginSheetModal(for: window) { response in done(response == .OK ? (panel.url?.path ?? "") : "") }
            } else {
                done(panel.runModal() == .OK ? (panel.url?.path ?? "") : "")
            }
            return
        }
        if message.name == "openPath" {
            guard let body = message.body as? [String: Any],
                  let path = body["path"] as? String, path.hasPrefix("/")
            else {
                Self.note("openPath: refused a message without an absolute path: \(message.body)")
                return
            }
            var isDir: ObjCBool = false
            let standard = (path as NSString).standardizingPath
            guard FileManager.default.fileExists(atPath: standard, isDirectory: &isDir), isDir.boolValue
            else {
                Self.note("openPath: \(standard) is not an existing folder")
                return
            }
            Self.note("openPath: opening \(standard) in \(body["app"] as? String ?? "Finder")")
            let folder = URL(fileURLWithPath: standard)
            // "Open in" (ROADMAP S6): a fixed list of apps by bundle id, never
            // a name or path from the page, so this cannot launch arbitrary
            // programs. An app that is not installed is simply skipped.
            let bundles = Self.openInApps
            if let app = body["app"] as? String, let bundle = bundles[app],
               let appURL = NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundle) {
                NSWorkspace.shared.open([folder], withApplicationAt: appURL,
                                        configuration: NSWorkspace.OpenConfiguration())
            } else {
                NSWorkspace.shared.activateFileViewerSelecting([folder])
            }
            return
        }
        if message.name == "whatsapp" {
            // The page asks to show, hide or forget the WhatsApp window. Nothing else: it cannot make the window act.
            let action = (message.body as? [String: Any])?["action"] as? String ?? ""
            DispatchQueue.main.async {
                switch action {
                case "show": WhatsAppWindow.shared.show()
                case "start": WhatsAppWindow.shared.startQuietly()
                case "stop": WhatsAppWindow.shared.stop()
                case "loadOlder":
                    // The person pressed "Load older messages" for one chat: it opens that chat and scrolls it up, slowly, and stops.
                    let b = message.body as? [String: Any]
                    WhatsAppWindow.shared.loadOlder(chat: b?["chat"] as? String ?? "", count: b?["count"] as? Int ?? 0, page: message.webView)
                case "cancelOlder": WhatsAppWindow.shared.cancelOlder(reason: "stopped")
                case "forget":
                    WhatsAppWindow.shared.forget {
                        message.webView?.evaluateJavaScript("window.dispatchEvent(new Event('whatsapp-forgotten'))")
                    }
                default: break
                }
            }
            return
        }
        if message.name == "openApps" {
            // Which "Open in" apps are installed, so the menu offers only those.
            let bundles = Self.openInApps
            let installed = bundles.compactMap { key, bundle in
                NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundle) == nil ? nil : key
            }
            let json = installed.map { "\"\($0)\"" }.joined(separator: ",")
            message.webView?.evaluateJavaScript("window.__openApps = [\(json)]; window.dispatchEvent(new Event('openapps'));")
            return
        }
        guard message.name == "titlebar",
              let body = message.body as? [String: Any],
              let height = body["height"] as? Double,
              let rects = body["rects"] as? [[String: Any]]
        else { return }

        headerHeight = max(28, CGFloat(height))
        layoutDragView()
        // AppKit resets the traffic lights to their stock frame on window
        // resize and on zoom/full-screen transitions, and there is no
        // notification for it. Riding the bridge's own polling interval is
        // what keeps the offset from silently reverting after either.
        layoutTrafficLights()

        // CSS pixels are top-left origin and the strip is bottom-left origin,
        // so y is flipped into the strip's own coordinates.
        dragView.passthroughRects = rects.compactMap { rect in
            guard let x = rect["x"] as? Double, let y = rect["y"] as? Double,
                  let width = rect["width"] as? Double, let height = rect["height"] as? Double
            else { return nil }
            return NSRect(x: x,
                          y: self.headerHeight - y - height,
                          width: width,
                          height: height)
        }
    }
}

// MARK: - Application

final class AppDelegate: NSObject, NSApplicationDelegate, NSWindowDelegate {
    private let server = ServerProcess()
    private var controller: MainWindowController?
    /// Set once the user has answered the quit prompt, so the confirmed quit
    /// does not ask a second time on its way out.
    private var quitConfirmed = false

    func applicationDidFinishLaunching(_ notification: Notification) {
        // Updated from a version that predates the rename: that version's
        // updater kept the old folder name. Move to Dispatch.app and start
        // again from there, once, before the server binds the port.
        if Self.renameLegacyBundle() { return }
        NSApp.setActivationPolicy(.regular)
        buildMenu()

        do {
            try server.start()
        } catch {
            fail(with: error.localizedDescription)
            return
        }

        // Health checking blocks, so it runs off the main thread while the
        // dock icon is already visible.
        DispatchQueue.global(qos: .userInitiated).async { [server] in
            let result = server.waitUntilHealthy()
            // Asked before the window exists, because one of the answers is
            // that this build must not open one. See checkVersion.
            let verdict = (try? Self.checkVersion(baseURL: server.baseURL)) ?? .ok
            DispatchQueue.main.async {
                if case .refused(let message) = verdict {
                    self.fail(with: message)
                    return
                }
                switch result {
                case .success:
                    let controller = MainWindowController(url: server.baseURL)
                    self.controller = controller
                    // So the red button asks before it closes; see
                    // windowShouldClose. NSWindowController sets itself as the
                    // window's delegate by default, which would swallow this.
                    controller.window?.delegate = self
                    controller.showWindow(nil)
                    NSApp.activate(ignoringOtherApps: true)
                    MeetingBar.shared.install()
                    FloatingPetPanel.shared.base = self.server.baseURL
                    WhatsAppWindow.shared.base = self.server.baseURL
                    WhatsAppWindow.shared.resumeIfConnected()
                    if FloatingPetPanel.wanted { FloatingPetPanel.shared.show() }
                    FloatingPetPanel.shared.attachDesk()
                    PetDevice.shared.resumeIfWanted()
                    CallWatcher.shared.start()
                    // Hold Fn (or double-tap) to dictate in any app.
                    FnDictation.shared.baseURL = self.server.baseURL
                    FnDictation.shared.start()
                case .failure(let error):
                    self.fail(with: error.localizedDescription)
                }
            }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        server.stop()
    }

    /// What the server thinks of this build.
    enum VersionVerdict {
        case ok
        /// Too old to run. The app says why and quits rather than opening.
        case refused(String)
    }

    /**
     Ask the server whether this build may run, before opening a window.

     The order matters. A build the server refuses must not get as far as
     showing a transcript and then failing somewhere unpredictable; the honest
     moment to stop is before anything is on screen. Warnings are left to the
     page, which can show them without taking the app away.

     Any failure here resolves to `.ok`. This runs against a server this app
     just started on loopback, so a failure means the endpoint is missing or
     the answer was malformed, and neither is a reason to refuse someone their
     application.
     */
    static func checkVersion(baseURL: URL) throws -> VersionVerdict {
        let version = Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? ""
        var components = URLComponents(url: baseURL.appendingPathComponent("api/v1/app-version"),
                                       resolvingAgainstBaseURL: false)
        components?.queryItems = [URLQueryItem(name: "version", value: version)]
        guard let url = components?.url else { return .ok }

        var request = URLRequest(url: url)
        request.timeoutInterval = 5

        // Synchronous on purpose: this already runs off the main thread,
        // between the health check and the window, and the whole point is that
        // the window does not open until the answer is in.
        let semaphore = DispatchSemaphore(value: 0)
        var payload: Data?
        URLSession.shared.dataTask(with: request) { data, _, _ in
            payload = data
            semaphore.signal()
        }.resume()
        _ = semaphore.wait(timeout: .now() + 6)

        guard let payload,
              let json = try? JSONSerialization.jsonObject(with: payload) as? [String: Any],
              let status = json["status"] as? String
        else { return .ok }

        guard status == "unsupported" else { return .ok }
        let message = json["message"] as? String
            ?? "This version of Dispatch is too old to run against this server."
        let download = json["downloadUrl"] as? String
        return .refused(download.map { "\(message)\n\n\($0)" } ?? message)
    }

    /// Quitting is confirmed, and says what is still running.
    ///
    /// Renames "Work Manager.app" to "Dispatch.app" beside it and relaunches.
    /// Returns true when this process is about to exit for that.
    static func renameLegacyBundle() -> Bool {
        let path = Bundle.main.bundlePath
        guard (path as NSString).lastPathComponent == "Work Manager.app" else { return false }
        let target = ((path as NSString).deletingLastPathComponent as NSString).appendingPathComponent("Dispatch.app")
        let fm = FileManager.default
        guard !fm.fileExists(atPath: target) else { return false }
        do {
            try fm.moveItem(atPath: path, toPath: target)
        } catch {
            MainWindowController.note("rename: could not move to Dispatch.app: \(error)")
            return false
        }
        MainWindowController.note("rename: moved to \(target); relaunching")
        let pid = ProcessInfo.processInfo.processIdentifier
        let sh = Process()
        sh.executableURL = URL(fileURLWithPath: "/bin/sh")
        sh.arguments = ["-c", "while kill -0 \(pid) 2>/dev/null; do sleep 0.2; done; sleep 0.5; /usr/bin/open \"$0\"", target]
        try? sh.run()
        exit(0)
    }

    /// Closing the Manager never stops a jcode session, but it does take away
    /// the only place the user can see them, so an accidental ⌘Q is worth one
    /// question. The check is asynchronous because the running set is read from
    /// the page, so the reply is deferred and delivered later.
    /// Quit now, without the "agents are running" question (a restart the
    /// user asked for, to install an update).
    func quitWithoutAsking() {
        quitConfirmed = true
        NSApp.terminate(nil)
    }

    func applicationShouldTerminate(_ sender: NSApplication) -> NSApplication.TerminateReply {
        guard !quitConfirmed, let controller else { return .terminateNow }

        confirmQuit(controller: controller) { quit in
            self.quitConfirmed = quit
            NSApp.reply(toApplicationShouldTerminate: quit)
        }
        return .terminateLater
    }

    /**
     Asks the quit question, against the window it is about.

     Shared by ⌘Q and the red close button so the two cannot drift apart: one
     of them silently skipping the warning is exactly the bug this had.

     Presented as a sheet on the window rather than as a free-floating alert.
     A modal with no parent is what appeared after the window had already gone,
     which read as "the app closed and then asked", because that is what
     happened.
     */
    private func confirmQuit(controller: MainWindowController,
                             answer: @escaping (Bool) -> Void) {
        controller.runningSessions { names in
            let alert = NSAlert()
            alert.alertStyle = .warning
            alert.messageText = "Quit Dispatch?"

            if names.isEmpty {
                alert.informativeText = "No agents are running."
            } else {
                let shown = names.prefix(8).map { "  • \($0)" }.joined(separator: "\n")
                let more = names.count > 8 ? "\n  … and \(names.count - 8) more" : ""
                alert.informativeText = """
                \(names.count) agent\(names.count == 1 ? " is" : "s are") still running:

                \(shown)\(more)

                They keep running in jcode after the Manager quits; you just \
                will not be able to watch them here.
                """
            }

            alert.addButton(withTitle: "Quit")
            alert.addButton(withTitle: "Cancel")

            // Cancel is the safer answer, so Escape and Return both land on it
            // rather than on the destructive one.
            alert.buttons.last?.keyEquivalent = "\u{1b}"

            if let window = controller.window, window.isVisible {
                alert.beginSheetModal(for: window) { response in
                    answer(response == .alertFirstButtonReturn)
                }
            } else {
                // No window to hang it on, which is the ⌘Q-from-the-Dock case.
                answer(alert.runModal() == .alertFirstButtonReturn)
            }
        }
    }

    /**
     Full screen changes where the traffic lights live, so both sides are told.

     AppKit moves them into an auto-hiding overlay titlebar it owns, which is
     why the window controller stops offsetting them, and why the page must
     stop reserving a gutter for buttons that are no longer sitting in its
     header. There is no polling for this: the two notifications are exact, and
     the transition animates, so the layout is settled by the time they arrive.
     */
    /**
     Re-place the traffic lights as the window resizes.

     Their position is measured from the content view's height, and while a
     resize is in flight AppKit is also moving them for its own reasons. The
     page's bridge already re-ran the layout, but only on its one-second tick,
     so dragging a window edge left them visibly adrift for up to a second at a
     time: the reported offset from the window's top alternated between the
     intended 17pt and the full height of the window.

     This fires for every step of a live drag, so the correction lands in the
     same frame as the resize rather than a beat later.
     */
    func windowDidResize(_ notification: Notification) {
        controller?.relayoutChrome()
    }

    func windowDidEnterFullScreen(_ notification: Notification) {
        controller?.setFullScreen(true)
    }

    func windowDidExitFullScreen(_ notification: Notification) {
        controller?.setFullScreen(false)
    }

    /**
     The red button asks the same question, before anything closes.

     `applicationShouldTerminateAfterLastWindowClosed` returning true meant the
     close button destroyed the window and *then* the app asked whether to
     quit: the window was already gone by the time the alert appeared, so the
     warning arrived after the thing it was warning about. Deciding here, while
     the window is still on screen, is the only ordering that makes the
     question mean anything.
     */
    func windowShouldClose(_ sender: NSWindow) -> Bool {
        guard !quitConfirmed, let controller, sender === controller.window else { return true }

        confirmQuit(controller: controller) { quit in
            guard quit else { return }
            self.quitConfirmed = true
            // Terminate rather than close: this app has one window, and leaving
            // a server running behind a closed window is not what "close" means
            // here. applicationShouldTerminate sees quitConfirmed and does not
            // ask twice.
            NSApp.terminate(nil)
        }
        // Never close on this pass. The sheet's answer decides, and a confirmed
        // quit tears the window down with the app.
        return false
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }

    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        if !flag { controller?.showWindow(nil) }
        return true
    }

    /// dispatch://<path>: back from a sign-in in the browser (Google, Slack,
    /// Teams), or any link meant for the app. Brings the window forward and
    /// opens the path in it (dispatch://inbox -> the Inbox).
    func application(_ application: NSApplication, open urls: [URL]) {
        guard let url = urls.first(where: { $0.scheme == "dispatch" }) else { return }
        NSApp.activate(ignoringOtherApps: true)
        controller?.showWindow(nil)
        controller?.window?.makeKeyAndOrderFront(nil)
        var path = (url.host ?? "") + url.path
        if path.isEmpty { return }
        if !path.hasPrefix("/") { path = "/" + path }
        let safe = path.unicodeScalars.allSatisfy { CharacterSet.alphanumerics.contains($0) || "/-_".unicodeScalars.contains($0) }
        guard safe else { return }
        controller?.webView.evaluateJavaScript("window.__dispatchOpen ? window.__dispatchOpen('\(path)') : (location.pathname = '\(path)')")
    }

    private func fail(with message: String) {
        let alert = NSAlert()
        alert.alertStyle = .critical
        alert.messageText = "Dispatch could not start"
        alert.informativeText = message
        alert.addButton(withTitle: "Show Log")
        alert.addButton(withTitle: "Quit")
        if alert.runModal() == .alertFirstButtonReturn {
            NSWorkspace.shared.selectFile(server.logURL.path, inFileViewerRootedAtPath: "")
        }
        quitConfirmed = true
        server.stop()
        NSApp.terminate(nil)
    }

    // MARK: Menu

    @objc private func toggleFnDictation(_ sender: NSMenuItem) {
        FnDictation.shared.enabled.toggle()
        sender.state = FnDictation.shared.enabled ? .on : .off
        if FnDictation.shared.enabled && !FnDictation.shared.trusted {
            let a = NSAlert()
            a.messageText = "Allow Dispatch to dictate in other apps"
            a.informativeText = "System Settings → Privacy & Security → Accessibility → turn on Dispatch. Then reopen Dispatch, hold Fn to talk, or double-tap Fn for hands-free."
            a.addButton(withTitle: "Open Settings")
            a.addButton(withTitle: "Later")
            if a.runModal() == .alertFirstButtonReturn,
               let u = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility") {
                NSWorkspace.shared.open(u)
            }
        }
    }

    @objc private func reload() { controller?.reload() }

    // Text size, as in a browser: ⌘+ / ⌘− / ⌘0, kept between launches.
    @objc private func zoomIn() { controller?.setZoom(by: 0.1) }
    @objc private func zoomOut() { controller?.setZoom(by: -0.1) }
    @objc private func actualSize() { controller?.setZoom(to: 1) }

    @objc private func openInBrowser() {
        NSWorkspace.shared.open(server.baseURL)
    }

    /// Sends a test banner, so "are notifications working" is answerable.
    ///
    /// A notification can be dropped for reasons the app cannot see: Focus or
    /// Do Not Disturb suppresses it silently, and an unsigned build is refused
    /// by the modern API without a prompt. One menu item beats guessing, and
    /// the attempt is recorded in Logs/JcodeManager/notifications.log so the
    /// path taken is visible even when nothing appears on screen.
    @objc private func testNotification() {
        controller?.webView.evaluateJavaScript(
            "new Notification('Dispatch', { body: 'Notifications are working.' })")
    }

    @objc private func appUndo() { pageUndo("undo") }
    @objc private func appRedo() { pageUndo("redo") }

    /// Asks the page to undo its last action (window.__wmUndo answers
    /// whether it did); if not, the web view's own text undo runs.
    private func pageUndo(_ kind: String) {
        guard let webView = controller?.webView else { return }
        webView.evaluateJavaScript("window.__wmUndo ? window.__wmUndo('\(kind)') : false") { result, _ in
            if (result as? Bool) == true { return }
            NSApp.sendAction(Selector(("\(kind):")), to: nil, from: nil)
        }
    }

    @objc private func openLog() {
        NSWorkspace.shared.selectFile(server.logURL.path, inFileViewerRootedAtPath: "")
    }

    private func buildMenu() {
        let main = NSMenu()

        let appItem = NSMenuItem()
        let appMenu = NSMenu()
        appMenu.addItem(withTitle: "About Dispatch",
                        action: #selector(NSApplication.orderFrontStandardAboutPanel(_:)), keyEquivalent: "")
        appMenu.addItem(.separator())
        appMenu.addItem(withTitle: "Hide Dispatch",
                        action: #selector(NSApplication.hide(_:)), keyEquivalent: "h")
        appMenu.addItem(withTitle: "Quit Dispatch",
                        action: #selector(NSApplication.terminate(_:)), keyEquivalent: "q")
        appItem.submenu = appMenu
        main.addItem(appItem)

        let editItem = NSMenuItem()
        let edit = NSMenu(title: "Edit")
        // The page's undo first (a message marked done, a sender muted);
        // text undo when you are typing or the page has nothing to undo.
        edit.addItem(withTitle: "Undo", action: #selector(appUndo), keyEquivalent: "z")
        edit.addItem(withTitle: "Redo", action: #selector(appRedo), keyEquivalent: "Z")
        edit.addItem(.separator())
        edit.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        editItem.submenu = edit
        main.addItem(editItem)

        let viewItem = NSMenuItem()
        let view = NSMenu(title: "View")
        view.addItem(withTitle: "Reload", action: #selector(reload), keyEquivalent: "r")
        view.addItem(.separator())
        view.addItem(withTitle: "Actual Size", action: #selector(actualSize), keyEquivalent: "0")
        view.addItem(withTitle: "Zoom In", action: #selector(zoomIn), keyEquivalent: "=")
        // ⌘+ on most keyboards is ⌘⇧=; both zoom in, as in Safari.
        let zoomInPlus = NSMenuItem(title: "Zoom In", action: #selector(zoomIn), keyEquivalent: "+")
        zoomInPlus.isAlternate = false
        zoomInPlus.isHidden = true
        zoomInPlus.allowsKeyEquivalentWhenHidden = true
        view.addItem(zoomInPlus)
        view.addItem(withTitle: "Zoom Out", action: #selector(zoomOut), keyEquivalent: "-")
        view.addItem(.separator())
        let fn = NSMenuItem(title: "Fn Dictation (hold Fn, or double-tap)", action: #selector(toggleFnDictation(_:)), keyEquivalent: "")
        fn.state = FnDictation.shared.enabled ? .on : .off
        view.addItem(fn)
        view.addItem(.separator())
        // ⌃⌘F, the macOS standard: ⌘F is the page's Find (in the part of
        // the window you are in), and a menu key would take it first.
        let fullScreen = NSMenuItem(title: "Enter Full Screen",
                                    action: #selector(NSWindow.toggleFullScreen(_:)), keyEquivalent: "f")
        fullScreen.keyEquivalentModifierMask = [.command, .control]
        view.addItem(fullScreen)
        view.addItem(.separator())
        view.addItem(withTitle: "Open in Browser", action: #selector(openInBrowser), keyEquivalent: "b")
        view.addItem(withTitle: "Show Server Log", action: #selector(openLog), keyEquivalent: "l")
        view.addItem(withTitle: "Test Notification", action: #selector(testNotification), keyEquivalent: "")
        viewItem.submenu = view
        main.addItem(viewItem)

        let windowItem = NSMenuItem()
        let window = NSMenu(title: "Window")
        window.addItem(withTitle: "Minimize", action: #selector(NSWindow.miniaturize(_:)), keyEquivalent: "m")
        window.addItem(withTitle: "Zoom", action: #selector(NSWindow.performZoom(_:)), keyEquivalent: "")
        // ⇧⌘W, not ⌘W: ⌘W closes the current session tab (ROADMAP T1), as in
        // a browser. A menu key equivalent is taken before the web view sees
        // the keystroke, so leaving ⌘W here would close the whole window.
        let closeWindow = NSMenuItem(title: "Close Window",
                                     action: #selector(NSWindow.performClose(_:)), keyEquivalent: "w")
        closeWindow.keyEquivalentModifierMask = [.command, .shift]
        window.addItem(closeWindow)
        windowItem.submenu = window
        main.addItem(windowItem)
        NSApp.windowsMenu = window

        NSApp.mainMenu = main
    }
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.run()


// MARK: Menu bar: meetings and notes from anywhere

/**
 The Dispatch item in the macOS menu bar (docs/MEETINGS_PLAN.md, M2).

 Take meeting notes or a voice note without finding the window: the page
 opens the recorder (it owns transcription and saving); this only brings the
 window forward and asks it. While recording, the icon turns into a red dot
 with a timer, and the menu offers to show the notes. The page reports
 recording state through the `meetingState` message.
 */
final class MeetingBar: NSObject {
    static let shared = MeetingBar()
    private var item: NSStatusItem?
    private var recording = false
    private var title = ""
    private var since = Date()
    private var timer: Timer?

    func install() {
        guard item == nil else { return }
        let it = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        item = it
        it.button?.toolTip = "Dispatch: take notes"
        render()
        rebuildMenu()
    }

    func update(recording now: Bool, title t: String) {
        DispatchQueue.main.async {
            if now && !self.recording { self.since = Date() }
            self.recording = now
            self.title = t
            self.timer?.invalidate()
            if now {
                self.timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in self?.render() }
            }
            self.render()
            self.rebuildMenu()
        }
    }

    private func render() {
        guard let button = item?.button else { return }
        if recording {
            let s = Int(Date().timeIntervalSince(since))
            let clock = s >= 3600 ? String(format: "%d:%02d:%02d", s / 3600, (s % 3600) / 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
            button.image = NSImage(systemSymbolName: "record.circle.fill", accessibilityDescription: "Recording")
            button.contentTintColor = .systemRed
            button.title = " " + clock
        } else {
            let img = NSImage(systemSymbolName: "waveform", accessibilityDescription: "Dispatch")
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = nil
            button.title = ""
        }
        button.imagePosition = .imageLeading
    }

    /// The menu follows the desk pet's link ("Desk pet (connected)").
    func refreshMenu() { rebuildMenu() }

    private func rebuildMenu() {
        let menu = NSMenu()
        if recording {
            let head = NSMenuItem(title: title.isEmpty ? "Recording" : title, action: nil, keyEquivalent: "")
            head.isEnabled = false
            menu.addItem(head)
            menu.addItem(entry("Show notes", #selector(showNotes)))
        } else {
            // One way in: it starts at once; a call or a note to self is
            // worked out from what is said.
            menu.addItem(entry("New recording", #selector(takeMeeting)))
        }
        menu.addItem(.separator())
        menu.addItem(entry("Today's brief", #selector(showBrief)))
        menu.addItem(entry("Ask Dispatch…", #selector(ask)))
        menu.addItem(entry("Talk to Dispatch", #selector(talk)))
        menu.addItem(entry("Open Dispatch", #selector(openApp)))
        menu.addItem(.separator())
        let petItem = entry("Floating pet", #selector(togglePet))
        petItem.state = FloatingPetPanel.shared.isVisible ? .on : .off
        menu.addItem(petItem)
        let deskItem = entry(PetDevice.shared.connected ? "Desk pet (connected)" : "Desk pet", #selector(toggleDeskPet))
        deskItem.state = PetDevice.wanted ? .on : .off
        menu.addItem(deskItem)
        item?.menu = menu
    }

    private func entry(_ title: String, _ action: Selector) -> NSMenuItem {
        let m = NSMenuItem(title: title, action: action, keyEquivalent: "")
        m.target = self
        return m
    }

    /// Run a line of the page's script without bringing the window forward
    /// (recording from the pet: you stay where you are, the call or the pet).
    func quiet(_ js: String) {
        MainWindowController.shared?.webView.evaluateJavaScript(js)
    }

    /// Bring the window forward and run a line of the page's script.
    private func page(_ js: String) {
        guard let controller = MainWindowController.shared else { return }
        controller.window?.makeKeyAndOrderFront(nil)
        NSApp.activate(ignoringOtherApps: true)
        controller.webView.evaluateJavaScript(js)
    }

    @objc private func takeMeeting() { page("window.__dispatchMeeting && window.__dispatchMeeting('meeting')") }
    @objc private func takeNote() { page("window.__dispatchMeeting && window.__dispatchMeeting('note')") }
    @objc private func showNotes() { page("window.__dispatchMeeting && window.__dispatchMeeting('show')") }
    @objc private func showBrief() { page("window.__dispatchMeeting && window.__dispatchMeeting('brief')") }
    @objc private func ask() { FloatingPetPanel.shared.openChat(voice: false) }
    @objc private func talk() { FloatingPetPanel.shared.openChat(voice: true) }
    @objc private func openApp() { page("void 0") }
    /// One Inbox message in the main window (from the pet's news card).
    func openInboxItem(_ json: String) {
        page("(function(d){ window.__openInboxItem && window.__openInboxItem(d.id, d.then); })(\(json))")
    }
    /// One agent session in the main window (from the pet's Sent tab). The id is passed as
    /// JSON, never spliced into the script.
    func openSession(_ json: String) {
        page("(function(d){ window.__openSession && window.__openSession(d.id); })(\(json))")
    }
    @objc private func togglePet() {
        FloatingPetPanel.shared.toggle()
        rebuildMenu()
    }
    /// The desk pet (a board over Bluetooth). macOS asks for Bluetooth the first time this is switched on.
    @objc private func toggleDeskPet() {
        PetDevice.shared.setEnabled(!PetDevice.wanted)
        rebuildMenu()
    }

    /// The pet's menu goes through the same doors as the menu bar's.
    /// A calendar meeting from the pet: notes start with its title and
    /// attendees (the page gets them as JSON).
    func startCalendarMeeting(_ event: [String: Any]) {
        guard let data = try? JSONSerialization.data(withJSONObject: event),
              let json = String(data: data, encoding: .utf8) else { return takeMeeting() }
        page("window.__dispatchMeeting && window.__dispatchMeeting('meeting', \(json))")
    }

    func perform(_ action: String) {
        switch action {
        case "meeting": takeMeeting()
        case "note": takeNote()
        case "show": showNotes()
        case "brief": showBrief()
        case "ask": ask()
        default: openApp()
        }
    }
}

// MARK: Floating pet

/**
 The pet outside the window (docs/MEETINGS_PLAN.md, M2b): a small borderless
 panel that floats over every app and Space, never takes focus from the call,
 and can be dragged anywhere (its place is remembered). It loads the page with
 ?pet=1 (FloatingPet.tsx), which asks for actions through the `pet` handler;
 recording state and bubbles come back through window.__petState.
 */
/// A borderless panel that can take clicks (borderless windows refuse key
/// status, so the web view inside never saw the first click).

// MARK: - Looking at the screen (the pet's "Look at my screen")

/// What is on the screen right now, as text: the front app, its window title and
/// the words macOS reads off the display. Taken only when the person sends a
/// question with "Look at my screen" on. Nothing is kept: no image is written to
/// disk and no text is stored here. The text goes to the assistant in that one
/// question. Dispatch's own windows are left out (the pet sees them already).
///
/// Needs Screen Recording permission. Without it this asks nothing and shows
/// nothing: it reports `needsPermission` so the pet can say what to do.
enum ScreenLook {
    static var allowed: Bool { CGPreflightScreenCaptureAccess() }

    /// Asks macOS for the permission (shows its prompt the first time).
    static func request() -> Bool { CGRequestScreenCaptureAccess() }

    static func look(completion: @escaping ([String: Any]) -> Void) {
        guard allowed else {
            completion(["ok": false, "needsPermission": true])
            return
        }
        let front = NSWorkspace.shared.frontmostApplication
        let mine = ProcessInfo.processInfo.processIdentifier
        // The front app that is not Dispatch: when Dispatch itself is in front,
        // the person means what is behind the pet, so take the next window down.
        let options: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
        let infos = (CGWindowListCopyWindowInfo(options, kCGNullWindowID) as? [[String: Any]]) ?? []
        var target: [String: Any]?
        for w in infos {
            let layer = w[kCGWindowLayer as String] as? Int ?? 0
            let pid = w[kCGWindowOwnerPID as String] as? Int32 ?? 0
            let b = w[kCGWindowBounds as String] as? [String: Double] ?? [:]
            if layer == 0, pid != mine, (b["Width"] ?? 0) > 200, (b["Height"] ?? 0) > 150 {
                target = w
                break
            }
        }
        guard let t = target, let id = t[kCGWindowNumber as String] as? CGWindowID else {
            completion(["ok": false, "error": "No other window is open to look at."])
            return
        }
        let app = t[kCGWindowOwnerName as String] as? String ?? front?.localizedName ?? ""
        let title = t[kCGWindowName as String] as? String ?? ""
        // Just that window, not the whole desktop: whatever else is open (a
        // password manager, a chat) is not read.
        guard let image = CGWindowListCreateImage(.null, .optionIncludingWindow, id, [.boundsIgnoreFraming, .bestResolution]) else {
            completion(["ok": false, "error": "Could not read that window."])
            return
        }
        let request = VNRecognizeTextRequest { req, err in
            let lines = (req.results as? [VNRecognizedTextObservation] ?? [])
                .compactMap { $0.topCandidates(1).first?.string }
            var text = lines.joined(separator: "\n")
            let cap = 12000
            var cut = false
            if text.count > cap { text = String(text.prefix(cap)); cut = true }
            completion(["ok": true, "app": app, "title": title, "text": text, "truncated": cut, "lines": lines.count])
        }
        request.recognitionLevel = .accurate
        request.usesLanguageCorrection = true
        DispatchQueue.global(qos: .userInitiated).async {
            do { try VNImageRequestHandler(cgImage: image, options: [:]).perform([request]) }
            catch { completion(["ok": false, "error": "Could not read the text on screen."]) }
        }
    }
}

final class PetPanel: NSPanel {
    override var canBecomeKey: Bool { true }
}

/// The web view takes the first click even when the panel is not key.
final class FirstClickWebView: WKWebView {
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
    /// A transparent web view would otherwise let macOS drag the whole window from a press on it, on top of the
    /// page's own drag: the pet then moved twice as far as the cursor and ran away from it.
    override var mouseDownCanMoveWindow: Bool { false }
}

final class FloatingPetPanel: NSObject, WKScriptMessageHandler, WKScriptMessageHandlerWithReply, WKUIDelegate {
    static let shared = FloatingPetPanel()
    static let wantedKey = "floatingPetShown"
    static var wanted: Bool {
        get { UserDefaults.standard.object(forKey: wantedKey) as? Bool ?? true }
        set { UserDefaults.standard.set(newValue, forKey: wantedKey) }
    }
    var base: URL?
    private var panel: NSPanel?
    private var web: WKWebView?
    private var recording = false
    /// The size the panel was last given ("small", "open", "news", "chat") and the side popups open on.
    private var kind = "small"
    private var side = PetGeometry.Side.right
    /// A drag in progress: where the cursor and the panel were when the press began.
    private var drag: (mouse: NSPoint, origin: NSPoint)?

    var isVisible: Bool { panel?.isVisible ?? false }

    func toggle() {
        if isVisible {
            panel?.orderOut(nil)
            Self.wanted = false
        } else {
            show()
            Self.wanted = true
        }
    }

    func show() {
        if panel == nil { build() }
        panel?.orderFrontRegardless()
    }

    private func build() {
        guard let base else { return }
        let size = Self.small
        let p = PetPanel(contentRect: NSRect(origin: .zero, size: size),
                        styleMask: [.borderless, .nonactivatingPanel],
                        backing: .buffered, defer: false)
        p.isFloatingPanel = true
        p.level = .floating
        p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary]
        p.backgroundColor = .clear
        p.isOpaque = false
        p.hasShadow = false
        // Moved only by the pet's own drag (see "drag-start" and "move"), never by macOS dragging the background too.
        p.isMovableByWindowBackground = false
        p.hidesOnDeactivate = false
        // Never in a screen share or recording (as the copilot answers will be).
        p.sharingType = .none
        // Where the pet sits, kept across launches. Saved as the small panel's bottom-right corner (as it always
        // was, so nobody's pet moves on update); the pet button is a fixed distance inside that corner.
        let d = UserDefaults.standard
        if let screen = NSScreen.main?.visibleFrame {
            let x = d.object(forKey: "petCornerX") as? Double ?? Double(screen.maxX - 12)
            // First time: halfway up the right edge, clear of the window's
            // own assistant (bottom right) and the Dock.
            let y = d.object(forKey: "petCornerY") as? Double ?? Double(screen.midY - size.height / 2)
            let corner = NSPoint(x: min(max(x, screen.minX + size.width), screen.maxX), y: min(max(y, screen.minY), screen.maxY - size.height))
            p.setFrame(NSRect(x: corner.x - size.width, y: corner.y, width: size.width, height: size.height), display: false)
        }
        NotificationCenter.default.addObserver(forName: NSWindow.didMoveNotification, object: p, queue: .main) { [weak self] _ in
            guard let self else { return }
            // The pet's own position, whatever size the panel is now: a popup opening must not change it.
            let pet = self.petPosition(of: p)
            d.set(pet.x + PetGeometry.pad + PetGeometry.button, forKey: "petCornerX")
            d.set(pet.y - PetGeometry.pad, forKey: "petCornerY")
        }
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default()
        config.userContentController.add(self, name: "pet")
        config.userContentController.add(self, name: "petDevice")
        // The pet's chat asks the main window about its page (petBridge.ts).
        config.userContentController.addScriptMessageHandler(self, contentWorld: .page, name: "petAsk")
        let w = FirstClickWebView(frame: NSRect(origin: .zero, size: size), configuration: config)
        w.uiDelegate = self
        w.setValue(false, forKey: "drawsBackground")
        w.autoresizingMask = [.width, .height]
        p.contentView = w
        var comps = URLComponents(url: base, resolvingAgainstBaseURL: false)!
        comps.queryItems = [URLQueryItem(name: "pet", value: "1")]
        w.load(URLRequest(url: comps.url!))
        panel = p
        web = w
    }

    /// Connects the desk pet's link to the pet's page: the link's state and the board's lines go to
    /// window.__petDevice, which exists once the page has loaded (it asks with "ready" when it does).
    func attachDesk() {
        // What you said to the board: handed to the page as base64 WAV, which turns it into words and asks the
        // pet's session. The audio is not kept anywhere: it exists in memory until the page has sent it on.
        PetDevice.shared.onSpeech = { [weak self] wav, seconds, missing in
            let b64 = wav.base64EncodedString()
            self?.web?.evaluateJavaScript("window.__petDevice && window.__petDevice({ speech: '\(b64)', seconds: \(seconds), missing: \(missing) })")
        }
        PetDevice.shared.deliver = { [weak self] connected, line in
            var parts: [String] = []
            if let c = connected { parts.append("connected: \(c)") }
            if let l = line, let d = try? JSONSerialization.data(withJSONObject: [l], options: []),
               let arr = String(data: d, encoding: .utf8) { parts.append("line: \(arr)[0]") }
            guard !parts.isEmpty else { return }
            self?.web?.evaluateJavaScript("window.__petDevice && window.__petDevice({ \(parts.joined(separator: ", ")) })")
            DispatchQueue.main.async { MeetingBar.shared.refreshMenu() }
        }
    }

    /// Whether the pet's own web view is capturing the microphone (macOS 14+).
    @available(macOS 14.0, *)
    var micActive: Bool { web?.microphoneCaptureState == .active }

    /// "In a call? Take notes" (CallWatcher).
    func offerNotes() {
        DispatchQueue.main.async {
            self.web?.evaluateJavaScript("window.__petState && window.__petState({ offer: true })")
        }
    }

    /// Whether a call is on the microphone, for the calendar nudge at a
    /// meeting's start ("not joined yet" means no call).
    func setInCall(_ on: Bool) {
        DispatchQueue.main.async {
            self.web?.evaluateJavaScript("window.__petState && window.__petState({ inCall: \(on) })")
        }
    }

    func setState(recording: Bool, bubble: String?) {
        DispatchQueue.main.async {
            self.recording = recording
            var parts = ["recording: \(recording)"]
            if let bubble {
                let data = (try? JSONSerialization.data(withJSONObject: [bubble])) ?? Data("[\"\"]".utf8)
                let json = String(data: data, encoding: .utf8) ?? "[\"\"]"
                parts.append("bubble: \(json)[0]")
            }
            // The page says when to grow (it knows when the bubble is drawn).
            let js = "window.__petState ? (window.__petState({ \(parts.joined(separator: ", ")) }), 'ok') : 'no petState'"
            self.web?.evaluateJavaScript(js)
        }
    }

    /// Pet-sized while closed, so it hides nothing behind it; grown up and
    /// left (the pet stays where it is) while its menu or a bubble is open.
    static let small = NSSize(width: 72, height: 72)
    static let large = NSSize(width: 260, height: 300)
    /// A new message's card (from the Inbox): wider and taller than a
    /// bubble, with room for the line, its actions and the pet under it.
    static let news = NSSize(width: 340, height: 420)
    /// The chat: a conversation's worth, beside and above the pet.
    static let chat = NSSize(width: 400, height: 600)

    /// The pet button's bottom-left corner on screen, for the panel as it is now.
    private func petPosition(of p: NSPanel) -> (x: Double, y: Double) {
        PetGeometry.pet(originX: Double(p.frame.origin.x), originY: Double(p.frame.origin.y), side: side,
                        panelWidth: Double(p.frame.width), small: kind == "small")
    }

    private func panelSize(_ kind: String) -> NSSize {
        kind == "chat" ? Self.chat : kind == "news" ? Self.news : kind == "open" ? Self.large : Self.small
    }

    /// Gives the panel `kind`'s size WITHOUT moving the pet: the button stays exactly where it is on screen, and
    /// the popup opens toward the middle of the screen (to the right of a pet on the left, to the left of one on
    /// the right). Only when the panel genuinely does not fit is it nudged, and then the pet moves with it.
    private func place(_ newKind: String) {
        guard let p = panel else { return }
        let pet = petPosition(of: p)
        let size = panelSize(newKind)
        let vis = (p.screen ?? NSScreen.main)?.visibleFrame ?? NSRect(x: 0, y: 0, width: 4000, height: 4000)
        let newSide = PetGeometry.side(petX: pet.x, midX: Double(vis.midX))
        let o = PetGeometry.origin(petX: pet.x, petY: pet.y, side: newSide, panelWidth: Double(size.width), small: newKind == "small")
        let c = PetGeometry.clamp(x: o.x, y: o.y, width: Double(size.width), height: Double(size.height),
                                  minX: Double(vis.minX), maxX: Double(vis.maxX), minY: Double(vis.minY), maxY: Double(vis.maxY))
        kind = newKind
        side = newSide
        // The page lays itself out for the side before the window changes shape, so the pet does not jump.
        web?.evaluateJavaScript("window.__petState && window.__petState({ side: '\(newSide.rawValue)' })")
        p.setFrame(NSRect(x: c.x, y: c.y, width: size.width, height: size.height), display: true)
    }

    private func resize(_ kindName: String) {
        guard let p = panel else { return }
        place(kindName)
        let kind = kindName
        // Typing in the chat needs the panel to take the keyboard; closed,
        // it gives it back so the pet never steals focus from a call.
        if kind == "chat" {
            NSApp.activate(ignoringOtherApps: true)
            p.makeKey()
            if let w = web {
                p.makeFirstResponder(w)
                // The page focused its box before the panel took the keyboard.
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.4) {
                    w.evaluateJavaScript("document.querySelector('[data-testid=pet-chat] textarea')?.focus()")
                }
            }
        }
    }

    /// Open the pet's chat (⌘J, the menu bar, "Ask"); voice starts listening.
    func openChat(voice: Bool) {
        DispatchQueue.main.async {
            if !self.isVisible { self.show() }
            self.web?.evaluateJavaScript("window.__petState && window.__petState({ chat: true, voice: \(voice) })")
        }
    }

    /// The microphone, for talking to the pet: same rule as the main window.
    @available(macOS 12.0, *)
    func webView(_ webView: WKWebView, requestMediaCapturePermissionFor origin: WKSecurityOrigin,
                 initiatedByFrame frame: WKFrameInfo, type: WKMediaCaptureType,
                 decisionHandler: @escaping (WKPermissionDecision) -> Void) {
        let isLocal = origin.host == "127.0.0.1" || origin.host == "localhost"
        decisionHandler(isLocal && type == .microphone ? .grant : .deny)
    }

    /// petAsk: what is on screen in the main window, or run one of its actions.
    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage,
                               replyHandler: @escaping (Any?, String?) -> Void) {
        let body = message.body as? [String: Any] ?? [:]
        // Copy: straight to the system pasteboard (the pet's panel does not
        // take the web clipboard reliably, and needs no main window for it).
        if body["op"] as? String == "copy" {
            let text = body["text"] as? String ?? ""
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(text, forType: .string)
            replyHandler("ok", nil)
            return
        }
        // Looking at the screen: asked by the pet's page when a question is sent.
        // Answered here, not through the main window, so it works with it closed.
        if body["op"] as? String == "screen-status" {
            replyHandler(["allowed": ScreenLook.allowed], nil)
            return
        }
        if body["op"] as? String == "screen-permission" {
            // Asks macOS (its own prompt, the first time). It does NOT open
            // System Settings by itself: that opened on every click and, with
            // the permission already ticked but stale, left the person looping.
            replyHandler(["allowed": ScreenLook.request()], nil)
            return
        }
        if body["op"] as? String == "screen-settings" {
            if let url = URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture") {
                NSWorkspace.shared.open(url)
            }
            replyHandler("ok", nil)
            return
        }
        if body["op"] as? String == "screen-look" {
            ScreenLook.look { result in DispatchQueue.main.async { replyHandler(result, nil) } }
            return
        }
        guard let main = MainWindowController.shared?.webView else {
            replyHandler(nil, "Dispatch is not open.")
            return
        }
        switch body["op"] as? String {
        case "snapshot":
            main.callAsyncJavaScript("return window.__assistantSnapshot ? JSON.stringify(window.__assistantSnapshot()) : null",
                                     arguments: [:], in: nil, in: .page) { result in
                switch result {
                case .success(let v): replyHandler(v, nil)
                case .failure(let e): replyHandler(nil, e.localizedDescription)
                }
            }
        case "run":
            let type = body["type"] as? String ?? ""
            let params = body["params"] ?? [String: Any]()
            main.callAsyncJavaScript("if (!window.__assistantRun) throw new Error('Open Dispatch first.'); return await window.__assistantRun(type, params);",
                                     arguments: ["type": type, "params": params], in: nil, in: .page) { result in
                switch result {
                case .success(let v): replyHandler(v, nil)
                case .failure(let e): replyHandler(nil, (e as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String ?? e.localizedDescription)
                }
            }
        case "listen":
            // One utterance through the main window's microphone.
            main.callAsyncJavaScript("if (!window.__assistantListen) throw new Error('Open Dispatch first.'); return await window.__assistantListen();",
                                     arguments: [:], in: nil, in: .page) { result in
                switch result {
                case .success(let v): replyHandler(v, nil)
                case .failure(let e): replyHandler(nil, (e as NSError).userInfo["WKJavaScriptExceptionMessage"] as? String ?? e.localizedDescription)
                }
            }
        case "listen-stop":
            main.evaluateJavaScript("window.__assistantListenStop && window.__assistantListenStop()")
            replyHandler("ok", nil)
        default:
            replyHandler(nil, "Unknown request.")
        }
    }

    func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
        let body = message.body as? [String: Any] ?? [:]
        // The desk pet: the page sends events to the board and asks for the link's state. Only JSON moves here.
        if message.name == "petDevice" {
            switch body["action"] as? String {
            case "send": if let ev = body["event"] as? [String: Any] { PetDevice.shared.send(ev) }
            case "speak":
                // The page asks for an answer to be read aloud on the board: base64 of the .m4a the server made.
                if let b64 = body["audio"] as? String, b64.count < 8_000_000, let d = Data(base64Encoded: b64) {
                    DispatchQueue.global(qos: .userInitiated).async {
                        // The AAC is converted here, off the main thread; only the Bluetooth writes happen on it.
                        guard let pcm = PetSpeech.pcm16k(fromAudioFile: d) else { return }
                        DispatchQueue.main.async { PetDevice.shared.speak(pcm: pcm) }
                    }
                }
            case "ready": PetDevice.shared.pageReady()
            default: break
            }
            return
        }
        let action = body["action"] as? String ?? "open"
        DispatchQueue.main.async {
            // Dragging is driven by where the CURSOR is on screen, read here, not by distances reported from
            // inside the window that is itself moving (they lag, and the pet fell behind the cursor).
            if action == "drag-start", let p = self.panel {
                self.drag = (NSEvent.mouseLocation, p.frame.origin)
                return
            }
            if action == "move", let p = self.panel {
                if let d = self.drag {
                    let m = NSEvent.mouseLocation
                    let o = PetGeometry.dragged(startX: Double(d.origin.x), startY: Double(d.origin.y),
                                                mouseStartX: Double(d.mouse.x), mouseStartY: Double(d.mouse.y),
                                                mouseX: Double(m.x), mouseY: Double(m.y))
                    p.setFrameOrigin(NSPoint(x: o.x, y: o.y))
                } else {
                    // No press seen (an older page): fall back to the distances. Screen y is down in the page.
                    let dx = body["dx"] as? Double ?? 0, dy = body["dy"] as? Double ?? 0
                    p.setFrameOrigin(NSPoint(x: p.frame.origin.x + dx, y: p.frame.origin.y - dy))
                }
                return
            }
            if action == "drag-end" {
                self.drag = nil
                // A popup open while the pet was carried across the middle of the screen reopens on the other side.
                if self.kind != "small" { self.place(self.kind) }
                return
            }
            if action == "size" {
                self.resize(body["size"] as? String ?? ((body["open"] as? Bool ?? false) ? "open" : "small"))
                return
            }
            // Recording from the pet's chat: started and stopped in the main
            // window's recorder (it owns the mic and the call audio), quietly.
            if action == "record" {
                return MeetingBar.shared.quiet("window.__dispatchMeeting && window.__dispatchMeeting('record')")
            }
            if action == "record-stop" {
                return MeetingBar.shared.quiet("window.__dispatchMeeting && window.__dispatchMeeting('record-stop')")
            }
            // A calendar meeting's Join: its call link, opened in its own app
            // (Teams, Zoom, the browser for Meet). Only web links.
            if action == "join", let s = body["url"] as? String, let url = URL(string: s),
               url.scheme == "https" {
                NSWorkspace.shared.open(url)
                return
            }
            // Join + take notes: recording starts in the background (the main
            // window keeps its place while you join), named for the meeting.
            if action == "record", let event = body["event"] as? [String: Any],
               let data = try? JSONSerialization.data(withJSONObject: event),
               let json = String(data: data, encoding: .utf8) {
                return MeetingBar.shared.quiet("window.__dispatchMeeting && window.__dispatchMeeting('record', \(json))")
            }
            if action == "meeting", let event = body["event"] as? [String: Any] {
                return MeetingBar.shared.startCalendarMeeting(event)
            }
            // The pet's news card: one Inbox message in the main window,
            // with its reply box or the hand-over when asked. The id is
            // passed as JSON, never spliced into the script.
            if action == "inbox-item", let id = body["id"] as? String, !id.isEmpty, id.count < 300 {
                var args: [String: Any] = ["id": id]
                if let then = body["then"] as? String, then == "reply" || then == "handover" { args["then"] = then }
                if let data = try? JSONSerialization.data(withJSONObject: args),
                   let json = String(data: data, encoding: .utf8) {
                    return MeetingBar.shared.openInboxItem(json)
                }
            }
            if action == "open-session", let id = body["id"] as? String, !id.isEmpty, id.count < 200 {
                if let data = try? JSONSerialization.data(withJSONObject: ["id": id]),
                   let json = String(data: data, encoding: .utf8) {
                    return MeetingBar.shared.openSession(json)
                }
            }
            MeetingBar.shared.perform(action)
        }
    }
}


// MARK: Call audio ("Them")

/**
 The call's own audio for meeting notes (docs/MEETINGS_PLAN.md, M2): what
 this Mac plays (Zoom, Teams, Meet, a huddle), heard through a Core Audio
 process tap, so the other side is transcribed as "Them" even on headphones.
 The microphone stays the "Me" track in the page.

 Only while a meeting is being recorded, started and stopped by the page.
 The audio is cut into 12 s pieces, turned into 16 kHz WAV and handed to the
 page, which sends it to the speech server on this Mac and keeps only the
 text. Nothing is written to disk. macOS asks once ("System Audio
 Recording"); refused, the tap hears silence, and the page says so.
 */
final class CallAudio {
    static let shared = CallAudio()
    private var tapID = AudioObjectID(0)
    private var aggregateID = AudioObjectID(0)
    private var procID: AudioDeviceIOProcID?
    private var timer: Timer?
    private let lock = NSLock()
    private var samples: [Float] = []
    private var rate: Double = 48_000
    private var startedAt = Date()
    private var heardAnything = false
    private(set) var running = false

    private func send(_ js: String) {
        MainWindowController.shared?.webView.evaluateJavaScript(js)
    }

    private func status(_ s: String, _ message: String = "") {
        let msg = message.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "'", with: "\\'")
        send("window.__callAudio && window.__callAudio({ status: '\(s)', message: '\(msg)' })")
    }

    func start() {
        guard !running else { return status("on") }
        guard #available(macOS 14.2, *) else {
            return status("error", "Hearing the call needs macOS 14.2 or newer.")
        }
        do {
            try open()
            running = true
            heardAnything = false
            startedAt = Date()
            timer = Timer.scheduledTimer(withTimeInterval: 12, repeats: true) { [weak self] _ in self?.cut() }
            status("on")
        } catch {
            close()
            status("error", "\(error)")
        }
    }

    func stop() {
        guard running else { return }
        timer?.invalidate()
        timer = nil
        cut()
        close()
        running = false
        status("off")
    }

    struct Failure: Error, CustomStringConvertible {
        let description: String
    }

    private func check(_ err: OSStatus, _ what: String) throws {
        if err != noErr { throw Failure(description: "\(what) failed (\(err))") }
    }

    @available(macOS 14.2, *)
    private func open() throws {
        // Everything this Mac plays except Dispatch itself.
        var me = AudioObjectID(0)
        var pid = getpid()
        var size = UInt32(MemoryLayout<AudioObjectID>.size)
        var addr = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyTranslatePIDToProcessObject,
                                              mScope: kAudioObjectPropertyScopeGlobal,
                                              mElement: kAudioObjectPropertyElementMain)
        _ = AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &addr,
                                       UInt32(MemoryLayout<pid_t>.size), &pid, &size, &me)
        let desc = CATapDescription(stereoGlobalTapButExcludeProcesses: me == 0 ? [] : [me])
        desc.name = "Dispatch call notes"
        desc.isPrivate = true
        desc.muteBehavior = .unmuted
        try check(AudioHardwareCreateProcessTap(desc, &tapID), "Creating the audio tap")

        // The tap's format (sample rate) and the output device it follows.
        var fmt = AudioStreamBasicDescription()
        size = UInt32(MemoryLayout<AudioStreamBasicDescription>.size)
        addr.mSelector = kAudioTapPropertyFormat
        try check(AudioObjectGetPropertyData(tapID, &addr, 0, nil, &size, &fmt), "Reading the tap format")
        rate = fmt.mSampleRate > 0 ? fmt.mSampleRate : 48_000

        var output = AudioDeviceID(0)
        size = UInt32(MemoryLayout<AudioDeviceID>.size)
        addr.mSelector = kAudioHardwarePropertyDefaultSystemOutputDevice
        try check(AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &addr, 0, nil, &size, &output), "Finding the output device")
        var outUID: CFString = "" as CFString
        size = UInt32(MemoryLayout<CFString>.size)
        addr.mSelector = kAudioDevicePropertyDeviceUID
        try check(withUnsafeMutablePointer(to: &outUID) { AudioObjectGetPropertyData(output, &addr, 0, nil, &size, $0) }, "Reading the output device")

        let aggregate: [String: Any] = [
            kAudioAggregateDeviceNameKey: "Dispatch call notes",
            kAudioAggregateDeviceUIDKey: "dispatch-call-notes-\(UUID().uuidString)",
            kAudioAggregateDeviceMainSubDeviceKey: outUID as String,
            kAudioAggregateDeviceIsPrivateKey: true,
            kAudioAggregateDeviceIsStackedKey: false,
            kAudioAggregateDeviceTapAutoStartKey: true,
            kAudioAggregateDeviceSubDeviceListKey: [[kAudioSubDeviceUIDKey: outUID as String]],
            kAudioAggregateDeviceTapListKey: [[kAudioSubTapDriftCompensationKey: true, kAudioSubTapUIDKey: desc.uuid.uuidString]],
        ]
        try check(AudioHardwareCreateAggregateDevice(aggregate as CFDictionary, &aggregateID), "Creating the capture device")

        let channels = max(1, Int(fmt.mChannelsPerFrame))
        try check(AudioDeviceCreateIOProcIDWithBlock(&procID, aggregateID, nil) { [weak self] _, input, _, _, _ in
            guard let self else { return }
            let list = UnsafeMutableAudioBufferListPointer(UnsafeMutablePointer(mutating: input))
            guard let buf = list.first, let data = buf.mData else { return }
            let count = Int(buf.mDataByteSize) / MemoryLayout<Float>.size
            let p = data.assumingMemoryBound(to: Float.self)
            let ch = max(1, Int(buf.mNumberChannels) > 0 ? Int(buf.mNumberChannels) : channels)
            var mono = [Float](repeating: 0, count: count / ch)
            for i in 0..<mono.count {
                var s: Float = 0
                for c in 0..<ch { s += p[i * ch + c] }
                mono[i] = s / Float(ch)
            }
            self.lock.lock()
            self.samples.append(contentsOf: mono)
            self.lock.unlock()
        }, "Listening to the capture device")
        try check(AudioDeviceStart(aggregateID, procID), "Starting the capture")
    }

    private func close() {
        if aggregateID != 0 {
            if let procID {
                AudioDeviceStop(aggregateID, procID)
                AudioDeviceDestroyIOProcID(aggregateID, procID)
            }
            AudioHardwareDestroyAggregateDevice(aggregateID)
        }
        if tapID != 0, #available(macOS 14.2, *) { AudioHardwareDestroyProcessTap(tapID) }
        procID = nil
        aggregateID = 0
        tapID = 0
        lock.lock()
        samples.removeAll()
        lock.unlock()
    }

    /// The last 12 s as a WAV piece for the page; silence is skipped.
    private func cut() {
        lock.lock()
        let piece = samples
        samples.removeAll(keepingCapacity: true)
        lock.unlock()
        let at = max(0, Date().timeIntervalSince(startedAt) - Double(piece.count) / rate)
        guard !piece.isEmpty else { return }
        var energy: Float = 0
        for s in piece { energy += s * s }
        let rms = (energy / Float(piece.count)).squareRoot()
        if rms < 0.004 {
            // Twenty-four seconds of nothing at the start: say so once, it is
            // usually the macOS permission (a refused tap hears silence).
            if !heardAnything && Date().timeIntervalSince(startedAt) > 23 {
                heardAnything = true
                status("quiet")
            }
            return
        }
        heardAnything = true
        let wav = Self.wav(Self.resample(piece, from: rate, to: 16_000), rate: 16_000)
        send("window.__callAudio && window.__callAudio({ wav: '\(wav.base64EncodedString())', at: \(at) })")
    }

    static func resample(_ x: [Float], from: Double, to: Double) -> [Float] {
        guard from != to, !x.isEmpty else { return x }
        let n = Int(Double(x.count) * to / from)
        var out = [Float](repeating: 0, count: n)
        let step = from / to
        for i in 0..<n {
            // Average over the source window: a cheap low-pass before decimating.
            let a = Int(Double(i) * step), b = min(x.count, max(a + 1, Int(Double(i + 1) * step)))
            var s: Float = 0
            for j in a..<b { s += x[j] }
            out[i] = s / Float(b - a)
        }
        return out
    }

    static func wav(_ x: [Float], rate: Int) -> Data {
        var d = Data()
        func u32(_ v: UInt32) { var v = v.littleEndian; d.append(Data(bytes: &v, count: 4)) }
        func u16(_ v: UInt16) { var v = v.littleEndian; d.append(Data(bytes: &v, count: 2)) }
        let bytes = UInt32(x.count * 2)
        d.append("RIFF".data(using: .ascii)!); u32(36 + bytes)
        d.append("WAVEfmt ".data(using: .ascii)!); u32(16); u16(1); u16(1)
        u32(UInt32(rate)); u32(UInt32(rate * 2)); u16(2); u16(16)
        d.append("data".data(using: .ascii)!); u32(bytes)
        for s in x { u16(UInt16(bitPattern: Int16(max(-1, min(1, s)) * 32767))) }
        return d
    }
}

// MARK: Pet geometry

// BEGIN PetGeometry (compiled on its own by mac/test-pet-geometry.sh: keep it free of AppKit)
/// Where the floating pet's panel sits, worked out from where the PET is, not from the panel.
///
/// The panel is only a window around a 56-point button with 4 points of padding. The button is what the person
/// sees and drags, so its screen position is the fact to keep: every size of panel is placed so the button does
/// not move. When the pet is on the right the panel grows to its left; on the left it grows to its right.
/// (It used to always grow left, and on a left-hand pet the panel ran off the screen and was shoved right, taking
/// the pet with it.)
struct PetGeometry {
    static let button = 56.0
    static let pad = 4.0
    static let smallWidth = 72.0

    enum Side: String { case left, right }

    /// The side a popup should open on: toward the middle of the screen, where the room is.
    static func side(petX: Double, midX: Double) -> Side { petX + button / 2 < midX ? .left : .right }

    /// Where the button's left edge sits inside a panel. A closed pet is always drawn right-aligned (it is the
    /// same picture whichever side it is on); an open panel puts it at the side it grows away from.
    static func buttonX(side: Side, panelWidth: Double, small: Bool) -> Double {
        if small || side == .right { return panelWidth - pad - button }
        return pad
    }

    /// The panel's bottom-left corner that keeps the button exactly at (petX, petY).
    static func origin(petX: Double, petY: Double, side: Side, panelWidth: Double, small: Bool) -> (x: Double, y: Double) {
        (petX - buttonX(side: side, panelWidth: panelWidth, small: small), petY - pad)
    }

    /// The button's position given the panel's bottom-left corner (the inverse of `origin`).
    static func pet(originX: Double, originY: Double, side: Side, panelWidth: Double, small: Bool) -> (x: Double, y: Double) {
        (originX + buttonX(side: side, panelWidth: panelWidth, small: small), originY + pad)
    }

    /// Keeps a panel inside the visible screen. Only moves it when it genuinely does not fit.
    static func clamp(x: Double, y: Double, width: Double, height: Double,
                      minX: Double, maxX: Double, minY: Double, maxY: Double) -> (x: Double, y: Double) {
        var nx = x, ny = y
        if nx + width > maxX { nx = maxX - width }
        if nx < minX { nx = minX }
        if ny + height > maxY { ny = maxY - height }
        if ny < minY { ny = minY }
        return (nx, ny)
    }

    /// A drag, from where the cursor really is: the panel's start corner plus how far the cursor has gone since
    /// the press. Uses the cursor's position on the screen (not positions reported from inside the moving
    /// window), so the pet stays under the cursor however fast it is dragged.
    static func dragged(startX: Double, startY: Double, mouseStartX: Double, mouseStartY: Double,
                        mouseX: Double, mouseY: Double) -> (x: Double, y: Double) {
        (startX + (mouseX - mouseStartX), startY + (mouseY - mouseStartY))
    }
}
// END PetGeometry

// MARK: Call detection

// BEGIN CallDecision (compiled on its own by mac/test-call-decision.sh: keep it free of AppKit)
/**
 The decision half of the call watcher, kept apart so it can be tested. Core Audio says the microphone is in
 use but not by whom, so Dispatch has to take its OWN use out: dictating (Fn, the pet's mic, the composer's mic)
 is not a call. While Dispatch holds the microphone nothing changes, and for a few seconds after it lets go
 (the device takes a moment to report idle) it still does not count; a call needs ten seconds of use that is
 not Dispatch's.
 */
struct CallDecision {
    enum Action { case none, offer, ended }
    /// How long the microphone must be in use, by something else, before it is a call.
    static let callAfter: TimeInterval = 10
    /// How long after Dispatch's own use the microphone is still not counted.
    static let afterOwn: TimeInterval = 6

    private(set) var inCall = false
    private var since: Date?
    private var lastOwn: Date?

    mutating func tick(now: Date, micBusy: Bool, dispatchUsing: Bool) -> Action {
        if dispatchUsing {
            // Its own use: not a call, and not the end of one that is already on. Start counting afresh after.
            lastOwn = now
            since = nil
            return .none
        }
        if let own = lastOwn, now.timeIntervalSince(own) < Self.afterOwn {
            since = nil
            return .none
        }
        if micBusy && !inCall {
            if since == nil { since = now; return .none }
            if now.timeIntervalSince(since!) < Self.callAfter { return .none }
            inCall = true
            return .offer
        }
        if !micBusy {
            since = nil
            if inCall { inCall = false; return .ended }
        }
        return .none
    }
}
// END CallDecision

/**
 Notices a call starting (docs/MEETINGS_PLAN.md, M2): the default input
 device goes in use while Dispatch is not using it itself (Zoom, Teams, Meet in a
 browser, a Slack huddle all open the microphone). The pet then asks "In a
 call? Take notes" once per call; nothing records until it is pressed.
 Polled every 3 s through Core Audio (kAudioDevicePropertyDeviceIsRunningSomewhere),
 which says only whether the mic is in use, not by whom: so Dispatch's own use
 (a meeting it records, Fn dictation, the pet's or the composer's microphone in a
 web view) is taken out first. See CallDecision.
 */
final class CallWatcher {
    static let shared = CallWatcher()
    private var timer: Timer?
    private var decision = CallDecision()
    /// Set while Dispatch itself records a meeting, so its own use is not a "call".
    var dispatchRecording = false

    func start() {
        guard timer == nil else { return }
        timer = Timer.scheduledTimer(withTimeInterval: 3, repeats: true) { [weak self] _ in self?.tick() }
    }

    private func micInUse() -> Bool {
        var device = AudioDeviceID(0)
        var size = UInt32(MemoryLayout<AudioDeviceID>.size)
        var addr = AudioObjectPropertyAddress(mSelector: kAudioHardwarePropertyDefaultInputDevice,
                                              mScope: kAudioObjectPropertyScopeGlobal,
                                              mElement: kAudioObjectPropertyElementMain)
        guard AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject), &addr, 0, nil, &size, &device) == noErr, device != 0 else { return false }
        var running = UInt32(0)
        size = UInt32(MemoryLayout<UInt32>.size)
        addr.mSelector = kAudioDevicePropertyDeviceIsRunningSomewhere
        guard AudioObjectGetPropertyData(device, &addr, 0, nil, &size, &running) == noErr else { return false }
        return running != 0
    }

    /// Whether Dispatch itself has the microphone: a meeting being recorded, Fn dictation, or a web view
    /// (the main window's recorder and voice, the pet's listening, the composer's mic) capturing audio.
    private func dispatchUsingMic() -> Bool {
        if dispatchRecording || FnDictation.shared.isRecording { return true }
        if #available(macOS 14.0, *) {
            if MainWindowController.shared?.webView.microphoneCaptureState == .active { return true }
            if FloatingPetPanel.shared.micActive { return true }
        }
        return false
    }

    private func tick() {
        switch decision.tick(now: Date(), micBusy: micInUse(), dispatchUsing: dispatchUsingMic()) {
        case .offer:
            FloatingPetPanel.shared.setInCall(true)
            if UserDefaults.standard.object(forKey: "callPrompt") as? Bool ?? true {
                if !FloatingPetPanel.shared.isVisible { FloatingPetPanel.shared.show() }
                FloatingPetPanel.shared.offerNotes()
            }
        case .ended:
            FloatingPetPanel.shared.setInCall(false)
        case .none:
            break
        }
    }
}


// MARK: Fn dictation, in any app

/**
 Dictate into whatever text box has focus, in any app (to replace Wispr Flow):

   hold Fn            talk while held; let go and the words are typed
   double-tap Fn      hands-free: talks until Fn is tapped again (or 2 min)

 The audio goes only to this Mac's speech server, through the Manager
 (/api/v1/speech/transcribe: your people and app words as a hint, names
 fixed). The text is put on the pasteboard and pasted with Cmd-V, then the
 pasteboard is given back what it held.

 macOS asks for two things once: Microphone, and Accessibility (to see the Fn
 key from other apps and to paste into them). Without Accessibility nothing
 happens and the menu says why. Turn off in View → Fn Dictation.
 */
final class FnDictation {
    static let shared = FnDictation()
    var baseURL: URL?
    private var monitor: Any?
    private var fnDown = false
    private var downAt = Date.distantPast
    private var lastTapUp = Date.distantPast
    private var handsFree = false
    private var recording = false
    /// Whether Fn dictation holds the microphone now (the call watcher must not take it for a call).
    var isRecording: Bool { recording }
    private let engine = AVAudioEngine()
    private var samples: [Float] = []
    private var rate: Double = 48_000
    private let lock = NSLock()
    private var hud: NSPanel?
    private var hudLabel: NSTextField?
    private var stopTimer: Timer?

    var enabled: Bool {
        get { UserDefaults.standard.object(forKey: "fnDictation") as? Bool ?? true }
        set { UserDefaults.standard.set(newValue, forKey: "fnDictation"); newValue ? start() : stop() }
    }

    /// Has macOS let this app see keys in other apps (and paste into them)?
    var trusted: Bool { AXIsProcessTrusted() }

    func start() {
        guard enabled, monitor == nil else { return }
        // Not granted: do nothing at all. Even listening for keys can make macOS
        // show its "control this Mac" box, and at every launch (ad hoc signing
        // forgets the grant). The menu toggle explains and opens Settings; the
        // grant is picked up the next time the app starts.
        guard AXIsProcessTrusted() else { return }
        // Never ask from here: this runs at every launch, and the app is signed
        // ad hoc, so macOS forgets the permission after each update and would
        // show its "control this Mac" box every time. The menu toggle asks
        // (toggleFnDictation); the monitor works as soon as it is granted.
        monitor = NSEvent.addGlobalMonitorForEvents(matching: .flagsChanged) { [weak self] e in self?.flags(e) }
        // Also when Dispatch itself is in front.
        NSEvent.addLocalMonitorForEvents(matching: .flagsChanged) { [weak self] e in self?.flags(e); return e }
    }

    func stop() {
        if let m = monitor { NSEvent.removeMonitor(m) }
        monitor = nil
        if recording { finish(type: false) }
    }

    private func flags(_ e: NSEvent) {
        guard enabled else { return }
        // Fn alone: other modifiers held means a shortcut (Fn-F1 etc.), not dictation.
        let fn = e.modifierFlags.contains(.function)
        let others = e.modifierFlags.intersection([.command, .option, .control, .shift])
        if fn == fnDown { return }
        fnDown = fn
        if fn {
            guard others.isEmpty else { return }
            downAt = Date()
            if handsFree {
                // A tap while hands-free ends it.
                handsFree = false
                finish(type: true)
                return
            }
            // Second tap within 0.4 s of the first one's release: hands-free.
            if Date().timeIntervalSince(lastTapUp) < 0.4 {
                handsFree = true
                if !recording { begin() }
                showHUD("Listening, hands-free · Fn to stop")
                stopTimer?.invalidate()
                stopTimer = Timer.scheduledTimer(withTimeInterval: 120, repeats: false) { [weak self] _ in
                    guard let self, self.handsFree else { return }
                    self.handsFree = false
                    self.finish(type: true)
                }
                return
            }
            // Held: start after a short moment so a tap does not record.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) { [weak self] in
                guard let self, self.fnDown, !self.handsFree, !self.recording else { return }
                self.begin()
                self.showHUD("Listening · let go of Fn to type")
            }
        } else {
            let held = Date().timeIntervalSince(downAt)
            if handsFree { return }
            if held < 0.25 {
                lastTapUp = Date()
                // A single short tap that was the start of a double tap, or a stray one.
                return
            }
            if recording { finish(type: true) }
        }
    }

    private func begin() {
        recording = true
        lock.lock(); samples.removeAll(); lock.unlock()
        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        rate = format.sampleRate
        input.removeTap(onBus: 0)
        input.installTap(onBus: 0, bufferSize: 4096, format: format) { [weak self] buf, _ in
            guard let self, let ch = buf.floatChannelData else { return }
            let n = Int(buf.frameLength)
            self.lock.lock()
            self.samples.append(contentsOf: UnsafeBufferPointer(start: ch[0], count: n))
            self.lock.unlock()
        }
        do { try engine.start() } catch {
            recording = false
            showHUD("Microphone not available", hideAfter: 2)
        }
    }

    private func finish(type: Bool) {
        stopTimer?.invalidate()
        guard recording else { return }
        recording = false
        engine.inputNode.removeTap(onBus: 0)
        engine.stop()
        lock.lock(); let piece = samples; samples.removeAll(); lock.unlock()
        // Under half a second, or silence: nothing to type.
        guard type, Double(piece.count) / rate > 0.5 else { hideHUD(); return }
        var energy: Float = 0
        for s in piece { energy += s * s }
        if (energy / Float(max(piece.count, 1))).squareRoot() < 0.003 { showHUD("Didn't hear anything", hideAfter: 1.2); return }
        showHUD("Writing…")
        let wav = CallAudio.wav(CallAudio.resample(piece, from: rate, to: 16_000), rate: 16_000)
        transcribe(wav) { [weak self] text in
            DispatchQueue.main.async {
                guard let self else { return }
                let t = (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                if t.isEmpty { self.showHUD(text == nil ? "Speech server not reachable" : "Didn't catch that", hideAfter: 1.5); return }
                self.hideHUD()
                self.paste(t)
            }
        }
    }

    private func transcribe(_ wav: Data, done: @escaping (String?) -> Void) {
        guard let base = baseURL else { return done(nil) }
        var req = URLRequest(url: base.appendingPathComponent("api/v1/speech/transcribe"))
        req.httpMethod = "POST"
        req.timeoutInterval = 60
        let boundary = "fn-\(UUID().uuidString)"
        req.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        var body = Data()
        body.append("--\(boundary)\r\nContent-Disposition: form-data; name=\"audio\"; filename=\"fn.wav\"\r\nContent-Type: audio/wav\r\n\r\n".data(using: .utf8)!)
        body.append(wav)
        body.append("\r\n--\(boundary)--\r\n".data(using: .utf8)!)
        req.httpBody = body
        URLSession.shared.dataTask(with: req) { data, resp, _ in
            guard let data, (resp as? HTTPURLResponse)?.statusCode == 200,
                  let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return done(nil) }
            done(obj["text"] as? String ?? "")
        }.resume()
    }

    /// Types the text where the cursor is: pasteboard + Cmd-V, then the
    /// pasteboard gets back what it had.
    private func paste(_ text: String) {
        let pb = NSPasteboard.general
        let saved = pb.pasteboardItems?.compactMap { item -> NSPasteboardItem? in
            let copy = NSPasteboardItem()
            for t in item.types { if let d = item.data(forType: t) { copy.setData(d, forType: t) } }
            return copy
        } ?? []
        pb.clearContents()
        pb.setString(text, forType: .string)
        let src = CGEventSource(stateID: .combinedSessionState)
        let v: CGKeyCode = 9
        let down = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: true)
        let up = CGEvent(keyboardEventSource: src, virtualKey: v, keyDown: false)
        down?.flags = .maskCommand
        up?.flags = .maskCommand
        down?.post(tap: .cghidEventTap)
        up?.post(tap: .cghidEventTap)
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.6) {
            pb.clearContents()
            if !saved.isEmpty { pb.writeObjects(saved) }
        }
    }

    // A small pill at the bottom of the screen while listening or writing.
    private func showHUD(_ text: String, hideAfter: TimeInterval? = nil) {
        if hud == nil {
            let p = NSPanel(contentRect: NSRect(x: 0, y: 0, width: 300, height: 36), styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
            p.level = .statusBar
            p.isOpaque = false
            p.backgroundColor = .clear
            p.hasShadow = true
            p.ignoresMouseEvents = true
            p.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
            let v = NSVisualEffectView(frame: p.contentView!.bounds)
            v.material = .hudWindow
            v.state = .active
            v.wantsLayer = true
            v.layer?.cornerRadius = 18
            v.autoresizingMask = [.width, .height]
            let l = NSTextField(labelWithString: "")
            l.font = .systemFont(ofSize: 13, weight: .medium)
            l.textColor = .white
            l.alignment = .center
            l.frame = NSRect(x: 12, y: 9, width: 276, height: 18)
            l.autoresizingMask = [.width]
            v.addSubview(l)
            p.contentView = v
            hud = p
            hudLabel = l
        }
        hudLabel?.stringValue = "● " + text
        if let screen = NSScreen.main, let p = hud {
            let f = screen.visibleFrame
            p.setFrameOrigin(NSPoint(x: f.midX - 150, y: f.minY + 60))
        }
        hud?.orderFrontRegardless()
        if let s = hideAfter { DispatchQueue.main.asyncAfter(deadline: .now() + s) { [weak self] in self?.hideHUD() } }
    }

    private func hideHUD() { hud?.orderOut(nil) }
}
