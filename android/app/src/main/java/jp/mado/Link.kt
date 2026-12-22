package jp.mado

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import androidx.webkit.ProxyConfig
import androidx.webkit.ProxyController
import jp.mado.core.Core
import jp.mado.core.Host
import jp.mado.core.Node
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.Authenticator
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.net.PasswordAuthentication
import java.net.Proxy
import java.net.URI
import java.util.concurrent.Executors

/** PCへの道の状態。画面はこれだけを見て、何を出すかを決める。 */
sealed interface Road {
    data object Looking : Road
    /** 道が決まり、画面を読み込める。own は、アプリの中のTailscaleを通るとき。 */
    data class Open(val own: Boolean) : Road
    /** 本体のTailscaleがオフで、アプリにもまだログインしていない。 */
    data object Ask : Road
    data class Login(val url: String) : Road
    data class Broken(val why: String) : Road
}

/**
 * PCへの道を選ぶ。スマホのTailscaleがオンならそのまま通り、オフならアプリの中だけでTailscaleにつなぐ。
 * どちらでも画面のURLは同じなので、開いていた場所や設定は引き継がれる。
 */
class Link private constructor(context: Context) {
    companion object {
        private var one: Link? = null
        /** Tailscaleの接続はアプリに1つだけ。画面、知らせ、ファイルの受け渡しが同じものを使う。 */
        @Synchronized fun of(context: Context) = one ?: Link(context.applicationContext).also { one = it }
    }

    private var screen: ((Road) -> Unit)? = null
    /** 回線が替わったとき。つなぎっぱなしの通信は、ここでつなぎ直す。 */
    var switched: () -> Unit = {}
    private val app = context.applicationContext
    private val main = Handler(Looper.getMainLooper())
    private val work = Executors.newSingleThreadExecutor()
    private val net = context.getSystemService(ConnectivityManager::class.java)
    private val dir = File(context.filesDir, "tailscale")
    private val address = URI(App.origin)
    private val target = "${address.host}:${address.port}"

    @Volatile var road: Road = Road.Looking
        private set
    @Volatile var node: Node? = null
        private set
    val signedIn get() = Core.signedIn(dir.path)

    private var users = 0 // 使っている相手の数。いなくなると、アプリの中のTailscaleを止める
    private val shown get() = users > 0
    private var ifname = ""
    private var joining = false
    private var serial = 0 // 古い調べの結果を捨てるための番号
    private val again = Runnable { decide() }
    private val rest = Runnable { stopNode() }

    private val watch = object : ConnectivityManager.NetworkCallback() {
        override fun onLinkPropertiesChanged(network: Network, props: LinkProperties) = moved(props.interfaceName.orEmpty())
        override fun onLost(network: Network) = moved("")
        private fun moved(name: String) {
            main.post {
                if (name == ifname) return@post
                ifname = name
                node?.let { n -> work.execute { n.networkChanged(name) } }
                switched()
                main.removeCallbacks(again)
                main.postDelayed(again, 300)
            }
        }
    }

    init {
        Authenticator.setDefault(object : Authenticator() {
            override fun getPasswordAuthentication() = node?.takeIf { requestorType == RequestorType.PROXY }?.let { PasswordAuthentication(it.user(), it.token().toCharArray()) }
        })
    }

    /** 画面が現れた。裏ですでにつながっていれば、WebViewもその道へ向ける。 */
    fun attach(tell: (Road) -> Unit) { screen = tell; (road as? Road.Open)?.takeIf { shown }?.let(::go) }
    fun detach(tell: (Road) -> Unit) { if (screen == tell) screen = null }

    fun start() {
        if (users++ == 0) {
            main.removeCallbacks(rest)
            if (node == null) road = Road.Looking // 前に使ったときの答えは古い
            net.registerDefaultNetworkCallback(watch)
        }
        decide()
    }

    /** 使う相手がいなくなったら、少し待ってからアプリの中のTailscaleを止めて電池を使わないようにする。 */
    fun stop(wait: Long = 60_000) {
        if (--users > 0) return
        net.unregisterNetworkCallback(watch)
        main.removeCallbacks(again)
        if (road !is Road.Login) main.postDelayed(rest, wait)
    }

    /** 裏の仕事が、道が決まるのを待つ。つながらないとき、ログインが要るときは null。 */
    fun await(limit: Long): Proxy? {
        val end = SystemClock.elapsedRealtime() + limit
        while (SystemClock.elapsedRealtime() < end) when (road) {
            is Road.Open -> return proxy
            is Road.Looking -> Thread.sleep(50)
            else -> return null
        }
        return null
    }

