# Demo Studio — Windows 图形版 EXE

**直接双击**仓库根目录的 **`DemoManager.exe`**。无需 CMD 菜单、无需 Python、无需另外安装 Go，也不必复制 Demo 完整路径。

应用会优先通过系统自带的 **Microsoft Edge 应用窗口** 打开（独立窗口、无浏览器标签栏）；如果电脑没有 Edge，则使用默认浏览器打开本地界面。管理程序的 HTTP 服务**只监听本机 `127.0.0.1`**，不会启动任何互联网服务或上传 Demo；网页静态资源已全部内嵌在 EXE 中。关闭窗口且无运行中的任务后，服务会在空闲一段时间后自动退出。

## 黑白界面和动效

应用使用离线的黑、白、灰三色视觉系统，包括导航、文件列表、预设管理、语音、设置和任务状态。首次打开时出现短暂的 Demo Studio 几何启动动画；因为动画很短，不显示单独的跳过按钮，仍可按 **Esc** 提前进入工作区。动画仅是界面反馈，不影响解析器任务的实际执行，也不会伪装文件转换进度。

启动动画、按钮反馈、后台任务及通知采用轻量动效。**侧栏切换不再对整块工作区执行淡入动画**；已加载的 Demo、回放和语音列表保留在页面中，只有首次加载或手动刷新时才重新读取，刷新不会先把旧数据清空。素材库和游戏 Demo 的搜索、筛选、页码及选中状态分别保留。应用会自动遵守 Windows/浏览器的 **减少动态效果**（`prefers-reduced-motion`）设置。所有动画、图标和样式都嵌入 EXE，不访问在线字体、CDN 或动画服务。

### 资源管理器快捷入口与文字清晰度

顶部工具栏的文件夹按钮可打开当前页面对应的工作目录（游戏、素材库或解析输出）。在**目录与设置**中，每个目录右边新增“打开”；在选中的 Demo 上可以“在资源管理器中定位 Demo”，直接选中对应的 .dem 文件。已安装与未受管的 Bot Replay 预设可直接打开对应模式的目录，旧版 .dem 可定位文件，语音导出页面可以打开每份语音输出目录；Demo 安装预览中已有解析输出的 full/pregame 也能直接打开其文件夹。

目录按钮只接受已保存的工作目录；如果正在编辑尚未保存的目录，“打开”会暂时禁用。后端会重新核验文件索引、路径是否存在和目录归属，**不会接受网页传入任意磁盘路径**。按钮只打开 Windows 文件资源管理器，不执行任何文件删除、复制或修改操作。

视觉方面将主要正文、列表、操作按钮和路径信息改为更合理的阅读字号，统一使用 Windows 的 Segoe UI / Microsoft YaHei UI 回退字体，增加次要文本的对比度。文字承载区域改为透明度切换，避免缩放/平移动画反复光栅化文字造成发虚；系统降低动态效果设置仍受支持。

### Windows 图标和快捷方式

`DemoManager.exe` 已包含独立的黑白 DS Windows 应用图标和产品信息，图标支持 16–256 像素、随 EXE 分发，不依赖 Edge 图标。运行 `powershell -ExecutionPolicy Bypass -File scripts/install-app-shortcuts.ps1` 会创建桌面的 **Demo Studio** 快捷方式，并更新原有开始菜单 `DemoManager` 快捷方式，两者使用黑白 DS 图标。脚本仅在目标是本项目 EXE 时更新现有快捷方式，并在更新前备份。

图标原始绘制脚本是 `scripts/generate_app_icon.py`（仅重新生成时需要 Pillow），输出 `cmd/demo-manager-gui/resources/demo-studio.ico` 和浏览器 `favicon.ico`。Windows PE 图标资源由 `cmd/demo-manager-gui/resources/demo-studio.rc` 用 `windres` 编译成同包的 `demo_studio_windows.syso`，编译后的资源已随项目提交，平时运行 `go build` 不要求 Python、Pillow 或风格生成工具。

**窗口与任务栏注意**：当前界面仍通过 Microsoft Edge `--app` 窗口显示，Edge 有可能为正在运行的窗口显示自己的任务栏图标。EXE 和 Windows 桌面/开始菜单快捷方式已使用 DS 图标；若还想把任务栏运行图标也彻底与 Edge 分离，需要改为原生 WebView2 窗口承载，而不是只修改快捷方式。

## 功能

