// Owning the Manager server's lifecycle on the desktop.
//
// The whole point of a desktop app here is that it is one thing to launch. The
// browser version asks you to start a server, remember a port, and keep a tab.
// So the app starts the server, and stops the one it started.
//
// Two rules shape all of this, and both are inherited from the Manager's own
// behaviour towards jcode:
//
//   1. Never stop something you did not start. A Manager already running was
//      started deliberately, very likely from a terminal by someone who wants
//      its logs. Closing a window must not take it away.
//   2. Stopping the Manager never stops jcode. That already holds: the Manager
//      leaves a pre-existing bridge alone on shutdown, and sessions outlive it.
//
// Rule 1 is also what makes the app safe to open twice.

use std::net::{Ipv4Addr, SocketAddrV4, TcpStream};
use std::path::PathBuf;
use std::process::{Child, Command};
use std::sync::Mutex;
use std::time::Duration;

use tauri::path::BaseDirectory;
use tauri::{App, Manager, RunEvent};

/// The address the app expects its Manager on.
///
/// It matches the server's own default, which is what the UI probes and what the
/// README documents. Loopback, not a wildcard: a desktop app quietly exposing a
/// session-controlling API to the network would be a poor default for a
/// convenience the user did not ask for.
const HOST: Ipv4Addr = Ipv4Addr::LOCALHOST;
const PORT: u16 = 7777;

/// The app's name, from backend/internal/brand (scripts/build-app.sh passes it in as DISPATCH_APP_NAME).
const APP_NAME: &str = match option_env!("DISPATCH_APP_NAME") {
    Some(name) => name,
    None => "Dispatch",
};

/// Where the bundled server lives, relative to the resources (or the crate in development).
#[cfg(windows)]
const SERVER_BINARY: &str = "binaries/equal-work-manager-server.exe";
#[cfg(not(windows))]
const SERVER_BINARY: &str = "binaries/equal-work-manager-server";

/// A server this app started, so that it can be stopped and nothing else can.
struct Owned(Mutex<Option<Child>>);

pub fn start(app: &mut App) -> Result<(), String> {
    if port_is_open() {
        // Someone else's Manager. Use it, do not manage it. The UI will probe
        // the same address and find it, so this is not a degraded mode.
        return Ok(());
    }

    let binary = locate_binary(app)?;

    let mut command = Command::new(&binary);
    // Explicit rather than relying on the binary's default, so a future
    // change to that default cannot silently move the server away from the
    // address the UI is about to probe.
    command.args(["-addr", &format!("{HOST}:{PORT}")]);

    // Same as the Mac app: the server is ours, bound to loopback for the one
    // person at this machine, so a sign-in screen in front of it guards nothing.
    // The server itself refuses this flag on any address that is not loopback.
    #[cfg(windows)]
    command.arg("-local-trust");

    // On Windows the server is a console program: without this a black console
    // window would open beside the app, and closing it would stop the server.
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        command.creation_flags(CREATE_NO_WINDOW);
    }

    // The server's own output, kept where a person can find and send it. A GUI
    // program has no console, so without this a server that dies at startup
    // leaves only "backend is not reachable" and nothing to diagnose it with.
    let log_path = log_file_path();
    if let Some(path) = &log_path {
        if let Some(dir) = path.parent() {
            let _ = std::fs::create_dir_all(dir);
        }
        if let Ok(file) = std::fs::File::create(path) {
            if let Ok(err) = file.try_clone() {
                command.stderr(err);
            }
            command.stdout(file);
        }
    }
    note(&log_path, &format!("starting {}", binary.display()));

    let mut child = command.spawn().map_err(|error| {
        let message = format!("could not run {}: {error}", binary.display());
        note(&log_path, &message);
        message
    })?;

    // An immediate exit (blocked by Windows, a missing library, a port already
    // taken) is written down too, rather than discovered later as a dead port.
    std::thread::sleep(Duration::from_millis(1500));
    if let Ok(Some(status)) = child.try_wait() {
        note(&log_path, &format!("the server exited straight away: {status}"));
    }

    app.manage(Owned(Mutex::new(Some(child))));
    Ok(())
}

/// Where the server's log goes: %LOCALAPPDATA%\\<app name>\\server.log on Windows.
fn log_file_path() -> Option<PathBuf> {
    #[cfg(windows)]
    {
        std::env::var_os("LOCALAPPDATA").map(|d| PathBuf::from(d).join(APP_NAME).join("server.log"))
    }
    #[cfg(not(windows))]
    {
        None
    }
}

/// Append a line to the log, beside whatever the server itself wrote.
fn note(path: &Option<PathBuf>, line: &str) {
    use std::io::Write;
    if let Some(path) = path {
        if let Ok(mut f) = std::fs::OpenOptions::new().append(true).create(true).open(path) {
            let _ = writeln!(f, "[app] {line}");
        }
    }
    eprintln!("{line}");
}

/// Stop the server, but only if this app started it.
///
/// Without this the server outlives the window. A child process is not killed
/// when its parent exits on macOS or Linux, it is merely orphaned, so closing
/// the app would leave a Manager holding port 7777 with no window attached and
/// no obvious way to find it again.
pub fn stop(app: &tauri::AppHandle, event: &RunEvent) {
    if !matches!(event, RunEvent::Exit) {
        return;
    }
    // No Owned state means the server was already running when we launched, so
    // there is nothing of ours to stop.
    let Some(owned) = app.try_state::<Owned>() else {
        return;
    };
    let Ok(mut guard) = owned.0.lock() else {
        return;
    };
    if let Some(mut child) = guard.take() {
        // A kill, not a graceful signal. The Manager's own shutdown path exists
        // for a service, and everything it protects is already durable: session
        // state belongs to jcode, and the Manager's metadata is committed to
        // SQLite as it changes rather than flushed at exit. Waiting on a clean
        // stop would only make closing the window feel slow.
        let _ = child.kill();
        let _ = child.wait();
    }
}

/// Whether something is already serving on the Manager's port.
///
/// A connect attempt rather than a bind attempt: binding would succeed on macOS
/// for a socket bound to a specific interface and tell us nothing, while a
/// successful connect means something is listening and answering.
fn port_is_open() -> bool {
    TcpStream::connect_timeout(
        &SocketAddrV4::new(HOST, PORT).into(),
        Duration::from_millis(300),
    )
    .is_ok()
}

/// Find the server binary that ships inside the app bundle.
///
/// It is listed in tauri.macos.conf.json rather than tauri.conf.json, so it is
/// bundled with the desktop app and not with the Android one: jcode does not
/// run on a phone, so a darwin/arm64 executable there is 25 MB that could never
/// be executed. The first APK shipped it.
///
/// In development the bundle does not exist yet, so the same path is resolved
/// relative to the crate. Falling back rather than failing is what lets
/// `tauri dev` work without a packaging step.
fn locate_binary(app: &App) -> Result<PathBuf, String> {
    let bundled = app.path().resolve(SERVER_BINARY, BaseDirectory::Resource);

    if let Ok(path) = bundled {
        if path.exists() {
            return Ok(path);
        }
    }

    let dev = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join(SERVER_BINARY);
    if dev.exists() {
        return Ok(dev);
    }

    Err(format!(
        "the Manager server binary is missing; build it with scripts/build-app.sh (looked in {})",
        dev.display()
    ))
}
