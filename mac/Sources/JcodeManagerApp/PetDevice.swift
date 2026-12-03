// The desk pet (an ES3C28P board) over Bluetooth LE: the same cards as the floating pet, on a small screen.
//
// This file only MOVES JSON lines. The page (web/src/components/usePetDevice.ts) decides what to show and what
// a tap on the board may do; the board's firmware (pet_ble.h) draws it. Nothing here reads the Inbox, sends a
// message, or decides anything for the person.
//
//   Service  D15A0001-9E4B-4F7A-8C3D-5E7A1B2C3D4E   advertised as "Dispatch Pet"
//   RX       D15A0002-...   this Mac writes JSON lines to the board
//   TX       D15A0003-...   the board notifies JSON lines back
//
// Off until the person turns "Desk pet" on in the menu (macOS then asks once for Bluetooth).

import AppKit
import AVFoundation
import CoreBluetooth
import WebKit

/// Splitting lines out of a stream of notifications, and cutting a line into packets. No Bluetooth in here, so
/// the rules can be tested without a board (mac/test-pet-device.sh).
enum PetDeviceWire {
    /// Longest line accepted from the board. Anything longer is dropped, not buffered forever.
    static let maxLine = 1024

    /// Appends `chunk` to `buffer` and returns the complete lines (without the newline), keeping any partial line.
    static func lines(from chunk: Data, into buffer: inout Data) -> [String] {
        buffer.append(chunk)
        var out: [String] = []
        while let nl = buffer.firstIndex(of: 10) {
            let raw = buffer[buffer.startIndex..<nl]
            buffer.removeSubrange(buffer.startIndex...nl)
            if raw.isEmpty || raw.count > maxLine { continue }
            if let s = String(data: raw, encoding: .utf8) { out.append(s.trimmingCharacters(in: .whitespacesAndNewlines)) }
        }
        if buffer.count > maxLine { buffer.removeAll() }   // a runaway line with no end
        return out.filter { !$0.isEmpty }
    }

    /// One JSON object as a line, cut into packets of at most `mtu` bytes. Nil when it is not an object or is too long
    /// for the board's buffer.
    static func packets(for event: [String: Any], mtu: Int) -> [Data]? {
        guard JSONSerialization.isValidJSONObject(event),
              let json = try? JSONSerialization.data(withJSONObject: event),
              json.count < 700 else { return nil }
        var bytes = json
        bytes.append(10)
        let size = max(20, mtu)
        var out: [Data] = []
        var i = 0
        while i < bytes.count {
            let end = min(bytes.count, i + size)
            out.append(bytes.subdata(in: i..<end))
            i = end
        }
        return out
    }

    /// How long to wait before the next scan when the link keeps failing: 1, 2, 4 ... 30 seconds.
    static func backoff(failures: Int) -> TimeInterval { min(30, pow(2, Double(max(0, min(failures, 5))))) }
}

/// What you say to the desk pet arrives as small frames on the audio characteristic: [type][sequence][payload].
/// Type 1 starts a recording (payload: sample rate, two bytes big endian), type 2 carries 8-bit mu-law samples,
/// type 3 ends it. This puts them back together. No Bluetooth in here either, so it is tested on its own.
struct PetAudioRecorder {
    enum Frame: Equatable { case start(rate: Int), audio(Int), end, junk }
    private(set) var rate = 8000
    private(set) var pcm = Data()          // 16-bit little endian, mono
    private(set) var missing = 0           // frames the link lost (gaps in the sequence)
    private(set) var recording = false
    private var expect: Int?
    /// Longest recording kept. The board stops at 12 seconds; this is a safety net against a runaway link.
    static let maxSamples = 8000 * 30

    static func ulaw(_ b: UInt8) -> Int16 {
        let u = Int(~b & 0xFF)
        var s = (((u & 15) << 3) + 132) << ((u >> 4) & 7)
        s -= 132
        return Int16((u & 0x80) != 0 ? -s : s)
    }

