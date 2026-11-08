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
	flag.Parse()

	if err := iparser.Run(*file, iparser.Options{
		Mode: iparser.PlaybackMode(*mode), OutputRoot: *output, MapName: *mapName,
		Voice: iparser.VoiceMode(*voiceMode), VoiceExtractor: *voiceExtractor,
	}); err != nil {
		log.Printf("demo conversion failed: %v", err)
		os.Exit(1)
	}
}
