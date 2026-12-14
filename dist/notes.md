## Proxy Box v3.0.3

**[中文使用指南](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.3/README.md) · [English guide](https://github.com/zhaoyangplus/proxy-box/blob/v3.0.3/README.en.md)**

### 本次更新

- **实时连接**。总览新增上下行曲线。可按应用汇总流量，查看命中规则与代理链，直接从连接创建网站规则。
- **智能分流**。应用和域名可以独立绑定节点。规则模式下先匹配应用，再匹配网站。绑定的节点消失时会阻止对应连接，请重新绑定或恢复默认。
- **双通道智能选线**。日常代理和专属通道可以分别设置延迟检测、优选周期、故障重试、切换冷却和最低评分提升。默认保留手动选择。
- **节点与设置**。新增地区旗帜、可编辑的四个本机端口和不限流量的测速选项。更改运行中的端口会重启内核，现有连接会断开。
- **界面和稳定性**。更新应用图标、深浅色界面、下拉菜单与滚动体验。改进订阅更新失败回退、内核退出后的代理恢复和 TUN 状态提示。

升级后，原有自动优选偏好沿用到专属通道。设置页已移除应用路径输入框，旧路径仍保留。请在「智能分流」管理应用出口。

### What's new

- **Live connections** show bandwidth, traffic by app, matched rules and proxy chains. Create a site rule from a connection.
- **App and domain rules** can pin a specific node. App rules take precedence. If a pinned node disappears, matching connections are blocked until you change the rule or restore the node.
- **Independent selection** gives each channel its own probe interval, ranking schedule, failure retry, cooldown and minimum score gain. Manual choices are protected by default.
- **Nodes and settings** include region flags, four editable local ports and an optional uncapped speed test. Applying port changes restarts a running core and disconnects clients.
- **Desktop and reliability** improvements cover the new icon, light and dark themes, menus, scrolling, subscription rollback, proxy recovery after core exits and TUN status.

The previous automatic selection preference carries over to the dedicated channel. Existing launch paths are preserved. Manage per-app routing in 智能分流.

### 下载与校验 · Downloads

推荐下载对应架构的压缩包，内含 mihomo v1.19.34。独立 Windows EXE 首次使用时可能需要下载内核。请对照 `SHA256SUMS.txt` 校验文件。

Choose the archive for your CPU. All six archives include mihomo v1.19.34. Standalone Windows executables may download the core on first use. Verify your file against `SHA256SUMS.txt`.

| Platform | x86-64 | ARM64 |
| --- | --- | --- |
| Windows | `ProxyBox-windows-amd64.zip` | `ProxyBox-windows-arm64.zip` |
| macOS | `ProxyBox-darwin-amd64.zip` | `ProxyBox-darwin-arm64.zip` |
| Linux | `ProxyBox-linux-amd64.tar.gz` | `ProxyBox-linux-arm64.tar.gz` |

macOS 使用临时签名，未经公证。Linux 桌面需要 WebKitGTK 4.1 和 GTK 3。

macOS builds are ad hoc signed and have no notarization. The Linux desktop requires WebKitGTK 4.1 and GTK 3.

[完整变更 · Full changelog](https://github.com/zhaoyangplus/proxy-box/compare/v3.0.2...v3.0.3)
