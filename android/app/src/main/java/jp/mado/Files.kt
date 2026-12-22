package jp.mado

import android.content.res.AssetFileDescriptor
import android.database.Cursor
import android.database.MatrixCursor
import android.graphics.Point
import android.net.Uri
import android.os.Bundle
import android.os.CancellationSignal
import android.os.Handler
import android.os.HandlerThread
import android.os.ParcelFileDescriptor
import android.os.ProxyFileDescriptorCallback
import android.os.storage.StorageManager
import android.provider.DocumentsContract
import android.provider.DocumentsContract.Document
import android.provider.DocumentsContract.Root
import android.provider.DocumentsProvider
import android.system.ErrnoException
import android.system.OsConstants
import android.util.Log
import android.webkit.MimeTypeMap
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileNotFoundException
import java.io.InputStream
import java.util.concurrent.ConcurrentHashMap

/**
 * ほかのアプリの「ファイルを選ぶ」画面に、PCのファイルを出す。読むだけで、書き込みはできない。
 * 開いたファイルは、読まれた部分だけをPCから取る。
 */
class Files : DocumentsProvider() {
    private class Doc(val path: String, val name: String, val dir: Boolean, val size: Long, val time: Long, val kind: String)
    private val known = ConcurrentHashMap<String, Doc>() // 一覧で見たもの。1つずつの問い合わせを省く
    private val reads by lazy { Handler(HandlerThread("files").apply { start() }.looper) }

    override fun onCreate() = true

    override fun queryRoots(projection: Array<String>?): Cursor = MatrixCursor(projection ?: arrayOf(Root.COLUMN_ROOT_ID, Root.COLUMN_TITLE, Root.COLUMN_SUMMARY, Root.COLUMN_ICON, Root.COLUMN_FLAGS, Root.COLUMN_DOCUMENT_ID)).apply {
        if (App.origin.isNotEmpty()) newRow().add(Root.COLUMN_ROOT_ID, "pc").add(Root.COLUMN_TITLE, "mado").add(Root.COLUMN_SUMMARY, app.getString(R.string.files_summary)).add(Root.COLUMN_ICON, R.mipmap.icon)
            .add(Root.COLUMN_FLAGS, Root.FLAG_SUPPORTS_SEARCH or Root.FLAG_SUPPORTS_IS_CHILD).add(Root.COLUMN_DOCUMENT_ID, TOP)
    }

    override fun isChildDocument(parent: String, child: String) = parent == TOP || child.startsWith("$parent/")

    override fun queryDocument(id: String, projection: Array<String>?): Cursor = table(projection).apply { add(madeUp(id) ?: find(id)) }

    override fun queryChildDocuments(id: String, projection: Array<String>?, order: String?): Cursor = list(projection) {
        when (id) {
            TOP -> home("doc").let { o -> val names = o.getJSONObject("names"); listOf(recentDoc()) + docs(o.getJSONArray("places")).map { Doc(it.path, names.optString(it.path, it.name), true, 0, it.time, "dir") } }
            RECENT_ID -> listOf("media", "doc").flatMap { docs(home(it).getJSONArray("recent")) }.sortedByDescending { it.time }
            else -> docs(JSONObject(Pc.text(app, "/api/doc?p=" + Uri.encode(pathOf(id)))).getJSONArray("ls"))
        }
    }
    private fun home(group: String) = JSONObject(Pc.text(app, "/api/home?g=$group"))

    override fun querySearchDocuments(root: String, query: String, projection: Array<String>?): Cursor = list(projection) {
        val groups = JSONObject(Pc.text(app, "/api/search?q=" + Uri.encode(query))).getJSONArray("groups")
        (0 until groups.length()).flatMap { docs(groups.getJSONObject(it).getJSONArray("ls")) }
    }

    override fun openDocument(id: String, mode: String, signal: CancellationSignal?): ParcelFileDescriptor {
        if (mode != "r") throw FileNotFoundException(app.getString(R.string.read_only))
        val d = find(id)
        return app.getSystemService(StorageManager::class.java).openProxyFileDescriptor(ParcelFileDescriptor.MODE_READ_ONLY, Remote(d.path, d.size), reads)
    }

