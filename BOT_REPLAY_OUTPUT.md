# bot_replay 数据转换与回合识别

本工具按项目中 `addons/sourcemod/scripting/bot_replay.sp` 的路径和数据结构导出 CS:GO Demo。

## 用法

从本项目根目录执行：

```powershell
go run ./cmd -file "D:\\path\\match.dem" -mode all
```

`-mode` 支持 `pregame`、`full`、`all`，默认 `all`。使用 `-output` 可指定输出根目录。部署到 SourceMod 时，此参数应指向服务器的 `addons/sourcemod/data/botmimic`，例如：

```powershell
go run ./cmd -file "D:\\path\\match.dem" -mode all -output "D:\\csgo-server\\csgo\\addons\\sourcemod\\data\\botmimic"
```

`-map` 可用于在 Demo 头缺失或地图名不符合服务器标准时指定地图名；默认使用 Demo Header 的 `MapName`。只转换一个模式可使用 `-mode pregame` 或 `-mode full`。

## 目录（区分大小写）

```text
output/
  pregame/
    de_mirage/
      match/
        round1/T/player.rec
        round1/CT/player.rec
        purchases.json
        purchases_raw.json
        money.json
        c4_holders.json
        players_info.json
        spawns.json
        rounds.json
        demo_info.json
        ... diagnostic JSON
  full/
    de_mirage/
      match/
        round1/T/player.rec
        round1/CT/player.rec
        purchases.json
        purchases_raw.json
        money.json
        c4_holders.json
        players_info.json
        spawns.json
        freeze.txt
        chat.json
        rounds.json
        demo_info.json
        ... diagnostic JSON
```

`pregame/purchases.json`：`roundN -> T/CT -> REC文件名 -> []string`；冻结时间结束时的装备快照，由 `bot_replay` 的 PreGame 购买计划读取。REC 从冻结结束前约一秒开始。

`full/purchases.json`：`roundN -> T/CT -> REC文件名 -> {initial_inventory,purchases}`；包含记录到的购买动作，供 `bot_replay` Full 模式读取。Full REC 从回合起始开始。两者不能互换或写在同一目录。

`purchases_raw.json` 保留当前解析得到的购买/丢弃记录，供诊断使用，不等于已精确证明的游戏完整购买历史；资金差、枪械转移仍可能基于推断。其他非 `bot_replay` 必需 JSON 为可选分析资料。

### 热身与拼刀判定

`rounds.json` 保存所有检测到的阶段及证据：

- `warmup`：GameRulesProxy 热身状态明确为真；可信度 high
- `knife`：未计分或被比分重置的回合含刀击/刀杀证据，且无购买、枪击或非刀击杀记录；按证据给出 medium/high
- `official`：后续比分确认的正式回合
- `unscored`：未能由比分确认、且没有足够证据认定拼刀的回合
- `restarted`：比分回退使之前的候选或正式回合失效
- `candidate`：文件提前结束等情况，尚未能确认的候选回合

对不可靠的 Demo 不会把零比分自动当成热身或拼刀：缺少明确证据时保留为 `unscored`。正式 REC 和各回合购买文件只包含尚未被清理的计分回合。

**注意：** `rounds.json` 是新的诊断元数据，当前 `bot_replay.sp` 不会主动播放热身或拼刀阶段 REC。要将热身/拼刀作为特殊可播放回合，还需要在插件侧设计新的播放入口。没有经过游戏服内的完整回放验收。

### 错误和安全

- 遇到错误 Demo、REC 无效帧、缺失必需数据时以非零退出码失败。
- 各模式在临时目录中生成，通过校验才替换旧输出；失败时保留先前成功的版本。
- 输出 REC 阵营目录必须是大写 `T`/`CT`，这是 Linux SourceMod 插件实际使用的大小写。
- 同名玩家和不安全文件名当前会显式报错，避免静默覆盖 REC；不会悄悄改变玩家名称和插件映射。后续如要支持同名，需要在编码器、经济文件和 `bot_replay` 统一引入稳定身份键。

运行回归：

```powershell
go test ./...
go vet ./...
```
