package jp.mado

import android.content.Context
import android.os.Handler
import android.os.Looper
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.util.Locale

/** PCには届いたが、断られた。理由は、そのまま見せられる文で届く。 */
class Refused(why: String) : IOException(why)

/** 画面の外から、PCのmadoと話す。 */
object Pc {
    private val main = Handler(Looper.getMainLooper())

    /** 使う間だけ道を開けておく。裏の仕事は続けて頼むことが多いので、少し待ってから閉じる。 */
    fun <T> use(c: Context, wait: Long = 5_000, work: () -> T): T {
        val link = Link.of(c)
        main.post { link.start() }
        try { return work() } finally { main.post { link.stop(wait) } }
    }

    fun open(c: Context, path: String, set: HttpURLConnection.() -> Unit = {}): HttpURLConnection {
        val road = Link.of(c).await(20_000) ?: throw IOException(c.getString(R.string.cant_connect_pc))
        val con = URL(App.origin + path).openConnection(road) as HttpURLConnection
        con.connectTimeout = 15_000; con.readTimeout = 30_000
        con.setRequestProperty("Accept-Language", Locale.getDefault().toLanguageTag())
        con.set()
        return con
    }

    fun text(c: Context, path: String, body: String? = null): String {
        val con = open(c, path) {
            if (body != null) { requestMethod = "POST"; doOutput = true; setRequestProperty("Content-Type", "application/json"); setRequestProperty("X-Mado", "1") }
        }
        if (body != null) con.outputStream.use { it.write(body.toByteArray()) }
        if (con.responseCode != 200) throw Refused(con.errorStream?.use { it.readBytes().decodeToString().trim() } ?: "${con.responseCode}")
        return con.inputStream.use { it.readBytes().decodeToString() }
    }
}
