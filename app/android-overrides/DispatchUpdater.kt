package work.equal.manager

import android.content.Context
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import org.bouncycastle.math.ec.rfc8032.Ed25519
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import android.util.Base64
import java.util.zip.ZipFile

/*
 * The phone app's own update: new screens from the Mac, no new APK.
 *
 * Almost all of this app is the web UI. Android will not let an app replace
 * its own APK silently, but it can run newer screens than the ones it shipped
 * with. The Mac this phone is paired with serves its current UI as a zip plus
 * phone-ui.json (see backend/internal/update/phoneui.go). This object:
 *
 *   1. downloads phone-ui.json and checks its Ed25519 signature against the
 *      key built in below (the key that signs Mac updates), then the version
 *      (must be newer than what runs now) and the shell version it needs;
 *   2. downloads the zip, checks its hash, unpacks it to a staging folder
 *      checking every file's hash and size, and refuses anything extra;
 *   3. at the next start (or "Restart now") swaps the staging folder in, and
 *      from then on answers requests for the app's own pages from it instead
 *      of from the APK's built-in copy;
 *   4. rolls back to the built-in screens if the new ones never confirm that
 *      they ran (page script calls confirm() a few seconds after loading), so
 *      a bad bundle costs at most one failed launch.
 *
 * Nothing here can reach outside the app's own storage, and nothing runs
 * unless the signature, the hashes and the version rules all pass.
 *
 * Kept in app/android-overrides/ (gen/android is regenerated; copied in by
 * scripts/build-app.sh). A Go test pins PUBLIC_KEY to the Mac's key.
 */
object DispatchUpdater {
  /** The key that signs Mac updates and the phone UI (internal/update.PublicKey). */
  const val PUBLIC_KEY = "Tbb5fXJUaf3QFs2vHc/j3eh12c3J40uWaYY6KQpU8E4="

  /** What this native shell can host. A bundle may demand a newer one. */
  const val SHELL_VERSION = 1

  private const val MAX_ZIP = 64L shl 20
  private const val MAX_FILES = 5000
  private const val CONFIRM_WINDOW_MS = 25_000L
  private val VERSION = Regex("""^\d+\.\d+\.\d+$""")

  private lateinit var root: File
  private val lock = Any()

  // Persisted.
  private var active = ""       // version in current/, "" = the built-in screens
  private var confirmed = true  // the active bundle has proved it runs
  private var rejected = ""     // a version that failed, not tried again
  private var apkTime = 0L
  private var tries = 0         // starts of the active bundle that ended unconfirmed

  // Not persisted.
  private var phase = "idle"
  private var candidate = ""
  private var progress = 0.0
  private var message = ""
  @Volatile private var activeDir: File? = null

  fun init(context: Context) {
    synchronized(lock) {
      root = File(context.filesDir, "ui").also { it.mkdirs() }
      load()
      val installed = try {
        context.packageManager.getPackageInfo(context.packageName, 0).lastUpdateTime
      } catch (e: Exception) { 0L }
      if (apkTime != installed) {
        // A new APK: its built-in screens are at least as new as anything
        // downloaded for the old one.
        wipe(); active = ""; confirmed = true; rejected = ""; apkTime = installed
      } else if (File(root, "pending/.ok").exists()) {
        swapInPending()
      } else if (active.isNotEmpty() && !confirmed) {
        // The last start ran a bundle that never confirmed it worked. One
        // short visit (the app closed within seconds) is not proof it is
        // broken, so it gets a second and third go before it is dropped.
        tries += 1
        if (tries >= 3) rollback()
      }
      activeDir = if (active.isNotEmpty() && File(root, "current/index.html").isFile) File(root, "current") else null
      if (activeDir == null && active.isNotEmpty()) { active = ""; confirmed = true }
      save()
    }
  }

  // --- state on disk ------------------------------------------------------

  private fun load() {
    try {
      val j = JSONObject(File(root, "state.json").readText())
      active = j.optString("active"); confirmed = j.optBoolean("confirmed", true)
      rejected = j.optString("rejected"); apkTime = j.optLong("apkTime"); tries = j.optInt("tries")
    } catch (e: Exception) {
      active = ""; confirmed = true; rejected = ""; apkTime = 0; tries = 0
    }
  }

