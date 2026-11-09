# Demo Studio × Bot Replay 游戏语音（2026-11-09）

Demo Studio 的 **index** 只包含语音包、说话者、回合与时间轴，不是可播放音频。**split-full** 才会为每个 SteamID64 产生与 Demo 同长度、时间对齐的 WAV；**single-full** 混合所有玩家，不能按 Bot 分别还原。

## 在游戏内使用 Demo 语音

1. 在 **目录与解析设置** 配置可运行的 csgove.exe 及其依赖 DLL。同时确保 ffmpeg.exe（含 MP3 编码器）位于系统 PATH。
2. 若已经有 REC/rounds.json，可在素材库预览直接点 **仅解码分人 WAV（不修改 REC）**。它会调用 split-full，保留已有的只读 REC，不必重做回放；或在常规一键解析前选择语音模式 split-full。随后确认预览显示 **已解码 WAV**，而不是 **只有索引**。
3. 对选中的 full 或 pregame 点击 **生成并安装游戏语音**。Demo Studio 将正式回合的 WAV 按时间切成逐句 MP3，生成 SourceMod 使用的 voice_info.json，并部署到 csgo/sound/botrec/模式/地图/预设/roundN/t或ct。原 REC 与 WAV 不被修改，预设存在时绝不覆盖。
4. 语音索引的一些段落会显示阵营 unknown。转换器优先核对相同回合和玩家名的 REC 文件所属 T/CT，不能可靠对应的段落将跳过，结果中显示跳过计数。
5. 由 Demo Studio 生成的声音预设保存文件名/大小/SHA256 清单。可以在界面安全卸载，只有文件内容与清单一致且目录没有额外文件时才删除。手工安装的预设不会被自动删除。

**新版界面入口：** 打开左侧 **“语音与音轨” → “游戏语音安装管理”**，搜索并选择 Demo。每个 Demo 的 **full** 与 **pregame** 均始终显示“安装语音”和“卸载语音”两个按钮；没有解码出分人 WAV 时按钮为灰色，旁边明确说明前置条件，不会假装已安装。配置解码器后，直接在该页选择“仅解码分人 WAV（不改 REC）”，完成后按模式安装。已经安装过的旧版/手工声音若结构完整，会额外显示 **“验证旧语音并纳入管理”**：仅登记现有文件哈希，不改动原 MP3/WAV；纳入管理后才可安全卸载，损坏或额外加入文件的预设会拒绝删除。

**游戏内需要重新载图或重启回放才会重新加载该声音清单。安装 REC 不代表安装了语音**：REC 与声音是两个独立的安装操作。

## 已解析 REC 的单独语音补装

Windows 官方 csgove 3.1.6 的发布包需要 `csgove.exe`、`tier0.dll`、`vaudio_celt.dll`、`opus.dll` 同处一个目录。设置页面可直接选择 `csgove.exe`；没有 WAV 时，在语音页点击“仅解码分人 WAV（不改 REC）”。不要通过重新解析整份 Demo 去覆盖只读 REC。

命令行同样支持：

```powershell
go run ./cmd -voice-only -file "C:\path\match.dem" -mode full -output "output" -voice split-full -voice-extractor "C:\path\csgove.exe"
```

官方 csgove 输出的分人文件名可能是 `<Demo>_<玩家名>_<SteamID64>.wav`，并非只有 `<SteamID64>.wav`。语音安装管理现兼容两种格式，使用最后的 SteamID64 绑定说话者；若同一个 SteamID 对应多个 WAV，则拒绝猜测使用哪份音轨。单独解码成功后再安装音频，full / pregame 仍分别管理，其他玩家不下载声音时仍无法听到 MP3 路径播放。
## 不要求别人下载声音

BetterBots 中 sm_botrec_voice_downloads 默认为 **0**，不再把这些自定义声音文件加入下载表，其他玩家可以不因 Bot Replay 音频被要求下载。改成 1 会恢复主动客户端下载。这个 ConVar 不能把服务器的声音本身传递给客户端：现有 EmitSound 只发送路径，没有对应 MP3/WAV 的客户端无法听到这段语音。若希望所有人都无需下载却能听见，就必须另外设计语音数据流通道，而不是只更改下载表。

## 是否应该实现不下载声音也能听到

CS:GO Legacy 的网络协议存在服务器传向客户端的 **svc_VoiceData**，与只播放客户端已有文件的 svc_Sounds / EmitSound 是两种不同途径。要让未下载自定义音频的玩家听到 Bot 讲话，需要独立的、只在服务器运行的原生 Metamod/SourceMod 扩展，把历史声段按服务器正在使用的语音编码器分包发送，并正确映射 Bot 身份、队伍/全体语音、静音、语音限制和生命周期。**仅把 WAV 改成 MP3、给文件加星号、调用 EmitSound 或关闭下载表都不能实现这个功能。**

