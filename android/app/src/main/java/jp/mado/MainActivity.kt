package jp.mado

import android.annotation.SuppressLint
import android.app.Activity
import android.app.AlertDialog
import android.app.UiModeManager
import android.content.ClipData
import android.content.ClipboardManager
import android.content.ContentValues
import android.Manifest.permission.POST_NOTIFICATIONS
import android.content.Intent
import android.content.pm.ActivityInfo
import android.content.pm.verify.domain.DomainVerificationManager
import android.content.pm.verify.domain.DomainVerificationUserState
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.drawable.ColorDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Environment
import android.os.Message
import android.provider.MediaStore
import android.provider.Settings
import android.view.HapticFeedbackConstants
import android.view.View
import android.view.ViewTreeObserver
import android.view.WindowInsets
import android.view.WindowInsetsController
import android.webkit.HttpAuthHandler
import android.webkit.MimeTypeMap
import android.webkit.RenderProcessGoneDetail
import android.webkit.ValueCallback
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import android.widget.Toast
import android.window.BackEvent
import android.window.OnBackAnimationCallback
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import org.json.JSONObject
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale
import kotlin.concurrent.thread

private val ORIGIN get() = App.origin
private const val PICK = 1
private val AI = Regex("t3|claude|chatgpt|openai|codex|gemini|anthropic|cursor|copilot|grok|deepseek|perplexity|termux|discord|slack|telegram", RegexOption.IGNORE_CASE)

class MainActivity : Activity() {
    private lateinit var root: FrameLayout
    private lateinit var web: WebView
    private lateinit var cover: Cover
    private lateinit var link: Link
    @Volatile private var here = "/" // 今の画面のパス
    private var popup: WebView? = null // 別の窓で開くHTML
    private var full: View? = null // 全画面の動画
    private var fullDone: WebChromeClient.CustomViewCallback? = null

    private var first = ORIGIN + "/" // 最初に開くURL
    private var loaded = false
    private var drawn = false
    private var failed = false // 読み込みに失敗した後は、WebViewが自分の英語の画面を出す。次に読み込むまで、覆いで隠しておく
    private var asked = "" // すでに開いたログインページ
    private var insets = 0 to 0
    private val servers = mutableSetOf<String>() // 開いたことのある開発サーバーのURL
    private var picking: ValueCallback<Array<Uri>>? = null // 開いているページが待っているファイル

