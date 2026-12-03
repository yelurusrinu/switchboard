
// ---- tests for WhatsAppReading (appended after WhatsAppWindow.swift by test-whatsapp.sh) ----
var failures = 0
func check(_ ok: Bool, _ what: String) { if !ok { failures += 1; print("FAIL: \(what)") } }

// state(from:) never invents a state
check(WhatsAppReading.state(from: "ready") == "ready", "ready")
check(WhatsAppReading.state(from: "qr") == "qr", "qr")
check(WhatsAppReading.state(from: "loading") == "loading", "loading")
check(WhatsAppReading.state(from: "unsupported") == "unsupported", "unsupported")
check(WhatsAppReading.state(from: "banana") == "loading", "an unknown state reads as loading")
check(WhatsAppReading.state(from: nil) == "loading", "nil reads as loading")
check(WhatsAppReading.state(from: 3) == "loading", "a number reads as loading")

// shouldPost: new text goes, the same text waits for the heartbeat
let t0 = Date(timeIntervalSince1970: 1_000_000)
check(WhatsAppReading.shouldPost(json: "a", last: nil, now: t0), "first look is posted")
check(WhatsAppReading.shouldPost(json: "b", last: ("a", t0), now: t0.addingTimeInterval(1)), "changed text is posted at once")
check(!WhatsAppReading.shouldPost(json: "a", last: ("a", t0), now: t0.addingTimeInterval(5)), "the same text 5 s later is not posted")
check(!WhatsAppReading.shouldPost(json: "a", last: ("a", t0), now: t0.addingTimeInterval(59)), "the same text 59 s later is not posted")
check(WhatsAppReading.shouldPost(json: "a", last: ("a", t0), now: t0.addingTimeInterval(60)), "the same text at the heartbeat is posted")

// endpoint: only this Mac
check(WhatsAppReading.endpoint(base: URL(string: "http://127.0.0.1:7788/")!)?.absoluteString == "http://127.0.0.1:7788/api/v1/whatsapp/snapshot", "endpoint on loopback")
check(WhatsAppReading.endpoint(base: URL(string: "http://localhost:7788/")!) != nil, "endpoint on localhost")
check(WhatsAppReading.endpoint(base: URL(string: "http://192.168.1.5:7788/")!) == nil, "no endpoint on a LAN address")
check(WhatsAppReading.endpoint(base: URL(string: "https://example.com/")!) == nil, "no endpoint on the internet")

// isWhatsAppHost: only WhatsApp stays in the window
check(WhatsAppReading.isWhatsAppHost(URL(string: "https://web.whatsapp.com/")), "web.whatsapp.com")
check(WhatsAppReading.isWhatsAppHost(URL(string: "https://static.whatsapp.net/x")), "static.whatsapp.net")
check(!WhatsAppReading.isWhatsAppHost(URL(string: "https://whatsapp.com.evil.example/")), "a lookalike host is refused")
check(!WhatsAppReading.isWhatsAppHost(URL(string: "https://evilwhatsapp.com/")), "evilwhatsapp.com is refused")
check(!WhatsAppReading.isWhatsAppHost(URL(string: "https://google.com/")), "google.com is refused")
check(!WhatsAppReading.isWhatsAppHost(nil), "nil is refused")

// isWhatsAppRecord: Forget removes only WhatsApp's data
check(WhatsAppReading.isWhatsAppRecord("web.whatsapp.com"), "web.whatsapp.com record")
check(WhatsAppReading.isWhatsAppRecord("whatsapp.com"), "whatsapp.com record")
check(WhatsAppReading.isWhatsAppRecord("static.whatsapp.net"), "whatsapp.net record")
check(!WhatsAppReading.isWhatsAppRecord("127.0.0.1"), "the Dispatch page's own record is never removed")
check(!WhatsAppReading.isWhatsAppRecord("localhost"), "localhost record is never removed")
check(!WhatsAppReading.isWhatsAppRecord("evilwhatsapp.com"), "a lookalike record is not WhatsApp's")
check(!WhatsAppReading.isWhatsAppRecord("whatsapp.com.evil.example"), "a lookalike suffix is not WhatsApp's")
check(!WhatsAppReading.isWhatsAppRecord(""), "an empty record is not WhatsApp's")

