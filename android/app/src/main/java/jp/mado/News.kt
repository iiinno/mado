package jp.mado

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.RemoteInput
import android.app.Service
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PersistableBundle
import android.os.PowerManager
import android.os.SystemClock
import android.util.Log
import org.json.JSONArray
import org.json.JSONObject
import java.net.HttpURLConnection
import kotlin.concurrent.thread

/*
 * PCのAIからの知らせ。
 *
 *   おまかせ  AIを使っている間だけつなぎ、使わなくなれば切る。それ以外は、15分おきに確かめる
 *   いつも    つないだままにする。間に合うのは速いが、電池を多めに使う
 *
 * つなぐのは Ear の1本だけ。画面・Watch・Check のどれかが要るときに動き、だれも要らなくなれば止まる。
 */

class Prefs(c: Context) {
    private val p = c.getSharedPreferences("news", Context.MODE_PRIVATE)
    var mode: String get() = p.getString("mode", "off")!!; set(v) = p.edit().putString("mode", v).apply()
    var last: Long get() = p.getLong("last", -1); set(v) = p.edit().putLong("last", v).apply()
    var ai: String get() = p.getString("ai", "")!!; set(v) = p.edit().putString("ai", v).apply()
}

object Ear {
    private val main = Handler(Looper.getMainLooper())
    private val users = mutableMapOf<String, (Boolean) -> Unit>() // 使う相手と、AIを使っているかの伝え先
    private var turn = 0
    @Volatile private var con: HttpURLConnection? = null
    /** 今スマホに出ている画面。見れば分かるものは、重ねて知らせない。 */
    var looking: () -> String? = { null }

    fun hold(c: Context, who: String, tell: (Boolean) -> Unit = {}) {
        val app = c.applicationContext
        if (users.put(who, tell) != null) return
        if (users.size > 1) return
        Link.of(app).start()
        Link.of(app).switched = ::poke
        val mine = ++turn
        thread(name = "ear") { listen(app, mine) }
    }

    fun drop(c: Context, who: String) {
        if (users.remove(who) == null || users.isNotEmpty()) return
        turn++; poke()
        Link.of(c).stop(5_000)
    }

    /** つなぎ直す。回線が替わると、古い接続は黙ったままになる。 */
    fun poke() { val old = con; if (old != null) thread { runCatching { old.disconnect() } } }

    private fun listen(c: Context, mine: Int) {
        val power = c.getSystemService(PowerManager::class.java).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "mado:news")
        val prefs = Prefs(c)
        var fails = 0
        while (mine == turn) {
            val from = SystemClock.elapsedRealtime()
            runCatching {
                val fresh = prefs.last < 0
                val it = Pc.open(c, "/api/news?since=${prefs.last.coerceAtLeast(0)}") { setRequestProperty("Accept", "text/event-stream"); readTimeout = 6 * 60_000 }
                con = it
                check(it.responseCode == 200) { it.responseCode }
                var first = fresh
                it.inputStream.bufferedReader().forEachLine { line ->
                    if (mine != turn || !line.startsWith("data: ")) return@forEachLine
                    power.acquire(20_000) // 受け取ってから出し終えるまで、眠らせない
                    try { take(c, prefs, JSONObject(line.substring(6)), first); first = false } finally { if (power.isHeld) power.release() }
                }
            }
            con = null
            if (mine != turn) return
            // すぐ切れるときは、間をあけていく。長くつながった後なら、すぐつなぎ直す
            fails = if (SystemClock.elapsedRealtime() - from > 60_000) 0 else fails + 1
            Thread.sleep(minOf(300_000L, 2_000L shl minOf(fails, 8)))
        }
    }

    // first は、知らせを受け取り始めた最初の1回。それまでの分は出さない
    private fun take(c: Context, prefs: Prefs, m: JSONObject, first: Boolean) {
        val n = m.getLong("n"); val list = m.getJSONArray("news")
        if (n < prefs.last) prefs.last = 0 // PCの記録が作り直された
        if (!first && prefs.mode != "off") for (i in 0 until list.length()) list.getJSONObject(i).let { if (it.getLong("n") > prefs.last) runCatching { Notes.show(c, prefs, it) }.onFailure { e -> Log.w("mado", "知らせを出せません", e) } }
        prefs.last = n
        val busy = m.getBoolean("busy")
        main.post { users.values.toList().forEach { it(busy) } }
    }
}

object Notes {
    private const val ASK = "ask"; private const val DONE = "done"; private const val STAY = "stay"
    @Volatile var replied = "" // この端末の知らせの上で答えた質問。結果に置き換えるので、消さない
    private fun manager(c: Context) = c.getSystemService(NotificationManager::class.java)

