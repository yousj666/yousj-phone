package cc.yousj.phone.companion

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Intent
import android.os.Bundle
import android.util.Log
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo

/**
 * 无障碍服务：副屏手势输入的唯一通道。
 *
 * 背景：小米 HyperOS 会丢弃 adb 注入到虚拟屏（scrcpy new_display）的输入，
 * 所以副屏上的点按/滑动必须走这里的 [dispatchGesture] + setDisplayId。
 *
 * 本服务不消费无障碍事件（第一版只要手势 + 输入能力），事件回调留空。
 * 开关策略：默认由用户在系统设置里手动开启；网关只在任务时经 adb
 * （settings put secure enabled_accessibility_services）打开、任务结束时关掉。
 * 网关侧的开关命令见 README。
 */
class YousjAccessibilityService : AccessibilityService() {

    override fun onServiceConnected() {
        super.onServiceConnected()
        instance = this
        Log.i(TAG, "accessibility service connected")
    }

    override fun onUnbind(intent: Intent?): Boolean {
        instance = null
        Log.i(TAG, "accessibility service unbound")
        return super.onUnbind(intent)
    }

    // 第一版不消费事件；树 / 事件推送是后续版本的事。
    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}

    override fun onInterrupt() {}

    /**
     * 向指定显示器派发手势。调用方必须保证在主线程调用。
     * @return dispatchGesture 的返回值；false 表示服务未连接或无法派发，
     *         此时 GestureResultCallback 不会回调。
     */
    fun performGesture(description: GestureDescription, callback: GestureResultCallback): Boolean {
        return dispatchGesture(description, callback, null)
    }

    /**
     * 在当前焦点输入框输入文字，输完读回校验。
     *
     * @return Pair(是否成功, 成功时为读回的文字，失败时为原因)
     * 注意：必须在主线程调用。
     */
    fun inputText(text: String): Pair<Boolean, String> {
        val root = rootInActiveWindow ?: return false to "no active window"
        val node = findFocusInput(root)
        root.recycle()
        if (node == null) return false to "no focused input field"
        try {
            val supportsSetText =
                node.actionList.any { it.id == AccessibilityNodeInfo.ACTION_SET_TEXT }
            if (!supportsSetText) {
                return false to "focused field does not support ACTION_SET_TEXT"
            }
            val args = Bundle().apply {
                putCharSequence(
                    AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE,
                    text,
                )
            }
            val performed = node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, args)
            if (!performed) return false to "ACTION_SET_TEXT returned false"
        } finally {
            node.recycle()
        }

        // 读回校验：重新取活动窗口 + 焦点框，对比文字。
        val root2 = rootInActiveWindow ?: return false to "set_text performed but no active window to verify"
        val node2 = findFocusInput(root2)
        root2.recycle()
        if (node2 == null) return false to "set_text performed but focus lost, cannot verify"
        try {
            val actual = node2.text?.toString() ?: ""
            return if (actual == text) {
                true to actual
            } else {
                false to "verify failed: expected [$text] got [$actual]"
            }
        } finally {
            node2.recycle()
        }
    }

    /**
     * 找当前焦点输入框：先用系统焦点 API，拿不到再在树里找
     * isEditable + isFocused 的节点。
     */
    private fun findFocusInput(root: AccessibilityNodeInfo): AccessibilityNodeInfo? {
        try {
            val focused = root.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
            if (focused != null) return focused
        } catch (e: Exception) {
            Log.w(TAG, "findFocus(FOCUS_INPUT) failed", e)
        }
        return findEditableFocused(root)
    }

    private fun findEditableFocused(node: AccessibilityNodeInfo): AccessibilityNodeInfo? {
        if (node.isEditable && node.isFocused) return node
        for (i in 0 until node.childCount) {
            val child = node.getChild(i) ?: continue
            val found = findEditableFocused(child)
            if (found != null) return found
            child.recycle()
        }
        return null
    }

    companion object {
        private const val TAG = "YousjA11y"

        /** 当前已连接的服务实例；未开启无障碍服务时为 null。仅供服务自身与 SocketServer 使用。 */
        @Volatile
        var instance: YousjAccessibilityService? = null

        val isConnected: Boolean get() = instance != null
    }
}
