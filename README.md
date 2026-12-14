<p align="center">
  <img src="ui/mark.png" width="88" alt="Proxy Box">
</p>
<h1 align="center">Proxy Box</h1>
<p align="center">简体中文 · <a href="README.en.md">English</a></p>

**在 Windows、macOS 和 Linux 上，为不同应用和网站选择各自的网络出口。** 浏览器走日常代理，开发工具走专属通道，某个网站还可以固定使用一个节点。打开实时连接，就能看到每条连接命中了哪条规则。

[下载 v3.0.3](https://github.com/zhaoyangplus/proxy-box/releases/tag/v3.0.3) · [最新版本](https://github.com/zhaoyangplus/proxy-box/releases/latest) · [快速开始](#快速开始) · [常见问题](#常见问题) · [反馈问题](https://github.com/zhaoyangplus/proxy-box/issues)

![总览中的双通道节点、实时流量曲线和路由模式](docs/images/overview.png)

> 截图使用演示数据。Proxy Box 自带代理内核，节点和订阅需自行准备。

## 下载安装

按系统和处理器选择 **v3.0.3 压缩包**。六个压缩包都包含 [mihomo v1.19.34](https://github.com/MetaCubeX/mihomo)，无需另装代理客户端。下载后可对照 [SHA256SUMS.txt](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/SHA256SUMS.txt) 校验。

| 系统 | Intel / AMD | ARM |
| --- | --- | --- |
| Windows | [x64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-amd64.zip) | [ARM64 · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-windows-arm64.zip) |
| macOS | [Intel · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-amd64.zip) | [Apple Silicon · zip](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-darwin-arm64.zip) |
| Linux | [x86-64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-amd64.tar.gz) | [ARM64 · tar.gz](https://github.com/zhaoyangplus/proxy-box/releases/download/v3.0.3/ProxyBox-linux-arm64.tar.gz) |

- **Windows** 解压整个目录，运行对应架构的 `ProxyBox-windows-*.exe`。桌面窗口使用 WebView2。发布页单独列出的 EXE 不含内核，首次使用时可能需要联网下载。
- **macOS** 解压后将 `ProxyBox.app` 移到「应用程序」。应用使用临时签名，未经 Apple 公证。若首次打开受阻，请先核实下载来源和校验值，再到「系统设置 → 隐私与安全性」允许打开。
- **Linux** 解压并进入程序目录，运行 `./ProxyBox`。桌面窗口依赖 WebKitGTK 4.1 和 GTK 3。在 Ubuntu 24.04 上可用 `sudo apt install libwebkit2gtk-4.1-0 libgtk-3-0` 安装。桌面快捷方式的配置见包内 `INSTALL.txt`。

## 快速开始

1. 打开 **订阅管理 → 添加订阅**，填入订阅地址，更新后确认节点数量。支持 Base64、明文 URI 和 Clash YAML。
2. 回到 **总览**，确认内核正在运行。分别为「日常代理」和「专属通道」点击 **智能优选**，也可以在「代理节点」中手动选择。
3. 选择 **规则分流**。希望浏览器跟随系统设置时，开启 **系统代理**。只想给某个客户端使用时，在客户端填写下表中的本机地址即可。
4. 发起一次新连接，在 **实时连接** 中搜索应用或域名，查看实际使用的节点。需要核对出口地区时，打开 **连接诊断**。

| 本机入口 | 默认地址 | 用途 |
| --- | --- | --- |
| 日常代理 | `127.0.0.1:27890` | 浏览器、系统代理和常规流量 |
| 专属通道 | `127.0.0.1:27892` | 指定应用及内置 AI 域名 |
| 控制接口 | `127.0.0.1:27891` | 本机内核管理，使用随机密钥 |
| 测速端口 | `127.0.0.1:27893` | 独立测试节点下载速度 |

## 让应用和网站走不同节点

在 **智能分流** 中按进程名或安装目录添加应用，或在「网站规则」中填写域名。每条规则都可以走日常代理、专属通道、直连或指定节点。

| 目标 | 设置方法 |
| --- | --- |
| 让编辑器的所有请求走专属通道 | 在「应用规则」找到编辑器，选择「专属」 |
| 只让 `api.example.com` 固定走一个节点 | 添加网站规则，选择「仅此域名」和「指定节点」 |
| 让 `example.org` 及其子域名直连 | 添加网站规则，选择「包含所有子域名」和「直连」 |

**应用规则优先于网站规则**，随后才是内置规则。例如，已指定专属通道的编辑器访问 `example.org` 时，仍会走专属通道。把应用恢复为「默认」，网站规则就能接管。网站之间优先匹配更具体的域名，同一域名优先精确匹配。日常端口保留局域网及程序自身的优先规则。

自定义规则只在规则分流模式下生效，请用新连接验证。固定节点按订阅和节点原名匹配。**若订阅停用或节点改名、被筛除，对应连接会被阻止**，请重新指定节点或恢复默认。

## 查看流量和规则

点击总览曲线或按 `Ctrl+7`（macOS 用 `⌘7`）打开实时连接。可查看最近 60 秒的上下行曲线、按应用汇总流量、筛选通道。点开一条连接可以查看代理链，并直接为该域名创建网站规则。

![实时连接按应用和域名展示命中规则、节点与上下行流量](docs/images/connections.png)

这里只显示经过内核的连接。页面可见时约每秒采样一次，短连接可能漏采。「已结束」仅在当前窗口内存中保留最近 300 条采样记录。暂停刷新、切换页面或隐藏窗口会中断采样。

## 选择节点

日常代理更看重吞吐量，专属通道更看重稳定性。智能优选综合延迟、成功率、延迟波动和最近 30 分钟的测速记录评分。没有测速记录时使用中性值，后台不会自动下载测速文件。旗帜根据节点名称识别，真实出口以「连接诊断」为准。

![深色模式下按地区筛选节点并比较延迟与下载速度](docs/images/nodes.png)

<details>
<summary><strong>设置 → 智能选线</strong>　查看两条通道各自的默认值和范围</summary>

| 每条通道可单独设置 | 默认值 | 范围 |
| --- | --- | --- |
| 自动优选 | 开启 | 开关 |
| 自动延迟检测周期 | 3 分钟 | 1～60 分钟 |
| 智能优选周期 | 5 分钟 | 1～60 分钟 |
| 故障重试间隔 | 10 秒 | 5～60 秒 |
| 节点切换冷却 | 3 分钟 | 0～30 分钟 |
| 最低评分提升 | 5 分 | 0～30 分 |
| 尊重手动节点选择 | 开启 | 开关 |

- 保存即生效。关闭自动优选后仍按周期检测延迟，内核自动组仍可在组内切换。
- 冷却时间或最低评分提升设为 0 可取消对应限制。重试确认故障后，允许绕过这两项限制。
- 默认保留手动选择，即使故障也不会自动替换。切回自动组或主动执行智能优选即可解除锁定。
- 专属通道可额外测试前三名到 `api.openai.com` 的连通性。该测试默认关闭，不验证账号权限。

</details>

## 常见问题

**改了规则，为什么看不到应用流量？**

先确认已切到规则分流，并重新建立连接。不遵循系统代理的程序可手动设置代理地址，或在「智能分流」中开启可选的 TUN。首次启用需要系统授权。Windows 使用系统服务，macOS 使用 LaunchDaemon，Linux 优先授予内核网络权限，必要时使用 systemd 服务。

**端口冲突或测速流量过大怎么办？**

在「设置 → 端口分配」中选择四个不同的可用端口。应用更改会重启正在运行的内核，中断连接和测速。手动配置的客户端也需更新地址。单节点测速默认上限 10 MB，可选 5、10、25 MB 或无上限。无上限仍保留约 6 秒的采样窗口，批量测速可能消耗大量流量。

**升级后找不到应用路径或节点怎么办？**

v3.0.3 保留已有启动路径，应用出口统一在「智能分流」中配置。旧版自动优选偏好沿用到专属通道。若 macOS 或 Linux 旧版升级后订阅仍在但节点缺失，先更新订阅。TUN 服务若仍指向旧内核目录，请重新安装服务。

**数据存放在哪里？**

配置和备份默认放在 `~/.proxy-box`。设置 `PROXYBOX_HOME` 可直接指定配置目录。分享日志前请遮盖订阅地址、密钥和个人路径。

| 系统 | 内核与地理数据 |
| --- | --- |
| Windows | `%LOCALAPPDATA%\ProxyBox\core` |
| macOS | `~/Library/Application Support/ProxyBox/core` |
| Linux | `${XDG_DATA_HOME:-~/.local/share}/proxy-box/core` |

## 从源码构建

使用 [go.mod](go.mod) 指定的 Go 版本和 Node.js 22 或更高版本。打包脚本读取 [VERSION](VERSION)，内核由[发布流程](.github/workflows/release.yml)单独下载并校验。

| 平台 | 在仓库根目录执行 |
| --- | --- |
| Windows | `.\build.ps1`，同时生成 amd64 和 arm64 |
| macOS | 在装有 Xcode 命令行工具的 Mac 上运行 `sh scripts/build-macos.sh` |
| Linux | 在对应架构上运行 `sh scripts/build-linux.sh amd64` 或 `sh scripts/build-linux.sh arm64` |

Linux 桌面构建需要 `libwebkit2gtk-4.1-dev`、`libgtk-3-dev`、`libgdk-pixbuf-2.0-dev`、`libdbus-1-dev` 和 `pkg-config`。只需要浏览器界面时，可用 `CGO_ENABLED=0 go build -tags webonly -o ProxyBox .` 编译，再运行 `./ProxyBox --web`。

提交前可运行以下检查。

```sh
go test ./...
go vet ./...
node --test uitest/*.test.js
```

## 致谢与链接

- [mihomo](https://github.com/MetaCubeX/mihomo) 提供代理内核，详见[第三方声明](assets/MIHOMO_NOTICE.txt)。
- 地区旗帜来自 [flag-icons](https://github.com/lipis/flag-icons)，使用 [MIT 许可](ui/flags/LICENSE.txt)。
- 友情链接 · [LINUX DO](https://linux.do)
