#!/usr/bin/env bash
#
# Build the desktop app, or the Android app.
#
#   scripts/build-app.sh desktop        # a macOS .app and .dmg
#   scripts/build-app.sh windows        # a Windows .exe installer (cross-built on a Mac)
#   scripts/build-app.sh android        # a debug APK
#   scripts/build-app.sh android release
#   scripts/build-app.sh dev            # run the desktop app against the Vite dev server
#
# The three targets share one UI. `web/` is built once per target into
# `web/dist-app` rather than into the Go binary's embed directory, because the
# apps ship the assets inside the bundle instead of being served by the Manager.
#
# The desktop app additionally carries the Manager server itself, so launching it
# is one action rather than "start a server, then open a page".
#
# Android carries no server. jcode is not on a phone, so there is nothing for a
# Manager to manage there; the app connects to one running on a computer.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
target="${1:-desktop}"
profile="${2:-debug}"

# Homebrew's android-commandlinetools is the SDK on this machine. Tauri needs
# both variables and a specific NDK, and its failure without them names an
# environment variable rather than a package, which is a slow thing to diagnose.
setup_android_env() {
  local sdk="${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}"
  if [[ ! -d "$sdk" ]]; then
    echo "Android SDK not found at $sdk" >&2
    echo "Install it with: brew install --cask android-commandlinetools" >&2
    exit 1
  fi
  export ANDROID_HOME="$sdk"
  export ANDROID_SDK_ROOT="$sdk"

  # Pick the NDK present rather than pinning a version, so a brew upgrade does
  # not break the build with a path that no longer exists.
  local ndk
  ndk="$(find "$sdk/ndk" -maxdepth 1 -mindepth 1 -type d 2>/dev/null | sort -V | tail -1)"
  if [[ -z "$ndk" ]]; then
    echo "No NDK under $sdk/ndk" >&2
    echo "Install it with: sdkmanager 'ndk;27.0.12077973'" >&2
    exit 1
  fi
  export NDK_HOME="$ndk"

  if [[ -z "${JAVA_HOME:-}" ]] && command -v /usr/libexec/java_home >/dev/null; then
    JAVA_HOME="$(/usr/libexec/java_home -v 21 2>/dev/null || /usr/libexec/java_home)"
    export JAVA_HOME
  fi
}

build_web() {
  echo "==> Building the web UI"
  cd "$root/web"
  # Into dist-app, not the Go embed directory: a packaged app that quietly
  # rewrote the server's assets would make `go build` produce a binary serving
  # a UI configured for a different shell.
  #
  # Done here rather than as a Tauri beforeBuildCommand. That hook runs from
  # whichever directory Tauri happens to be in, which is not the config's own
  # directory on the Android path, so a relative `cd ../../web` in it failed
  # with "No such file or directory" after the Android project was generated.
  VITE_OUT_DIR=dist-app pnpm build
}

build_server() {
  echo "==> Building the Manager server for the app bundle"
  cd "$root/backend"
  # The bundled server still embeds its own copy of the web assets. It is the
  # same binary someone would run from a terminal, and a server that 404s its
  # own UI would be a strange thing to ship inside an app that has one.
  go build -o "$root/app/src-tauri/binaries/equal-work-manager-server" ./cmd/server
}

# Let the Android app talk to a Manager over plain HTTP.
#
# The generated Gradle project sets usesCleartextTraffic=false for release,
# which is the right default for an app that talks to the internet and the wrong
# one for this app: the Manager it exists to reach serves plain HTTP on a LAN.
# Left alone, a release APK installs, launches, and then fails every request
# with nothing on screen to say why.
#
# Applied to the generated project rather than committed, because gen/android is
# regenerated from the config by `tauri android init` and anything edited there
# by hand is lost on the next machine.
# Dictation and talking to the assistant need the microphone. Android refuses
# it unless the manifest declares it; the generated WebView client then asks the
# person at first use (RustWebChromeClient asks for RECORD_AUDIO when the page
# asks for audio). gen/android is regenerated, so this is applied on every build.
allow_microphone() {
  local manifest="$root/app/src-tauri/gen/android/app/src/main/AndroidManifest.xml"
  [[ -f "$manifest" ]] || return 0
  grep -q 'android.permission.RECORD_AUDIO' "$manifest" && return 0
  echo "==> Declaring the microphone permission"
  /usr/bin/sed -i '' \
    's|<uses-permission android:name="android.permission.INTERNET" />|<uses-permission android:name="android.permission.INTERNET" />\
    <uses-permission android:name="android.permission.RECORD_AUDIO" />\
    <uses-permission android:name="android.permission.MODIFY_AUDIO_SETTINGS" />|' \
    "$manifest"
}

