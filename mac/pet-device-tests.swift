// ---- tests for PetDeviceWire (appended after PetDevice.swift by test-pet-device.sh) ----
var failures = 0
func check(_ ok: Bool, _ what: String) { if !ok { failures += 1; print("FAIL: \(what)") } else { print("ok:   \(what)") } }
func data(_ s: String) -> Data { Data(s.utf8) }

// lines(from:into:): a notification is 20 bytes, a line can be longer, a line can arrive in pieces
do {
    var buf = Data()
    check(PetDeviceWire.lines(from: data("{\"a\":\"do"), into: &buf).isEmpty, "half a line gives nothing yet")
    let got = PetDeviceWire.lines(from: data("ne\"}\n{\"a\":\"x\"}\n"), into: &buf)
    check(got == ["{\"a\":\"done\"}", "{\"a\":\"x\"}"], "the rest completes it, and two lines in one chunk both come out")
    check(buf.isEmpty, "nothing is left over")
}
do {
    var buf = Data()
    let got = PetDeviceWire.lines(from: data("\n\n  \n{\"a\":1}\r\n"), into: &buf)
    check(got == ["{\"a\":1}"], "blank lines are skipped and CRLF is trimmed")
}
do {
    var buf = Data()
    let long = String(repeating: "x", count: PetDeviceWire.maxLine + 10)
    let got = PetDeviceWire.lines(from: data(long + "\nok\n"), into: &buf)
    check(got == ["ok"], "a line over the limit is dropped, the next one still arrives")
}
do {
    var buf = Data()
    _ = PetDeviceWire.lines(from: Data(repeating: 0x61, count: PetDeviceWire.maxLine + 50), into: &buf)
    check(buf.isEmpty, "a runaway with no newline does not grow the buffer for ever")
    let got = PetDeviceWire.lines(from: data("fresh\n"), into: &buf)
    check(got == ["fresh"], "and the link recovers afterwards")
}
do {
    var buf = Data()
    let bad = Data([0xff, 0xfe, 0x0a])
    check(PetDeviceWire.lines(from: bad, into: &buf).isEmpty, "bytes that are not UTF-8 are dropped")
}

// packets(for:mtu:): one JSON line cut to the packet size
do {
    let ev: [String: Any] = ["v": 1, "e": "news", "id": "news:m1", "from": "Priya", "line": String(repeating: "word ", count: 60)]
    let pk = PetDeviceWire.packets(for: ev, mtu: 20)!
    check(pk.allSatisfy { $0.count <= 20 }, "no packet is bigger than the link allows")
    let joined = pk.reduce(Data()) { $0 + $1 }
    check(joined.last == 10, "the line ends with a newline")
    let obj = try? JSONSerialization.jsonObject(with: joined.dropLast()) as? [String: Any]
    check(obj?["id"] as? String == "news:m1" && obj?["v"] as? Int == 1, "putting the packets back together gives the same event")
    check(PetDeviceWire.packets(for: ev, mtu: 5)!.allSatisfy { $0.count <= 20 }, "a silly small mtu still uses at least 20 bytes")
    check(PetDeviceWire.packets(for: ev, mtu: 244)!.count < pk.count, "a bigger mtu needs fewer packets")
}
do {
    let tooBig: [String: Any] = ["e": "news", "line": String(repeating: "x", count: 800)]
    check(PetDeviceWire.packets(for: tooBig, mtu: 244) == nil, "an event too big for the board's buffer is refused, not truncated")
    check(PetDeviceWire.packets(for: ["bad": Date()], mtu: 244) == nil, "something that is not JSON is refused")
}
do {
    // a round trip through the same code in both directions, with the awkward split points
    let ev: [String: Any] = ["v": 1, "a": "answer", "id": "ask:s1:t", "val": "Yes — 100% ✓"]
    var buf = Data()
    var lines: [String] = []
    for p in PetDeviceWire.packets(for: ev, mtu: 7)! { lines += PetDeviceWire.lines(from: p, into: &buf) }
    check(lines.count == 1, "a line cut into tiny packets comes back as one line")
    let obj = try? JSONSerialization.jsonObject(with: Data(lines[0].utf8)) as? [String: Any]
    check(obj?["val"] as? String == "Yes — 100% ✓", "multi-byte characters survive being cut between packets")
}

