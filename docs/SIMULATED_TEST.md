# 模拟测试报告（SIMULATED，未接真机）

> ⚠️ 本文档全部结果来自 **fake adb + fake 伴侣 App 的模拟**，没有连接任何真实手机。
> 任何“真机上已验证”的说法都是错的；真机联调见 `docs/DEVICE_TEST_CHECKLIST.md`。

- 测试时间：2026-12-03 10:52（Asia/Shanghai）
- 运行命令：`./scripts/simulated-e2e.sh`（仓库根目录），出口码 0，结论 `SIMULATED E2E: ALL CHECKS PASSED`
- 单元测试：`go test -count=1 ./...` 全部通过（见下）

## 环境说明（重要）

构建曾踩过一个坑，已修好（2026-12-03）：任务指定的 Go 工具链 `~/workspace/toolchain/go`
里混入了旧版 go1.23.4 的残留文件（来源是同目录下的 `go.tgz`），`hello world` 都编不过
（`unsafeTraceExpWriter redeclared`、`hashkey undefined`）。修复办法：删掉旧目录，用
SHA-256 已与 go.dev 官方值核对一致的 go1.27.4 tarball（`7226736c…24840`）重解压；
修完与干净工具链 `diff -rq` 为 0，`hello world` 通过。注意：不要再把 `go.tgz`
（go1.23.4）解压覆盖到 `go/` 目录。本仓库构建/测试用的就是修复后的共享工具链。

## 模拟了什么

- `testdata/fake-adb.sh`：模拟 `adb devices`（一台 Xiaomi 17 Pro）、`uiautomator dump`
 （固定样例树，见 `testdata/sample-window-dump.xml`）、`screencap -d N -p`（1×1 PNG）、
  `dumpsys display`（marker 文件出现后多出 Display 1）、scrcpy server 启动、`push`、`forward`。
- `testdata/fake-companion.py`：127.0.0.1:45678 上的 JSON 行协议服务，ping/gesture/set_text 回 ok，
  tree 回 `not implemented`，全部请求记入日志。
- `scripts/mcp-smoke.py`：真正的 MCP stdio 客户端（initialize → tools/list → observe → tap）。

## 模拟流程与实测结果

1. `yousjphone devices` → `emulator-5554 device model=Xiaomi_17_Pro`。PASS
2. `yousjphone mcp` 启动 → 建虚拟屏：`virtual_display: {ID:1, 1080x2400/240, Virtual:true}`，
   审批网关随同一进程在 `127.0.0.1:18778` 就绪。PASS
3. MCP `observe` → 4 个节点，文本含“付款”。PASS
4. MCP `tap(540,1850)`（“付款 ¥99.00”按钮中心）→ 返回
   `{"status":"approval_pending","approval_id":"5a23937f268391c7","reason":"目标是提交类操作「付款」"}`，
   此时伴侣日志里**没有任何手势**（未执行）。PASS
5. `curl -X POST http://127.0.0.1:18778/approve/5a23937f268391c7` → 复核通过（按钮文字/位置未变），
   返回 `{"status":"ok","message":"executed approved tap (540,1850)","display_id":1}`；
   伴侣日志随即出现 `{"cmd":"gesture","type":"tap","x":540,"y":1850,"displayId":1,"durationMs":50}`。PASS
6. `GET /status` → `pending_approvals: null`（已消费，无挂起）。PASS
7. 运行目录 `~/.local/share/yousjphone/runs/20261203-105247/`：`steps.jsonl` 含 `approval_pending` 与
   `approve` 记录，4 张截图 PNG 落盘。PASS
8. `yousjphone daemon` 另起进程（fake adb）→ `/status` 同样显示虚拟屏 1 已就绪。PASS

## 单元测试摘要（`go test -count=1 ./...`）

| 包 | 结果 |
|---|---|
| internal/adb | ok（devices 解析、input text 转义、中文拒绝） |
| internal/approval | ok（单次使用、单设备单挂起、50ms 超时过期默认拒、复核失败变 stale、未知 id） |
| internal/companion | ok（ping/tap/swipe/long_press/set_text 协议、tree 未实现原样透传） |
| internal/gateway | ok（付款 tap 先挂起、approve 后才执行、执行经伴侣到 display 1、取消 tap 直接执行、历史落盘） |
| internal/mcp | ok（tools/list 6 个工具、observe 读屏、tap 付款返回 approval_pending；in-memory transport） |
| internal/policy | ok（强关键词、弱关键词+金额、误报用例：取消/返回/发送验证码/无金额） |
| internal/scrcpy | ok（new_display 参数、5.0.1 key=value 参数表与官方 Options.parse 核对） |
| internal/uiauto | ok（XML 解析、中心点、NodeAt、坏 bounds、畸形 XML） |
| cmd/yousjphone、internal/display、internal/history | 无测试文件 |

`go build ./...`、`go vet ./...`、`gofmt -l`（零输出）全部通过。

## 模拟覆盖不到的事（只能等真机）

- scrcpy server 在小米 17 Pro / HyperOS 4 / Android 17 上是否真的建出虚拟屏、displayId 是否如 `dumpsys` 所示。
- 伴侣 App 的 `dispatchGesture(setDisplayId)` 在虚拟屏上是否真的点得动（HyperOS 丢弃 adb 输入是报告所述，未实测）。
- `uiautomator dump` 在虚拟屏获焦/失焦时的行为；截图 `screencap -d 1 -p` 是否出图。
- 审批复核在真机上的表现（按钮移动/改名时是否正确判 stale）。
- 中文 `set_text`、剪贴板回落、长按/滑动的真实手感与耗时。
- 60 秒超时、并发动作、daemon 断线重连等真机边界。