// isConnected: reading resumes only for a WhatsApp the person connected
func j(_ s: String) -> Data { s.data(using: .utf8)! }
check(WhatsAppReading.isConnected(sourcesJSON: j(#"{"available":true,"sources":[{"source":"gmail","connected":true},{"source":"whatsapp","connected":true}]}"#)), "connected whatsapp resumes")
check(!WhatsAppReading.isConnected(sourcesJSON: j(#"{"sources":[{"source":"whatsapp","connected":false}]}"#)), "a never-connected whatsapp does not start a window")
check(!WhatsAppReading.isConnected(sourcesJSON: j(#"{"sources":[{"source":"gmail","connected":true}]}"#)), "gmail alone does not")
check(!WhatsAppReading.isConnected(sourcesJSON: j(#"{"sources":[]}"#)), "no sources")
check(!WhatsAppReading.isConnected(sourcesJSON: j("not json")), "garbage does not")
check(!WhatsAppReading.isConnected(sourcesJSON: j(#"{"sources":[{"source":"whatsapp","connected":"yes"}]}"#)), "a non-boolean connected does not")
check(!WhatsAppReading.isConnected(sourcesJSON: Data()), "empty body does not")

// the cadence: slower when it is not on screen
check(WhatsAppReading.hiddenEvery > WhatsAppReading.visibleEvery, "hidden looks are rarer")


// ---- loading older messages ----
check(WhatsAppHistory.target(0) == 1, "at least one message")
check(WhatsAppHistory.target(10) == 10, "ten is ten")
check(WhatsAppHistory.target(99999) == 100, "at most a hundred")
check(WhatsAppHistory.stopReason(kept: 10, target: 10, stalled: 0, steps: 0, elapsed: 2) == "reached", "stops as soon as it has what was asked")
check(WhatsAppHistory.stopReason(kept: 40, target: 30, stalled: 0, steps: 2, elapsed: 5) == "reached", "stops when it has more than asked")
check(WhatsAppHistory.stopReason(kept: 9, target: 10, stalled: 0, steps: 1, elapsed: 5) == nil, "goes on while short")
check(WhatsAppHistory.stopReason(kept: 1, target: 10, stalled: 0, steps: 1, elapsed: 5, needsPhone: true) == "phone", "stops at once when WhatsApp says the rest is on the phone")
check(WhatsAppHistory.stopReason(kept: 10, target: 10, stalled: 0, steps: 1, elapsed: 5, needsPhone: true) == "reached", "having enough wins over the phone notice")
check(WhatsAppHistory.stopReason(kept: nil, target: 10, stalled: 0, steps: 1, elapsed: 5) == nil, "goes on when the count is unknown")
check(WhatsAppHistory.stopReason(kept: 3, target: 10, stalled: 3, steps: 4, elapsed: 20) == "start", "stops at the start of the chat")
check(WhatsAppHistory.stopReason(kept: 3, target: 10, stalled: 2, steps: 4, elapsed: 20) == nil, "two stalls are not yet the start")
check(WhatsAppHistory.stopReason(kept: 3, target: 30, stalled: 0, steps: WhatsAppHistory.maxSteps, elapsed: 20) == "limit", "a step limit")
check(WhatsAppHistory.stopReason(kept: 3, target: 30, stalled: 0, steps: 3, elapsed: WhatsAppHistory.maxSeconds) == "limit", "a time limit")
check(WhatsAppHistory.firstLook(kept: nil, target: 10) == "noread", "no count after opening: it could not read the chat, so it does not scroll")
check(WhatsAppHistory.firstLook(kept: 0, target: 10) == "noread", "nothing stored after opening: it does not scroll")
check(WhatsAppHistory.firstLook(kept: 10, target: 10) == "reached", "enough on the first look: it does not scroll")
check(WhatsAppHistory.firstLook(kept: 25, target: 10) == "reached", "more than enough on the first look")
check(WhatsAppHistory.firstLook(kept: 6, target: 10) == nil, "short on the first look: it scrolls")
check(WhatsAppHistory.pause.lowerBound >= 2, "steps are never closer than 2 seconds")
check(WhatsAppHistory.kept(fromReply: Data("{\"ok\":true,\"openCount\":12}".utf8)) == 12, "reads the count from the reply")
check(WhatsAppHistory.kept(fromReply: Data("{\"ok\":true}".utf8)) == nil, "no count when the reply has none")
check(WhatsAppHistory.kept(fromReply: nil) == nil, "no count with no reply")
check(WhatsAppHistory.failure(open: "nolist") == "nolist" && WhatsAppHistory.failure(open: "notfound") == "notfound" && WhatsAppHistory.failure(open: "opening") == "noopen" && WhatsAppHistory.failure(open: nil) == "nochat", "each failure says which step failed")

if failures == 0 { print("whatsapp: all checks passed") } else { print("\(failures) FAILED"); exit(1) }