    /// Feed one notification. Returns what kind of frame it was; `.end` means the recording is complete.
    @discardableResult
    mutating func feed(_ d: Data) -> Frame {
        guard d.count >= 2 else { return .junk }
        let type = d[d.startIndex], seq = Int(d[d.startIndex + 1])
        if type == 1 {                                   // a new recording forgets the last one
            pcm.removeAll(); missing = 0; expect = (seq + 1) % 256; recording = true
            rate = d.count >= 4 ? Int(d[d.startIndex + 2]) << 8 | Int(d[d.startIndex + 3]) : 8000
            if rate < 4000 || rate > 48000 { rate = 8000 }
            return .start(rate: rate)
        }
        guard recording else { return .junk }
        if let e = expect, seq != e {
            // A frame we already have (a duplicate) is dropped; a gap is counted as lost frames.
            let ahead = (seq - e + 256) % 256
            if ahead > 128 { return .junk }
            missing += ahead
        }
        expect = (seq + 1) % 256
        switch type {
        case 2:
            let payload = d.dropFirst(2)
            if pcm.count / 2 + payload.count > Self.maxSamples { recording = false; return .end }
            for b in payload { var s = Self.ulaw(b); pcm.append(Data(bytes: &s, count: 2)) }
            return .audio(payload.count)
        case 3:
            // Only an open recording can end. A repeated end frame (the link may deliver a notification twice) must not
            // hand the same recording over a second time.
            recording = false
            return .end
        default:
            return .junk
        }
    }

    var seconds: Double { Double(pcm.count / 2) / Double(rate) }

    /// The recording as a WAV file (what Whisper takes).
    func wav() -> Data {
        var h = Data()
        func u32(_ v: UInt32) { var x = v.littleEndian; h.append(Data(bytes: &x, count: 4)) }
        func u16(_ v: UInt16) { var x = v.littleEndian; h.append(Data(bytes: &x, count: 2)) }
        h.append(Data("RIFF".utf8)); u32(UInt32(36 + pcm.count)); h.append(Data("WAVEfmt ".utf8))
        u32(16); u16(1); u16(1); u32(UInt32(rate)); u32(UInt32(rate * 2)); u16(2); u16(16)
        h.append(Data("data".utf8)); u32(UInt32(pcm.count)); h.append(pcm)
        return h
    }
}

/// What the pet says out loud: the reply turned into audio on the Mac (the same voice as the floating pet), cut into
/// small frames for the board's speaker, and sent no faster than it is played. No Bluetooth in here, so it is tested
/// on its own. Frames are [type][sequence][payload]: type 1 starts an answer (payload: sample rate, 16000), type 2
/// carries 8-bit mu-law samples, type 3 ends it. The board plays from a buffer of about 12 seconds.
enum PetSpeech {
    static let rate = 16000
    /// Longest answer spoken. The text is clipped before this, so it is a safety net.
    static let maxSeconds = 60
    /// Keep this far ahead of the board's playing, and no more: the board's buffer holds 12 seconds.
    static let leadSeconds = 0.8
    /// A touch faster than real time, so a slow packet does not starve the speaker; it never runs far ahead.
    static let pace = 1.05

    static func ulawEncode(_ pcm: Int16) -> UInt8 {
        var s = Int(pcm)
        var sign = 0
        if s < 0 { s = -s; sign = 0x80 }
        if s > 32635 { s = 32635 }
        s += 132
        var ex = 7
        var m = 0x4000
        while (s & m) == 0 && ex > 0 { ex -= 1; m >>= 1 }
        let mant = (s >> (ex + 3)) & 0x0F
        return UInt8(truncatingIfNeeded: ~(sign | (ex << 4) | mant))
    }

    /// Scales speech so its loudest point is 90% of full scale: every answer is about equally loud, and none clips.
    static func normalised(_ pcm: [Int16]) -> [Int16] {
        let peak = pcm.reduce(0) { max($0, abs(Int($1))) }
        guard peak > 0 else { return pcm }
        let k = 29490.0 / Double(peak)
        return pcm.map { Int16(max(-32767, min(32767, (Double($0) * k).rounded()))) }
    }

    struct Frame: Equatable { let data: Data; let audioBytes: Int }