// PetAudioRecorder: what you say to the pet, put back together from the board's frames
func frame(_ type: UInt8, _ seq: Int, _ payload: [UInt8] = []) -> Data { Data([type, UInt8(seq % 256)] + payload) }
do {
    var r = PetAudioRecorder()
    check(r.feed(frame(2, 0, [1, 2, 3])) == .junk, "audio before a start is ignored")
    check(r.feed(frame(1, 0, [0x1F, 0x40])) == .start(rate: 8000), "a start frame announces the sample rate")
    check(r.feed(frame(2, 1, [0xFF, 0xFF, 0xFF])) == .audio(3), "an audio frame carries its samples")
    check(r.feed(frame(2, 2, [0x80, 0x00])) == .audio(2), "and the next one follows")
    check(r.feed(frame(3, 3)) == .end, "an end frame completes it")
    check(r.missing == 0, "no frames were lost")
    check(r.pcm.count == 10, "five samples of two bytes each")
    check(PetAudioRecorder.ulaw(0xFF) == 0, "mu-law 0xFF is silence")
    check(PetAudioRecorder.ulaw(0x80) > 30000 && PetAudioRecorder.ulaw(0x00) < -30000, "mu-law extremes are loud, with opposite signs")
    let w = r.wav()
    check(String(data: w.prefix(4), encoding: .ascii) == "RIFF" && String(data: w[8..<12], encoding: .ascii) == "WAVE", "the file is a WAV")
    check(w.count == 44 + 10, "a 44 byte header then the samples")
    check(w[24] == 0x40 && w[25] == 0x1F, "the header says 8000 Hz")
}
do {
    var r = PetAudioRecorder()
    r.feed(frame(1, 250, [0x1F, 0x40]))
    for s in 251..<256 { r.feed(frame(2, s, [0xFF])) }
    r.feed(frame(2, 0, [0xFF]))          // the sequence wraps past 255
    check(r.missing == 0, "the sequence number wrapping round is not a loss")
    r.feed(frame(2, 4, [0xFF]))          // 1, 2, 3 never came
    check(r.missing == 3, "three frames missing is counted as three")
}
do {
    var r = PetAudioRecorder()
    r.feed(frame(1, 0, [0x1F, 0x40])); r.feed(frame(2, 1, [0xFF, 0xFF]))
    r.feed(frame(1, 9, [0x1F, 0x40]))
    check(r.pcm.isEmpty && r.missing == 0, "a new recording starts clean")
    check(r.feed(Data([2])) == .junk, "a frame too short to mean anything is junk")
    check(r.feed(frame(9, 10)) == .junk, "an unknown frame type is junk")
    r.feed(frame(1, 0, [0x00, 0x01]))
    check(r.rate == 8000, "an impossible sample rate falls back to 8000")
}
do {
    var r = PetAudioRecorder()
    r.feed(frame(1, 0, [0x1F, 0x40]))
    var seq = 1, ended = false
    while !ended && seq < 20000 { ended = r.feed(frame(2, seq, [UInt8](repeating: 0xFF, count: 200))) == .end; seq += 1 }
    check(ended, "a runaway stream is cut off")
    check(r.pcm.count / 2 <= PetAudioRecorder.maxSamples, "and never grows past the limit")
}

