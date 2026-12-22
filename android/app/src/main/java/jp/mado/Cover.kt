package jp.mado

import android.animation.ValueAnimator
import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.content.res.ColorStateList
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView

/** PCにつながるまでの案内。画面の上に重ね、つながれば消える。 */
class Cover(context: Context) : FrameLayout(context) {
    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt()
    private val title = text(24f, R.color.text, bold = true)
    private val body = text(16f, R.color.text2)
    private val main = button(true)
    private val sub = button(false)

    init {
        setBackgroundColor(context.getColor(R.color.page))
        isClickable = true
        val box = LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            addView(title)
            addView(body, params(top = 8))
            addView(main, params(top = 32, height = 56))
            addView(sub, params(top = 8, height = 56))
        }
        addView(box, LayoutParams(minOf(dp(420), resources.displayMetrics.widthPixels - dp(48)), LayoutParams.WRAP_CONTENT, Gravity.CENTER))
        visibility = GONE
    }

    fun show(head: String, text: String, first: Pair<String, () -> Unit>? = null, second: Pair<String, () -> Unit>? = null) {
        title.text = head
        body.text = text
        for ((view, act) in listOf(main to first, sub to second)) {
            view.visibility = if (act == null) GONE else VISIBLE
            view.text = act?.first
            view.setOnClickListener { act?.second?.invoke() }
        }
        animate().cancel()
        alpha = 1f
        visibility = VISIBLE
    }

    fun hide() {
        if (visibility == GONE) return
        animate().alpha(0f).setDuration(160).withEndAction { visibility = GONE }
    }

    private fun params(top: Int, height: Int = 0) =
        LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, if (height > 0) dp(height) else LinearLayout.LayoutParams.WRAP_CONTENT).apply { topMargin = dp(top) }

    private fun text(size: Float, color: Int, bold: Boolean = false) = TextView(context).apply {
        textSize = size
        setTextColor(context.getColor(color))
        setLineSpacing(0f, 1.3f)
        if (bold) typeface = Typeface.DEFAULT_BOLD
    }

    @SuppressLint("ClickableViewAccessibility") // 押した形を変えるだけで、押す処理は標準に任せる
    private fun button(filled: Boolean) = text(16f, if (filled) R.color.on_action else R.color.on_soft, bold = true).apply {
        gravity = Gravity.CENTER
        val shape = GradientDrawable().apply { cornerRadius = dp(28).toFloat(); setColor(context.getColor(if (filled) R.color.action else R.color.soft)) }
        val mask = GradientDrawable().apply { cornerRadius = dp(28).toFloat(); setColor(-1) }
        background = RippleDrawable(ColorStateList.valueOf(0x33808080), shape, mask)
        val bend = ValueAnimator.ofFloat(28f, 12f).setDuration(140)
        bend.addUpdateListener { val r = dp((it.animatedValue as Float).toInt()).toFloat(); shape.cornerRadius = r; mask.cornerRadius = r }
        setOnTouchListener { _, e -> when (e.actionMasked) { MotionEvent.ACTION_DOWN -> bend.start(); MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> bend.reverse() }; false }
        accessibilityDelegate = object : View.AccessibilityDelegate() {
            override fun onInitializeAccessibilityNodeInfo(host: View, info: android.view.accessibility.AccessibilityNodeInfo) {
                super.onInitializeAccessibilityNodeInfo(host, info)
                info.className = "android.widget.Button"
            }
        }
    }
}