    fun channels(c: Context) = manager(c).createNotificationChannels(listOf(
        NotificationChannel(ASK, c.getString(R.string.channel_ask), NotificationManager.IMPORTANCE_HIGH).apply { description = c.getString(R.string.channel_ask_desc) },
        NotificationChannel(DONE, c.getString(R.string.channel_done), NotificationManager.IMPORTANCE_DEFAULT).apply { description = c.getString(R.string.channel_done_desc) },
        NotificationChannel(STAY, c.getString(R.string.channel_stay), NotificationManager.IMPORTANCE_MIN).apply { description = c.getString(R.string.channel_stay_desc); setShowBadge(false) },
    ))
    fun allowed(c: Context) = manager(c).areNotificationsEnabled()

    fun stay(c: Context): Notification = Notification.Builder(c, STAY).setSmallIcon(R.drawable.note).setColor(c.getColor(R.color.action))
        .setContentTitle(c.getString(R.string.connected_to_pc))
        .setContentIntent(page(c, "/ai")).setOngoing(true).build()

    private fun page(c: Context, path: String): PendingIntent = PendingIntent.getActivity(c, path.hashCode(),
        Intent(Intent.ACTION_VIEW, Uri.parse(App.origin + path), c, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    fun show(c: Context, prefs: Prefs, n: JSONObject) {
        val kind = n.getString("kind"); val id = n.getString("id")
        if (kind == "gone") { if (id != replied) manager(c).cancel(id, 1); return }
        val here = Ear.looking()
        if (here == "/" || here?.startsWith("/ai") == true) return
        val asks = kind == "ask"
        val text = c.getString(if (asks) R.string.waiting_for_reply else R.string.results) + " · " + n.optString("text")
        val b = Notification.Builder(c, if (asks) ASK else DONE).setSmallIcon(R.drawable.note).setColor(c.getColor(R.color.action))
            .setContentTitle(n.optString("title")).setContentText(text).setAutoCancel(true).setWhen(n.optLong("at")).setShowWhen(true)
            .setContentIntent(page(c, n.optString("url", "/ai")))
            .setStyle(Notification.BigTextStyle().bigText(text))
        n.optString("pic").takeIf { it.isNotEmpty() }?.let { path ->
            runCatching { Pc.open(c, path).inputStream.use { BitmapFactory.decodeStream(it) } }.getOrNull()?.let { all ->
                val it = Bitmap.createBitmap(all, 0, 0, all.width, minOf(all.height, all.width / 2)) // 知らせは横長なので、上を残す
                b.setLargeIcon(it).setStyle(Notification.BigPictureStyle().bigPicture(it).bigLargeIcon(null as Icon?).setSummaryText(text))
            }
        }
        if (asks) {
            val pick = n.optJSONArray("pick")
            for (i in 0 until minOf(pick?.length() ?: 0, 2)) pick!!.getString(i).let { b.addAction(Notification.Action.Builder(null, it, send(c, id, it, i)).build()) }
            b.addAction(Notification.Action.Builder(null, c.getString(R.string.reply_with_text), send(c, id, null, 9)).addRemoteInput(RemoteInput.Builder("text").setLabel(c.getString(R.string.reply_to_ai)).build()).build())
        } else prefs.ai.takeIf { it.isNotEmpty() }?.let { c.packageManager.getLaunchIntentForPackage(it) }?.let {
            b.addAction(Notification.Action.Builder(null, c.getString(R.string.open_ai_app), PendingIntent.getActivity(c, 0, it, PendingIntent.FLAG_IMMUTABLE)).build())
        }
        manager(c).notify(id, 1, b.build())
    }

    private fun send(c: Context, id: String, pick: String?, i: Int): PendingIntent = PendingIntent.getBroadcast(c, i,
        Intent(c, Reply::class.java).setData(Uri.parse("mado:$id/$i")).putExtra("id", id).putExtra("pick", pick),
        PendingIntent.FLAG_UPDATE_CURRENT or if (pick == null && Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else if (pick == null) 0 else PendingIntent.FLAG_IMMUTABLE)

    /** 答えた後。文字で答えた知らせは、消すだけだと画面に残るので、結果に置き換える。伝わったときは、少しして消える。 */
    fun sent(c: Context, id: String, text: String?, kept: String = "") = manager(c).notify(id, 1, Notification.Builder(c, DONE).setSmallIcon(R.drawable.note).setColor(c.getColor(R.color.action))
        .setContentTitle(text ?: c.getString(R.string.sent_to_ai)).setContentIntent(page(c, "/ai/$id$kept")).setAutoCancel(true).setOnlyAlertOnce(true).apply { if (text == null) setTimeoutAfter(2500) }.build())
}

/** 知らせの上で答える。受け取る側に許されるのは10秒なので、送る仕事は Send に任せる。 */
class Reply : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) {
        val id = intent.getStringExtra("id") ?: return
        val set = PersistableBundle().apply {
            putString("id", id); putString("pick", intent.getStringExtra("pick"))
            putString("text", RemoteInput.getResultsFromIntent(intent)?.getCharSequence("text")?.toString().orEmpty())
        }
        Notes.replied = id
        Notes.sent(c, id, c.getString(R.string.sending), Send.kept(set)) // 押せたことをすぐに示し、二重に押させない
        c.getSystemService(JobScheduler::class.java).schedule(JobInfo.Builder(id.hashCode() or 2, ComponentName(c, Send::class.java)).setExtras(set)
            .apply { if (Build.VERSION.SDK_INT >= 31) setExpedited(true) else setOverrideDeadline(0) }.build())
    }
}

class Send : JobService() {
    override fun onStartJob(p: JobParameters): Boolean {
        val id = p.extras.getString("id")!!; val c = applicationContext
        thread {
            try {
                val body = JSONObject().put("id", id).put("text", p.extras.getString("text")).put("pick", JSONArray(listOfNotNull(p.extras.getString("pick"))))
                val heard = JSONObject(Pc.use(c) { Pc.text(c, "/api/answer", body.toString()) }).getBoolean("heard")
                Notes.sent(c, id, if (heard) null else c.getString(R.string.ai_not_waiting_tap))
            } catch (e: Exception) { lost(c, p) } finally { jobFinished(p, false) }
        }
        return true
    }
    override fun onStopJob(p: JobParameters): Boolean { lost(applicationContext, p); return false }
    private fun lost(c: Context, p: JobParameters) {
        Notes.replied = "" // アプリで答え直したら、この知らせも消す
        Notes.sent(c, p.extras.getString("id")!!, c.getString(R.string.send_failed_tap), kept(p.extras))
    }