    // PCのmadoが出しているURLか
    private fun ours(url: String) = url.startsWith("$ORIGIN/") || servers.any { url == it || url.startsWith("$it/") }

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        if (ORIGIN.isEmpty()) { startActivity(Intent(this, Guide::class.java)); finish(); return }
        window.setDecorFitsSystemWindows(false)
        root = FrameLayout(this)
        cover = Cover(this)
        link = Link.of(this)
        web = page()
        root.addView(web)
        root.addView(cover)
        setContentView(root)
        root.setOnApplyWindowInsetsListener { _, all -> fit(all); WindowInsets.CONSUMED }
        // 最初の画面が描けるまで起動画面を残し、白い画面を見せない
        root.viewTreeObserver.addOnPreDrawListener(object : ViewTreeObserver.OnPreDrawListener {
            override fun onPreDraw() = (drawn || cover.visibility == View.VISIBLE).also { if (it) root.viewTreeObserver.removeOnPreDrawListener(this) }
        })
        root.postDelayed({ if (cover.visibility != View.VISIBLE) waiting(); root.invalidate() }, 1500)
        if (saved == null) first = urlOf(intent) ?: first
        else if (web.restoreState(saved) != null) loaded = true
        Notes.channels(this)
        Check.plan(this)
        link.attach(way)
    }

    private val way: (Road) -> Unit = ::moved
    override fun onStart() {
        super.onStart(); web.onResume(); link.start(); pushApp(); pushPhone()
        Ear.looking = { here }
        if (Prefs(this).mode != "off") Ear.hold(this, "screen")
        Watch.end(this)
    }
    // 画面を離れても、AIを使っている間だけは知らせを待つ
    override fun onStop() { super.onStop(); web.onPause(); Ear.looking = { null }; Watch.begin(this); Ear.drop(this, "screen"); link.stop() }
    override fun onDestroy() { super.onDestroy(); if (!::link.isInitialized) return; link.detach(way); popup?.destroy(); web.destroy() }
    override fun onSaveInstanceState(out: Bundle) { super.onSaveInstanceState(out); web.saveState(out) }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        val url = urlOf(intent) ?: return
        if (!loaded) { first = url; return }
        closePopup()
        val text = intent.getStringExtra(Intent.EXTRA_TEXT)
        if (text != null) js("mado.text(${quote(text.trim().take(1000))})") else js("mado.link(${quote(url.removePrefix(ORIGIN))})")
    }

    private fun urlOf(intent: Intent): String? = when (intent.action) {
        Intent.ACTION_VIEW -> intent.dataString?.takeIf { it.startsWith("$ORIGIN/") }
        Intent.ACTION_SEND -> intent.getStringExtra(Intent.EXTRA_TEXT)?.let { "$ORIGIN/share?text=" + Uri.encode(it.take(1000)) }
        else -> null
    }

    // ---- つながり方に合わせて画面を出す ----
    private fun moved(road: Road) {
        if (road !is Road.Looking && road !is Road.Open) root.removeCallbacks(late)
        when (road) {
            is Road.Looking -> waiting()
            is Road.Open -> if (loaded) { cover.hide(); js("window.mado&&mado.online()") } else { loaded = true; failed = false; web.visibility = View.VISIBLE; if (cover.visibility == View.VISIBLE) waiting(); web.loadUrl(first) }
            is Road.Ask -> cover.show(
                getString(R.string.connect_pc_title), getString(R.string.connect_pc_body),
                getString(R.string.connect_builtin) to { link.join() }, getString(R.string.open_tailscale) to ::openTailscale,
            )
            is Road.Login -> {
                cover.show(
                    getString(R.string.waiting_login_title), getString(R.string.waiting_login_body),
                    getString(R.string.open_login_page) to { outside(Uri.parse(road.url)) }, getString(R.string.cancel) to { link.retry() },
                )
                if (asked != road.url) { asked = road.url; outside(Uri.parse(road.url)) }
            }
            is Road.Broken -> cover.show(getString(R.string.tailscale_failed_title), getString(R.string.tailscale_failed_body) + if (road.why.isEmpty()) "" else "\n\n${road.why}", getString(R.string.reconnect) to { link.retry() }, getString(R.string.open_tailscale) to ::openTailscale)
        }
    }
    private fun waiting() {
        if (drawn) return
        cover.show(getString(R.string.connecting_pc), "")
        root.removeCallbacks(late); root.postDelayed(late, 10_000)
    }
    // 長くかかるときは、待つほかにできることを示す
    private val late = Runnable {
        if (!drawn) cover.show(getString(R.string.connecting_pc), getString(R.string.connecting_slow), getString(R.string.reconnect) to { loaded = false; link.retry() }, getString(R.string.open_tailscale) to ::openTailscale)
    }

    private fun openTailscale() {
        val go = packageManager.getLaunchIntentForPackage("com.tailscale.ipn") ?: Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=com.tailscale.ipn"))
        runCatching { startActivity(go) }.onFailure { say(getString(R.string.cant_open_tailscale)) }
    }

    private fun settings() {
        val own = link.node != null
        val items = buildList<Pair<String, () -> Unit>> {
            if (!own && !link.signedIn) add(getString(R.string.enable_builtin) to { link.join() })
            if (own) add(getString(R.string.sign_out_builtin) to {
                AlertDialog.Builder(this@MainActivity).setMessage(getString(R.string.sign_out_confirm))
                    .setPositiveButton(getString(R.string.sign_out)) { _, _ -> link.signOut() }.setNegativeButton(getString(R.string.cancel), null).show()
            })
            if (Build.VERSION.SDK_INT >= 31) add(getString(R.string.open_links_setting) to ::linkSettings)
        }
        AlertDialog.Builder(this).setTitle(getString(if (own) R.string.connected_builtin else R.string.connected_device))
            .setItems(items.map { it.first }.toTypedArray()) { _, i -> items[i].second() }.show()
    }

    private fun linkSettings() { if (Build.VERSION.SDK_INT >= 31) startActivity(Intent(Settings.ACTION_APP_OPEN_BY_DEFAULT_SETTINGS, Uri.parse("package:$packageName"))) }

    // 画面が、更新とリンクの設定を案内するかを決めるための情報
    private fun pushApp() {
        val linked = Build.VERSION.SDK_INT < 31 || getSystemService(DomainVerificationManager::class.java).getDomainVerificationUserState(packageName)
            ?.let { it.isLinkHandlingAllowed && it.hostToStateMap.values.none { state -> state == DomainVerificationUserState.DOMAIN_STATE_NONE } } ?: true
        js("window.mado&&mado.app(${BuildConfig.VERSION_CODE},$linked,${link.node != null})")
    }

    // ---- AIからの知らせと、使っているAIアプリ ----
    private fun pushPhone() {
        val p = Prefs(this)
        val m = JSONObject().put("news", p.mode).put("mute", p.mode != "off" && !Notes.allowed(this)).put("ai", p.ai.takeIf { it.isNotEmpty() }?.let(::label) ?: "")
        js("window.mado&&mado.phone($m)")
    }
    private fun label(pkg: String) = runCatching { packageManager.getApplicationLabel(packageManager.getApplicationInfo(pkg, 0)).toString() }.getOrNull()
    private fun news(data: String) {
        val p = Prefs(this); val was = p.mode
        p.mode = if (data == "ask") "auto" else JSONObject(data).getString("mode")
        if (was == "off" && p.mode != "off") p.last = -1 // それまでの知らせは出さない
        if (p.mode != "off" && !Notes.allowed(this)) {
            if (Build.VERSION.SDK_INT >= 33 && (shouldShowRequestPermissionRationale(POST_NOTIFICATIONS) || !getPreferences(MODE_PRIVATE).getBoolean("asked", false))) { getPreferences(MODE_PRIVATE).edit().putBoolean("asked", true).apply(); requestPermissions(arrayOf(POST_NOTIFICATIONS), 2) }
            else startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))
        }
        Check.plan(this)
        if (p.mode == "off") Ear.drop(this, "screen") else Ear.hold(this, "screen")
        pushPhone()
    }
    override fun onRequestPermissionsResult(code: Int, names: Array<String>, results: IntArray) = pushPhone()

    private fun aiApp(choose: Boolean) {
        val p = Prefs(this)
        if (!choose) packageManager.getLaunchIntentForPackage(p.ai)?.let { return startActivity(it) }
        val apps = packageManager.queryIntentActivities(Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER), 0).filter { it.activityInfo.packageName != packageName }
            .map { it.activityInfo.packageName to it.loadLabel(packageManager).toString() }.distinctBy { it.first }
            .sortedWith(compareBy({ (pkg, name) -> !AI.containsMatchIn("$pkg $name") }, { it.second.lowercase() }))
        AlertDialog.Builder(this).setTitle(getString(R.string.ai_app_title)).setItems(apps.map { it.second }.toTypedArray()) { _, i -> p.ai = apps[i].first; pushPhone(); if (!choose) aiApp(false) }.show()
    }

    // ---- 全画面。横長の動画では、端末を縦に持ったままでも横向きに出す ----
    private var wideWeb = ""
    private fun fullscreen(how: String) {
        wideWeb = how
        requestedOrientation = if (how == "wide") ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        window.insetsController?.apply {
            systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            if (how.isEmpty()) show(WindowInsets.Type.systemBars()) else hide(WindowInsets.Type.systemBars())
        }
        root.rootWindowInsets?.let(::fit)
    }

    // ---- 画面の部品 ----
    @SuppressLint("SetJavaScriptEnabled")
    private fun WebView.prepare() {
        setBackgroundColor(getColor(R.color.page))
        overScrollMode = View.OVER_SCROLL_NEVER
        isVerticalScrollBarEnabled = false
        settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            setSupportZoom(true)
            builtInZoomControls = true
            displayZoomControls = false
            useWideViewPort = true
            textZoom = 100
            setSupportMultipleWindows(true)
        }
        setDownloadListener { url, _, _, _, _ -> save(url) }
    }

    private fun page() = WebView(this).apply {
        prepare()
        webChromeClient = Chrome()
        webViewClient = Client()
        // 渡す相手はmadoの画面だけ。隔離して表示するHTMLには、この口が現れない
        if (WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER))
            WebViewCompat.addWebMessageListener(this, "madoNative", setOf(ORIGIN)) { _, message, _, isMain, reply ->
                if (!isMain) return@addWebMessageListener
                val m = JSONObject(message.data.orEmpty()); val data = m.optString("data")
                when (m.optString("type")) {
                    "ready" -> { root.rootWindowInsets?.let(::fit); pushTones(); pushApp(); pushPhone() } // 画面の準備ができた。ここで渡せば取りこぼさない
                    "back" -> takeBack(data == "true")
                    "haptic" -> performHapticFeedback(if (data == "firm") HapticFeedbackConstants.LONG_PRESS else if (Build.VERSION.SDK_INT >= 34) HapticFeedbackConstants.SEGMENT_TICK else HapticFeedbackConstants.CLOCK_TICK)
                    "copy" -> clipboard().setPrimaryClip(ClipData.newPlainText("mado", data))
                    "clipboard" -> reply.postMessage(JSONObject().put("type", "clipboard").put("data", clipboard().primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty()).toString())
                    "share" -> startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, data), null))
                    "settings" -> settings()
                    "theme" -> theme(data)
                    "links" -> linkSettings()
                    "here" -> here = data
                    "full" -> fullscreen(data)
                    "news" -> news(data)
                    "aiapp" -> aiApp(data == "choose")
                    "own" -> if (Uri.parse(data).host == Uri.parse(ORIGIN).host) servers += data
                }
            }
    }

    private inner class Client : WebViewClient() {
        override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
            val url = request.url.toString()
            if (!request.isForMainFrame || url.startsWith("$ORIGIN/") || view === popup && ours(url)) return false
            outside(request.url)
            return true
        }
        override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) { if (view === web) told = null }
        override fun onPageCommitVisible(view: WebView, url: String) {
            if (view !== web || failed) return
            drawn = true
            cover.hide(); root.invalidate()
        }
        override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
            if (view === web && request.isForMainFrame) {
                loaded = false; drawn = false; failed = true; web.visibility = View.INVISIBLE; root.removeCallbacks(late)
                cover.show(getString(R.string.cant_connect_pc), getString(R.string.check_pc_awake), getString(R.string.reconnect) to { loaded = false; link.retry() }, getString(R.string.open_tailscale) to ::openTailscale)
            }
        }
        // 合言葉を求めるのは、この端末の中にある自分のプロキシーだけ
        override fun onReceivedHttpAuthRequest(view: WebView, handler: HttpAuthHandler, host: String, realm: String) {
            val n = link.node
            if (n != null && host.substringBefore(':') == "127.0.0.1") handler.proceed(n.user(), n.token()) else handler.cancel()
        }
        override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean { recreate(); return true }
    }

    private inner class Chrome : WebChromeClient() {
        override fun getDefaultVideoPoster(): Bitmap = Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888) // 再生前に、WebViewの灰色の絵を出さない
        override fun onCreateWindow(view: WebView, dialog: Boolean, gesture: Boolean, result: Message): Boolean {
            if (!gesture) return false
            val next = WebView(this@MainActivity)
            next.webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(v: WebView, request: WebResourceRequest) = route(v, request.url)
                override fun onPageStarted(v: WebView, url: String, favicon: Bitmap?) { if (v !== popup) route(v, Uri.parse(url)) }
            }
            (result.obj as WebView.WebViewTransport).webView = next
            result.sendToTarget()
            return true
        }
        // madoの中のHTMLは重ねて開き、外のサイトはブラウザに任せる
        private fun route(v: WebView, url: Uri): Boolean {
            if (url.toString().let { it.startsWith("$ORIGIN/view/") || !it.startsWith("$ORIGIN/") && ours(it) }) {
                if (v !== popup) {
                    closePopup(); popup = v
                    v.webViewClient = Client(); v.webChromeClient = Chrome(); v.prepare()
                    v.setBackgroundColor(-1) // 背景を指定しないHTMLは、白地に描かれる前提で作られている
                    val (top, bottom) = insets
                    root.addView(v, 1, FrameLayout.LayoutParams(-1, -1).apply { topMargin = top; bottomMargin = bottom })
                    v.alpha = 0f; v.animate().alpha(1f).setDuration(160); syncBack()
                }
                return false
            }
            if (url.scheme != "about") { outside(url); if (v !== popup) v.post { v.destroy() } }
            return true
        }
        override fun onShowFileChooser(view: WebView, done: ValueCallback<Array<Uri>>, params: FileChooserParams): Boolean {
            picking?.onReceiveValue(null); picking = done
            val ask = params.createIntent().putExtra(Intent.EXTRA_ALLOW_MULTIPLE, params.mode == FileChooserParams.MODE_OPEN_MULTIPLE)
            return runCatching { @Suppress("DEPRECATION") startActivityForResult(ask, PICK) }.onFailure { picking = null; say(getString(R.string.no_file_picker)) }.isSuccess
        }
        override fun onShowCustomView(view: View, done: CustomViewCallback) {
            full = view; fullDone = done
            root.addView(view)
            window.insetsController?.apply { systemBarsBehavior = WindowInsetsController.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE; hide(WindowInsets.Type.systemBars()) }
            syncBack()
        }
        override fun onHideCustomView() {
            root.removeView(full ?: return); full = null; fullDone = null
            window.insetsController?.show(WindowInsets.Type.systemBars())
            syncBack()
        }
    }

    @Deprecated("ComponentActivityを使わないので、結果はここで受け取る")
    override fun onActivityResult(request: Int, result: Int, data: Intent?) {
        if (request != PICK) return
        val many = data?.clipData?.let { c -> Array(c.itemCount) { c.getItemAt(it).uri } }
        picking?.onReceiveValue(if (result != RESULT_OK) null else many ?: data?.data?.let { arrayOf(it) }); picking = null
    }

    private fun closePopup() { val p = popup ?: return; popup = null; syncBack(); p.animate().alpha(0f).setDuration(140).withEndAction { root.removeView(p); p.destroy() } }

    private fun outside(url: Uri) {
        if (url.scheme !in setOf("https", "http", "mailto", "tel")) return
        runCatching { startActivity(Intent(Intent.ACTION_VIEW, url).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.onFailure { say(getString(R.string.no_app_to_open)) }
    }

    // ---- 状態バーとキーボードの分の余白 ----
    private fun fit(all: WindowInsets) {
        val bars = all.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
        val keys = all.getInsets(WindowInsets.Type.ime()).bottom
        val free = wideWeb == "wide" // 動画は、カメラの穴の横まで使う
        web.layoutParams = (web.layoutParams as FrameLayout.LayoutParams).apply { topMargin = if (wideWeb == "on") bars.top else 0; bottomMargin = keys; leftMargin = if (free) 0 else bars.left; rightMargin = if (free) 0 else bars.right }
        cover.setPadding(0, bars.top, 0, bars.bottom)
        val d = resources.displayMetrics.density
        insets = bars.top to if (keys > 0) 0 else bars.bottom
        cssInsets = (insets.first / d).toInt() to (insets.second / d).toInt()
        pushInsets()
    }
    private var cssInsets = 0 to 0
    private fun pushInsets() = js("window.mado&&mado.insets(${cssInsets.first},${cssInsets.second})")

    // ---- 端末が壁紙から作った色を、画面の配色に渡す ----
    private fun pushTones() {
        if (Build.VERSION.SDK_INT < 31) return
        val steps = mapOf(10 to 900, 20 to 800, 30 to 700, 40 to 600, 80 to 200, 90 to 100, 95 to 50, 99 to 10)
        val tones = JSONObject()
        for ((key, name) in listOf("p" to "accent1", "s" to "accent2", "t" to "accent3", "n" to "neutral1")) for ((tone, step) in steps) {
            if (tone > 90 && key != "n") continue
            @SuppressLint("DiscouragedApi") val id = resources.getIdentifier("system_${name}_$step", "color", "android")
            if (id != 0) tones.put("$key$tone", "#%06x".format(getColor(id) and 0xffffff))
        }
        js("window.mado&&mado.tones($tones)")
    }

    // ---- 設定で選んだ明暗。端末が覚えるので、次の起動画面から同じ色になる ----
    private fun theme(name: String) {
        if (Build.VERSION.SDK_INT < 31) return
        getSystemService(UiModeManager::class.java).setApplicationNightMode(
            when (name) { "light" -> UiModeManager.MODE_NIGHT_NO; "dark" -> UiModeManager.MODE_NIGHT_YES; else -> UiModeManager.MODE_NIGHT_AUTO }, // AUTO は端末の設定に従う
        )
    }
    // 画面を作り直すと読みかけの場所が揺れるので、色だけを塗り替える
    override fun onConfigurationChanged(now: Configuration) {
        super.onConfigurationChanged(now)
        setTheme(R.style.App)
        val light = resources.getBoolean(R.bool.light); val page = getColor(R.color.page)
        window.setBackgroundDrawable(ColorDrawable(page))
        web.setBackgroundColor(page); cover.paint()
        val both = WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
        window.insetsController?.setSystemBarsAppearance(if (light) both else 0, both)
        pushTones()
    }

    // ---- 戻る。画面が受けるときだけ割り込み、それ以外は端末の標準の動きに任せる ----
    private var told: Boolean? = null
    private var hooked = false
    private val onBack: OnBackInvokedCallback? = when {
        Build.VERSION.SDK_INT >= 34 -> object : OnBackAnimationCallback {
            private var plain = false
            override fun onBackStarted(e: BackEvent) { plain = popup != null || full != null; if (!plain) js("mado.peelStart()") }
            override fun onBackProgressed(e: BackEvent) { if (!plain) js("mado.peelMove(${e.progress})") }
            override fun onBackCancelled() { if (!plain) js("mado.peelCancel()") }
            override fun onBackInvoked() = back()
        }
        Build.VERSION.SDK_INT >= 33 -> OnBackInvokedCallback { back() }
        else -> null
    }
    private fun takeBack(yes: Boolean) { told = yes; syncBack() }
    private fun syncBack() {
        val want = told == true || popup != null || full != null
        if (want == hooked || Build.VERSION.SDK_INT < 33) return
        hooked = want
        if (want) onBackInvokedDispatcher.registerOnBackInvokedCallback(OnBackInvokedDispatcher.PRIORITY_DEFAULT, onBack!!)
        else onBackInvokedDispatcher.unregisterOnBackInvokedCallback(onBack!!)
    }
    private fun back() {
        when {
            full != null -> fullDone?.onCustomViewHidden()
            popup != null -> closePopup()
            else -> js("mado.peelCommit()")
        }
    }
    @Deprecated("Android 12までの端末で使う")
    override fun onBackPressed() { if (told == true || popup != null || full != null) back() else @Suppress("DEPRECATION") super.onBackPressed() }

    // ---- 端末に保存 ----
    private fun save(url: String) {
        if (!ours(url)) return outside(Uri.parse(url))
        val name = Uri.parse(url).lastPathSegment ?: "file"
        val update = url == "$ORIGIN/mado.apk"
        say(if (update) getString(R.string.downloading_update) else getString(R.string.saving_file, name))
        thread {
            val ok = runCatching {
                val con = URL(url).openConnection(link.proxy) as HttpURLConnection
                con.setRequestProperty("Accept-Language", Locale.getDefault().toLanguageTag())
                check(con.responseCode == 200) { con.responseCode }
                val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream"
                if (update) contentResolver.delete(MediaStore.Downloads.EXTERNAL_CONTENT_URI, "${MediaStore.Downloads.DISPLAY_NAME}=?", arrayOf(name)) // 前回の更新で使ったもの
                val row = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, ContentValues().apply {
                    put(MediaStore.Downloads.DISPLAY_NAME, name); put(MediaStore.Downloads.MIME_TYPE, type)
                    put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS); put(MediaStore.Downloads.IS_PENDING, 1)
                })!!
                try {
                    con.inputStream.use { from -> contentResolver.openOutputStream(row)!!.use { from.copyTo(it, 1 shl 16) } }
                    contentResolver.update(row, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
                } catch (e: Exception) { contentResolver.delete(row, null, null); throw e }
                row to type
            }
            runOnUiThread {
                val (row, type) = ok.getOrNull() ?: return@runOnUiThread say(getString(R.string.save_failed))
                if (update) startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(row, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
                else say(getString(R.string.saved_to_downloads, name))
            }
        }
    }

    private fun clipboard() = getSystemService(ClipboardManager::class.java)
    private fun say(text: String) = Toast.makeText(this, text, Toast.LENGTH_SHORT).show()
    private fun js(code: String) { web.evaluateJavascript(code, null) }
    private fun quote(text: String) = JSONObject.quote(text)
}