    /// The whole answer as frames: a start, the audio in pieces of `payload` samples, an end.
    static func frames(pcm: [Int16], payload: Int) -> [Frame] {
        let size = max(16, min(200, payload))
        let samples = Array(normalised(pcm).prefix(rate * maxSeconds))
        var seq = 0
        func head(_ type: UInt8) -> [UInt8] { defer { seq = (seq + 1) % 256 }; return [type, UInt8(seq)] }
        var out = [Frame(data: Data(head(1) + [UInt8(rate >> 8), UInt8(rate & 0xFF)]), audioBytes: 0)]
        var i = 0
        while i < samples.count {
            let end = min(samples.count, i + size)
            out.append(Frame(data: Data(head(2) + samples[i..<end].map(ulawEncode)), audioBytes: end - i))
            i = end
        }
        out.append(Frame(data: Data(head(3)), audioBytes: 0))
        return out
    }

    /// How many frames may have been sent `elapsed` seconds after the start: enough to stay `leadSeconds` ahead of playing.
    static func framesDue(_ frames: [Frame], elapsed: Double) -> Int {
        let allowed = Int(Double(rate) * (max(0, elapsed) * pace + leadSeconds))
        var sent = 0, n = 0
        for f in frames {
            if f.audioBytes > 0 && sent + f.audioBytes > allowed { break }
            sent += f.audioBytes; n += 1
        }
        return n
    }

    /// Streams frames to a link that takes a few at a time. `canSend` says whether the link has room right now and
    /// `write` hands it one frame. Call `pump` on every timer tick AND whenever the link reports it has room again:
    /// each call sends as many due frames as the link will take, then stops until the next call. Pure, so the exact
    /// bug it exists to prevent (carrying on only at the next timer tick, one frame per tick) can be tested.
    struct Sender {
        let frames: [Frame]
        private(set) var sent = 0
        init(frames: [Frame]) { self.frames = frames }
        var finished: Bool { sent >= frames.count }
        mutating func pump(elapsed: Double, canSend: () -> Bool, write: (Data) -> Void) {
            let due = PetSpeech.framesDue(frames, elapsed: elapsed)
            while sent < due, canSend() {
                write(frames[sent].data)
                sent += 1
            }
        }
    }

    /// An audio file (what the server's /speech/speak returns, AAC in an .m4a) as 16 kHz mono 16-bit samples.
    static func pcm16k(fromAudioFile data: Data) -> [Int16]? {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("dispatch-pet-\(UUID().uuidString).m4a")
        do { try data.write(to: url) } catch { return nil }
        defer { try? FileManager.default.removeItem(at: url) }
        guard let file = try? AVAudioFile(forReading: url), file.length > 0 else { return nil }
        let inFmt = file.processingFormat
        guard let outFmt = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: Double(rate), channels: 1, interleaved: true),
              let conv = AVAudioConverter(from: inFmt, to: outFmt) else { return nil }
        let inFrames = AVAudioFrameCount(file.length)
        guard let inBuf = AVAudioPCMBuffer(pcmFormat: inFmt, frameCapacity: inFrames), (try? file.read(into: inBuf)) != nil else { return nil }
        let outCap = AVAudioFrameCount(Double(inFrames) * Double(rate) / inFmt.sampleRate) + 2048
        guard let outBuf = AVAudioPCMBuffer(pcmFormat: outFmt, frameCapacity: outCap) else { return nil }
        var gave = false
        var err: NSError?
        let status = conv.convert(to: outBuf, error: &err) { _, st in
            if gave { st.pointee = .endOfStream; return nil }
            gave = true; st.pointee = .haveData; return inBuf
        }
        guard status != .error, err == nil, let ch = outBuf.int16ChannelData, outBuf.frameLength > 0 else { return nil }
        return Array(UnsafeBufferPointer(start: ch[0], count: Int(outBuf.frameLength)))
    }
}

final class PetDevice: NSObject, CBCentralManagerDelegate, CBPeripheralDelegate {
    static let shared = PetDevice()
    static let wantedKey = "deskPetWanted"
    static var wanted: Bool {
        get { UserDefaults.standard.object(forKey: wantedKey) as? Bool ?? false }
        set { UserDefaults.standard.set(newValue, forKey: wantedKey) }
    }

    private let service = CBUUID(string: "D15A0001-9E4B-4F7A-8C3D-5E7A1B2C3D4E")
    private let rxUUID = CBUUID(string: "D15A0002-9E4B-4F7A-8C3D-5E7A1B2C3D4E")
    private let txUUID = CBUUID(string: "D15A0003-9E4B-4F7A-8C3D-5E7A1B2C3D4E")
    private let audUUID = CBUUID(string: "D15A0004-9E4B-4F7A-8C3D-5E7A1B2C3D4E")
    private let spkUUID = CBUUID(string: "D15A0005-9E4B-4F7A-8C3D-5E7A1B2C3D4E")
    private var spk: CBCharacteristic?
    private var speaking: PetSpeech.Sender?
    private var speakStart = Date()
    private var speakTimer: Timer?
    private var audio = PetAudioRecorder()

