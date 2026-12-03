package cc.yousj.phone.companion

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.content.Context
import android.net.LocalServerSocket
import android.net.LocalSocket
import android.os.Handler
import android.os.Looper
import android.os.Process
import android.util.Log
import org.json.JSONException
import org.json.JSONObject
import java.io.BufferedReader
import java.io.BufferedWriter
import java.io.InputStreamReader
import java.io.OutputStreamWriter

/**
 * 抽象 socket 服务端：监听 `@yousjphone_companion`（local abstract）。
 *
 * 电脑侧接入：adb forward tcp:<端口> localabstract:yousjphone_companion
 *
 * 安全：只接受 uid 0（root）、uid 2000（shell，即 adbd）和 App 自身 uid
 * 的连接，其他一律直接断开（不回任何数据）。
 *
 * 协议：JSON 行协议，每行一个 JSON 请求，回复为一行 JSON，带相同 id。
 *   {"id":1,"cmd":"ping"}
 *   {"id":2,"cmd":"gesture","type":"tap","x":540,"y":1200,"displayId":1,"durationMs":50}
 *   {"id":3,"cmd":"gesture","type":"swipe","x1":100,"y1":800,"x2":100,"y2":300,"displayId":1,"durationMs":300}
 *   {"id":4,"cmd":"gesture","type":"long_press","x":540,"y":1200,"displayId":1,"durationMs":500}
 *   {"id":5,"cmd":"set_text","text":"你好","displayId":1}
 *   {"id":6,"cmd":"tree"}  // 第一版未实现
 *   {"id":7,"cmd":"status"} / {"id":8,"cmd":"pause"} / {"id":9,"cmd":"resume"}
 */
object SocketServer {
    const val SOCKET_NAME = "yousjphone_companion"
    const val VERSION = "0.1.0"

    /** 网关暂停开关：true 时 gesture/set_text 一律拒绝（无障碍服务本身保持开启）。 */
    @Volatile
    var paused = false

    @Volatile
    var running = false
        private set

    private const val TAG = "YousjSocket"
    private const val UID_ROOT = 0
    private const val UID_SHELL = 2000

    private var serverSocket: LocalServerSocket? = null
    private var acceptThread: Thread? = null
    private val clients = mutableSetOf<LocalSocket>()
    private val mainHandler = Handler(Looper.getMainLooper())

    @Synchronized
    fun start(context: Context): Boolean {
        if (running) return true
        return try {
            // 字符串构造器直接在抽象命名空间绑定该名字（即 @yousjphone_companion），
            // LocalServerSocket 没有接受 LocalSocketAddress 的构造器。
            serverSocket = LocalServerSocket(SOCKET_NAME)
            running = true
            acceptThread = Thread({ acceptLoop() }, "yousjphone-accept").apply {
                isDaemon = true
                start()
            }
            Log.i(TAG, "listening on @$SOCKET_NAME")
            true
        } catch (e: Exception) {
            Log.e(TAG, "failed to start socket server", e)
            running = false
            false
        }
    }

    @Synchronized
    fun stop() {
        running = false
        try {
            serverSocket?.close()
        } catch (_: Exception) {
        }
        serverSocket = null
        synchronized(clients) {
            clients.forEach { try { it.close() } catch (_: Exception) {} }
            clients.clear()
        }
        acceptThread?.interrupt()
        acceptThread = null
        Log.i(TAG, "socket server stopped")
    }

    private fun acceptLoop() {
        while (running) {
            val socket = try {
                serverSocket?.accept()
            } catch (e: Exception) {
                if (running) Log.w(TAG, "accept failed", e)
                break
            } ?: break
            synchronized(clients) { clients.add(socket) }
            Thread({
                try {
                    handleClient(socket)
                } finally {
                    synchronized(clients) { clients.remove(socket) }
                }
            }, "yousjphone-client").apply {
                isDaemon = true
                start()
            }
        }
    }

    private fun handleClient(socket: LocalSocket) {
        val uid = try {
            socket.peerCredentials?.uid
        } catch (e: Exception) {
            Log.w(TAG, "cannot read peer credentials", e)
            null
        }
        if (uid == null || (uid != UID_ROOT && uid != UID_SHELL && uid != Process.myUid())) {
            Log.w(TAG, "rejecting connection from uid=$uid")
            try {
                socket.close()
            } catch (_: Exception) {
            }
            return
        }
        Log.i(TAG, "accepted connection from uid=$uid")
        val reader = BufferedReader(InputStreamReader(socket.inputStream))
        val writer = BufferedWriter(OutputStreamWriter(socket.outputStream))
        try {
            while (running) {
                val line = reader.readLine() ?: break
                if (line.isBlank()) continue
                handleLine(line, writer)
            }
        } catch (e: Exception) {
            Log.i(TAG, "client disconnected: ${e.message}")
        } finally {
            try {
                socket.close()
            } catch (_: Exception) {
            }
        }
    }

