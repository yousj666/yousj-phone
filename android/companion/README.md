# YousjPhone 伴侣 App（Android）

YousjPhone 的安卓伴侣 App：一个无障碍服务 + 抽象 socket 服务端，让电脑侧网关能在
副屏（scrcpy `new_display` 虚拟显示）上点按、滑动、输入文字。

为什么必须有它：小米 HyperOS 会丢弃 adb 注入到虚拟屏的输入，副屏上的手势只能走
无障碍服务的 `dispatchGesture(setDisplayId)`。参考了 Pinky 伴侣 App 的做法
（Kotlin 无障碍服务 + 抽象 socket JSON 行协议），代码全部从零重写。

- 包名：`cc.yousj.phone.companion`
- minSdk 29、targetSdk 34、compileSdk 34
- 第一版只做手势输入 + `set_text`；`tree` 留了接口，未实现
- 零第三方依赖（JSON 用 Android 自带的 `org.json`）

## 编译

需要：JDK 17+（沙箱用 Java 21）、Android SDK（platforms;android-34 + build-tools 34.0.0）、
Gradle 8.14.3（走 wrapper，会自动下载；沙箱已有缓存）。

```sh
cd android/companion
export ANDROID_HOME=<你的 SDK 路径>   # 或写 local.properties：sdk.dir=<路径>
./gradlew assembleDebug
```

产物：`app/build/outputs/apk/debug/app-debug.apk`

### 沙箱替代：手动编译（不用 Gradle）

沙箱里 Gradle daemon 起得来、监听正常，但客户端每次 dispatch Build 后约 0.4 秒就读到 EOF、
daemon 随即退出（换 JDK 17/21、堆 512m/384m、`--no-daemon`、隔离 GRADLE_USER_HOME、
共享 GRADLE_USER_HOME 都一样；daemon 日志停在“Daemon server started”之后再无任何记录，
无 hs_err、无 OOM 记录，`oomKills` 为 0——根因未定位，疑似沙箱进程管控把 daemon 杀了）。
正常机器上请直接用 `./gradlew`；沙箱里用等价的手动脚本：

```sh
cd android/companion
./build-manual.sh
```

产物：`manual-build/app-debug.apk`（同包名、同 versionCode，已用临时 debug keystore 签名并通过
`apksigner verify`）。脚本流程：aapt2 编译资源与链接 → javac 编 R.java → kotlinc 编 5 个源码文件
（用 Gradle 缓存里的 kotlin-compiler-embeddable 2.2.20）→ d8 打 dex（含 kotlin-stdlib）→
装进 APK → zipalign → apksigner 签名。d8 会报 Kotlin metadata 警告（R8 8.2.2 与 Kotlin 2.2.20
的版本差），不影响 dex，可忽略。

沙箱实测：SDK 在 `~/workspace/toolchain/android-sdk`（platforms;android-34 是用 curl
从 dl.google.com 直下 zip 解压补装的，`sdkmanager` 在沙箱代理下一直拉不到远程 manifest，
见下文“已知问题”）；Gradle 用 `GRADLE_USER_HOME=~/workspace/toolchain/gradle-home`
复用已缓存的 AGP 8.7.3 / Kotlin 2.2.20 / Gradle 8.14.3。

## 安装到手机