  private fun save() {
    val j = JSONObject().put("active", active).put("confirmed", confirmed)
      .put("rejected", rejected).put("apkTime", apkTime).put("tries", tries)
    File(root, "state.json").writeText(j.toString())
  }

  private fun wipe() {
    File(root, "current").deleteRecursively()
    File(root, "pending").deleteRecursively()
    File(root, "pending.tmp").deleteRecursively()
    File(root, "pending.zip").delete()
    activeDir = null
  }

  private fun swapInPending() {
    val pending = File(root, "pending")
    val version = File(pending, ".version").readText().trim()
    File(root, "current").deleteRecursively()
    if (pending.renameTo(File(root, "current"))) {
      active = version; confirmed = false; tries = 0
      activeDir = File(root, "current")
    } else {
      pending.deleteRecursively()
    }
  }

  private fun rollback() {
    rejected = active
    File(root, "current").deleteRecursively()
    active = ""; confirmed = true; tries = 0; activeDir = null
  }

  // --- serving ------------------------------------------------------------

  /**
   * An answer for one of the app's own pages from the downloaded bundle, or
   * null to let the built-in copy answer. Only files that were verified into
   * current/ can be served, and nothing outside it.
   */
  fun serve(request: WebResourceRequest, documentStartScripts: Boolean): WebResourceResponse? {
    // Tauri's bridge reaches the page through a document-start script. A
    // WebView too old to have those gets it by rewriting the HTML it serves
    // itself, which this cannot do, so such a phone keeps its built-in screens.
    if (!documentStartScripts) return null
    val dir = activeDir ?: return null
    val url = request.url
    if (request.method != "GET" || url.host != "tauri.localhost") return null
    val rel = (url.path ?: "/").trimStart('/').ifEmpty { "index.html" }
    val base = dir.canonicalFile
    var file = File(base, rel).canonicalFile
    if (!file.path.startsWith(base.path + File.separator)) return null
    if (!file.isFile) {
      // A route like /inbox is the app's own router's business: the page.
      // A missing file with an extension is a real miss: the built-in copy decides.
      if (rel.substringAfterLast('/').contains('.')) return null
      file = File(base, "index.html")
      if (!file.isFile) return null
    }
    val headers = HashMap<String, String>()
    headers["Cache-Control"] = "no-store"
    return WebResourceResponse(mime(file.name), if (isText(file.name)) "utf-8" else null, 200, "OK", headers, FileInputStream(file))
  }

  private fun isText(name: String) = name.substringAfterLast('.', "").lowercase() in setOf("html", "js", "css", "svg", "json", "txt", "map", "mjs")

  private fun mime(name: String): String = when (name.substringAfterLast('.', "").lowercase()) {
    "html" -> "text/html"
    "js", "mjs" -> "text/javascript"
    "css" -> "text/css"
    "svg" -> "image/svg+xml"
    "png" -> "image/png"
    "webp" -> "image/webp"
    "jpg", "jpeg" -> "image/jpeg"
    "gif" -> "image/gif"
    "ico" -> "image/x-icon"
    "ttf" -> "font/ttf"
    "woff" -> "font/woff"
    "woff2" -> "font/woff2"
    "json", "map" -> "application/json"
    "wasm" -> "application/wasm"
    else -> "application/octet-stream"
  }

  // --- checking and downloading ------------------------------------------

  /** Compare dotted versions: positive when a is newer than b. */
  internal fun compare(a: String, b: String): Int {
    val x = a.split('.').map { it.toIntOrNull() ?: 0 }
    val y = b.split('.').map { it.toIntOrNull() ?: 0 }
    for (i in 0 until maxOf(x.size, y.size)) {
      val d = x.getOrElse(i) { 0 } - y.getOrElse(i) { 0 }
      if (d != 0) return d
    }
    return 0
  }

  private fun set(p: String, msg: String = "", prog: Double = 0.0) {
    synchronized(lock) { phase = p; message = msg; progress = prog }
  }

  /** Ask [base] (the Mac's address as the app uses it) for newer screens. */
  fun check(base: String, running: String) {
    synchronized(lock) {
      if (phase == "checking" || phase == "downloading") return
      if (!::root.isInitialized) return
      phase = "checking"; message = ""; progress = 0.0; candidate = ""
    }
    Thread {
      try {
        run(base.trimEnd('/'), running)
      } catch (e: Exception) {
        set("error", e.message ?: e.javaClass.simpleName)
      }
    }.start()
  }

