package parser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscardRoundDataRemovesAllRoundArtifacts(t *testing.T) {
	outputBaseDir = t.TempDir()
	roundDir := filepath.Join(outputBaseDir, "round1")
	if err := os.MkdirAll(roundDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(roundDir, "test.rec"), []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}

	allPurchaseData = AllRoundsPurchaseData{"round1": &RoundPurchaseData{}}
	allMoneyData = &MoneyData{RoundMoney: map[string]map[string]map[string]int{
		"round1": {},
	}}
	rawMoneyData = &MoneyData{RoundMoney: map[string]map[string]map[string]int{
		"round1": {},
	}}
	pendingFreezeRecords = map[int]pendingFreezeRecord{1: {Info: "round1: 15.00秒"}}
	allC4Holders = []C4HolderInfo{{RoundNum: 1, PlayerName: "A"}}
	allC4States = []C4StateInfo{{RoundNum: 1, State: "carried", PlayerName: "A"}}
	allBombPlants = []BombPlantInfo{{Round: 1, PlayerName: "A"}}
	allBuyDrops = []BuyDropRecord{{Round: 1, BuyerName: "A"}}
	allWeaponDrops = []WeaponDropRecord{{Round: 1, PlayerName: "A"}}
	allRoundsSpawns = []RoundSpawnData{{Round: 1}}
	allChatMessages = []ChatMessage{{Round: 1, PlayerName: "A"}}
	allPlayersInfo = map[string]*PlayerInfo{"A": {SteamID: 1}}
	playerInfoFirstRound = map[string]int{"A": 1}
	buttonTickMap = make(map[TickPlayer]int32)
	recentPickups = make(map[TickPlayer]int)
	recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
	pendingWeaponDrops = make(map[string][]int)
	playerScopeStates = make(map[string]sniperScopeState)
	weaponTracker = NewWeaponTracker()

	discardRoundData(1)

	if _, err := os.Stat(roundDir); !os.IsNotExist(err) {
		t.Fatalf("round directory still exists, err=%v", err)
	}
	if _, ok := allPurchaseData["round1"]; ok {
		t.Fatal("purchase data was not removed")
	}
	if _, ok := allMoneyData.RoundMoney["round1"]; ok {
		t.Fatal("money data was not removed")
	}
	if _, ok := rawMoneyData.RoundMoney["round1"]; ok {
		t.Fatal("raw money data was not removed")
	}
	if len(pendingFreezeRecords) != 0 || len(allC4Holders) != 0 || len(allC4States) != 0 || len(allBombPlants) != 0 ||
		len(allBuyDrops) != 0 || len(allWeaponDrops) != 0 || len(allRoundsSpawns) != 0 || len(allChatMessages) != 0 {
		t.Fatal("round-scoped records were not fully removed")
	}
	if len(allPlayersInfo) != 0 || len(playerInfoFirstRound) != 0 {
		t.Fatal("player info first seen in discarded round was not removed")
	}
}

func TestConfirmRoundDataCommitsFreezeInfoOnlyOnce(t *testing.T) {
	allRoundsFreezeInfo = nil
	allFreezeDurations = nil
	pendingFreezeRecords = map[int]pendingFreezeRecord{
		1: {Info: "round1: 15.00秒", Duration: 15, HasDuration: true},
	}

	confirmRoundData(1)
	confirmRoundData(1)

	if len(allRoundsFreezeInfo) != 1 || allRoundsFreezeInfo[0] != "round1: 15.00秒" {
		t.Fatalf("unexpected freeze info: %#v", allRoundsFreezeInfo)
	}
	if len(allFreezeDurations) != 1 || allFreezeDurations[0] != 15 {
		t.Fatalf("unexpected freeze durations: %#v", allFreezeDurations)
	}
}

func TestResetDetectedMatchDataRemovesOnlyRoundDirectories(t *testing.T) {
	outputBaseDir = t.TempDir()
	for _, name := range []string{"round1", "round2", "round_notes"} {
		if err := os.MkdirAll(filepath.Join(outputBaseDir, name), 0755); err != nil {
			t.Fatal(err)
		}
	}
	allPurchaseData = AllRoundsPurchaseData{"round1": &RoundPurchaseData{}}
	allMoneyData = &MoneyData{RoundMoney: map[string]map[string]map[string]int{"round1": {}}}
	rawMoneyData = &MoneyData{RoundMoney: map[string]map[string]map[string]int{"round1": {}}}
	pendingFreezeRecords = map[int]pendingFreezeRecord{1: {Info: "round1"}}
	allPlayersInfo = map[string]*PlayerInfo{"A": {SteamID: 1}}
	playerInfoFirstRound = map[string]int{"A": 1}
	buttonTickMap = make(map[TickPlayer]int32)
	recentPickups = make(map[TickPlayer]int)
	recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
	pendingWeaponDrops = make(map[string][]int)
	playerScopeStates = make(map[string]sniperScopeState)
	weaponTracker = NewWeaponTracker()

	resetDetectedMatchData()

	for _, name := range []string{"round1", "round2"} {
		if _, err := os.Stat(filepath.Join(outputBaseDir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s was not removed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(outputBaseDir, "round_notes")); err != nil {
		t.Fatalf("non-round directory was removed: %v", err)
	}
	if len(allPurchaseData) != 0 || len(allMoneyData.RoundMoney) != 0 || len(rawMoneyData.RoundMoney) != 0 || len(allPlayersInfo) != 0 {
		t.Fatal("match-scoped state was not reset")
	}
}