    override fun openDocumentThumbnail(id: String, hint: Point, signal: CancellationSignal?): AssetFileDescriptor {
        val d = find(id)
        val file = File(app.cacheDir, "thumb-" + (d.path + d.time).hashCode().toUInt())
        if (!file.exists()) wrap { Pc.use(app) { Pc.open(app, "/thumb?p=" + Uri.encode(d.path)).inputStream.use { from -> val part = File.createTempFile("thumb", null, app.cacheDir); part.outputStream().use { from.copyTo(it) }; part.renameTo(file) } } }
        return AssetFileDescriptor(ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY), 0, AssetFileDescriptor.UNKNOWN_LENGTH)
    }

    // 選ぶ画面は「/.」を含む番号のものを、設定によらず隠してしまう。番号では、その点を別の書き方にする
    private fun idOf(path: String) = path.replace("%", "%25").replace("/.", "/%2E")
    private fun pathOf(id: String) = id.replace("/%2E", "/.").replace("%25", "%")

    // ---- PCとのやりとり ----
    private val app get() = context!!.applicationContext
    private fun <T> wrap(work: () -> T): T = try { work() } catch (e: Exception) { throw FileNotFoundException(e.message) }

    private fun find(id: String) = pathOf(id).let { known[it] ?: look(it) }

    /** 一覧にないものを、中身を読まずに確かめる。 */
    private fun look(path: String): Doc = wrap {
        Pc.use(app) {
            val con = Pc.open(app, "/raw/" + Uri.encode(path.removePrefix("/"), "/")) { requestMethod = "HEAD" }
            val ok = con.responseCode == 200
            if (!ok) JSONObject(Pc.text(app, "/api/doc?p=" + Uri.encode(path)))
            Doc(path, path.substringAfterLast('/'), !ok, if (ok) con.contentLengthLong else 0, con.lastModified, "")
        }
    }.also { known[path] = it }

    private fun docs(a: JSONArray) = (0 until a.length()).map { a.getJSONObject(it) }.map { Doc(it.getString("p"), it.getString("p").substringAfterLast('/'), it.optString("k", "dir") == "dir", it.optLong("s"), it.optLong("t"), it.optString("k")) }.onEach { known[it.path] = it }

    private fun list(projection: Array<String>?, work: () -> List<Doc>): Cursor {
        val out = table(projection)
        try { Pc.use(app, 30_000) { work() }.forEach { out.add(it) } } catch (e: Exception) { Log.w("mado", "一覧を読めません", e); out.extras = Bundle().apply { putString(DocumentsContract.EXTRA_ERROR, (e as? Refused)?.message ?: app.getString(R.string.cant_connect_pc_check)) } }
        return out
    }

    private fun table(projection: Array<String>?) = MatrixCursor(projection ?: arrayOf(Document.COLUMN_DOCUMENT_ID, Document.COLUMN_DISPLAY_NAME, Document.COLUMN_MIME_TYPE, Document.COLUMN_SIZE, Document.COLUMN_LAST_MODIFIED, Document.COLUMN_FLAGS))
    private fun MatrixCursor.add(d: Doc) {
        newRow().add(Document.COLUMN_DOCUMENT_ID, idOf(d.path)).add(Document.COLUMN_DISPLAY_NAME, d.name).add(Document.COLUMN_MIME_TYPE, type(d)).add(Document.COLUMN_SIZE, if (d.dir) null else d.size)
            .add(Document.COLUMN_LAST_MODIFIED, d.time).add(Document.COLUMN_FLAGS, if (d.kind == "image") Document.FLAG_SUPPORTS_THUMBNAIL else 0)
    }
    private fun type(d: Doc) = if (d.dir) Document.MIME_TYPE_DIR else MimeTypeMap.getSingleton().getMimeTypeFromExtension(d.name.substringAfterLast('.', "").lowercase())
        ?: if (d.kind in setOf("md", "code", "text", "table")) "text/plain" else "application/octet-stream"

    /** PCのファイルを、読まれた位置から取る。続けて読まれる間は、同じ接続から受け取る。 */
    private inner class Remote(private val path: String, private val size: Long) : ProxyFileDescriptorCallback() {
        private var from: InputStream? = null
        private var at = 0L
        init { android.os.Handler(app.mainLooper).post { Link.of(app).start() } }
        override fun onGetSize() = size
        override fun onRead(offset: Long, want: Int, data: ByteArray): Int {
            if (offset >= size) return 0
            var tries = 0
            while (true) try {
                val s = from.takeIf { at == offset } ?: run {
                    from?.close()
                    val con = Pc.open(app, "/raw/" + Uri.encode(path.removePrefix("/"), "/")) { setRequestProperty("Range", "bytes=$offset-"); setRequestProperty("Accept-Encoding", "identity") }
                    if (con.responseCode != 206 && !(con.responseCode == 200 && offset == 0L)) throw java.io.IOException("${con.responseCode}")
                    con.inputStream.also { from = it; at = offset }
                }
                val n = s.readNBytes(data, 0, minOf(want.toLong(), size - offset).toInt())
                at += n
                return n
            } catch (e: java.io.IOException) {
                runCatching { from?.close() }; from = null
                if (++tries > 1) throw ErrnoException("read", OsConstants.EIO)
            }
        }
        override fun onRelease() { runCatching { from?.close() }; android.os.Handler(app.mainLooper).post { Link.of(app).stop(30_000) } }
    }

    private fun recentDoc() = Doc(RECENT_ID, app.getString(R.string.new_files), true, 0, 0, "dir")
    private fun madeUp(id: String) = when (id) {
        TOP -> Doc(TOP, "mado", true, 0, 0, "dir")
        RECENT_ID -> recentDoc()
        else -> null
    }

    private companion object {
        const val TOP = "/"
        // 選ぶ画面の「最近」は、端末の外にあるものを並べない。その代わりに、新しいファイルを集めたフォルダを出す
        const val RECENT_ID = "recent"
    }
}
