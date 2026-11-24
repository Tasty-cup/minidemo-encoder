package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hx-w/minidemo-encoder/internal/encoder"
)

type pendingFreezeRecord struct {
	Info        string
	Duration    float64
	HasDuration bool
}

var pendingFreezeRecords map[int]pendingFreezeRecord
var playerInfoFirstRound map[string]int

func confirmRoundData(roundNum int) {
	if record, ok := pendingFreezeRecords[roundNum]; ok {
		allRoundsFreezeInfo = append(allRoundsFreezeInfo, record.Info)
		if record.HasDuration {
			allFreezeDurations = append(allFreezeDurations, record.Duration)
		}
		delete(pendingFreezeRecords, roundNum)
	}
}

func discardRoundData(roundNum int) {
	if roundNum <= 0 {
		return
	}

	os.RemoveAll(filepath.Join(outputBaseDir, fmt.Sprintf("round%d", roundNum)))
	delete(allPurchaseData, fmt.Sprintf("round%d", roundNum))
	if allMoneyData != nil {
		delete(allMoneyData.RoundMoney, fmt.Sprintf("round%d", roundNum))
	}
	if rawMoneyData != nil {
		delete(rawMoneyData.RoundMoney, fmt.Sprintf("round%d", roundNum))
	}
	delete(pendingFreezeRecords, roundNum)

	allC4Holders = filterC4Holders(allC4Holders, roundNum)
	allC4States = filterC4States(allC4States, roundNum)
	allBombPlants = filterBombPlants(allBombPlants, roundNum)
	allBuyDrops = filterBuyDrops(allBuyDrops, roundNum)
	allWeaponDrops = filterWeaponDrops(allWeaponDrops, roundNum)
	allRoundsSpawns = filterRoundSpawns(allRoundsSpawns, roundNum)
	allChatMessages = filterChatMessages(allChatMessages, roundNum)

	for name, firstRound := range playerInfoFirstRound {
		if firstRound == roundNum {
			delete(playerInfoFirstRound, name)
			delete(allPlayersInfo, name)
		}
	}

	clearTransientRoundState()
}

func resetDetectedMatchData() {
	removeRoundDirectories()

	allRoundsFreezeInfo = make([]string, 0)
	allFreezeDurations = make([]float64, 0)
	pendingFreezeRecords = make(map[int]pendingFreezeRecord)
	allPurchaseData = make(AllRoundsPurchaseData)
	allMoneyData = &MoneyData{RoundMoney: make(map[string]map[string]map[string]int, 30)}
	rawMoneyData = &MoneyData{RoundMoney: make(map[string]map[string]map[string]int, 30)}
	allC4Holders = make([]C4HolderInfo, 0)
	allC4States = make([]C4StateInfo, 0)
	allBombPlants = make([]BombPlantInfo, 0)
	pendingBombPlant = nil
	allBuyDrops = make([]BuyDropRecord, 0)
	allWeaponDrops = make([]WeaponDropRecord, 0)
	allRoundsSpawns = make([]RoundSpawnData, 0)
	allChatMessages = make([]ChatMessage, 0)
	allPlayersInfo = make(map[string]*PlayerInfo)
	playerInfoFirstRound = make(map[string]int)
	currentRoundPurchases = nil
	clearTransientRoundState()
}

func removeRoundDirectories() {
	entries, err := os.ReadDir(outputBaseDir)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() && isRoundDirectoryName(entry.Name()) {
				os.RemoveAll(filepath.Join(outputBaseDir, entry.Name()))
			}
		}
	}
}

func isRoundDirectoryName(name string) bool {
	if !strings.HasPrefix(name, "round") {
		return false
	}
	number := strings.TrimPrefix(name, "round")
	if number == "" {
		return false
	}
	_, err := strconv.Atoi(number)
	return err == nil
}

func clearTransientRoundState() {
	buttonTickMap = make(map[TickPlayer]int32, 1000)
	grenadeFireEvidenceByPlayer = make(map[string][]grenadeFireEvidence)
	recentPickups = make(map[TickPlayer]int)
	recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
	pendingWeaponDrops = make(map[string][]int)
	purchaseObservation = make(map[uint64]purchaseObservationState)
	moneySpendEvidenceByPlayer = make(map[uint64][]moneySpendEvidence)
	recentInferredPurchases = make(map[rawPurchaseKey]inferredPurchaseEvidence)
	pendingInventoryAdditions = make(map[uint64][]inventoryAdditionEvidence)
	pendingBombPlant = nil
	playerScopeStates = make(map[string]sniperScopeState)
	weaponTracker = NewWeaponTracker()

	for playerName := range encoder.PlayerFramesMap {
		delete(encoder.PlayerFramesMap, playerName)
	}
	for playerName := range playerLastFrame {
		delete(playerLastFrame, playerName)
	}
	for playerName := range playerLastKeyframeTick {
		delete(playerLastKeyframeTick, playerName)
	}
	for playerName := range bufWeaponMap {
		delete(bufWeaponMap, playerName)
	}
}

func filterC4Holders(src []C4HolderInfo, roundNum int) []C4HolderInfo {
	dst := src[:0]
	for _, item := range src {
		if item.RoundNum != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterC4States(src []C4StateInfo, roundNum int) []C4StateInfo {
	dst := src[:0]
	for _, item := range src {
		if item.RoundNum != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterBombPlants(src []BombPlantInfo, roundNum int) []BombPlantInfo {
	dst := src[:0]
	for _, item := range src {
		if item.Round != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterBuyDrops(src []BuyDropRecord, roundNum int) []BuyDropRecord {
	dst := src[:0]
	for _, item := range src {
		if item.Round != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterWeaponDrops(src []WeaponDropRecord, roundNum int) []WeaponDropRecord {
	dst := src[:0]
	for _, item := range src {
		if item.Round != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterRoundSpawns(src []RoundSpawnData, roundNum int) []RoundSpawnData {
	dst := src[:0]
	for _, item := range src {
		if item.Round != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}

func filterChatMessages(src []ChatMessage, roundNum int) []ChatMessage {
	dst := src[:0]
	for _, item := range src {
		if item.Round != roundNum {
			dst = append(dst, item)
		}
	}
	return dst
}