    /// Called with a finished recording of what you said to the pet (a WAV file) and how many frames the link lost.
    var onSpeech: ((_ wav: Data, _ seconds: Double, _ missing: Int) -> Void)?

    private var central: CBCentralManager?
    private var pet: CBPeripheral?
    private var rx: CBCharacteristic?
    private var inbox = Data()
    private var failures = 0
    private var queue: [Data] = []
    private var sending = false
    private var sendingSince = Date.distantPast

    /// Where lines from the board go (the floating pet's page) and the link's state.
    var deliver: ((_ connected: Bool?, _ line: String?) -> Void)?
    private(set) var connected = false

    /// Starts (or stops) looking for the board. The Bluetooth permission prompt appears the first time.
    func setEnabled(_ on: Bool) {
        Self.wanted = on
        if on {
            if central == nil { central = CBCentralManager(delegate: self, queue: .main) }
            else if central?.state == .poweredOn { scan() }
        } else {
            central?.stopScan()
            if let p = pet { central?.cancelPeripheralConnection(p) }
            pet = nil; rx = nil
            setConnected(false)
        }
    }

    /// Called at launch: only when the person asked for it, so nobody gets a Bluetooth prompt they did not expect.
    func resumeIfWanted() { if Self.wanted { setEnabled(true) } }

    /// The answer, read aloud on the board. `audio` is what the server's /speech/speak returned (an .m4a). It is
    /// turned into 16 kHz speech and streamed to the board's speaker as fast as it plays (never far ahead of it).
    /// Returns false when the board is not connected, has no speaker characteristic (an older build), or the audio
    /// could not be read. A newer answer replaces one still being spoken.
    @discardableResult
    func speak(audioFile audio: Data) -> Bool {
        guard connected, pet != nil, spk != nil, let pcm = PetSpeech.pcm16k(fromAudioFile: audio) else { return false }
        return speak(pcm: pcm)
    }

    /// The same, from samples already converted (so the conversion can be done off the main thread).
    @discardableResult
    func speak(pcm: [Int16]) -> Bool {
        guard connected, pet != nil, spk != nil, !pcm.isEmpty else { return false }
        let mtu = pet?.maximumWriteValueLength(for: .withoutResponse) ?? 20
        speakTimer?.invalidate()
        speaking = PetSpeech.Sender(frames: PetSpeech.frames(pcm: pcm, payload: max(16, min(200, mtu - 2))))
        speakStart = Date()
        let t = Timer(timeInterval: 0.05, repeats: true) { [weak self] _ in self?.speakTick() }
        RunLoop.main.add(t, forMode: .common)
        speakTimer = t
        speakTick()
        return true
    }

    func stopSpeaking() { speakTimer?.invalidate(); speakTimer = nil; speaking = nil }

    private func speakTick() {
        guard connected, let p = pet, let ch = spk, var s = speaking else { return stopSpeaking() }
        // Send what is due while the link has room. When it is full, stop here: CoreBluetooth calls
        // peripheralIsReady(toSendWriteWithoutResponse:) the moment there is room, and that calls this again. Waiting
        // for the next timer tick instead (what this did at first) sent one frame per 50 ms, a quarter of real time.
        s.pump(elapsed: Date().timeIntervalSince(speakStart), canSend: { p.canSendWriteWithoutResponse },
               write: { p.writeValue($0, for: ch, type: .withoutResponse) })
        speaking = s
        if s.finished { stopSpeaking() }
    }

    func peripheralIsReady(toSendWriteWithoutResponse peripheral: CBPeripheral) {
        if speaking != nil { speakTick() }
    }

    /// The page asks for its state when it loads.
    func pageReady() { deliver?(connected, nil) }

    /// One event from the page to the board.
    func send(_ event: [String: Any]) {
        guard connected, let p = pet, let packets = PetDeviceWire.packets(for: event, mtu: p.maximumWriteValueLength(for: .withResponse)) else { return }
        queue.append(contentsOf: packets)
        pump()
    }

