package cc.yousj.phone.companion

import android.accessibilityservice.GestureDescription
import android.graphics.Path
import android.os.Build
import org.json.JSONObject

/**
 * 把 socket 协议里的 gesture 命令转成 [GestureDescription]。
 *
 * 关键点：
 * - 坐标就是副屏物理像素，不做任何缩放换算；
 * - tap：单点路径；swipe：起点→终点的直线路径；long_press：单点长时路径；
 * - displayId 经 [GestureDescription.Builder.setDisplayId] 发到指定副屏
 *   （API 30+ 才有；API 29 上 displayId 非 0 直接报错）。
 */
object GestureExecutor {

    fun build(req: JSONObject): GestureDescription {
        val type = req.optString("type", "")
        val displayId = req.optInt("displayId", 0)
        val builder = GestureDescription.Builder()
        when (type) {
            "tap" -> {
                val x = reqNum(req, "x")
                val y = reqNum(req, "y")
                val duration = req.optInt("durationMs", 50).coerceAtLeast(1)
                val path = Path().apply { moveTo(x, y) }
                builder.addStroke(GestureDescription.StrokeDescription(path, 0, duration.toLong()))
            }
            "swipe" -> {
                val x1 = reqNum(req, "x1")
                val y1 = reqNum(req, "y1")
                val x2 = reqNum(req, "x2")
                val y2 = reqNum(req, "y2")
                val duration = req.optInt("durationMs", 300).coerceAtLeast(1)
                val path = Path().apply {
                    moveTo(x1, y1)
                    lineTo(x2, y2)
                }
                builder.addStroke(GestureDescription.StrokeDescription(path, 0, duration.toLong()))
            }
            "long_press" -> {
                val x = reqNum(req, "x")
                val y = reqNum(req, "y")
                val duration = req.optInt("durationMs", 500).coerceAtLeast(1)
                val path = Path().apply { moveTo(x, y) }
                builder.addStroke(GestureDescription.StrokeDescription(path, 0, duration.toLong()))
            }
            else -> throw IllegalArgumentException("unknown gesture type: $type")
        }
        if (displayId != 0 && Build.VERSION.SDK_INT < Build.VERSION_CODES.R) {
            throw IllegalArgumentException("displayId requires Android 11+ (API 30)")
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
            builder.setDisplayId(displayId)
        }
        return builder.build()
    }

    private fun reqNum(req: JSONObject, key: String): Float {
        if (!req.has(key)) throw IllegalArgumentException("missing field: $key")
        val v = req.optDouble(key, Double.NaN)
        if (v.isNaN() || v < 0) throw IllegalArgumentException("invalid $key: $v")
        return v.toFloat()
    }
}
