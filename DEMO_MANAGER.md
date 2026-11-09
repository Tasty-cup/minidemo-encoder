# CS:GO Demo 管理器（Windows）

> 推荐使用新图形版 **`DemoManager.exe`**，不需要输入菜单编号，见 [DEMO_MANAGER_GUI.md](DEMO_MANAGER_GUI.md)。下文的 `DemoManager.cmd` 是保留的旧命令行菜单。

在本仓库根目录**双击 `DemoManager.cmd`**，或在命令行中运行：

```powershell
.\DemoManager.cmd
# 也可以直接运行：
go run ./cmd/demo-manager

# 不打开菜单，快速对一份 Demo 运行语音完整扫描：
.\DemoManager.cmd -probe "D:\path\match.dem"
```

需要已安装 Go 并能从命令行找到 `go`。启动后是中文 CMD 交互菜单，不需要记住和反复粘贴 Demo 的完整路径。

## 首次配置

1. 选 **1「选择游戏目录」**：可选 CS:GO 安装根目录（例如 `D:\SteamLibrary\steamapps\common\Counter-Strike Global Offensive`），程序会自动使用其中的 `csgo` 子目录；或者直接选择该 `csgo` 目录。拒绝 CS2 的 `game\csgo` 目录，以免放错游戏。
2. 选 **2「选择 Demo 素材库目录」**：可以选择存了多个比赛子目录的任意 Demo 目录，例如 `D:\tool\csgo\demo`。索引时自动递归列出子目录中的 `.dem`。
3. 路径输入支持直接粘贴或输入 **B** 打开 Windows 系统文件夹选择窗口。选择和输入均会保存，不用下次重新设置。
4. 选 **11「回放、语音提取与输出设置」** 调整 `pregame/full/all`、`off/index/split-full/single-full`、解析输出目录、`csgove.exe` 路径；默认回放 `all`、语音 `index`。

设置信息保存在当前 Windows 用户的 **`%AppData%\MiniDemoEncoder\demo-manager.json`**，不是 Git 仓库内容。调试或多套配置可传 `-config` 参数指定单独路径。

## 菜单

| 菜单 | 作用 |
|---|---|
| 3 / 4 | 分别列出**素材库 / 游戏目录**的 Demo；支持翻页、关键字筛选，选中后可查看有无语音及同名解析导出结果 |
| 5 | 选择素材库中的 Demo，将 `.dem` 复制到游戏 `csgo` 目录，方便在 CS:GO 控制台 `playdemo` |
| 6 | **仅卸载本工具安装、且安装后未变化的 Demo**；不会清理游戏原有的 Demo |
| 7 | 将游戏中的 Demo 复制到素材库，不删原件；重名拒绝覆盖 |
| 8 | 选择一份 Demo，完整扫描是否有网络语音包 |
| 9 | 展示 `output/voice/<地图>/<Demo>/voice.json` 及实际存在的 WAV 文件 |
| 10 | 选择素材库或游戏里的 Demo **直接调用解析器**，无需复制文件或粘贴路径 |
| 11 | 配置解析模式、语音模式、输出目录及 WAV 解码器 |
| 12 | 可选批量扫描此前未检查、或已发生变化的 Demo |
| 0 | 退出 |

可输入 `s 关键词` 搜索 Demo，`s` 清除搜索，`n`/`p` 翻页。大文件夹首次列举不需要逐个完整解析。

## 如何判断 Demo 是否有语音

列表里会显示以下几种状态：

- **未检查**：仅找到 `.dem` 文件，尚未完整扫描其中的 `svc_VoiceData`。此状态不能代表有无语音。
- **有语音 (N包)**：已实际解析到 N 个编码语音数据包。注意这不等于已能解码，也不等于已识别出语音文字。
- **无语音包**：已成功扫描整个 Demo，但没有检测到网络语音数据包。官匹 Demo 可能本就不包含语音音频。
- **检查失败**：格式不支持、Demo 损坏或解析出错；**不会错误地判断为「无语音」**。

扫描结果按**文件完整路径 + 文件字节数 + 修改时间**缓存，文件变化后自动重查。批量检查会在开始前要求确认，大 Demo 会耗费较长时间。游戏和素材库的音频索引与 WAV 由解析器输出：音频默认仅生成 `voice.json`；只有安装并配置兼容的外部 `csgove.exe`，并将语音模式切换为 `split-full` 或 `single-full`，才可实际导出 WAV。相关细节见 [VOICE_INTEGRATION.md](VOICE_INTEGRATION.md)。

同名 Demo 可能来自不同赛事/地图，管理器展示“同名解析结果”时会提示核对地图，不把同名结果当作该文件已证实包含音频。

## 安装、卸载的安全限制

- 安装只接受**当前配置素材库内部的常规 `.dem` 文件**，不会覆盖游戏里已存在的同名文件。
- 安装采用临时文件复制，成功后才登记本工具的安装记录。
- 卸载仅允许通过本工具管理的记录，且必须是当前游戏目录下内容与安装时 SHA-256 一致的文件；被修改、替换、改名、或非本工具安装的文件**不会被卸载**。
- 素材库中的源文件始终保留；`replays` 中的原有游戏 Demo 不会被自动清理。
- 拷贝到游戏的路径为 `<游戏目录>\csgo\<Demo文件名>.dem`（如果你选择的是安装根目录）。
- 操作是在本地完成；不联网同步和上传 Demo，也不会自动 `git push`。

## 开发与测试

```powershell
go test ./...
go vet ./...
go build -o build/demo-manager.exe ./cmd/demo-manager
```

建议先在一个临时测试文件夹里体验安装/卸载，不要以 CS2 目录测试。Demo 是否有可用语音音频依赖原始文件是否记录了语音数据；本工具不能从缺少语音包的 Demo 中凭空恢复语音。