  private class Bad(msg: String) : Exception(msg)

  private fun get(url: String, limit: Long): HttpURLConnection {
    val c = URL(url).openConnection() as HttpURLConnection
    c.connectTimeout = 8000; c.readTimeout = 20000; c.instanceFollowRedirects = true
    c.setRequestProperty("Accept", "application/json")
    if (c.responseCode != 200) throw Bad("The Mac answered ${c.responseCode}")
    if (c.contentLengthLong > limit) throw Bad("The download is larger than allowed")
    return c
  }

  private fun sha256(): MessageDigest = MessageDigest.getInstance("SHA-256")
  private fun hex(b: ByteArray) = b.joinToString("") { "%02x".format(it) }

  private fun run(base: String, running: String) {
    if (!base.startsWith("http")) throw Bad("This phone is not paired yet")
    val raw = get("$base/phone-ui.json", 2L shl 20).inputStream.use { it.readBytes().also { b -> if (b.size > (2 shl 20)) throw Bad("Manifest too large") } }
    val outer = try { JSONObject(String(raw, Charsets.UTF_8)) } catch (e: Exception) {
      // An older Mac answers with its page: nothing to update from.
      set("current", "This Mac does not offer new screens"); return
    }
    val manifestText = outer.optString("manifest")
    val signature = Base64.decode(outer.optString("signature"), Base64.DEFAULT)
    val manifestBytes = manifestText.toByteArray(Charsets.UTF_8)
    val pub = Base64.decode(PUBLIC_KEY, Base64.DEFAULT)
    if (signature.size != 64 || !Ed25519.verify(signature, 0, pub, 0, manifestBytes, 0, manifestBytes.size)) {
      throw Bad("The new screens are not signed by your Mac's release key: not installed")
    }
    val m = JSONObject(manifestText)
    val version = m.getString("version")
    if (!VERSION.matches(version)) throw Bad("Bad version")
    val files = m.getJSONArray("files")
    if (files.length() == 0 || files.length() > MAX_FILES) throw Bad("Bad file list")
    if (m.getInt("minShell") > SHELL_VERSION) {
      set("needs-apk", "Version $version needs a newer app than this one"); candidate = version; return
    }
    // What is really running: the downloaded bundle's version if there is one,
    // else what the page reports for the built-in screens.
    val now = synchronized(lock) { if (active.isNotEmpty()) active else running }
    if (compare(version, now) <= 0 || version == rejected) {
      set("current", "Up to date"); return
    }
    synchronized(lock) {
      if (File(root, "pending/.ok").exists() && File(root, "pending/.version").readText().trim() == version) {
        candidate = version; phase = "ready"; message = "Ready"; progress = 1.0; return
      }
    }
    val want = LinkedHashMap<String, Pair<String, Long>>()
    for (i in 0 until files.length()) {
      val f = files.getJSONObject(i)
      val p = f.getString("path")
      val bad = p.isEmpty() || p.startsWith("/") || p.contains("\\") || p.split('/').any { it.isEmpty() || it == "." || it == ".." }
      if (bad || want.containsKey(p) || p.startsWith(".")) throw Bad("Bad path in the file list")
      want[p] = f.getString("sha256") to f.getLong("size")
    }
    if (!want.containsKey("index.html")) throw Bad("The bundle has no index.html")
    val zipSize = m.getLong("zipSize"); val zipHash = m.getString("zipSha256")
    if (zipSize <= 0 || zipSize > MAX_ZIP) throw Bad("Bad bundle size")

    candidate = version
    set("downloading", "Downloading $version", 0.0)
    val part = File(root, "pending.zip"); part.delete()
    val digest = sha256(); var got = 0L
    val conn = get("$base/phone-ui.zip", zipSize)
    conn.inputStream.use { ins ->
      FileOutputStream(part).use { out ->
        val buf = ByteArray(64 * 1024)
        while (true) {
          val n = ins.read(buf); if (n < 0) break
          got += n
          if (got > zipSize) throw Bad("The download is larger than announced")
          digest.update(buf, 0, n); out.write(buf, 0, n)
          set("downloading", "Downloading $version", got.toDouble() / zipSize * 0.8)
        }
      }
    }
    if (got != zipSize || hex(digest.digest()) != zipHash) { part.delete(); throw Bad("The download does not match its signed hash: not installed") }

    set("downloading", "Checking $version", 0.85)
    val tmp = File(root, "pending.tmp"); tmp.deleteRecursively(); tmp.mkdirs()
    val tmpBase = tmp.canonicalFile
    val seen = HashSet<String>()
    try {
      ZipFile(part).use { zf ->
        val entries = zf.entries()
        while (entries.hasMoreElements()) {
          val e = entries.nextElement()
          if (e.isDirectory) continue
          val (hash, size) = want[e.name] ?: throw Bad("The bundle holds a file that was not signed: ${e.name}")
          if (!seen.add(e.name)) throw Bad("Duplicate file in the bundle")
          val dest = File(tmpBase, e.name).canonicalFile
          if (!dest.path.startsWith(tmpBase.path + File.separator)) throw Bad("Bad path")
          dest.parentFile?.mkdirs()
          val d = sha256(); var n = 0L
          zf.getInputStream(e).use { ins ->
            FileOutputStream(dest).use { out ->
              val buf = ByteArray(64 * 1024)
              while (true) {
                val r = ins.read(buf); if (r < 0) break
                n += r
                if (n > size) throw Bad("A file is larger than signed: ${e.name}")
                d.update(buf, 0, r); out.write(buf, 0, r)
              }
            }
          }
          if (n != size || hex(d.digest()) != hash) throw Bad("A file does not match its signed hash: ${e.name}")
        }
      }
      if (seen.size != want.size) throw Bad("The bundle is missing signed files")
      File(tmp, ".version").writeText(version)
      File(tmp, ".ok").writeText("ok")
    } catch (e: Exception) {
      tmp.deleteRecursively(); part.delete(); throw e
    }
    part.delete()
    synchronized(lock) {
      File(root, "pending").deleteRecursively()
      if (!tmp.renameTo(File(root, "pending"))) throw Bad("Could not stage the new screens")
      phase = "ready"; message = "Ready"; progress = 1.0
    }
  }