# Newer screens from the paired Mac, without a new APK (DispatchUpdater.kt).
#
# Four things in the generated project, none of which survive a regenerate, so
# all are re-applied on every build: the updater itself, the crypto library it
# verifies signatures with (Android's own Ed25519 only exists from Android 13,
# this app supports 7), a rule keeping the page-facing bridge from being
# stripped by the release build, and a one-line hook that lets downloaded
# screens answer the app's own page requests ahead of the built-in copy.
dispatch_updater() {
  local gen="$root/app/src-tauri/gen/android/app"
  local java="$gen/src/main/java/work/equal/manager"
  [[ -d "$java" ]] || return 0
  cp "$root/app/android-overrides/DispatchUpdater.kt" "$java/DispatchUpdater.kt"

  if ! grep -q 'bcprov' "$gen/build.gradle.kts"; then
    echo "==> Adding the signature library for phone self-update"
    /usr/bin/sed -i '' 's|^dependencies {|dependencies {\
    implementation("org.bouncycastle:bcprov-jdk18on:1.79")|' "$gen/build.gradle.kts"
  fi
  if ! grep -q 'META-INF/versions' "$gen/build.gradle.kts"; then
    # The library and jspecify both carry a META-INF/versions/9 manifest, which
    # the packager refuses to merge. Neither is read at run time.
    /usr/bin/sed -i '' 's|^android {|android {\
    packaging { resources.excludes += listOf("META-INF/versions/**", "META-INF/*.MF", "META-INF/LICENSE*") }|' "$gen/build.gradle.kts"
  fi
  if ! grep -q 'DispatchUpdater' "$gen/proguard-rules.pro"; then
    printf '\n# Called from the page (phone self-update).\n-keepclassmembers class work.equal.manager.DispatchUpdater$Bridge {\n  @android.webkit.JavascriptInterface <methods>;\n}\n' >> "$gen/proguard-rules.pro"
  fi
  # The Rust build rewrites generated/RustWebViewClient.kt after this script
  # has run, so editing it here does not last. A Gradle task patches it just
  # before the Kotlin is compiled, which is after that rewrite.
  if ! grep -q 'patchDispatchUpdater' "$gen/build.gradle.kts"; then
    cat >> "$gen/build.gradle.kts" <<'GRADLE'

// Let downloaded screens (DispatchUpdater.kt) answer the app's own page
// requests ahead of the built-in copy. Idempotent; fails the build if the
// generated client no longer has the line to hook after.
val patchDispatchUpdater = tasks.register("patchDispatchUpdater") {
    val client = file("src/main/java/work/equal/manager/generated/RustWebViewClient.kt")
    doLast {
        val text = client.readText()
        if (!text.contains("DispatchUpdater")) {
            val anchor = "        lastInterceptedUrl = request.url\n"
            if (!text.contains(anchor)) throw GradleException("RustWebViewClient.kt changed: cannot hook DispatchUpdater")
            client.writeText(text.replace(anchor, anchor +
                "        DispatchUpdater.serve(request, (view as? RustWebView)?.isDocumentStartScriptEnabled == true)?.let { return it }\n"))
        }
    }
}
tasks.configureEach {
    if (name.startsWith("compile") && name.endsWith("Kotlin")) dependsOn(patchDispatchUpdater)
}
GRADLE
  fi
}

