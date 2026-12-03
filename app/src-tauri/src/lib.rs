// The desktop and Android shell around the Dispatch web UI.
//
// The UI is the same build the browser gets. This crate exists for the one thing
// a browser cannot do: on the desktop, own the Manager server's lifecycle so the
// app is a single thing to launch rather than a server to start and a page to
// remember.
//
// On Android it does nothing but host the webview. A phone cannot run the
// Manager, because jcode is not on it, so the app is a client to one running
// elsewhere and the server code below is compiled out.

#[cfg(desktop)]
mod server;

/// Open a web link in the person's default browser.
///
/// A webview window cannot open a new window itself (Windows: WebView2 swallows `window.open` and `target=_blank`), so
/// sign-in and every other "open in browser" link did nothing. The page calls this instead (web/src/lib/openExternal.ts).
/// Only http and https are accepted, and the address goes to the shell as one argument, never through a command line.
#[cfg(desktop)]
#[tauri::command]
fn open_external(url: String) -> Result<(), String> {
    let lower = url.to_ascii_lowercase();
    if !(lower.starts_with("https://") || lower.starts_with("http://")) || url.len() > 4096 {
        return Err("only http and https links can be opened".into());
    }
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        std::process::Command::new("rundll32")
            .args(["url.dll,FileProtocolHandler", &url])
            .creation_flags(CREATE_NO_WINDOW)
            .spawn()
            .map(|_| ())
            .map_err(|e| e.to_string())
    }
    #[cfg(target_os = "macos")]
    {
        std::process::Command::new("open").arg(&url).spawn().map(|_| ()).map_err(|e| e.to_string())
    }
    #[cfg(all(desktop, not(windows), not(target_os = "macos")))]
    {
        std::process::Command::new("xdg-open").arg(&url).spawn().map(|_| ()).map_err(|e| e.to_string())
    }
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    let builder = tauri::Builder::default();

    // The phone pairs by scanning the QR code the Mac shows in Preferences →
    // Phone: a camera scanner inside the app, so it is one step.
    #[cfg(mobile)]
    let builder = builder.plugin(tauri_plugin_barcode_scanner::init());

    #[cfg(desktop)]
    let builder = builder.invoke_handler(tauri::generate_handler![open_external]);

    #[cfg(desktop)]
    let builder = builder.setup(|app| {
        // Failure here is deliberately not fatal. The Manager may already be
        // running, started from a terminal by someone who wants its logs, and
        // refusing to open the window in that case would make the app less
        // useful than the browser it replaces. The UI probes the address and
        // says what it found, which is a better error than a window that never
        // appears.
        if let Err(error) = server::start(app) {
            eprintln!("could not start the Manager server: {error}");
        }
        Ok(())
    });

    builder
        .build(tauri::generate_context!())
        .expect("error while building the Dispatch app")
        .run(|_app, _event| {
            // The server has to be stopped from the run loop rather than after
            // it returns: a child process is orphaned rather than killed when
            // its parent exits, so closing the window would otherwise leave a
            // Manager holding port 7777 with no window attached to it.
            #[cfg(desktop)]
            server::stop(_app, &_event);
        });
}
