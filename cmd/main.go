package main

import (
	"flag"
	"log"
	"os"

	iparser "github.com/hx-w/minidemo-encoder/internal/parser"
)

func main() {
	file := flag.String("file", "", "CS:GO .dem file")
	mode := flag.String("mode", "all", "bot_replay output: pregame, full, or all")
	output := flag.String("output", "output", "output root; contains <mode>/<map>/<demo>")
	mapName := flag.String("map", "", "override demo-header map name")
	voiceMode := flag.String("voice", "off", "voice output: off, index, split-full, or single-full (opt-in)")
	voiceExtractor := flag.String("voice-extractor", "", "path to csgove executable for WAV output (or find csgove in PATH)")
	entityAuditOnly := flag.Bool("audit-entities-only", false, "audit weapon entity transfers from existing rounds.json without rewriting any REC files")
	voiceOnly := flag.Bool("voice-only", false, "decode voice using existing rounds.json; never rebuild REC")
	flag.Parse()
	if *entityAuditOnly && *voiceOnly {
		log.Print("-voice-only and -audit-entities-only cannot be combined")
		os.Exit(2)
	}

	if *entityAuditOnly {
		auditMode := iparser.PlaybackMode(*mode)
		if auditMode == iparser.ModeAll {
			auditMode = iparser.ModeFull
		}
		result, err := iparser.AnalyzeEntityEquipmentOnly(*file, *output, auditMode)
		if err != nil {
			log.Printf("read-only equipment audit failed: %v", err)
			os.Exit(1)
		}
		log.Printf("equipment observations=%d verified_weapon_transfers=%d c4_transfers=%d unpaired_drops=%d unpaired_pickups=%d",
			len(result.Observations), result.WeaponTransfers, result.ObjectiveTransfers, result.UnpairedDrops, result.UnpairedPickups)
		return
	}

	run := iparser.Run
	if *voiceOnly {
		run = iparser.RunVoiceOnly
	}
	if err := run(*file, iparser.Options{
		Mode: iparser.PlaybackMode(*mode), OutputRoot: *output, MapName: *mapName,
		Voice: iparser.VoiceMode(*voiceMode), VoiceExtractor: *voiceExtractor,
	}); err != nil {
		log.Printf("demo conversion failed: %v", err)
		os.Exit(1)
	}
}