allow_cleartext() {
  local gradle="$root/app/src-tauri/gen/android/app/build.gradle.kts"
  [[ -f "$gradle" ]] || return 0
  # Only the defaultConfig line: the debug block already sets it true, and
  # rewriting every occurrence would leave the file saying the same thing twice.
  if grep -q 'manifestPlaceholders\["usesCleartextTraffic"\] = "false"' "$gradle"; then
    echo "==> Allowing cleartext HTTP, so a release build can reach a LAN Manager"
    /usr/bin/sed -i '' \
      's/manifestPlaceholders\["usesCleartextTraffic"\] = "false"/manifestPlaceholders["usesCleartextTraffic"] = "true"/' \
      "$gradle"
  fi
}

# Draw behind the system bars, and tell the web layer how far.
#
# The generated theme inherits a stock Material one, which lays the window out
# inside the status and navigation bars. The web layer then sees
# env(safe-area-inset-*) as zero, which is technically true and useless: the
# CSS was correct and had nothing to apply.
#
# Turning that off puts the app in charge of its own edges, which is what makes
# the header reach the sides of the screen, and makes the insets report real
# numbers so the header can pad itself out from under the clock. Both halves are
# needed; either alone leaves the overlap or the grey band.
#
# Rewritten here rather than committed, because gen/android is regenerated from
# the config and hand edits there do not survive another machine.
edge_to_edge() {
  local dir="$root/app/src-tauri/gen/android/app/src/main/res"
  [[ -d "$dir" ]] || return 0
  local applied=0
  for themes in "$dir"/values/themes.xml "$dir"/values-night/themes.xml; do
    [[ -f "$themes" ]] || continue
    grep -q 'windowOptOutEdgeToEdgeEnforcement' "$themes" && continue
    /usr/bin/sed -i '' \
      's|<!-- Customize your theme here. -->|<item name="android:windowLayoutInDisplayCutoutMode">shortEdges</item>\
        <item name="android:statusBarColor">@android:color/transparent</item>\
        <item name="android:navigationBarColor">@android:color/transparent</item>\
        <item name="android:windowTranslucentStatus">false</item>\
        <item name="android:windowTranslucentNavigation">false</item>\
        <item name="android:windowDrawsSystemBarBackgrounds">true</item>\
        <item name="android:windowOptOutEdgeToEdgeEnforcement">false</item>|' \
      "$themes"
    applied=1
  done
  [[ $applied -eq 1 ]] && echo "==> Drawing edge to edge, so the safe-area insets are real"
  return 0
}

