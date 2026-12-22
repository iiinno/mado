package jp.mado

import android.app.Activity
import android.app.Application
import android.content.Context
import android.os.Bundle
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder

/** つなぐ相手のPC。PCのmadoがAPKを渡すときに、署名の区画へ書き足している (apk.go)。 */
class App : Application() {
    companion object {
        /** https://PCの名前:8600 の形。PC以外から入れたときは空。 */
        lateinit var origin: String
            private set
    }

    override fun attachBaseContext(base: Context) {
        super.attachBaseContext(base)
        origin = BuildConfig.ORIGIN.ifEmpty { runCatching { stamped(File(base.applicationInfo.sourceDir)) }.getOrNull().orEmpty() }
    }
}

private const val ORIGIN_ID = 0x6d61646f

private fun stamped(apk: File): String? = RandomAccessFile(apk, "r").use { f ->
    fun read(at: Long, n: Int) = ByteArray(n).also { f.seek(at); f.readFully(it) }.let { ByteBuffer.wrap(it).order(ByteOrder.LITTLE_ENDIAN) }
    val end = f.length() - 22 // 末尾の記録に、注釈は付けていない
    check(read(end, 4).int == 0x06054b50)
    val dir = read(end + 16, 4).int.toLong()
    val size = read(dir - 24, 8).long
    val pairs = read(dir - size, (size - 24).toInt())
    while (pairs.hasRemaining()) {
        val n = pairs.long.toInt()
        val id = pairs.int
        if (id == ORIGIN_ID) return@use ByteArray(n - 4).also(pairs::get).decodeToString()
        pairs.position(pairs.position() + n - 4)
    }
    null
}

/** つなぐ相手が分からないとき。PCのmadoから入れ直してもらう。 */
class Guide : Activity() {
    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        setContentView(Cover(this).apply {
            show("PCのmadoから入れてください", "このアプリには、つなぐPCがまだ設定されていません。PCで mado setup を実行し、表示されたQRコードを読み取って、開いた画面の「アプリを入れる」を押してください。そのまま上書きできます。", "閉じる" to { finish() })
        })
    }
}
