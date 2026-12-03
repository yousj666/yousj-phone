package cc.yousj.phone.companion

import android.Manifest
import android.accessibilityservice.AccessibilityServiceInfo
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import android.view.accessibility.AccessibilityManager
import android.widget.Button
import android.widget.TextView

/**
 * 主界面：只做三件事——显示无障碍服务与 socket 服务的状态、
 * 打开系统无障碍设置、启动/停止 socket 服务。
 *
 * 无障碍服务本身只能由用户在系统设置里手动开启（Android 不允许 App
 * 自己给自己开无障碍服务）；网关在任务时经 adb 开关，见 README。
 */
class MainActivity : Activity() {

    private lateinit var statusA11y: TextView
    private lateinit var statusSocket: TextView

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(R.layout.activity_main)

        statusA11y = findViewById(R.id.status_a11y)
        statusSocket = findViewById(R.id.status_socket)

        findViewById<Button>(R.id.btn_open_settings).setOnClickListener {
            startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS))
        }
        findViewById<Button>(R.id.btn_start_service).setOnClickListener {
            CompanionService.start(this)
            refreshStatus()
        }
        findViewById<Button>(R.id.btn_stop_service).setOnClickListener {
            CompanionService.stop(this)
            refreshStatus()
        }

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                PackageManager.PERMISSION_GRANTED
            ) {
                requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 1)
            }
        }
    }

    override fun onResume() {
        super.onResume()
        refreshStatus()
    }

    private fun refreshStatus() {
        val manager = getSystemService(ACCESSIBILITY_SERVICE) as AccessibilityManager
        val enabled = manager
            .getEnabledAccessibilityServiceList(AccessibilityServiceInfo.FEEDBACK_ALL_MASK)
            .any { it.id.contains(packageName) }
        statusA11y.setText(
            if (enabled) R.string.status_a11y_on else R.string.status_a11y_off,
        )
        statusSocket.setText(
            if (CompanionService.isRunning) R.string.status_socket_on else R.string.status_socket_off,
        )
    }
}
