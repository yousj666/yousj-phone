package cc.yousj.phone.companion

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import android.util.Log

/**
 * 前台服务：保住 [SocketServer] 的进程。
 *
 * 无障碍服务本身是系统绑定的长生命周期服务，但 socket 服务端需要一个
 * 独立的宿主——没有它，App 进程随时会被系统回收，网关就连不上。
 * 服务启动即拉起 socket，销毁即停掉。
 */
class CompanionService : Service() {

    override fun onCreate() {
        super.onCreate()
        isRunning = true
        createNotificationChannel()
        val notification = buildNotification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
        if (!SocketServer.start(this)) {
            Log.e(TAG, "socket server failed to start")
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP) {
            stopSelf()
            return START_NOT_STICKY
        }
        return START_STICKY
    }

    override fun onDestroy() {
        SocketServer.stop()
        isRunning = false
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun createNotificationChannel() {
        val manager = getSystemService(NOTIFICATION_SERVICE) as NotificationManager
        val channel = NotificationChannel(
            CHANNEL_ID,
            "YousjPhone 伴侣",
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = "保持与电脑网关的连接"
        }
        manager.createNotificationChannel(channel)
    }

    private fun buildNotification(): Notification {
        return Notification.Builder(this, CHANNEL_ID)
            .setContentTitle("YousjPhone 伴侣运行中")
            .setContentText("监听 @yousjphone_companion，等待网关连接")
            .setSmallIcon(android.R.drawable.ic_menu_info_details)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val TAG = "YousjService"
        const val ACTION_STOP = "cc.yousj.phone.companion.action.STOP"
        private const val NOTIFICATION_ID = 1
        private const val CHANNEL_ID = "yousjphone"

        @Volatile
        var isRunning = false
            private set

        fun start(context: Context) {
            val intent = Intent(context, CompanionService::class.java)
            context.startForegroundService(intent)
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, CompanionService::class.java))
        }
    }
}