// PetSpeech: the answer read aloud on the board
do {
    check(PetSpeech.ulawEncode(0) == 0xFF, "silence encodes to 0xFF")
    check(PetSpeech.ulawEncode(32767) == 0x80 && PetSpeech.ulawEncode(-32768) == 0x00, "the loudest samples encode to the extremes")
    var worst = 0
    for v in stride(from: -32768, through: 32767, by: 7) {
        let back = Int(PetAudioRecorder.ulaw(PetSpeech.ulawEncode(Int16(v))))
        worst = max(worst, abs(back - v) - max(0, abs(v) / 16))   // mu-law error grows with loudness: allow about 6%
    }
    check(worst <= 140, "encoding then decoding stays close to the original (mu-law, about 6 percent)")
    check(PetSpeech.normalised([]).isEmpty, "nothing to scale is nothing")
    check(PetSpeech.normalised([0, 0, 0]) == [0, 0, 0], "silence stays silence")
    let quiet = PetSpeech.normalised([100, -200, 50])
    check(quiet.map { abs(Int($0)) }.max() == 29490, "the loudest point goes to 90% of full scale")
    check(quiet[1] < 0 && quiet[0] > 0, "and the signs are kept")
    check(PetSpeech.normalised([32767, -32768]).allSatisfy { abs(Int($0)) <= 32767 }, "a full scale input cannot overflow")
}
do {
    let pcm = [Int16](repeating: 1000, count: 16000)          // one second
    let fr = PetSpeech.frames(pcm: pcm, payload: 182)
    check(fr.first?.data.count == 4 && fr.first?.data[0] == 1, "the first frame starts the answer and carries the rate")
    check(Int(fr.first!.data[2]) << 8 | Int(fr.first!.data[3]) == 16000, "the rate is 16000")
    check(fr.last?.data.count == 2 && fr.last?.data[0] == 3, "the last frame ends it")
    check(fr.dropFirst().dropLast().allSatisfy { $0.data[0] == 2 && $0.data.count <= 2 + 182 }, "audio frames fit the packet")
    check(fr.reduce(0, { $0 + $1.audioBytes }) == 16000, "every sample is in some frame, none twice")
    check(fr.enumerated().allSatisfy { Int($1.data[1]) == $0 % 256 }, "the sequence numbers count up from zero and wrap")
    check(PetSpeech.frames(pcm: [], payload: 100).count == 2, "no audio is just a start and an end")
    check(PetSpeech.frames(pcm: [Int16](repeating: 7, count: 100), payload: 1).dropFirst().first!.audioBytes == 16, "a silly small payload is raised to a sane one")
    let longPcm = [Int16](repeating: 5, count: 16000 * 90)
    check(PetSpeech.frames(pcm: longPcm, payload: 200).reduce(0, { $0 + $1.audioBytes }) == 16000 * PetSpeech.maxSeconds, "an answer longer than a minute is cut there")
}
do {
    let fr = PetSpeech.frames(pcm: [Int16](repeating: 1000, count: 16000 * 10), payload: 200)
    let n0 = PetSpeech.framesDue(fr, elapsed: 0)
    let sent0 = fr.prefix(n0).reduce(0) { $0 + $1.audioBytes }
    check(n0 >= 1 && sent0 <= Int(16000 * PetSpeech.leadSeconds), "at the start it sends the start frame and about 0.8 s of audio, no more")
    let n3 = PetSpeech.framesDue(fr, elapsed: 3)
    let sent3 = fr.prefix(n3).reduce(0) { $0 + $1.audioBytes }
    check(sent3 > sent0 && Double(sent3) <= 16000 * (3 * PetSpeech.pace + PetSpeech.leadSeconds), "after 3 s it is a little ahead of what has played, not far ahead")
    check(Double(sent3) / 16000 - 3 < 1.5, "never more than 1.5 s ahead of the speaker, so the board's 12 s buffer cannot fill")
    check(PetSpeech.framesDue(fr, elapsed: 1000) == fr.count, "late enough, everything has been sent, including the end")
    check(PetSpeech.framesDue(fr, elapsed: -5) == n0, "a clock that went backwards sends no extra")
}
do {
    // A real round trip: a tone through the Mac's own AAC encoder, then back to 16 kHz speech.
    let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("pet-test-\(UUID().uuidString).m4a")
    let say = Process()
    say.executableURL = URL(fileURLWithPath: "/usr/bin/say")
    say.arguments = ["-o", tmp.path, "--file-format=m4af", "--data-format=aac", "New message"]
    try? say.run(); say.waitUntilExit()
    if let m4a = try? Data(contentsOf: tmp), let pcm = PetSpeech.pcm16k(fromAudioFile: m4a) {
        let secs = Double(pcm.count) / 16000
        check(secs > 0.4 && secs < 3, "the Mac's own speech file is read back as about a second of audio (\(String(format: "%.2f", secs)) s)")
        let peak = pcm.reduce(0) { max($0, abs(Int($1))) }
        check(peak > 2000, "and it is not silent (peak \(peak))")
        let fr = PetSpeech.frames(pcm: pcm, payload: 182)
        check(fr.count > 10 && fr.last?.data[0] == 3, "and becomes a sensible run of frames")
    } else {
        check(false, "the Mac's own speech file could not be read back")
    }
    try? FileManager.default.removeItem(at: tmp)
    check(PetSpeech.pcm16k(fromAudioFile: Data([1, 2, 3, 4])) == nil, "bytes that are not audio are refused, not guessed at")
    check(PetSpeech.pcm16k(fromAudioFile: Data()) == nil, "nothing is refused")
}

