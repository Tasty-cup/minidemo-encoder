# Voice extraction integration (CS:GO Demo)

Voice extraction is optional and does **not** modify REC recordings or bot_replay playback. The default `-voice off` keeps existing behavior.

## Usage

```powershell
go run ./cmd -file "D:\path\match.dem" -mode all -voice index
go run ./cmd -file "D:\path\match.dem" -mode all -voice split-full -voice-extractor "D:\path\csgove.exe"
go run ./cmd -file "D:\path\match.dem" -mode all -voice single-full -voice-extractor "D:\path\csgove.exe"
```

- `index`: scans CS:GO `svc_VoiceData` network packets using the same demoinfocs dependency as the REC encoder; does **not** require native CELT libraries.
- `split-full`: one synchronized, demo-length WAV per talker, via an installed `csgove` binary and its native libraries.
- `single-full`: one synchronized, mixed WAV, via `csgove`.
- `off`: no voice pass (default).
- An executable named `csgove` on PATH may be used instead of `-voice-extractor`.

The external decoder is the local `csgo-voice-extractor` project (or its independently built executable). The tool is run with `-exit-on-first-error`. It must be compatible with the target OS, CPU architecture and CELT libraries; merely having its Go source does **not** mean WAV decoding is ready. On Windows, bundle required DLLs beside the executable.

Outputs are isolated:

```text
output/
  pregame/de_inferno/match/...  # replay files
  full/de_inferno/match/...     # replay files
  voice/de_inferno/match/
    voice.json
    match_7656119....wav       # only in split-full mode (if voice is present)
    match.wav                  # only in single-full mode (if voice is present)
```

`voice.json` includes the codec announcement when present, packet counts, elapsed Demo seconds, and grouped **voice packet bursts** (speaker identity, observed client slot, team, alive/dead state, phase, detected round, packet boundary ticks and times). The `round_reference` field points at the replay parser's `rounds.json`. This prevents assigning speech to a fake official round merely because an unscored knife round, warmup, or match restart preceded it. Periods marked `candidate`, `knife`, `restarted`, `warmup`, or `outside_round` remain distinct rather than automatically being renumbered.

**Time semantics:** WAV split-full / single-full is synchronized to the *whole Demo*, not reset at freeze time. `first_packet_seconds` / `last_packet_seconds` are packet timestamps, **not** proven spoken-word boundaries. `seconds_from_period_start` is computed from source ticks and the demo tick rate; it is an approximate offset into the classified period, not the onset of speech. Audio packet gaps of at most 0.7 s are merged into a single burst. A speaker without a valid SteamID may only be known by the network client slot.

**Limitations:**

- Official Valve Matchmaking Demo recordings commonly **do not contain voice packets**. In that case `status = "no_voice_packets"` and no WAV is created. This is normal and does not imply a decode failure.
- This is **audio extraction / indexing, not speech-to-text transcription**. There are no fabricated transcripts.
- The optional WAV extractor may report success even if no audio is written. The integration checks that generated WAV files exist and have valid RIFF/WAVE headers.
- This does not alter the SourceMod `bot_replay` plugin to play voice audio. Playback or speech recognition requires a separately implemented consumer.
- This stage parses the Demo one additional time only when voice is enabled. Audio mode adds a third pass inside the external decoder.
- Only CSGO Demo input is supported by minidemo-encoder. A separate decoder can support CS2, but this replay tool cannot.

A voice stage failure exits nonzero **after** successful replay output has been published. The previously successful voice output remains in place: new voice output is generated in a temporary sibling directory and published only after validation. Running `-voice index` replaces the old voice directory with a manifest-only result intentionally.

## Local development

```powershell
go test ./...
go vet ./...
go build ./cmd
```

A real CSGO Demo containing `svc_VoiceData` and a compatible native decoder are needed to verify decoded WAV audio and timing end to end. Unit tests alone cannot prove that the replay recreates a real player's actions, grenade timing or the original spoken sentences.