    private func pump() {
        guard !sending, let p = pet, let rx = rx, !queue.isEmpty else { return }
        sending = true
        sendingSince = Date()
        p.writeValue(queue.removeFirst(), for: rx, type: .withResponse)
        armWriteWatchdog()
    }

    /// A write the board never acknowledges would leave `sending` set for ever and the Mac silent: nothing more would
    /// reach the pet until the link dropped. If an acknowledgement has not come in 3 seconds, give up on that write,
    /// drop what was queued (a half-sent line is useless to the board anyway) and carry on with the next event.
    private func armWriteWatchdog() {
        let started = sendingSince
        DispatchQueue.main.asyncAfter(deadline: .now() + 3) { [weak self] in
            guard let self = self, self.sending, self.sendingSince == started else { return }
            Self.note("desk pet: a write was never acknowledged, clearing the queue")
            self.sending = false
            self.queue.removeAll()
        }
    }

    static func note(_ s: String) { NSLog("%@", s) }

    private func scan() {
        guard let c = central, c.state == .poweredOn, pet == nil else { return }
        c.scanForPeripherals(withServices: [service], options: nil)
    }

    private func setConnected(_ on: Bool) {
        if connected == on { return }
        connected = on
        if !on { queue.removeAll(); sending = false; inbox.removeAll(); stopSpeaking() }
        deliver?(on, nil)
    }

    private func retryLater() {
        let wait = PetDeviceWire.backoff(failures: failures)
        failures += 1
        DispatchQueue.main.asyncAfter(deadline: .now() + wait) { [weak self] in
            guard let self = self, Self.wanted, self.pet == nil else { return }
            self.scan()
        }
    }

    // MARK: CBCentralManagerDelegate
    func centralManagerDidUpdateState(_ c: CBCentralManager) {
        if c.state == .poweredOn { if Self.wanted { scan() } } else { setConnected(false); pet = nil; rx = nil }
    }

    func centralManager(_ c: CBCentralManager, didDiscover p: CBPeripheral, advertisementData: [String: Any], rssi RSSI: NSNumber) {
        c.stopScan()
        pet = p
        spk = nil
        p.delegate = self
        c.connect(p, options: nil)
    }

    func centralManager(_ c: CBCentralManager, didConnect p: CBPeripheral) { p.discoverServices([service]) }

    func centralManager(_ c: CBCentralManager, didFailToConnect p: CBPeripheral, error: Error?) {
        pet = nil
        retryLater()
    }

    func centralManager(_ c: CBCentralManager, didDisconnectPeripheral p: CBPeripheral, error: Error?) {
        pet = nil; rx = nil
        setConnected(false)
        if Self.wanted { retryLater() }
    }

    // MARK: CBPeripheralDelegate
    func peripheral(_ p: CBPeripheral, didDiscoverServices error: Error?) {
        for s in p.services ?? [] where s.uuid == service { p.discoverCharacteristics([rxUUID, txUUID, audUUID, spkUUID], for: s) }
    }

    func peripheral(_ p: CBPeripheral, didDiscoverCharacteristicsFor s: CBService, error: Error?) {
        for ch in s.characteristics ?? [] {
            if ch.uuid == rxUUID { rx = ch }
            if ch.uuid == spkUUID { spk = ch }
            if ch.uuid == txUUID || ch.uuid == audUUID { p.setNotifyValue(true, for: ch) }
        }
        if rx != nil {
            failures = 0
            setConnected(true)
        }
    }

    func peripheral(_ p: CBPeripheral, didWriteValueFor ch: CBCharacteristic, error: Error?) {
        sending = false
        if error != nil { queue.removeAll(); return }
        pump()
    }

    func peripheral(_ p: CBPeripheral, didUpdateValueFor ch: CBCharacteristic, error: Error?) {
        guard let d = ch.value else { return }
        if ch.uuid == audUUID {
            if audio.feed(d) == .end, audio.seconds > 0 { onSpeech?(audio.wav(), audio.seconds, audio.missing) }
            return
        }
        guard ch.uuid == txUUID else { return }
        for line in PetDeviceWire.lines(from: d, into: &inbox) { deliver?(nil, line) }
    }
}