- **Demo 素材库**：指定一次路径（可递归包含多级赛事文件夹），以后直接搜索、筛选并点击 Demo。
- **游戏 Demo**：查看当前 CS:GO 游戏目录、`replays`、`downloaded_demos` 中的 `.dem`。
- **语音检测**：点选 Demo 并点击“检查语音”；区分“未检查、有语音包、无语音包、检查失败”。支持一次性批量扫描未检查文件和检测结果缓存。
- **语音与音轨**：显示解析生成的 `voice.json`、语音包数、片段数量及实际输出的 WAV。
- **安装 Bot Replay 回放**：从素材库选中 Demo，安装前会根据录像头显示**地图、预设名称、full/pregame 各自的安装状态与目标目录**。选择 `full`、`pregame` 或“全部”；缺少解析结果时先自动解析，再部署 REC 及配套 JSON 到 `csgo/addons/sourcemod/data/botmimic/<mode>/<map>/<demo>`。已有的模式不覆盖，如果“全部”中只有一种模式未安装，则只补装缺失的一种。**不再把原始 .dem 复制到游戏目录**。
- **查看及安全卸载**：左侧“已安装的 Bot Replay”显示受管回放，可逐个模式卸载。卸载前检查安装记录及文件 SHA-256；不修改素材库和解析输出。也能看到游戏原有的手工回放，主动点“验证并纳入管理”后才允许卸载。
- **旧版小写目录兼容**：旧回放常见的 `roundN/t/`、`roundN/ct/` 和大写 `T/CT` 都能验证和纳入管理；检查仍要求有效 BotMimic REC 文件头及正确的回合目录结构。旧回放和新解析结果可能不同，若需要重新安装旧模式，请先在已安装页面纳入管理并安全卸载，再重新部署。
- **REC 只读保护**：素材库中选中 Demo 后，可以对解析输出的 `full`、`pregame` 分别查看 REC 只读数量，并一键设置所有 `.rec` 只读或恢复可写；“全部”模式支持同时处理两种输出。“目录与设置”下方还有**全部解析输出 REC** 的批量保护/解除按钮（操作前确认）。在“已安装的 Bot Replay”中，还能检查、设置和解除游戏里相应 REC 的只读属性，包含旧的未受管预设。**只修改 REC 文件属性，不修改 Demo、JSON、WAV 或任何录制数据**。新安装过程保留解析源 REC 的只读属性，已受管的只读 REC 也可正常校验与卸载。重新解析到已有只读 REC 的目录前，应先解除只读，避免解析器写入失败。
- **旧版清理**：此前错误的“安装到游戏”产生的 .dem 复制记录仍在“已安装的 Bot Replay”页面下方，可按旧记录单独清理，其他游戏 Demo 不受影响。
- **复制 Demo 到素材库**：从游戏内的 Demo 复制，不删除游戏原始文件，重名拒绝覆盖。
- **一键解析**：点选 Demo 并点击“一键解析”，直接调用原解析器生成 `pregame`、`full` 和可选的语音索引或 WAV。解析不会自动部署，需要按模式点击“安装到 Bot Replay”。长时间运行期间，页面右下角显示任务状态。
- **路径和解析设置持久化**：CS:GO 安装目录、素材库目录、结果目录、回放模式、语音模式、外部 csgove.exe 配置都保存在当前 Windows 用户目录。

首次运行进入“目录与设置”，设置游戏目录和 Demo 素材库。可以粘贴路径，也可以点击“浏览…”打开 Windows 的选择文件夹窗口。设置保存到 `%AppData%\MiniDemoEncoder\demo-manager.json`，与命令行版共用。

Windows 10/11 的 Edge 应用模式只是 GUI 展示容器，**它不是网络应用**；无需在线服务。音频解码仍遵循 [VOICE_INTEGRATION.md](VOICE_INTEGRATION.md)：`index` 无需 CELT DLL；`split-full`、`single-full` 需要外部 csgove.exe 与其依赖库，官匹 Demo 常常没有语音数据。

**语音索引与 Bot Replay 的区别**：`output/voice/<地图>/<Demo>/voice.json` 包含语音包、说话者和时间位置，当前的 bot_replay.sp **不会读取它来播放声音**。插件的语音播放需要另外制作的 `sound/botrec/<模式>/<地图>/<Demo>/voice_info.json` 和可实际播放的音频片段。仅部署 REC 或 WAV 不代表 Demo 语音已在游戏中启用。

## 已编译的 EXE

主入口：**`DemoManager.exe`**（项目根目录）。

备用相同文件：`build\DemoManager.exe`。

这是已编译的独立 Windows x64 EXE。将它单独复制给朋友即可（对方的 Windows 需要可用的 Edge 或默认浏览器）。无需复制本仓库源码、Go 环境、CSS、JS 或 `.cmd` 文件。若对方需要 WAV 解码，仍须独立准备 `csgove.exe` 和所需 DLL。

此程序是本地未签名的开发版本；Windows 可能显示常见的“未知发布者”提示。建议在受信任的个人电脑上使用。

## 开发者重新编译

开发本地环境需 Go。直接运行仓库根目录的 `Build-DemoManager-GUI.cmd`，或执行：

```powershell
go build -trimpath -ldflags="-H=windowsgui" -o DemoManager.exe ./cmd/demo-manager-gui
```

`-H=windowsgui` 使 EXE 双击后不弹出黑色 CMD 窗口。旧 `DemoManager.cmd` 及 `cmd/demo-manager` 仍可作为命令行兼容版本使用。

本地调试（会在终端打印监听的 URL，不自动打开窗口）：

```powershell
go run ./cmd/demo-manager-gui -no-browser -port 48765
```

命令行错误和启动异常会记录在 `%AppData%\MiniDemoEncoder\gui.log`。如果启动失败且无终端，会弹出 Windows 错误窗口。

## 安全与注意事项

安装只接受来自用户当前所选**素材库索引内**的常规 `.dem` 文件，且游戏目录中必须存在 SourceMod 的 `bot_replay.smx` 与 `data/botmimic`。已有回放若和目标同名，不会被覆盖。手工安装的预设默认只读，必须显式纳入管理才可卸载，且缺少必需文件或校验未通过时不会纳入管理。本地 API 使用进程级随机令牌、Origin/Host 检查，只绑定环回地址。设置目录不允许素材库与游戏目录互相包含。

GUI 目前不会提供中断正在运行的底层 Demo 解析器操作，所以长时间解析时请保留程序运行。关闭窗口后，后台正在运行的解析会完成，随后空闲超时退出。

游戏测试建议先在临时目录中尝试安装卸载，尤其注意大 Demo 会额外占用磁盘空间。语音扫描判断的是 Demo 内是否有编码语音包，**不等于已经语音转写**，也不能从缺少音频数据的 Demo 中恢复声音。真实游戏录制和回放精度仍需要另行验收。

项目仍按要求**只在本地 Git 提交，不推送到公开仓库**。