SourceMod 的纯 SourcePawn 层没有已验证的跨版本通用“发送任意机器人麦克风音频”接口。CS:GO/CS2 的 Metamod API 和编码器可能不同，不应直接安装只适配 CS2 的扩展到 CS:GO Legacy。实测 `sp1cay` 语音头给出的编解码器为 `vaudio_celt`（quality=5、version=3），意味着可以研究**直接按录制时间把原始压缩语音包转发到兼容的语音通道**，理论上不必经过 WAV→MP3；但只有在客户端/服务器协商的编解码器一致、声音包格式/发送周期/说话者映射和语音权限均正确时才成立。当前 Demo Studio 不保留可供服务端直接转发的原始 payload，也没有这样的插件，因此这仍是候选架构而非已实现的功能。研究/实验宜用**单独、可随时关闭的服务器插件**进行真实 32 位 Legacy 引擎验证：确认接入者无需下载时能听见并遵守语音静音、无封包损坏/掉线、限速避免占满网络、失败回退本地音频、原生更新不会破坏 ABI。验证之前仍保留当前 WAV→逐句 MP3 的资源播放路径。

## 武器实体审计：高度还原，但不强制改变可交互比赛

新的 **核验武器实体转移（不修改 REC）** 按钮与命令行 `-audit-entities-only` 只使用已有正式回合 `rounds.json` 扫描同一份 Demo 的 `ItemDrop`/ `ItemPickup` 和武器实体 UniqueID，独立写入 `output/entity-audit/<模式>/<地图>/<预设>/entity_equipment_evidence.json`，不会重建或覆盖旧 REC、现有游戏库存或语音。普通全量解析也会额外生成一个只供研究的 `entity_equipment_evidence.json`。其中 `verified_transfers` 按武器实体 ID 配对，区分普通枪械 `weapon`、任务物品 C4 的 `objective`、其他装备 `equipment`；它不是游戏插件的可执行掉枪指令。

过去的 `weapon_transfers.json` 以同队、同类物品和时间窗口推断，因此不能当作精确实体交接。新的审计里 `unpaired_drops` / `unpaired_pickups` 表示**事件证据不完整**，不等于枪没被人拾走；`player_alive` 也只是事件回调时的生命状态采样，不能单独证明玩家主动按下丢枪键。官方 Demo 事件可能缺失，不能凭记录中的空白替游戏发明行为。

真实 `sp1cay` Demo 的第一次完整审计记录 1694 条装备掉落/拾取观察，75 次同实体交接（其中 **59 次枪械，16 次 C4**）、5 次本人重新拾回；原有推断式武器转移为 31 条，这不是同一算法下的可比数据。额外按原记录中的回合、同一玩家、同类武器及掉落时刻 ±32 tick 交叉核查：其中 **22 条获得新实体审计的同身份佐证，9 条仍无法佐证**。后者不代表必然误判，因为高层 ItemDrop/Pickup 事件本身可能不完整；更不能据此强制游戏重现这些转移。下一步的回放系统应保留两种目标：**纯历史重演**优先记录时序，**真人参与的可交互回放**以服务器实际库存/死亡/拾取结果为权威，历史事件只作为参考。出现“Demo 中 A 给 B 枪，但本局 B 不捡”时，不应凭历史记录强制 B 获得一把复制枪，需正常保留/回收地面世界实体、跳过后续无效的录制持枪/射击行为，必要时让 Bot 决策接管局部动作。为了避免强行掉枪，可以用 BetterBots 的 `sm_botrec_drops 0` 关闭录制丢弃动作，但这会牺牲一部分历史重现精度。

## 已确认的 sp1cay 录制数据

sp1cay_AWP_Penta_1Bullet5Kills_inferno_tick-123000 的 index 有 64,483 个语音包、4,732 段说话记录，其中正式回合 4,030 段，1,658 段正式回合的阵营字段 unknown。录音清单 audio_files 为空，当前系统未设置 csgove，游戏 csgo/sound/botrec 也没有声效。**因此目前实际听不到语音是预期结果，不是 REC 安装漏掉了可播放的 WAV。**

逐句 MP3、时间戳、文件布局及安全卸载在隔离的人工 WAV/REC 样例中跑通；真实 CSGO 插件的声音同步仍需启动服务器播放验证。强制下载关闭时，本机外无音频资源的客户仍听不到相应声效。