  // --- the page's side ----------------------------------------------------

  /** True when the running bundle has not yet proved it works. */
  fun needsConfirm(): Boolean = synchronized(lock) { active.isNotEmpty() && !confirmed }

  /**
   * The page ran for a few seconds: keep this bundle. Any page that got here
   * was served from the active bundle (or there is no active bundle and this
   * does nothing), so it does not matter what version the page believes it is.
   */
  fun confirm() {
    synchronized(lock) {
      if (active.isNotEmpty() && !confirmed) { confirmed = true; tries = 0; save() }
    }
  }

  /** Swap the staged screens in now and reload the page. Main thread. */
  fun applyAndReload(webView: WebView): Boolean {
    val ok = synchronized(lock) {
      if (!File(root, "pending/.ok").exists()) return@synchronized false
      swapInPending(); save(); phase = "idle"; message = ""
      true
    }
    if (ok) {
      armWatchdog(webView)
      webView.reload()
    }
    return ok
  }

  /** If the bundle has not confirmed itself soon, put the built-in screens back. */
  fun armWatchdog(webView: WebView) {
    if (!needsConfirm()) return
    webView.postDelayed({
      val back = synchronized(lock) {
        if (active.isNotEmpty() && !confirmed) { rollback(); save(); true } else false
      }
      if (back) webView.reload()
    }, CONFIRM_WINDOW_MS)
  }

  fun statusJson(): String = synchronized(lock) {
    val ready = File(root, "pending/.ok").exists()
    JSONObject()
      .put("shell", SHELL_VERSION).put("active", active).put("rejected", rejected)
      .put("confirmed", confirmed).put("tries", tries)
      .put("phase", if (ready && phase != "checking" && phase != "downloading") "ready" else phase)
      .put("version", candidate).put("message", message).put("progress", progress)
      .put("pending", if (ready) File(root, "pending/.version").readText().trim() else "")
      .toString()
  }

  /** What the page calls (window.DispatchNative). */
  class Bridge(private val webView: WebView) {
    @JavascriptInterface fun status(): String = statusJson()
    @JavascriptInterface fun check(base: String, running: String) { DispatchUpdater.check(base, running) }
    @JavascriptInterface fun confirm() { DispatchUpdater.confirm() }
    @JavascriptInterface fun apply() { webView.post { DispatchUpdater.applyAndReload(webView) } }
  }
}
