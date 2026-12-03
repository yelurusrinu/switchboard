// ---- tests for ChildEnvironment (appended after ChildEnvironment.swift by test-child-environment.sh) ----
var failures = 0
func check(_ ok: Bool, _ what: String) { if !ok { failures += 1; print("FAIL: \(what)") } else { print("ok:   \(what)") } }

let launched: [String: String] = [
    "PATH": "/usr/bin", "HOME": "/Users/x", "TMPDIR": "/Users/x/.jcode/scratch", "JCODE_SCRATCH_DIR": "/Users/x/.jcode/scratch",
    "JCODE_SESSION_ID": "session_abc", "JCODE_RUNTIME_PROVIDER": "claude", "JCODE_NON_INTERACTIVE": "1", "JCM_HUB_DOMAIN": "hub.example",
]
let out = ChildEnvironment.clean(launched, userTemp: "/var/folders/ab/cd/T/")
check(out["TMPDIR"] == "/var/folders/ab/cd/T/", "TMPDIR is the person's own temporary folder, not the launcher's scratch folder")
check(out["JCODE_SESSION_ID"] == nil && out["JCODE_SCRATCH_DIR"] == nil && out["JCODE_RUNTIME_PROVIDER"] == nil && out["JCODE_NON_INTERACTIVE"] == nil, "the launching session's own variables are dropped")
check(out["PATH"] == "/usr/bin" && out["HOME"] == "/Users/x" && out["JCM_HUB_DOMAIN"] == "hub.example", "everything else is kept")
check(ChildEnvironment.clean(["PATH": "/bin"], userTemp: "/var/T/")["TMPDIR"] == "/var/T/", "TMPDIR is set when the launcher had none")
check(ChildEnvironment.clean(["TMPDIR": "/wrong"], userTemp: "  ")["TMPDIR"] == nil, "with no system folder known, a wrong inherited TMPDIR is removed, not trusted")
check(Set(ChildEnvironment.clean(launched, userTemp: "/var/T/").keys) == ["PATH", "HOME", "TMPDIR", "JCM_HUB_DOMAIN"], "nothing is invented and nothing else is lost")
let real = ChildEnvironment.systemUserTemp()
check(real.hasPrefix("/") && real.hasSuffix("/"), "the system's temporary folder is an absolute folder path ending in a slash")
check(!real.contains(".jcode"), "and it is not a scratch folder")

if failures > 0 { print("\(failures) failed"); exit(1) }
print("child environment: all checks passed")
