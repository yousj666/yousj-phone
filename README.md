# YousjPhone

让 MCP Agent 在安卓手机的**隐藏虚拟副屏**上干活的开源工具：AI 只碰副屏，主屏照常归用户；高危操作必须由人点头，网关硬拦截，不靠提示词自觉。

对标 [DIYgod/pinky](https://github.com/DIYgod/pinky)，从零重写，只做安卓。MIT 开源。

> 状态：P0 骨架。本地编译、单测、模拟端到端已通过；**尚未接真机**，真机表现一律未验证，见 [docs/DEVICE_TEST_CHECKLIST.md](docs/DEVICE_TEST_CHECKLIST.md)。

## 怎么工作

```
Claude Code / Codex / Cursor / 脚本
        │ MCP (stdio)
        ▼
┌──────────────────────────────┐
│ yousjphone mcp / daemon      │
│ 观察 → 策略判定 → 审批中心    │  审批 HTTP 127.0.0.1:18778
│ → 执行 → 读屏校验 → 记录      │
└──────┬───────────────┬───────┘
       │ adb / scrcpy  │ 伴侣协议
       ▼               ▼
  虚拟副屏 (scrcpy      伴侣 App
  new_display)          无障碍手势
```

1. **虚拟副屏是第一版核心**：scrcpy server 的 `new_display` 给 Android 13+ 手机开一块隐藏副屏，Agent 在上面干活，用户主屏照常用、绝不抢主屏。
2. **副屏输入走伴侣 App**：小米 HyperOS 会丢弃 adb 注入到虚拟屏的输入，所以副屏上的点按/滑动必须走伴侣 App 无障碍服务的 `dispatchGesture(setDisplayId)`。主屏输入可回落 `adb shell input`。
3. **审批网关第一版就有**：提交类动作（发送/付款/下单/删除/转账等关键词 + 金额识别）命中即挂起，等用户在桌面点允许/拒绝；60 秒超时默认拒绝；审批 ID 单次使用，执行前复核按钮文字与位置。
4. **记录只存本地**：每步截图 + `steps.jsonl`，默认 `~/.local/share/yousjphone/runs/<时间>/`。

## 快速开始

前提：Go 1.27.4+、adb（Android platform-tools）、手机开 USB 调试。

```sh
# 1. 编译
go build -o yousjphone ./cmd/yousjphone

# 2. 装伴侣 App（见 android/companion/README.md）
adb install android/companion/app/build/outputs/apk/debug/app-debug.apk
# 手机上打开「YousjPhone 伴侣」→ 启动 Socket 服务 → 开启无障碍服务

# 3. 连手机
adb devices
./yousjphone devices

# 4. 跑 MCP（给 Agent 用）
./yousjphone mcp
# 或无头网关模式
./yousjphone daemon
```

Claude Code 接入（`mcp.json`）：

```json
{
  "mcpServers": {
    "yousjphone": {
      "command": "/path/to/yousjphone",
      "args": ["mcp"]
    }
  }
}
```

审批（提交类动作挂起后，二选一）：

```sh
curl -X POST http://127.0.0.1:18778/approve/<approval_id>
curl -X POST http://127.0.0.1:18778/deny/<approval_id>
# 或
./yousjphone approve <approval_id>
./yousjphone deny <approval_id>
```

## MCP 工具（6 个）

| 工具 | 作用 |
|---|---|
| `observe` | 读副屏：无障碍树 + 截图 |
| `tap` | 点按（副屏走伴侣手势） |
| `swipe` | 滑动（副屏走伴侣手势） |
| `type` | 输入文字（首选伴侣 `set_text`） |
| `key` | 按键（返回/主页等） |
| `launch` | 启动 App |

## 小米手机注意事项

- **USB 调试（安全设置）**：开发者选项里打开，否则点按/输入会被系统拦截；打开后要重启手机才生效；该开关要联网向小米核验，可能要求插 SIM 卡。
- **USB 安装**：经 USB 装 APK 需要开这个开关，同样要联网核验、可能要求插 SIM 卡。打不开时改手动安装：把 APK 拷到手机上，在文件管理器里点开安装。
- **HyperOS 丢弃虚拟屏 adb 输入**：副屏手势必须走伴侣 App，不要再试 `adb shell input tap` 去点副屏。
- 部分 ROM 长时间不用会自动关 ADB；连不上时先检查开发者选项里的 USB 调试还在不在。

## 仓库结构

```
cmd/yousjphone/        入口：daemon / mcp / approve / deny / devices / status
internal/adb/          系统 adb 命令行封装（devices / shell / screencap / uiautomator / input）
internal/uiauto/       uiautomator dump XML 解析成树
internal/scrcpy/       scrcpy server 启动、虚拟屏参数（server v5.0.1，见 third_party）
internal/companion/    伴侣 App JSON 行协议客户端（adb forward 到 @yousjphone_companion）
internal/display/      虚拟屏管理（dumpsys display 差分找 displayId、指定屏截图）
internal/policy/       提交检测：关键词 + 金额识别
internal/approval/     审批中心：单次 ID、60 秒超时默认拒、执行前复核
internal/gateway/      执行引擎 + 审批 HTTP（127.0.0.1:18778）
internal/mcp/          MCP server（stdio，官方 Go SDK）
internal/history/      本地记录：截图 PNG + steps.jsonl
android/companion/     伴侣 App（Kotlin 无障碍服务，包名 cc.yousj.phone.companion）
third_party/scrcpy-server/  scrcpy server v5.0.1（Apache-2.0，随官方发布包提供）
testdata/              fake adb / fake 伴侣 / 样例 dump XML（模拟测试用）
scripts/              fetch-scrcpy-server.sh、simulated-e2e.sh、mcp-smoke.py
docs/                 SIMULATED_TEST.md（模拟测试报告）、DEVICE_TEST_CHECKLIST.md（真机联调清单）
```

## 测试状态

- `go build ./...`、`go vet ./...`、`go test ./...` 全部通过（8 个包有单测）。
- 模拟端到端 `scripts/simulated-e2e.sh`：**ALL CHECKS PASSED**（fake adb + fake 伴侣，含“付款 ¥99.00 点按先挂起、批准后才执行、批准前伴侣零手势”）。详见 [docs/SIMULATED_TEST.md](docs/SIMULATED_TEST.md)。
- 真机联调：未做。清单见 [docs/DEVICE_TEST_CHECKLIST.md](docs/DEVICE_TEST_CHECKLIST.md)，需要把手机插电脑、开 USB 调试。

## 已知缺口（P0）

- 中文输入：无伴侣 App 时 `adb shell input text` 只支持 ASCII，中文明确报错；有伴侣时走 `set_text`。
- 伴侣 App 的 `tree` 命令未实现（读屏目前走 `uiautomator dump`）。
- 无实时视频流投屏；截图走 `screencap -d <displayId>`。
- `mcp` 与 `daemon` 各持一个审批中心（各自进程内闭环）；P1 考虑改成 MCP 垫片连 daemon。
- 只做安卓；苹果端不做（门槛高一个量级，见调研报告）。

调研背景：对标 DIYgod/pinky 的实现调研（架构、安卓驱动、安全设计）是指导本项目设计的参考资料，未随仓库发布。

## 致谢

- [scrcpy](https://github.com/Genymobile/scrcpy)（Apache-2.0）：虚拟屏与投屏。
- [Pinky](https://github.com/DIYgod/pinky)（Apache-2.0）：架构与安全设计的参考，代码全部从零重写。
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)（Apache-2.0）。

## License

MIT，见 [LICENSE](LICENSE)。
