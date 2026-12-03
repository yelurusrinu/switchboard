// Tests for CallDecision. Time is passed in, so each case is a short script of 3-second ticks.
var failures = 0
func check(_ ok: Bool, _ what: String) { if !ok { failures += 1; print("FAIL: \(what)") } else { print("ok:   \(what)") } }

let t0 = Date(timeIntervalSince1970: 1_800_000_000)
func at(_ s: Double) -> Date { t0.addingTimeInterval(s) }

/// Runs ticks every 3 s: each step is (micBusy, dispatchUsing). Returns the actions in order.
func run(_ steps: [(Bool, Bool)], from start: Double = 0, on d: inout CallDecision) -> [CallDecision.Action] {
    var out: [CallDecision.Action] = []
    for (i, s) in steps.enumerated() { out.append(d.tick(now: at(start + Double(i) * 3), micBusy: s.0, dispatchUsing: s.1)) }
    return out
}
func offers(_ a: [CallDecision.Action]) -> Int { a.filter { $0 == .offer }.count }

// 1. Someone else's call: the mic is busy and Dispatch is not using it. After 10 s it is offered, once.
do {
    var d = CallDecision()
    let a = run(Array(repeating: (true, false), count: 8), on: &d)
    check(offers(a) == 1, "a call on the mic is offered once")
    check(a[0] == .none && a[1] == .none && a[2] == .none, "not offered in the first seconds")
}

// 2. THE BUG: dictating. The mic is busy because Dispatch is using it. Never a call, however long.
do {
    var d = CallDecision()
    let a = run(Array(repeating: (true, true), count: 30), on: &d)
    check(offers(a) == 0, "dictation (Dispatch's own use) is never offered as a call, even for 90 s")
}

// 3. Dictation that ends: the device takes a moment to report idle. Not a call for a few seconds after.
do {
    var d = CallDecision()
    var steps: [(Bool, Bool)] = Array(repeating: (true, true), count: 5)     // dictating
    steps += Array(repeating: (true, false), count: 2)                        // Dispatch let go, device still reports busy
    steps += Array(repeating: (false, false), count: 3)                       // then idle
    let a = run(steps, on: &d)
    check(offers(a) == 0, "the moment after dictation, while the device still says busy, is not a call")
}

// 3b. The grace is what matters: the device keeps saying busy for a few ticks after Dispatch lets go. Without a
// grace the ten-second count would start the instant dictation ends, so a lag of twelve seconds (longer than
// the call threshold) would be taken for a call. With it, the count starts only after the grace.
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, true), count: 2), on: &d)             // 0..3 s dictating
    a += run(Array(repeating: (true, false), count: 5), from: 6, on: &d)      // 6..18 s: Dispatch done, device still busy
    a += run(Array(repeating: (false, false), count: 3), from: 21, on: &d)    // then idle
    check(offers(a) == 0, "twelve seconds of the device lagging after dictation is not a call")
}
// And a mic that stays busy long after the grace IS something else using it.
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, true), count: 2), on: &d)
    a += run(Array(repeating: (true, false), count: 12), from: 6, on: &d)     // busy from 6 s to 39 s
    check(offers(a) == 1, "a mic still busy well after the grace is a call")
}

// 4. A call that starts right after dictating is still found (the grace is short).
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, true), count: 3), on: &d)             // 0..6 s dictating
    a += run(Array(repeating: (true, false), count: 10), from: 9, on: &d)     // a call from 9 s on
    check(offers(a) == 1, "a real call right after dictation is still offered")
}

// 5. Dispatch's own use in the middle of a call does not end it or re-offer it.
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, false), count: 6), on: &d)            // call on, offered
    a += run(Array(repeating: (true, true), count: 4), from: 18, on: &d)      // dictating during the call
    a += run(Array(repeating: (true, false), count: 8), from: 30, on: &d)     // call carries on
    check(offers(a) == 1, "dictating during a call neither ends it nor offers notes again")
}

// 6. The call ends: reported once, and a later call is offered again.
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, false), count: 6), on: &d)
    a += run(Array(repeating: (false, false), count: 2), from: 18, on: &d)
    check(a.filter { $0 == .ended }.count == 1, "the end of a call is reported once")
    a += run(Array(repeating: (true, false), count: 6), from: 40, on: &d)
    check(offers(a) == 2, "the next call is offered again")
}

// 7. A short use by something else (a voice memo, 6 s) is not a call.
do {
    var d = CallDecision()
    var a = run(Array(repeating: (true, false), count: 2), on: &d)
    a += run(Array(repeating: (false, false), count: 3), from: 6, on: &d)
    check(offers(a) == 0, "a few seconds of someone else's use is not a call")
}

// 8. Nothing busy, nothing happens.
do {
    var d = CallDecision()
    let a = run(Array(repeating: (false, false), count: 10), on: &d)
    check(a.allSatisfy { $0 == .none }, "an idle mic does nothing")
}

print(failures == 0 ? "ALL PASS" : "\(failures) FAILED")
exit(failures == 0 ? 0 : 1)
