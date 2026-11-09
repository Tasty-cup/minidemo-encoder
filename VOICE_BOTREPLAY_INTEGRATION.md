# Demo Studio × Bot Replay 游戏语音（2026-11-09）

Demo Studio 的 **index** 只包含语音包、说话者、回合与时间轴，不是可播放音频。**split-full** 才会为每个 SteamID64 产生与 Demo 同长度、时间对齐的 WAV；**single-full** 混合所有玩家，不能按 Bot 分别还原。

## 在游戏内使用 Demo 语音

1. 在 **目录与解析设置** 配置可运行的 csgove.exe 及其依赖 DLL。同时确保 ffmpeg.exe（含 MP3 编码器）位于系统 PATH。
2. 若已经有 REC/rounds.json，可在素材库预览直接点 **仅解码分人 WAV（不修改 REC）**。它会调用 split-full，保留已有的只读 REC，不必重做回放；或在常规一键解析前选择语音模式 split-full。随后确认预览显示 **已解码 WAV**，而不是 **只有索引**。
3. 对选中的 full 或 pregame 点击 **生成并安装游戏语音**。Demo Studio 将正式回合的 WAV 按时间切成逐句 MP3，生成 SourceMod 使用的 voice_info.json，并部署到 csgo/sound/botrec/模式/地图/预设/roundN/t或ct。原 REC 与 WAV 不被修改，预设存在时绝不覆盖。
4. 语音索引的一些段落会显示阵营 unknown。转换器优先核对相同回合和玩家名的 REC 文件所属 T/CT，不能可靠对应的段落将跳过，结果中显示跳过计数。
5. 由 Demo Studio 生成的声音预设保存文件名/大小/SHA256 清单。可以在界面安全卸载，只有文件内容与清单一致且目录没有额外文件时才删除。手工安装的预设不会被自动删除。

**游戏内需要重新载图或重启回放才会重新加载该声音清单。安装 REC 不代表安装了语音**：REC 与声音是两个独立的安装操作。

## 不要求别人下载声音

BetterBots 中 sm_botrec_voice_downloads 默认为 **0**，不再把这些自定义声音文件加入下载表，其他玩家可以不因 Bot Replay 音频被要求下载。改成 1 会恢复主动客户端下载。这个 ConVar 不能把服务器的声音本身传递给客户端：现有 EmitSound 只发送路径，没有对应 MP3/WAV 的客户端无法听到这段语音。若希望所有人都无需下载却能听见，就必须另外设计语音数据流通道，而不是只更改下载表。

## 已确认的 sp1cay 录制数据

sp1cay_AWP_Penta_1Bullet5Kills_inferno_tick-123000 的 index 有 64,483 个语音包、4,732 段说话记录，其中正式回合 4,030 段，1,658 段正式回合的阵营字段 unknown。录音清单 audio_files 为空，当前系统未设置 csgove，游戏 csgo/sound/botrec 也没有声效。**因此目前实际听不到语音是预期结果，不是 REC 安装漏掉了可播放的 WAV。**

逐句 MP3、时间戳、文件布局及安全卸载在隔离的人工 WAV/REC 样例中跑通；真实 CSGO 插件的声音同步仍需启动服务器播放验证。强制下载关闭时，本机外无音频资源的客户仍听不到相应声效。