do {
    var r = PetAudioRecorder()
    r.feed(frame(1, 0, [0x1F, 0x40])); r.feed(frame(2, 1, [0xFF, 0xFF])); r.feed(frame(2, 2, [0xFF]))
    check(r.feed(frame(3, 3)) == .end, "the first end frame completes the recording")
    check(r.feed(frame(3, 3)) == .junk, "the same end frame arriving a second time is ignored, not handed over again")
    check(r.feed(frame(2, 4, [0xFF])) == .junk, "and audio after the end is ignored until a new recording starts")
}
do {
    var r = PetAudioRecorder()
    r.feed(frame(1, 0, [0x1F, 0x40])); r.feed(frame(2, 1, [0xFF, 0xFF])); r.feed(frame(2, 2, [0xFF, 0xFF]))
    check(r.feed(frame(2, 2, [0xFF, 0xFF])) == .junk, "a data frame delivered twice is dropped")
    check(r.pcm.count == 8 && r.missing == 0, "and does not add audio or count as a loss")
}

do {
    // The bug that made spoken answers play at a quarter of real time: a link that takes only a few frames at a time
    // must be driven again as soon as it says it has room, not only on the next 50 ms timer tick.
    let fr = PetSpeech.frames(pcm: [Int16](repeating: 1000, count: 16000 * 6), payload: 198)   // 6 s of speech
    func run(carryOnWhenReady: Bool) -> Double {
        var s = PetSpeech.Sender(frames: fr)
        var t = 0.0                       // seconds on the clock
        var written = 0, room = 1         // the real link: it took ONE frame, then was full until the next tick (410 frames in 20.5 s)
        func pump() { s.pump(elapsed: t, canSend: { room > 0 }, write: { _ in room -= 1; written += 1 }) }
        while !s.finished && t < 60 {
            pump()                         // the 50 ms timer tick
            t += 0.05
            room = 1                       // time passes, the link drains one frame's worth and reports it has room
            if carryOnWhenReady { for _ in 0..<40 { pump(); room = max(room, 0) + 1 } } // peripheralIsReady fires again after each write, so it keeps going while due
        }
        return t
    }
    let fixed = run(carryOnWhenReady: true), old = run(carryOnWhenReady: false)
    check(fixed < 8, "with the fix, 6 s of speech is all written in about 6 s (took \(String(format: "%.1f", fixed)) s)")
    check(old > fixed * 2.5, "the old behaviour (one frame per 50 ms tick) took far longer, so this test catches the bug (old \(String(format: "%.1f", old)) s)")
}
do {
    // A sender never writes past what is due, and never skips a frame, whatever the link does.
    let fr = PetSpeech.frames(pcm: [Int16](repeating: 1000, count: 16000 * 3), payload: 198)
    var s = PetSpeech.Sender(frames: fr)
    var seen: [Data] = []
    s.pump(elapsed: 0, canSend: { true }, write: { seen.append($0) })
    let lead = seen.reduce(0) { $0 + max(0, $1.count - 2) }
    check(!seen.isEmpty && lead <= Int(16000 * PetSpeech.leadSeconds) + 200, "at the start it writes only about 0.8 s ahead")
    s.pump(elapsed: 0, canSend: { false }, write: { _ in seen.append(Data()) })
    check(seen.last?.isEmpty == false, "a link with no room gets nothing")
    s.pump(elapsed: 100, canSend: { true }, write: { seen.append($0) })
    check(s.finished && seen.count == fr.count, "given time and room, every frame is written exactly once")
    check(zip(seen, fr).allSatisfy { $0.0 == $0.1.data }, "and in order")
}

// backoff(failures:)
check(PetDeviceWire.backoff(failures: 0) == 1, "first retry after 1 second")
check(PetDeviceWire.backoff(failures: 3) == 8, "then it backs off")
check(PetDeviceWire.backoff(failures: 50) == 30, "and never waits more than 30 seconds")
check(PetDeviceWire.backoff(failures: -4) == 1, "a negative count is treated as none")

if failures > 0 { print("\(failures) FAILED"); exit(1) }
print("all pet device tests passed")
