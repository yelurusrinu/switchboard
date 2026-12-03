package work.equal.manager

import android.os.Bundle
import android.webkit.WebView
import androidx.activity.enableEdgeToEdge
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat

/*
 * The app draws edge to edge (behind the status and navigation bars). Android's
 * WebView reports env(safe-area-inset-*) as 0, so the page cannot tell how
 * tall the bars are and its header ends up under the clock. Here the real
 * sizes are read from the system and handed to the page as CSS variables
 * (--sat, --sab, --sal, --sar, in CSS pixels), kept current on rotation and
 * when the bars change. index.css uses them in place of env().
 *
 * Kept in app/android-overrides/ (gen/android is regenerated; this file is
 * copied in by scripts/build-app.sh).
 */
class MainActivity : TauriActivity() {
  private var insetsJs = ""

  override fun onCreate(savedInstanceState: Bundle?) {
    // Before the first page request: decides whether newer screens, downloaded
    // earlier from the Mac, are used (DispatchUpdater.kt).
    DispatchUpdater.init(applicationContext)
    enableEdgeToEdge()
    super.onCreate(savedInstanceState)
  }

  override fun onWebViewCreate(webView: WebView) {
    webView.addJavascriptInterface(DispatchUpdater.Bridge(webView), "DispatchNative")
    DispatchUpdater.armWatchdog(webView)
    ViewCompat.setOnApplyWindowInsetsListener(webView) { view, insets ->
      val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
      // The keyboard. Edge to edge, Android no longer shrinks the page for
      // it, so the message box sat under it; the page lifts itself by this.
      // Only the part of the keyboard that covers the web view counts (if the
      // view was already shrunk for it, nothing is covered).
      val imeFull = insets.getInsets(WindowInsetsCompat.Type.ime()).bottom
      val loc = IntArray(2)
      view.getLocationOnScreen(loc)
      val screenH = view.rootView.height
      val viewBottomGap = screenH - (loc[1] + view.height)
      val imeBottom = (imeFull - viewBottomGap).coerceAtLeast(0)
      val ime = androidx.core.graphics.Insets.of(0, 0, 0, imeBottom)
      val d = resources.displayMetrics.density
      insetsJs = "(function(){var s=document.documentElement.style;" +
        "s.setProperty('--sat','${bars.top / d}px');" +
        "s.setProperty('--sab','${bars.bottom / d}px');" +
        "s.setProperty('--sal','${bars.left / d}px');" +
        "s.setProperty('--sar','${bars.right / d}px');" +
        "s.setProperty('--ime','${ime.bottom / d}px');" +
        "document.documentElement.toggleAttribute('data-keyboard',${ime.bottom > 0});" +
        "document.documentElement.setAttribute('data-native-insets','');})();"
      (view as WebView).evaluateJavascript(insetsJs, null)
      insets
    }
    ViewCompat.requestApplyInsets(webView)
    // A page load (or reload) starts without them: set them again.
    webView.viewTreeObserver.addOnGlobalLayoutListener {
      if (insetsJs.isNotEmpty() && webView.progress == 100 && webView.tag != webView.url) {
        webView.tag = webView.url
        webView.evaluateJavascript(insetsJs, null)
      }
    }
  }
}
