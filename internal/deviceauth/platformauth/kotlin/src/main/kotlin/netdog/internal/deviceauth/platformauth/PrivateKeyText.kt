package netdog.internal.deviceauth.platformauth

import android.graphics.Typeface
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.widget.FrameLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.activity.ComponentActivity
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import dev.mygo.Native
import dev.mygo.NativeUnsupportedException
import kotlin.math.roundToInt

fun makePrivateKeyText(): PrivateKeyText {
    val activity = Native.activity as? ComponentActivity ?: throw NativeUnsupportedException()
    if (activity.lifecycle.currentState != Lifecycle.State.RESUMED) throw NativeUnsupportedException()
    return KeyTextView(activity)
}

private class KeyTextView(private val activity: ComponentActivity) :
    ScrollView(activity), PrivateKeyText, DefaultLifecycleObserver {
    private val content = TextView(activity).apply {
        typeface = Typeface.MONOSPACE
        textSize = 12f
    }

    init {
        val inset = (8 * resources.displayMetrics.density).roundToInt()
        content.setPadding(inset, inset, inset, inset)
        addView(content, FrameLayout.LayoutParams(MATCH_PARENT, WRAP_CONTENT))
        activity.lifecycle.addObserver(this)
    }

    override fun show(text: String, foreground: Long, background: Long) {
        if (activity.lifecycle.currentState != Lifecycle.State.RESUMED) throw NativeUnsupportedException()
        val opaque = 0xff000000.toInt()
        setBackgroundColor(background.toInt() or opaque)
        content.setTextColor(foreground.toInt() or opaque)
        content.text = text
    }

    override fun onWindowFocusChanged(hasWindowFocus: Boolean) {
        super.onWindowFocusChanged(hasWindowFocus)
        if (!hasWindowFocus) content.text = null
    }

    override fun onPause(owner: LifecycleOwner) {
        content.text = null
    }

    override fun onDetachedFromWindow() {
        content.text = null
        super.onDetachedFromWindow()
    }

    override fun close() {
        activity.lifecycle.removeObserver(this)
        content.text = null
    }
}
