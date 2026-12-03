# 真机联调清单（DEVICE TEST CHECKLIST）

> 全部未测。需要用户把小米 17 Pro 插电脑、开 USB 调试后逐项做。做完一项勾一项，
> 失败项记下现象、日志与复现步骤，不要只写“不行”。

前置（用户做）：
- [ ] 手机插电脑，开发者选项 → USB 调试开；**“USB 调试（安全设置）”开**（否则无法输入，
      开后需重启手机才生效；小米要联网核验，可能要求插 SIM 卡）。
- [ ] 电脑上 `adb devices` 能看到手机（状态 device，不是 unauthorized）。
- [ ] 伴侣 App 已装到手机（`android/` 目录的 APK，另一个 agent 在写），无障碍服务已授权。
- [ ] 手机保持亮屏、不要锁屏（第一次联调用主屏对照，虚拟屏验证通过后再试熄屏）。

## 1. 连接与虚拟屏
- [ ] `yousjphone devices` 列出真机序列号与型号。
- [ ] `yousjphone daemon` 启动：日志出现 `virtual display <N> (1080x2400/240) ready`。
- [ ] 手机上 `adb shell dumpsys display` 能看到新增的 Display N（与 daemon 打印的 id 一致）。
- [ ] 退出 daemon（Ctrl+C）后，虚拟屏消失（`dumpsys display` 不再有 Display N），
      且 `/data/local/tmp/scrcpy-server.jar` 的 server 进程已退出。
- [ ] 用 `--width/--height/--dpi` 换一组尺寸（如 720x1280/320）再建一次，确认参数生效。

## 2. 读屏与截图
- [ ] MCP `observe`：返回的节点数、文字与手机虚拟屏上的实际画面一致（先在虚拟屏上打开一个已知 App，
      如设置，核对标题文字）。
- [ ] 截图 PNG 能打开、是虚拟屏的画面、不是主屏的画面（主屏另外打开一个不同 App 对照）。
- [ ] `uiautomator dump` 在虚拟屏未获焦时是否还能 dump 到虚拟屏的树（若 dump 到的是主屏的树，
      记下现象——P1 需改走伴侣 App 的 `tree` 命令）。

## 3. 副屏输入（伴侣 App 通道）
- [ ] MCP `tap` 点虚拟屏上的一个普通按钮（如“取消”）：手机虚拟屏有反应，且主屏无反应。
- [ ] `swipe` 在虚拟屏上滑动列表，页面滚动。
- [ ] `type` 输入中文（如“你好世界”）：虚拟屏输入框里出现中文（走伴侣 `set_text`）。
- [ ] 拔掉伴侣 App（停用无障碍服务或卸载）后，虚拟屏 tap 应明确报错
      “virtual display input needs the companion App”，而不是静默无反应。

## 4. 主屏回落
- [ ] 不建虚拟屏（或虚拟屏创建失败）时，`tap` 走 `adb shell input` 在主屏生效。
- [ ] 无伴侣 App 时 `type` 英文成功、中文明确报错（不乱码、不吞字）。

## 5. 审批网关（重点）
- [ ] MCP `tap` 点“付款/下单/删除/发送”等提交按钮 → 返回 `approval_pending`，手机上**什么都没发生**。
- [ ] 审批期间再发任何动作 → 返回 `busy`。
- [ ] `yousjphone approve <id>`（或浏览器 POST）→ 动作执行；同一个 id 再 approve 一次 → 报错（单次使用）。
- [ ] 点提交按钮后、批准前，在手机上把按钮挪走/改名/切走页面 → approve 应返回 `stale` 且不执行。
- [ ] 挂起 60 秒不批 → 自动过期；之后 approve 该 id → 报错；`status` 里无挂起。
- [ ] `yousjphone deny <id>` → 动作不执行，设备恢复可用。
- [ ] 误报检查：在非提交页面点“取消/返回/下一页/发送验证码（无金额）”→ 直接执行，不弹审批。

## 6. 记录
- [ ] `~/.local/share/yousjphone/runs/<时间>/` 里每步都有 `steps.jsonl` 记录与截图 PNG，
      截图与当时屏幕一致。

## 7. 异常与恢复
- [ ] 手机中途拔线：工具调用返回明确错误，不卡死；重新插线后 `daemon` 重启恢复。
- [ ] 伴侣 App 崩溃/无障碍服务被系统关掉：tap 报错信息是否清楚（不要静默失败）。
- [ ] 连续跑 20 步以上：无内存/句柄泄漏迹象，daemon 不退出。

## 8. 与报告的差异记录
- [ ] 实际的 scrcpy server 行为与 `internal/scrcpy` 的 key=value 参数表是否一致
      （如 server 报错 `Invalid key=value pair`，把完整 server 输出贴回来）。
- [ ] HyperOS 是否确实丢弃 adb 注入到虚拟屏的输入（在虚拟屏上试一次 `adb shell input tap`，
      看是否无反应——验证报告 §2.4 的说法）。
- [ ] “USB 调试（安全设置）”未开时输入是否失败、失败现象是什么。
