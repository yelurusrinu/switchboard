import Foundation

/// The environment the app gives the server it starts (and so the jcode helper the server starts).
///
/// A GUI app inherits whatever launched it. Started from a terminal or an agent session, that includes a TMPDIR pointing at
/// someone's scratch folder, and jcode looks for its socket under TMPDIR: the helper then waited at one path while jcode listened
/// at another, and every request (hand to agent, the sessions list) failed with "handshake: EOF". So what decides where jcode's
/// sockets live is not inherited from the launcher: TMPDIR is the person's own per-user temporary folder, and the variables that
/// name another session or runtime are dropped.
enum ChildEnvironment {
    /// Variables of an agent session that launched the app. They describe that session, not this one.
    static let sessionVars: [String] = [
        "JCODE_SESSION_ID", "JCODE_SCRATCH_DIR", "JCODE_RUNTIME_PROVIDER", "JCODE_ACTIVE_PROVIDER",
        "JCODE_NON_INTERACTIVE", "JCODE_RELOAD_DETACH_COMMAND", "JCODE_DEFERRED_AUTH_BOOTSTRAP", "JCODE_READY_FD",
    ]

    /// `env` with the session's own variables removed and TMPDIR set to `userTemp` (the person's per-user temporary folder,
    /// as the system reports it, with its trailing slash).
    static func clean(_ env: [String: String], userTemp: String) -> [String: String] {
        var out = env
        for k in sessionVars { out.removeValue(forKey: k) }
        let t = userTemp.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty { out["TMPDIR"] = t } else { out.removeValue(forKey: "TMPDIR") }
        return out
    }

    /// The per-user temporary folder the system gives every app (what a normal launch has as TMPDIR).
    static func systemUserTemp() -> String {
        let n = confstr(_CS_DARWIN_USER_TEMP_DIR, nil, 0)
        guard n > 0 else { return NSTemporaryDirectory() }
        var buf = [CChar](repeating: 0, count: n)
        guard confstr(_CS_DARWIN_USER_TEMP_DIR, &buf, n) > 0 else { return NSTemporaryDirectory() }
        return String(cString: buf)
    }
}