    companion object {
        /** 書いた答えを持って開くための、URLの続き。#の後なので、PCには届かない。 */
        fun kept(b: PersistableBundle) = "#" + listOfNotNull(b.getString("text")?.takeIf { it.isNotEmpty() }?.let { "say=" + Uri.encode(it) }, b.getString("pick")?.let { "pick=" + Uri.encode(it) }).joinToString("&")
    }
}

/** つないでいる間の、画面のない部分。 */
class Watch : Service() {
    override fun onBind(intent: Intent?) = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(1, Notes.stay(this))
        val always = Prefs(this).mode == "always"
        Ear.hold(this, "watch") { busy -> if (!busy && Prefs(this).mode != "always") stopSelf() }
        return if (always) START_STICKY else START_NOT_STICKY
    }
    override fun onDestroy() { Ear.drop(this, "watch") }

    companion object {
        /** 画面を離れるときに呼ぶ。AIを使っていなければ、つないですぐに自分で止まる。 */
        fun begin(c: Context) { if (Prefs(c).mode != "off") runCatching { c.startForegroundService(Intent(c, Watch::class.java)) } }
        fun end(c: Context) { c.stopService(Intent(c, Watch::class.java)) }
    }
}

/** 15分おきの確認。AIを使っていれば、許される間だけそのまま待つ。 */
class Check : JobService() {
    private val main = Handler(Looper.getMainLooper())
    private var job: JobParameters? = null
    private val limit = Runnable { finish() }
    override fun onStartJob(p: JobParameters): Boolean {
        job = p
        main.postDelayed(limit, 45_000)
        Ear.hold(this, "check") { busy -> main.removeCallbacks(limit); if (busy) main.postDelayed(limit, 9 * 60_000) else finish() }
        return true
    }
    private fun finish() { main.removeCallbacks(limit); Ear.drop(this, "check"); job?.let { jobFinished(it, false) }; job = null }
    override fun onStopJob(p: JobParameters): Boolean { job = null; main.removeCallbacks(limit); Ear.drop(this, "check"); return false }

    companion object {
        fun plan(c: Context) {
            val s = c.getSystemService(JobScheduler::class.java)
            if (Prefs(c).mode == "off") return s.cancel(1)
            if (s.getPendingJob(1) == null) s.schedule(JobInfo.Builder(1, ComponentName(c, Check::class.java)).setPeriodic(15 * 60_000).setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY).setPersisted(true).build())
        }
    }
}

class Boot : BroadcastReceiver() {
    override fun onReceive(c: Context, intent: Intent) { Check.plan(c); if (Prefs(c).mode == "always") Watch.begin(c) }
}