    fun decide() {
        if (!shown || joining || node != null) return
        val mine = ++serial
        work.execute {
            val direct = throughSystem()
            main.post { if (mine == serial && shown && node == null) if (direct) go(Road.Open(false)) else if (signedIn) join() else set(Road.Ask) }
        }
    }

    /** アプリの中だけでTailscaleにつなぐ。初回はログインの画面が要る。 */
    fun join() {
        if (joining || node != null) return
        joining = true
        val turn = ++serial
        if (!signedIn) set(Road.Looking)
        work.execute {
            val n = try {
                Core.start(dir.path, "mado-android", target, BuildConfig.CONTROL, Phone(turn))
            } catch (e: Exception) {
                main.post { if (turn == serial) { joining = false; set(Road.Broken(e.message.orEmpty())) } }
                return@execute
            }
            n.networkChanged(net.getLinkProperties(net.activeNetwork)?.interfaceName.orEmpty())
            main.post {
                if (turn != serial) { work.execute { n.close() }; return@post }
                joining = false
                node = n
                // 前にログインしていれば、つながるのを待たずに画面を出す。通信はプロキシーの側で待つ
                if (signedIn) go(Road.Open(true))
            }
        }
    }

    fun retry() {
        stopNode()
        set(Road.Looking)
        decide()
    }

    fun signOut() {
        val n = node ?: return
        node = null
        serial++
        set(Road.Looking)
        work.execute {
            runCatching { n.signOut() }
            Core.forget(dir.path)
            main.post { decide() }
        }
    }

    /** 保存のときに使う道。 */
    val proxy: Proxy get() = node?.let { Proxy(Proxy.Type.HTTP, InetSocketAddress("127.0.0.1", it.port().toInt())) } ?: Proxy.NO_PROXY

    private fun stopNode() {
        serial++
        joining = false
        val n = node ?: return
        node = null
        work.execute { n.close() }
    }

    private fun set(r: Road) {
        if (r == road) return
        road = r
        screen?.invoke(r)
    }

    /** WebViewの通信の道を切り替えてから、画面に知らせる。 */
    private fun go(r: Road.Open) {
        val done = Runnable { road = r; screen?.invoke(r) }
        if (screen == null) return done.run() // 画面がなければ、WebViewを起こさない
        val control = ProxyController.getInstance()
        val n = node
        if (n == null) control.clearProxyOverride(main::post, done)
        else control.setProxyOverride(
            ProxyConfig.Builder()
                .addProxyRule("http://127.0.0.1:${n.port()}")
                .addBypassRule(address.host)
                .setReverseBypassEnabled(true) // mado宛てだけを通す
                .build(),
            main::post, done,
        )
    }

    /** スマホのTailscaleがオンなら、PCの名前がtailnetの番地に変わる。 */
    private fun throughSystem(): Boolean {
        val vpn = @Suppress("DEPRECATION") net.allNetworks.any { net.getNetworkCapabilities(it)?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true }
        if (!vpn) return false
        return runCatching { InetAddress.getAllByName(address.host) }.getOrNull()?.any { a ->
            val b = a.address.map { it.toInt() and 255 }
            if (b.size == 4) b[0] == 100 && b[1] in 64..127 else b.take(6) == listOf(0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0)
        } == true
    }

    private inner class Phone(private val turn: Int) : Host {
        override fun interfaces(): String {
            val list = JSONArray()
            for (i in NetworkInterface.getNetworkInterfaces()) runCatching {
                list.put(JSONObject().put("name", i.name).put("index", i.index).put("mtu", i.mtu).put("up", i.isUp)
                    .put("loop", i.isLoopback).put("p2p", i.isPointToPoint).put("multi", i.supportsMulticast())
                    .put("addrs", JSONArray(i.interfaceAddresses.map { "${it.address.hostAddress?.substringBefore('%')}/${it.networkPrefixLength}" })))
            }
            return list.toString()
        }

        override fun changed(state: String, detail: String) {
            main.post {
                if (turn != serial) return@post // 止めた後に届いた知らせ
                when (state) {
                    "login" -> set(Road.Login(detail))
                    "ready" -> if (node != null && road != Road.Open(true)) go(Road.Open(true))
                    "failed" -> {
                        stopNode()
                        val why = if (detail == "needs-auth" || detail == "Tailscaleの管理画面で、この端末の承認が必要です。") app.getString(R.string.tailscale_needs_auth) else detail
                        set(Road.Broken(why))
                    }
                }
            }
        }
    }
}