case "$target" in
  dev)
    cd "$root/app/src-tauri"
    exec cargo tauri dev
    ;;

  desktop)
    build_web
    build_server
    echo "==> Bundling the desktop app"
    cd "$root/app/src-tauri"
    # --no-bundle-check is not passed: a bundle that silently skipped the server
    # binary would launch and then fail to find a Manager.
    cargo tauri build
    echo
    echo "Built:"
    find "$root/app/src-tauri/target/release/bundle" -maxdepth 2 -name "*.app" -o -maxdepth 2 -name "*.dmg" 2>/dev/null | sed 's/^/  /'
    ;;

  windows)
    # Cross-built from a Mac: needs `brew install nsis llvm lld`, `cargo install
    # cargo-xwin --locked` and `rustup target add x86_64-pc-windows-msvc`.
    # tauri.windows.conf.json is picked up by Tauri only when the target is
    # Windows, so the Mac build is unaffected.
    build_web
    echo "==> Building the Manager server for Windows"
    # The version the app reports and compares with releases (auto-update): web/package.json's, like the Mac app.
    win_version="$(node -p "require('$root/web/package.json').version")"
    echo "==> Version $win_version"
    (cd "$root/backend" && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
      go build -ldflags="-s -w -X main.version=$win_version" -o "$root/app/src-tauri/binaries/equal-work-manager-server.exe" ./cmd/server)
    # jcode's Windows CLI has no `api-bridge` command: the harness API is served by a separate program, built from
    # jcode's own source (crates/jcode-harness-api-server). The Manager starts `jcode serve`, then this.
    bridge="$root/app/src-tauri/binaries/jcode-harness-api-bridge.exe"
    if [[ ! -f "$bridge" ]]; then
      echo "==> Building jcode's Windows harness bridge (once)"
      src="${JCODE_SRC:-$(mktemp -d)/jcode}"
      [[ -d "$src" ]] || git clone --depth 1 --branch "${JCODE_TAG:-v1.0.1}" https://github.com/1jehuang/jcode "$src"
      (cd "$src" && PATH="/opt/homebrew/opt/llvm/bin:$PATH" cargo xwin build --release --target x86_64-pc-windows-msvc \
        -p jcode-harness-api-server --bin jcode-harness-api-bridge)
      cp "$src/target/x86_64-pc-windows-msvc/release/jcode-harness-api-bridge.exe" "$bridge"
    fi
    echo "==> Bundling the Windows installer"
    cd "$root/app/src-tauri"
    export PATH="/opt/homebrew/opt/llvm/bin:$PATH"
    # The app's name comes from backend/internal/brand (one place), not from this script or tauri.windows.conf.json.
    brand_json="$(cd "$root/backend" && go run ./cmd/brand)"
    app_name="$(printf '%s' "$brand_json" | python3 -c 'import sys,json; print(json.load(sys.stdin)["name"])')"
    app_id="$(printf '%s' "$brand_json" | python3 -c 'import sys,json; print(json.load(sys.stdin)["identifier"])')"
    echo "==> Naming the app: $app_name ($app_id)"
    export DISPATCH_APP_NAME="$app_name"
    cargo tauri build --runner cargo-xwin --target x86_64-pc-windows-msvc \
      --config "{\"version\":\"$win_version\",\"productName\":\"$app_name\",\"identifier\":\"$app_id\",\"app\":{\"windows\":[{\"title\":\"$app_name\",\"width\":1400,\"height\":900,\"minWidth\":380,\"minHeight\":500,\"resizable\":true,\"center\":true}]}}"
    echo
    echo "Built:"
    find "$root/app/src-tauri/target/x86_64-pc-windows-msvc/release/bundle" -name "*.exe" 2>/dev/null | sed 's/^/  /'
    ;;

  android)
    setup_android_env
    build_web
    echo "==> Building the Android app ($profile)"
    cd "$root/app/src-tauri"
    if [[ ! -d gen/android ]]; then
      echo "==> Initialising the Android project"
      cargo tauri android init
    fi
    # The generated project blocks cleartext HTTP in release builds, which is
    # Android's sensible default and wrong for this app specifically: the
    # Manager it connects to serves plain HTTP on a LAN, so a release APK would
    # install, start, and then fail every request with no visible reason.
    allow_cleartext
    allow_microphone
    edge_to_edge
    dispatch_updater
    # Our activity (tells the page the real status/nav bar sizes; the WebView
    # reports env(safe-area-inset-*) as 0, which put the header under the
    # clock). gen/android is regenerated, so it lives in app/android-overrides.
    cp "$root/app/android-overrides/MainActivity.kt" "$root/app/src-tauri/gen/android/app/src/main/java/work/equal/manager/MainActivity.kt"
    # Resources Tauri copied in before the server became macOS-only stay in the
    # generated project, because nothing there is cleaned by a rebuild. Leaving
    # them behind put a 25 MB darwin/arm64 executable inside an APK that cannot
    # run it, and the second build kept shipping it after the config stopped
    # asking for it.
    rm -rf gen/android/app/src/main/assets/binaries
    # ANDROID_ABI=arm64 builds the slim ~16 MB phone APK instead of the
    # 473 MB universal one (which also carries emulator ABIs).
    abi_args=()
    if [[ "${ANDROID_ABI:-}" == "arm64" ]]; then
      abi_args=(--apk --target aarch64 --ci)
    fi
    if [[ "$profile" == "release" ]]; then
      cargo tauri android build "${abi_args[@]}"
    else
      cargo tauri android build --debug "${abi_args[@]}"
    fi
    echo
    echo "Built:"
    find "$root/app/src-tauri/gen/android" -name "*.apk" 2>/dev/null | sed 's/^/  /'
    ;;

  *)
    echo "Usage: scripts/build-app.sh [desktop|windows|android|dev] [debug|release]" >&2
    exit 1
    ;;
esac