```sh
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

装好后在手机上打开「YousjPhone 伴侣」，点「启动 Socket 服务」；再点「打开无障碍设置」，
找到「YousjPhone 伴侣」并开启。状态页会显示两项是否就绪。

电脑侧接入：

```sh
adb forward tcp:18777 localabstract:yousjphone_companion
```

端口号由网关定，抽象 socket 名固定是 `@yousjphone_companion`。

## 协议（JSON 行协议，每行一个 JSON，回复带相同 id）

| 请求 | 回复 |
|---|---|
| `{"id":1,"cmd":"ping"}` | `{"id":1,"ok":true}` |
| `{"id":2,"cmd":"gesture","type":"tap","x":540,"y":1200,"displayId":1,"durationMs":50}` | `{"id":2,"ok":true}` 或 `{"id":2,"ok":false,"error":"..."}` |
| `{"id":3,"cmd":"gesture","type":"swipe","x1":100,"y1":800,"x2":100,"y2":300,"displayId":1,"durationMs":300}` | 同上 |
| `{"id":4,"cmd":"gesture","type":"long_press","x":540,"y":1200,"displayId":1,"durationMs":500}` | 同上 |
| `{"id":5,"cmd":"set_text","text":"你好","displayId":1}` | `{"id":5,"ok":true,"text":"你好"}`（读回校验一致才算成功）或 `{"id":5,"ok":false,"error":"..."}` |
| `{"id":6,"cmd":"tree"}` | `{"id":6,"ok":false,"error":"not implemented"}`（第一版未实现） |
| `{"id":7,"cmd":"status"}` | `{"id":7,"ok":true,"accessibilityConnected":true,"paused":false,"socket":"@yousjphone_companion","version":"0.1.0"}` |
| `{"id":8,"cmd":"pause"}` / `{"id":9,"cmd":"resume"}` | `{"id":8,"ok":true,"paused":true}`（暂停时 gesture/set_text 一律拒绝） |

说明：

- 坐标就是副屏物理像素，不做缩放换算。
- `displayId` 是 scrcpy 虚拟显示的 id（主屏为 0）；`setDisplayId` 需要 Android 11+（API 30），
  API 29 的手机上 `displayId` 非 0 会直接报错。
- 安全：socket 只接受 uid 0（root）、uid 2000（shell，即 adbd）和 App 自身 uid 的连接，
  其他 uid 连上来直接断开。
- 手势结果经 `GestureResultCallback` 回写：`onCompleted` → `ok:true`，
  `onCancelled` → `ok:false, error:"gesture cancelled"`；`dispatchGesture` 返回 false
  或无障碍服务未开启时直接回 `ok:false`。
- `set_text` 用 `ACTION_SET_TEXT` 找到当前焦点输入框输入，输完读回校验；焦点框不支持
  `ACTION_SET_TEXT`、没有焦点框、读回不一致时都回 `ok:false` 并注明原因。
  第一版 `displayId` 对 `set_text` 不生效（无障碍树取的是活动窗口）。

## 无障碍服务的开关（网关侧）

App 自己不能给自己开无障碍服务，开关由用户手动或网关经 adb 控制：

```sh
# 开（任务开始时）
adb shell settings put secure enabled_accessibility_services cc.yousj.phone.companion/.YousjAccessibilityService
adb shell settings put secure accessibility_enabled 1
# 关（任务结束时）
adb shell settings put secure enabled_accessibility_services ""
adb shell settings put secure accessibility_enabled 0
```

只在任务时开启：银行 App 会拒绝在无障碍服务开启的手机上运行。另外 socket 层还有
`pause`/`resume`：暂停后手势一律拒绝，无障碍服务本身保持开启，适合任务中途临时挂起。

## 小米手机注意事项

- **USB 调试（安全设置）**：开发者选项里打开，否则点按/输入会被系统拦截；打开后要重启手机
  才生效；该开关要联网向小米核验，可能要求插 SIM 卡。
- **USB 安装**：经 USB 装 APK 需要开这个开关，同样要联网核验、可能要求插 SIM 卡。
  没插 SIM 卡打不开时，改手动安装：把 APK 拷到手机上（微信/QQ/数据线传文件都行），
  在手机文件管理器里点开 APK 安装。
- **HyperOS 丢弃虚拟屏 adb 输入**：这是本 App 存在的理由——副屏手势必须走无障碍，
  不要再试 `adb shell input tap` 去点副屏。
- 部分 ROM 长时间不用会自动关 ADB；连不上时先检查开发者选项里的 USB 调试还在不在。

## 已知问题

- **Gradle daemon 在沙箱里连不上（已定位到现象、根因未定）**：daemon 能启动、能监听、
  客户端也能 TCP 连上并 dispatch Build，但约 0.4 秒后客户端读到 EOF、daemon 退出；
  daemon 日志停在“Daemon server started”后无任何记录，无 hs_err、无 OOM 记录。
  JDK 17/21、堆 512m/384m、`--no-daemon`、隔离/共享 GRADLE_USER_HOME 全试过，
  现象一致。沙箱外正常机器上 `./gradlew assembleDebug` 应该是通的（AGP 8.7.3 +
  Kotlin 2.2.20 + Gradle 8.14.3 都已在缓存里）；沙箱内请用 `./build-manual.sh`，
  本次交付的 APK 就是这么编出来的。
- 沙箱里 `sdkmanager` 拉不到远程 manifest（`IO exception while downloading manifest`，
  代理 JVM 参数、显式 `--proxy` 都试过），`platforms;android-34` 是直接 curl
  `https://dl.google.com/android/repository/platform-34-ext12_r01.zip`（SHA1 已校验）
  解压到 SDK 的 `platforms/android-34/` 补装的；后续在正常网络的机器上 `./gradlew`
  会自动用已装好的平台，不受影响。
- 真机联调尚未做（沙箱没有真机）：手势落到副屏的实际效果、`set_text` 在各输入框的
  表现、`tree` 的实现，都要等真机验证。