    private fun handleLine(line: String, writer: BufferedWriter) {
        val req = try {
            JSONObject(line)
        } catch (e: JSONException) {
            send(writer, JSONObject().put("ok", false).put("error", "invalid json: ${e.message}"))
            return
        }
        val reply: (JSONObject) -> Unit = { obj -> send(writer, obj) }
        when (req.optString("cmd", "")) {
            "ping" -> reply(baseReply(req).put("ok", true))
            "gesture" -> handleGesture(req, reply)
            "set_text" -> handleSetText(req, reply)
            "tree" -> reply(baseReply(req).put("ok", false).put("error", "not implemented"))
            "status" -> reply(
                baseReply(req)
                    .put("ok", true)
                    .put("accessibilityConnected", YousjAccessibilityService.isConnected)
                    .put("paused", paused)
                    .put("socket", "@$SOCKET_NAME")
                    .put("version", VERSION),
            )
            "pause" -> {
                paused = true
                reply(baseReply(req).put("ok", true).put("paused", true))
            }
            "resume" -> {
                paused = false
                reply(baseReply(req).put("ok", true).put("paused", false))
            }
            else -> reply(
                baseReply(req).put("ok", false)
                    .put("error", "unknown cmd: ${req.optString("cmd", "")}"),
            )
        }
    }

    private fun handleGesture(req: JSONObject, reply: (JSONObject) -> Unit) {
        if (paused) {
            reply(baseReply(req).put("ok", false).put("error", "paused by gateway"))
            return
        }
        val service = YousjAccessibilityService.instance
        if (service == null) {
            reply(baseReply(req).put("ok", false).put("error", "accessibility service not enabled"))
            return
        }
        val description = try {
            GestureExecutor.build(req)
        } catch (e: IllegalArgumentException) {
            reply(baseReply(req).put("ok", false).put("error", e.message ?: e.toString()))
            return
        }
        // dispatchGesture + 回调都要走主线程；结果经回调回写。
        mainHandler.post {
            val dispatched = try {
                service.performGesture(
                    description,
                    object : AccessibilityService.GestureResultCallback() {
                        override fun onCompleted(gestureDescription: GestureDescription?) {
                            reply(baseReply(req).put("ok", true))
                        }

                        override fun onCancelled(gestureDescription: GestureDescription?) {
                            reply(baseReply(req).put("ok", false).put("error", "gesture cancelled"))
                        }
                    },
                )
            } catch (e: Exception) {
                reply(
                    baseReply(req).put("ok", false)
                        .put("error", "dispatch failed: ${e.message ?: e.toString()}"),
                )
                return@post
            }
            if (!dispatched) {
                reply(baseReply(req).put("ok", false).put("error", "dispatchGesture returned false"))
            }
        }
    }

    private fun handleSetText(req: JSONObject, reply: (JSONObject) -> Unit) {
        if (paused) {
            reply(baseReply(req).put("ok", false).put("error", "paused by gateway"))
            return
        }
        val service = YousjAccessibilityService.instance
        if (service == null) {
            reply(baseReply(req).put("ok", false).put("error", "accessibility service not enabled"))
            return
        }
        val text = req.optString("text", null)
        if (text == null) {
            reply(baseReply(req).put("ok", false).put("error", "missing field: text"))
            return
        }
        // 注意：set_text 的 displayId 第一版暂不强制——无障碍树取的是活动窗口，
        // 焦点框所在屏由系统决定；如需指定副屏输入，后续版本再按 displayId 选窗口。
        mainHandler.post {
            val (ok, info) = try {
                service.inputText(text)
            } catch (e: Exception) {
                false to "input failed: ${e.message ?: e.toString()}"
            }
            val res = baseReply(req).put("ok", ok)
            if (ok) res.put("text", info) else res.put("error", info)
            reply(res)
        }
    }

    /** 回复里原样带回请求里的 id（没有 id 就不带）。 */
    private fun baseReply(req: JSONObject): JSONObject {
        val res = JSONObject()
        if (req.has("id")) res.put("id", req.opt("id"))
        return res
    }

    private fun send(writer: BufferedWriter, obj: JSONObject) {
        try {
            synchronized(writer) {
                writer.write(obj.toString())
                writer.write("\n")
                writer.flush()
            }
        } catch (e: Exception) {
            Log.w(TAG, "failed to send reply: ${e.message}")
        }
    }
}
