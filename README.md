# 微信视频号下载器（桌面版）

基于 [Wails v2](https://wails.io) 构建的微信视频号视频下载工具，内置管理窗口与本地代理服务，打开微信视频号页面即可一键下载。

## 功能特性

- **桌面管理界面**：一键启动 / 停止服务，实时展示识别到的视频列表，无需命令行
- **自动识别**：服务启动后，在微信 PC 端打开视频号页面，视频会自动出现在识别列表中
- **原始画质下载**：默认保存清晰度最好的原始视频，无需手动挑选
- **证书一键安装**：首次使用自动检测根证书状态，窗口内一键安装
- **微信 4.x 兼容**：自动检测 LiteApp 灰度开关（开启会导致页面不经代理、无法注入），提供一键修复
- **公众号支持**：内置公众号内容识别模块
- **安全退出**：停止服务或退出应用时自动恢复系统代理，不影响正常上网

## 使用说明

1. 从 [Releases](https://github.com/chenjycm/wx_video_download/releases) 页面下载对应平台的桌面应用安装包，**以管理员身份运行**
2. 首次打开会检测证书，按提示在窗口内安装根证书
3. 点击「启动服务」，等待服务就绪
4. 打开微信 PC 端，进入需要下载的视频号页面，页面内会出现下载按钮（无按钮时页面侧边或底部会有悬浮功能入口）
5. 等待视频开始播放后即可点击下载；已识别的视频也会出现在桌面窗口的列表中，点击「下载」保存到下载目录

> 下载期间请保持对应视频号页面打开（识别列表通过页面中继下载）。

## 开发

桌面开发模式（需先安装 Wails CLI）：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.1

wails dev
```

前端为静态页面，无需单独构建，由 Wails 直接嵌入。

## 打包

```bash
# macOS
wails build

# Windows
wails build -platform windows/amd64
```

## CLI 子命令

除桌面模式外，程序保留了原有 CLI 能力（以服务器模式部署时使用）：

| 命令 | 说明 |
| --- | --- |
| `wx_video_download server` | 服务器模式运行（无桌面窗口） |
| `wx_video_download download` | 下载视频 |
| `wx_video_download decrypt` | 解密视频 |
| `wx_video_download uninstall` | 删除证书 |
| `wx_video_download update` | 检查并更新到最新版本 |
| `wx_video_download version` | 查看版本 |
| `wx_video_download deploy` | 部署 Cloudflare Worker |

## 致谢

- https://github.com/ltaoo/wx_channels_download
- 前端解密部分参考自 [kanadeblisst00/WechatVideoSniffer2.0](https://github.com/kanadeblisst00/WechatVideoSniffer2.0)
- 后端解密代码来自 [Hanson/WechatSphDecrypt](https://github.com/Hanson/WechatSphDecrypt)

## ⚠️ 免责声明

```text
本项目为开源项目
仅用于技术交流学习和研究的目的
请遵守法律法规，请勿用作任何非法用途
否则造成一切后果自负
若您下载并使用即视为您知晓并同意
```
