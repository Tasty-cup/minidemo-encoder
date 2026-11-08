package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	ilog "github.com/hx-w/minidemo-encoder/internal/logger"
	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

type ItemAction string

const (
	ActionPurchase ItemAction = "purchased"
	ActionPickup   ItemAction = "picked_up"
	ActionDrop     ItemAction = "dropped"
	ActionBuyDrop  ItemAction = "buy_dropped"
)

type PurchaseRecord struct {
	Time   float64    `json:"time"`
	Item   string     `json:"item"`
	Slot   string     `json:"slot"`
	Action ItemAction `json:"action"`
}

type PlayerPurchaseData struct {
	InitialInventory      []string         `json:"initial_inventory"`
	Purchases             []PurchaseRecord `json:"purchases"`
	FreezetimeEndGrenades []string         `json:"-"`
}

type RoundPurchaseData struct {
	T  map[string]*PlayerPurchaseData `json:"T"`
	CT map[string]*PlayerPurchaseData `json:"CT"`
}

type AllRoundsPurchaseData map[string]*RoundPurchaseData

type BuyDropRecord struct {
	Round                      int     `json:"round"`
	Team                       string  `json:"team"`
	BuyerName                  string  `json:"buyer_name"`
	BuyerSteamID               uint64  `json:"buyer_steamid"`
	Item                       string  `json:"item"`
	Slot                       string  `json:"slot"`
	PurchaseTick               int     `json:"purchase_tick,omitempty"`
	PurchaseTimeFromRoundStart float64 `json:"purchase_time_from_round_start,omitempty"`
	PurchaseTimeAfterFreeze    float64 `json:"purchase_time_after_freeze,omitempty"`
	MoneySpent                 int     `json:"money_spent,omitempty"`
	DropTick                   int     `json:"drop_tick"`
	DropTimeFromRoundStart     float64 `json:"drop_time_from_round_start"`
	DropTimeAfterFreeze        float64 `json:"drop_time_after_freeze"`
	ReceiverName               string  `json:"receiver_name,omitempty"`
	ReceiverSteamID            uint64  `json:"receiver_steamid,omitempty"`
	PickupTick                 int     `json:"pickup_tick,omitempty"`
	PickupTimeFromRoundStart   float64 `json:"pickup_time_from_round_start,omitempty"`
	PickupTimeAfterFreeze      float64 `json:"pickup_time_after_freeze,omitempty"`
	Detection                  string  `json:"detection"`
	Source                     string  `json:"source"`
	Confidence                 string  `json:"confidence"`
}

type WeaponDropRecord struct {
	Round                      int     `json:"round"`
	Team                       string  `json:"team"`
	PlayerName                 string  `json:"player_name"`
	PlayerSteamID              uint64  `json:"player_steamid"`
	Item                       string  `json:"item"`
	Slot                       string  `json:"slot"`
	PurchaseTick               int     `json:"purchase_tick,omitempty"`
	PurchaseTimeFromRoundStart float64 `json:"purchase_time_from_round_start,omitempty"`
	PurchaseTimeAfterFreeze    float64 `json:"purchase_time_after_freeze,omitempty"`
	MoneySpent                 int     `json:"money_spent,omitempty"`
	DropTick                   int     `json:"drop_tick"`
	DropTimeFromRoundStart     float64 `json:"drop_time_from_round_start"`
	DropTimeAfterFreeze        float64 `json:"drop_time_after_freeze"`
	InBuyWindow                bool    `json:"in_buy_window"`
	RecentPurchase             bool    `json:"recent_purchase"`
	ReceiverName               string  `json:"receiver_name,omitempty"`
	ReceiverSteamID            uint64  `json:"receiver_steamid,omitempty"`
	PickupTick                 int     `json:"pickup_tick,omitempty"`
	PickupTimeFromRoundStart   float64 `json:"pickup_time_from_round_start,omitempty"`
	PickupTimeAfterFreeze      float64 `json:"pickup_time_after_freeze,omitempty"`
	Detection                  string  `json:"detection"`
	buyDropIndex               int
}

type rawPurchaseKey struct {
	SteamID uint64
	Item    string
}

type rawPurchaseEvent struct {
	Round              int
	Team               string
	BuyerName          string
	BuyerSteamID       uint64
	Tick               int
	TimeFromRoundStart float64
	TimeAfterFreeze    float64
	SawBuyerPickup     bool
}

type purchaseObservationState struct {
	Round         int
	LastMoney     int
	LastInventory map[string]int
}

type moneySpendEvidence struct {
	Round              int
	Team               string
	BuyerName          string
	BuyerSteamID       uint64
	Tick               int
	TimeFromRoundStart float64
	TimeAfterFreeze    float64
	Amount             int
	Matched            bool
	MatchedItem        string
	Action             ItemAction
}

type inferredPurchaseEvidence struct {
	Round              int
	Team               string
	BuyerName          string
	BuyerSteamID       uint64
	Item               string
	Tick               int
	TimeFromRoundStart float64
	TimeAfterFreeze    float64
	Amount             int
}

type inventoryAdditionEvidence struct {
	Round int
	Item  string
	Tick  int
	Cost  int
}

var allBuyDrops []BuyDropRecord
var allWeaponDrops []WeaponDropRecord
var recentRawPurchases map[rawPurchaseKey]rawPurchaseEvent
var pendingWeaponDrops map[string][]int
var purchaseObservation map[uint64]purchaseObservationState
var moneySpendEvidenceByPlayer map[uint64][]moneySpendEvidence
var recentInferredPurchases map[rawPurchaseKey]inferredPurchaseEvidence
var pendingInventoryAdditions map[uint64][]inventoryAdditionEvidence

func teamNameForPlayer(player *common.Player) string {
	if player == nil {
		return "Unknown"
	}
	switch player.Team {
	case common.TeamTerrorists:
		return "T"
	case common.TeamCounterTerrorists:
		return "CT"
	default:
		return "Unknown"
	}
}

func normalizeEventItemName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.TrimPrefix(name, "weapon_")
	name = strings.TrimPrefix(name, "item_")

	aliases := map[string]string{
		"kevlar": "vest", "assaultsuit": "vesthelm", "kevlarhelmet": "vesthelm",
		"defuser": "defuser", "cutters": "defuser",
		"m4a1_silencer": "m4a1_silencer", "usp_silencer": "usp_silencer",
		"fiveseven": "fn57", "hkp2000": "hkp2000", "galilar": "galilar",
	}
	if normalized, ok := aliases[name]; ok {
		return normalized
	}

	weapon := common.NewEquipment(common.MapEquipment(name))
	if weapon.Type != common.EqUnknown {
		return getEquipmentName(weapon)
	}
	return normalizeWeaponName(name)
}

func equipmentSlotFromName(item string) string {
	weapon := common.NewEquipment(common.MapEquipment(item))
	if weapon.Type != common.EqUnknown {
		return getEquipmentSlot(weapon.Type)
	}
	switch item {
	case "vest", "vesthelm", "defuser":
		return "gear"
	default:
		return "unknown"
	}
}

func rememberRawPurchase(roundNum int, player *common.Player, item string, tick int, timeFromRoundStart, timeAfterFreeze float64) {
	if player == nil || item == "" {
		return
	}
	recentRawPurchases[rawPurchaseKey{SteamID: player.SteamID64, Item: item}] = rawPurchaseEvent{
		Round: roundNum, Team: teamNameForPlayer(player), BuyerName: player.Name,
		BuyerSteamID: player.SteamID64, Tick: tick,
		TimeFromRoundStart: timeFromRoundStart, TimeAfterFreeze: timeAfterFreeze,
	}
}

func markRawPurchasePickup(player *common.Player, item string, tick int) bool {
	if player == nil || item == "" {
		return false
	}
	key := rawPurchaseKey{SteamID: player.SteamID64, Item: item}
	purchase, ok := recentRawPurchases[key]
	if !ok || tick < purchase.Tick || tick-purchase.Tick > 8 {
		return false
	}
	purchase.SawBuyerPickup = true
	recentRawPurchases[key] = purchase
	return true
}

func consumeRecentRawPurchase(player *common.Player, item string, tick int) (rawPurchaseEvent, bool) {
	if player == nil || item == "" {
		return rawPurchaseEvent{}, false
	}
	key := rawPurchaseKey{SteamID: player.SteamID64, Item: item}
	purchase, ok := recentRawPurchases[key]
	if !ok || tick < purchase.Tick || tick-purchase.Tick > 8 {
		return rawPurchaseEvent{}, false
	}
	delete(recentRawPurchases, key)
	return purchase, true
}

func appendPurchaseRecord(roundPurchases *RoundPurchaseData, player *common.Player, item string, action ItemAction, eventTime float64) {
	if roundPurchases == nil || player == nil || item == "" || shouldFilterWeapon(item) {
		return
	}
	team := teamNameForPlayer(player)
	if team == "Unknown" {
		return
	}
	var exists bool
	if team == "T" {
		_, exists = roundPurchases.T[player.Name]
	} else {
		_, exists = roundPurchases.CT[player.Name]
	}
	if !exists {
		initializePlayerInRound(player, roundPurchases)
	}
	appendPurchaseRecordByIdentity(roundPurchases, team, player.Name, item, action, eventTime)
}

func appendPurchaseRecordByIdentity(roundPurchases *RoundPurchaseData, team, playerName, item string, action ItemAction, eventTime float64) {
	if roundPurchases == nil || playerName == "" || item == "" || shouldFilterWeapon(item) {
		return
	}

	var teamMap map[string]*PlayerPurchaseData
	switch team {
	case "T":
		teamMap = roundPurchases.T
	case "CT":
		teamMap = roundPurchases.CT
	default:
		return
	}

	if teamMap[playerName] == nil {
		teamMap[playerName] = &PlayerPurchaseData{
			InitialInventory:      []string{},
			Purchases:             []PurchaseRecord{},
			FreezetimeEndGrenades: []string{},
		}
	}

	teamMap[playerName].Purchases = append(teamMap[playerName].Purchases, PurchaseRecord{
		Time: eventTime, Item: item, Slot: equipmentSlotFromName(item), Action: action,
	})
}

func replaceRecentPurchaseWithBuyDrop(roundPurchases *RoundPurchaseData, team, playerName, item string, purchaseTime float64) bool {
	if roundPurchases == nil {
		return false
	}
	var teamMap map[string]*PlayerPurchaseData
	if team == "T" {
		teamMap = roundPurchases.T
	} else if team == "CT" {
		teamMap = roundPurchases.CT
	} else {
		return false
	}
	playerData := teamMap[playerName]
	if playerData == nil {
		return false
	}
	for i := len(playerData.Purchases) - 1; i >= 0; i-- {
		record := &playerData.Purchases[i]
		if record.Item != item || record.Action != ActionPurchase {
			continue
		}
		if purchaseTime > 0 && record.Time > 0 && record.Time-purchaseTime > 1.0 {
			continue
		}
		record.Action = ActionBuyDrop
		return true
	}
	return false
}

func removePurchaseAction(roundPurchases *RoundPurchaseData, team, playerName, item string, action ItemAction, eventTime float64) bool {
	if roundPurchases == nil {
		return false
	}
	var teamMap map[string]*PlayerPurchaseData
	if team == "T" {
		teamMap = roundPurchases.T
	} else if team == "CT" {
		teamMap = roundPurchases.CT
	} else {
		return false
	}
	playerData := teamMap[playerName]
	if playerData == nil {
		return false
	}
	for i := len(playerData.Purchases) - 1; i >= 0; i-- {
		record := playerData.Purchases[i]
		if record.Item != item || record.Action != action || absFloat(record.Time-eventTime) > 0.25 {
			continue
		}
		playerData.Purchases = append(playerData.Purchases[:i], playerData.Purchases[i+1:]...)
		return true
	}
	return false
}

func absFloat(value float64) float64 {
	if value < 0 {
		return -value
	}
	return value
}

func snapshotPurchaseInventory(player *common.Player) map[string]int {
	result := make(map[string]int, 16)
	if player == nil {
		return result
	}
	for _, item := range getFinalInventory(player) {
		if item != "" {
			result[item]++
		}
	}
	return result
}

func purchasePriceForAddition(item string, previousInventory map[string]int) int {
	if shouldFilterWeapon(item) {
		return 0
	}
	// 已经有防弹衣时购买头盔，CS:GO 实际只扣头盔升级差价 350。
	if item == "vesthelm" && previousInventory["vest"] > 0 {
		return 350
	}
	return getEquipmentPrice(item)
}

func isDonateWeapon(item string) bool {
	slot := equipmentSlotFromName(item)
	return slot == "pistol" || slot == "smg" || slot == "rifle" || slot == "sniper" || slot == "heavy" || slot == "zeus"
}

func initializePurchaseObservation(player *common.Player, roundNum int) {
	if player == nil || roundNum <= 0 {
		return
	}
	purchaseObservation[player.SteamID64] = purchaseObservationState{
		Round:         roundNum,
		LastMoney:     player.Money(),
		LastInventory: snapshotPurchaseInventory(player),
	}
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func hasRecentRawPurchase(steamID uint64, item string, tick int) bool {
	purchase, ok := recentRawPurchases[rawPurchaseKey{SteamID: steamID, Item: item}]
	return ok && absInt(purchase.Tick-tick) <= 64
}

func consumeMoneySpendForCost(steamID uint64, roundNum, cost, referenceTick, maxTickDistance int, item string, action ItemAction) (moneySpendEvidence, bool) {
	if cost <= 0 {
		return moneySpendEvidence{}, false
	}
	spends := moneySpendEvidenceByPlayer[steamID]
	for i := len(spends) - 1; i >= 0; i-- {
		spend := &spends[i]
		if spend.Matched || spend.Round != roundNum || spend.Amount != cost {
			continue
		}
		if absInt(spend.Tick-referenceTick) > maxTickDistance {
			continue
		}
		spend.Matched = true
		spend.MatchedItem = item
		spend.Action = action
		matched := *spend
		moneySpendEvidenceByPlayer[steamID] = spends
		return matched, true
	}
	return moneySpendEvidence{}, false
}

func rememberInferredPurchase(spend moneySpendEvidence, item string) {
	recentInferredPurchases[rawPurchaseKey{SteamID: spend.BuyerSteamID, Item: item}] = inferredPurchaseEvidence{
		Round: spend.Round, Team: spend.Team, BuyerName: spend.BuyerName,
		BuyerSteamID: spend.BuyerSteamID, Item: item, Tick: spend.Tick,
		TimeFromRoundStart: spend.TimeFromRoundStart, TimeAfterFreeze: spend.TimeAfterFreeze,
		Amount: spend.Amount,
	}
}

func getRecentInferredPurchase(steamID uint64, item string, roundNum, tick int) (inferredPurchaseEvidence, bool) {
	purchase, ok := recentInferredPurchases[rawPurchaseKey{SteamID: steamID, Item: item}]
	if !ok || purchase.Round != roundNum || tick < purchase.Tick || tick-purchase.Tick > 2560 {
		return inferredPurchaseEvidence{}, false
	}
	return purchase, true
}

func recordInferredSelfPurchase(spend moneySpendEvidence, item string, roundPurchases *RoundPurchaseData) {
	if !hasRecentRawPurchase(spend.BuyerSteamID, item, spend.Tick) {
		appendPurchaseRecordByIdentity(roundPurchases, spend.Team, spend.BuyerName, item, ActionPurchase, spend.TimeFromRoundStart)
	}
	rememberInferredPurchase(spend, item)
}

func matchPendingAdditionWithSpend(player *common.Player, roundNum int, addition inventoryAdditionEvidence, roundPurchases *RoundPurchaseData) bool {
	spend, ok := consumeMoneySpendForCost(player.SteamID64, roundNum, addition.Cost, addition.Tick, 128, addition.Item, ActionPurchase)
	if !ok {
		return false
	}
	recordInferredSelfPurchase(spend, addition.Item, roundPurchases)
	return true
}

func observePurchaseState(player *common.Player, roundNum, tick int, timeFromRoundStart, timeAfterFreeze float64, inBuyWindow bool, roundPurchases *RoundPurchaseData) {
	if player == nil || roundNum <= 0 || !inBuyWindow {
		return
	}
	team := teamNameForPlayer(player)
	if team == "Unknown" {
		return
	}

	state, exists := purchaseObservation[player.SteamID64]
	if !exists || state.Round != roundNum {
		initializePurchaseObservation(player, roundNum)
		return
	}

	currentMoney := player.Money()
	currentInventory := snapshotPurchaseInventory(player)

	if inBuyWindow && currentMoney < state.LastMoney {
		moneySpendEvidenceByPlayer[player.SteamID64] = append(moneySpendEvidenceByPlayer[player.SteamID64], moneySpendEvidence{
			Round: roundNum, Team: team, BuyerName: player.Name, BuyerSteamID: player.SteamID64,
			Tick: tick, TimeFromRoundStart: timeFromRoundStart, TimeAfterFreeze: timeAfterFreeze,
			Amount: state.LastMoney - currentMoney,
		})

		// 某些Demo的库存属性会比金钱早更新一帧。新扣款到达后，再尝试匹配此前暂存的库存新增。
		pending := pendingInventoryAdditions[player.SteamID64]
		kept := pending[:0]
		for _, addition := range pending {
			if addition.Round != roundNum || tick-addition.Tick > 128 {
				continue
			}
			if !matchPendingAdditionWithSpend(player, roundNum, addition, roundPurchases) {
				kept = append(kept, addition)
			}
		}
		pendingInventoryAdditions[player.SteamID64] = kept
	}

	if inBuyWindow {
		for item, currentCount := range currentInventory {
			added := currentCount - state.LastInventory[item]
			for i := 0; i < added; i++ {
				cost := purchasePriceForAddition(item, state.LastInventory)
				addition := inventoryAdditionEvidence{Round: roundNum, Item: item, Tick: tick, Cost: cost}
				if cost <= 0 || !matchPendingAdditionWithSpend(player, roundNum, addition, roundPurchases) {
					pendingInventoryAdditions[player.SteamID64] = append(pendingInventoryAdditions[player.SteamID64], addition)
				}
			}
		}
	}

	state.LastMoney = currentMoney
	state.LastInventory = currentInventory
	purchaseObservation[player.SteamID64] = state
}

func weaponDropPendingKey(team, item string) string {
	return team + "\x00" + item
}

func recordRawWeaponDrop(roundNum int, player *common.Player, item string, tick int, timeFromRoundStart, timeAfterFreeze float64, inBuyWindow bool) {
	if player == nil || item == "" || shouldFilterWeapon(item) || equipmentSlotFromName(item) == "grenade" {
		return
	}

	purchase, recentPurchase := consumeRecentRawPurchase(player, item, tick)
	detection := "item_remove"
	buyDropIndex := -1
	if recentPurchase {
		if purchase.SawBuyerPickup {
			detection = "purchase_then_drop"
		} else {
			detection = "direct_buy_drop_candidate"
			allBuyDrops = append(allBuyDrops, BuyDropRecord{
				Round: roundNum, Team: teamNameForPlayer(player), BuyerName: player.Name,
				BuyerSteamID: player.SteamID64, Item: item, Slot: equipmentSlotFromName(item),
				PurchaseTick: purchase.Tick, PurchaseTimeFromRoundStart: purchase.TimeFromRoundStart,
				PurchaseTimeAfterFreeze: purchase.TimeAfterFreeze,
				DropTick:                tick, DropTimeFromRoundStart: timeFromRoundStart,
				DropTimeAfterFreeze: timeAfterFreeze, Detection: detection,
				Source: "item_purchase+item_remove", Confidence: "medium",
			})
			buyDropIndex = len(allBuyDrops) - 1
		}
	} else if inBuyWindow && isDonateWeapon(item) {
		// HLTV Demo 可能没有 item_purchase。若玩家在 item_remove 附近恰好扣除了
		// 该武器的完整价格，并且这笔扣款尚未被自己的库存新增消费，则可高可信
		// 认定为购买菜单直接给队友购买/丢出。
		price := getEquipmentPrice(item)
		if spend, ok := consumeMoneySpendForCost(player.SteamID64, roundNum, price, tick, 64, item, ActionBuyDrop); ok {
			recentPurchase = true
			detection = "right_click_buy_drop"
			if !replaceRecentPurchaseWithBuyDrop(currentRoundPurchases, spend.Team, spend.BuyerName, item, spend.TimeFromRoundStart) {
				appendPurchaseRecordByIdentity(currentRoundPurchases, spend.Team, spend.BuyerName, item, ActionBuyDrop, spend.TimeFromRoundStart)
			}
			allBuyDrops = append(allBuyDrops, BuyDropRecord{
				Round: roundNum, Team: spend.Team, BuyerName: spend.BuyerName,
				BuyerSteamID: spend.BuyerSteamID, Item: item, Slot: equipmentSlotFromName(item),
				PurchaseTick: spend.Tick, PurchaseTimeFromRoundStart: spend.TimeFromRoundStart,
				PurchaseTimeAfterFreeze: spend.TimeAfterFreeze, MoneySpent: spend.Amount,
				DropTick: tick, DropTimeFromRoundStart: timeFromRoundStart,
				DropTimeAfterFreeze: timeAfterFreeze,
				Detection:           detection, Source: "money+item_remove", Confidence: "medium",
			})
			buyDropIndex = len(allBuyDrops) - 1
		}
	}

	record := WeaponDropRecord{
		Round: roundNum, Team: teamNameForPlayer(player), PlayerName: player.Name,
		PlayerSteamID: player.SteamID64, Item: item, Slot: equipmentSlotFromName(item),
		PurchaseTick: 0,
		DropTick:     tick, DropTimeFromRoundStart: timeFromRoundStart,
		DropTimeAfterFreeze: timeAfterFreeze, InBuyWindow: inBuyWindow,
		RecentPurchase: recentPurchase, Detection: detection, buyDropIndex: buyDropIndex,
	}
	if buyDropIndex >= 0 && buyDropIndex < len(allBuyDrops) {
		buyDrop := allBuyDrops[buyDropIndex]
		record.PurchaseTick = buyDrop.PurchaseTick
		record.PurchaseTimeFromRoundStart = buyDrop.PurchaseTimeFromRoundStart
		record.PurchaseTimeAfterFreeze = buyDrop.PurchaseTimeAfterFreeze
		record.MoneySpent = buyDrop.MoneySpent
	}
	allWeaponDrops = append(allWeaponDrops, record)
	key := weaponDropPendingKey(record.Team, item)
	pendingWeaponDrops[key] = append(pendingWeaponDrops[key], len(allWeaponDrops)-1)
}

func consumeTeamMoneySpendForItem(team string, receiverSteamID uint64, item string, roundNum, tick, maxTickDistance int) (moneySpendEvidence, bool) {
	price := getEquipmentPrice(item)
	if price <= 0 {
		return moneySpendEvidence{}, false
	}

	bestSteamID := uint64(0)
	bestIndex := -1
	bestDistance := maxTickDistance + 1
	for steamID, spends := range moneySpendEvidenceByPlayer {
		if steamID == receiverSteamID {
			continue
		}
		for i := len(spends) - 1; i >= 0; i-- {
			spend := spends[i]
			if spend.Matched || spend.Round != roundNum || spend.Team != team || spend.Amount != price {
				continue
			}
			distance := absInt(spend.Tick - tick)
			if distance > maxTickDistance || distance >= bestDistance {
				continue
			}
			bestSteamID = steamID
			bestIndex = i
			bestDistance = distance
		}
	}

	if bestIndex < 0 {
		return moneySpendEvidence{}, false
	}
	spends := moneySpendEvidenceByPlayer[bestSteamID]
	spends[bestIndex].Matched = true
	spends[bestIndex].MatchedItem = item
	spends[bestIndex].Action = ActionBuyDrop
	matched := spends[bestIndex]
	moneySpendEvidenceByPlayer[bestSteamID] = spends
	return matched, true
}

func recordRawWeaponPickup(player *common.Player, item string, roundNum, tick int, timeFromRoundStart, timeAfterFreeze float64) (wasPurchase bool, matchedDrop bool) {
	if player == nil || item == "" {
		return false, false
	}
	if markRawPurchasePickup(player, item, tick) {
		return true, false
	}

	key := weaponDropPendingKey(teamNameForPlayer(player), item)
	indices := pendingWeaponDrops[key]
	for pos := len(indices) - 1; pos >= 0; pos-- {
		index := indices[pos]
		if index < 0 || index >= len(allWeaponDrops) {
			continue
		}
		record := &allWeaponDrops[index]
		if record.ReceiverSteamID != 0 || record.PlayerSteamID == player.SteamID64 || tick < record.DropTick {
			continue
		}
		// 超过5秒的同名武器不再自动关联，避免把远处的旧丢枪配给新拾取。
		if tick-record.DropTick > 640 {
			break
		}
		record.ReceiverName = player.Name
		record.ReceiverSteamID = player.SteamID64
		record.PickupTick = tick
		record.PickupTimeFromRoundStart = timeFromRoundStart
		record.PickupTimeAfterFreeze = timeAfterFreeze
		if record.buyDropIndex >= 0 && record.buyDropIndex < len(allBuyDrops) {
			buyDrop := &allBuyDrops[record.buyDropIndex]
			buyDrop.ReceiverName = player.Name
			buyDrop.ReceiverSteamID = player.SteamID64
			buyDrop.PickupTick = tick
			buyDrop.PickupTimeFromRoundStart = timeFromRoundStart
			buyDrop.PickupTimeAfterFreeze = timeAfterFreeze
		} else if record.InBuyWindow && isDonateWeapon(item) {
			// HLTV Demo 不提供 donated 标志。按资金账判断：购买阶段发生枪械转移，
			// 且转出方在附近存在尚未被自购库存匹配的完整价格扣款。
			// 已经被买家库存消费的款项不可重复解释为右键赠枪。
			spend, ok := consumeMoneySpendForCost(record.PlayerSteamID, record.Round, getEquipmentPrice(item), record.DropTick, 64, item, ActionBuyDrop)
			if ok {
				// item_remove 到达时金钱属性可能还没更新；到队友真正拾取时再次匹配。
				// 如果能对上完整武器价格，则升级为高可信右键购买，而不是普通转移。
				removePurchaseAction(currentRoundPurchases, record.Team, record.PlayerName, item, ActionDrop, record.DropTimeFromRoundStart)
				if !replaceRecentPurchaseWithBuyDrop(currentRoundPurchases, spend.Team, spend.BuyerName, item, spend.TimeFromRoundStart) {
					appendPurchaseRecordByIdentity(currentRoundPurchases, spend.Team, spend.BuyerName, item, ActionBuyDrop, spend.TimeFromRoundStart)
				}
				allBuyDrops = append(allBuyDrops, BuyDropRecord{
					Round: record.Round, Team: spend.Team, BuyerName: spend.BuyerName,
					BuyerSteamID: spend.BuyerSteamID, Item: item, Slot: record.Slot,
					PurchaseTick: spend.Tick, PurchaseTimeFromRoundStart: spend.TimeFromRoundStart,
					PurchaseTimeAfterFreeze: spend.TimeAfterFreeze, MoneySpent: spend.Amount,
					DropTick: record.DropTick, DropTimeFromRoundStart: record.DropTimeFromRoundStart,
					DropTimeAfterFreeze: record.DropTimeAfterFreeze,
					ReceiverName:        player.Name, ReceiverSteamID: player.SteamID64,
					PickupTick: tick, PickupTimeFromRoundStart: timeFromRoundStart,
					PickupTimeAfterFreeze: timeAfterFreeze,
					Detection:             "right_click_buy_drop", Source: "money+item_remove+item_pickup", Confidence: "medium",
				})
				record.buyDropIndex = len(allBuyDrops) - 1
				record.RecentPurchase = true
				record.Detection = "right_click_buy_drop"
				record.PurchaseTick = spend.Tick
				record.PurchaseTimeFromRoundStart = spend.TimeFromRoundStart
				record.PurchaseTimeAfterFreeze = spend.TimeAfterFreeze
				record.MoneySpent = spend.Amount
			}
		}
		return false, true
	}

	// 有些“直接买给队友”的Demo不会给买家产生 item_remove：
	// item_purchase 后直接由队友 item_pickup。仅在极短时间、同队、买家自己
	// 从未拾取该武器时才进行回退关联。
	var candidateKey rawPurchaseKey
	var candidate rawPurchaseEvent
	foundCandidate := false
	for purchaseKey, purchase := range recentRawPurchases {
		if purchaseKey.Item != item || purchase.BuyerSteamID == player.SteamID64 || purchase.Team != teamNameForPlayer(player) {
			continue
		}
		if purchase.SawBuyerPickup || tick < purchase.Tick || tick-purchase.Tick > 8 {
			continue
		}
		if !foundCandidate || purchase.Tick > candidate.Tick {
			candidateKey = purchaseKey
			candidate = purchase
			foundCandidate = true
		}
	}
	if foundCandidate {
		replaceRecentPurchaseWithBuyDrop(currentRoundPurchases, candidate.Team, candidate.BuyerName, item, candidate.TimeFromRoundStart)
		buyDrop := BuyDropRecord{
			Round: candidate.Round, Team: candidate.Team, BuyerName: candidate.BuyerName,
			BuyerSteamID: candidate.BuyerSteamID, Item: item, Slot: equipmentSlotFromName(item),
			PurchaseTick: candidate.Tick, PurchaseTimeFromRoundStart: candidate.TimeFromRoundStart,
			PurchaseTimeAfterFreeze: candidate.TimeAfterFreeze,
			DropTick:                candidate.Tick, DropTimeFromRoundStart: candidate.TimeFromRoundStart,
			DropTimeAfterFreeze: candidate.TimeAfterFreeze,
			ReceiverName:        player.Name, ReceiverSteamID: player.SteamID64, PickupTick: tick,
			PickupTimeFromRoundStart: timeFromRoundStart, PickupTimeAfterFreeze: timeAfterFreeze,
			Detection: "direct_buy_drop_no_item_remove",
			Source:    "item_purchase+item_pickup", Confidence: "medium",
		}
		allBuyDrops = append(allBuyDrops, buyDrop)
		allWeaponDrops = append(allWeaponDrops, WeaponDropRecord{
			Round: candidate.Round, Team: candidate.Team, PlayerName: candidate.BuyerName,
			PlayerSteamID: candidate.BuyerSteamID, Item: item, Slot: equipmentSlotFromName(item),
			PurchaseTick: candidate.Tick, PurchaseTimeFromRoundStart: candidate.TimeFromRoundStart,
			PurchaseTimeAfterFreeze: candidate.TimeAfterFreeze,
			DropTick:                candidate.Tick, DropTimeFromRoundStart: candidate.TimeFromRoundStart,
			DropTimeAfterFreeze: candidate.TimeAfterFreeze, InBuyWindow: true, RecentPurchase: true,
			ReceiverName: player.Name, ReceiverSteamID: player.SteamID64, PickupTick: tick,
			PickupTimeFromRoundStart: timeFromRoundStart, PickupTimeAfterFreeze: timeAfterFreeze,
			Detection: "direct_buy_drop_no_item_remove", buyDropIndex: len(allBuyDrops) - 1,
		})
		delete(recentRawPurchases, candidateKey)
		return false, true
	}

	// HLTV Demo 没有 item_purchase / item_remove 时，右键购买仍会体现为：
	// 某个同队玩家扣除完整武器价格，随后另一名队友直接 item_pickup。
	if isDonateWeapon(item) {
		spend, ok := consumeTeamMoneySpendForItem(teamNameForPlayer(player), player.SteamID64, item, roundNum, tick, 96)
		if !ok {
			return false, false
		}
		appendPurchaseRecordByIdentity(currentRoundPurchases, spend.Team, spend.BuyerName, item, ActionBuyDrop, spend.TimeFromRoundStart)
		buyDrop := BuyDropRecord{
			Round: spend.Round, Team: spend.Team, BuyerName: spend.BuyerName,
			BuyerSteamID: spend.BuyerSteamID, Item: item, Slot: equipmentSlotFromName(item),
			PurchaseTick: spend.Tick, PurchaseTimeFromRoundStart: spend.TimeFromRoundStart,
			PurchaseTimeAfterFreeze: spend.TimeAfterFreeze, MoneySpent: spend.Amount,
			DropTick: spend.Tick, DropTimeFromRoundStart: spend.TimeFromRoundStart,
			DropTimeAfterFreeze: spend.TimeAfterFreeze,
			ReceiverName:        player.Name, ReceiverSteamID: player.SteamID64, PickupTick: tick,
			PickupTimeFromRoundStart: timeFromRoundStart, PickupTimeAfterFreeze: timeAfterFreeze,
			Detection: "right_click_buy_drop_no_item_remove",
			Source:    "money+item_pickup", Confidence: "medium",
		}
		allBuyDrops = append(allBuyDrops, buyDrop)
		allWeaponDrops = append(allWeaponDrops, WeaponDropRecord{
			Round: spend.Round, Team: spend.Team, PlayerName: spend.BuyerName,
			PlayerSteamID: spend.BuyerSteamID, Item: item, Slot: equipmentSlotFromName(item),
			PurchaseTick: spend.Tick, PurchaseTimeFromRoundStart: spend.TimeFromRoundStart,
			PurchaseTimeAfterFreeze: spend.TimeAfterFreeze, MoneySpent: spend.Amount,
			DropTick: spend.Tick, DropTimeFromRoundStart: spend.TimeFromRoundStart,
			DropTimeAfterFreeze: spend.TimeAfterFreeze, InBuyWindow: true, RecentPurchase: true,
			ReceiverName: player.Name, ReceiverSteamID: player.SteamID64, PickupTick: tick,
			PickupTimeFromRoundStart: timeFromRoundStart, PickupTimeAfterFreeze: timeAfterFreeze,
			Detection: "right_click_buy_drop_no_item_remove", buyDropIndex: len(allBuyDrops) - 1,
		})
		return false, true
	}
	return false, false
}

func saveBuyDropData() error {
	outputFile := filepath.Join(outputBaseDir, "buy_drops.json")
	data, err := json.MarshalIndent(allBuyDrops, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}
	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}
	return nil
}

func saveItemRemovalData() error {
	outputFile := filepath.Join(outputBaseDir, "item_removals.json")
	data, err := json.MarshalIndent(allWeaponDrops, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}
	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}
	return nil
}

func saveWeaponTransferData() error {
	transfers := make([]WeaponDropRecord, 0, len(allWeaponDrops))
	for _, record := range allWeaponDrops {
		if record.ReceiverSteamID != 0 {
			transfers = append(transfers, record)
		}
	}

	outputFile := filepath.Join(outputBaseDir, "weapon_transfers.json")
	data, err := json.MarshalIndent(transfers, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}
	if err := os.WriteFile(outputFile, data, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}
	return nil
}

func countWeaponTransfers() int {
	count := 0
	for _, record := range allWeaponDrops {
		if record.ReceiverSteamID != 0 {
			count++
		}
	}
	return count
}

// 改进的WeaponTracker
type WeaponTracker struct {
	seenWeapons    map[int64]bool   // 记录见过的所有武器UniqueID
	droppedWeapons map[int64]uint64 // 记录被丢弃武器及其前任拥有者
}

func NewWeaponTracker() *WeaponTracker {
	return &WeaponTracker{
		seenWeapons:    make(map[int64]bool, 100),
		droppedWeapons: make(map[int64]uint64, 50),
	}
}

// IsNewWeapon 判断是否为新武器（从未见过的UniqueID）
func (wt *WeaponTracker) IsNewWeapon(weapon *common.Equipment) bool {
	if weapon == nil {
		return false
	}
	weaponID := weapon.UniqueID()

	// 检查是否见过这个武器
	if wt.seenWeapons[weaponID] {
		return false
	}

	// 标记为已见过
	wt.seenWeapons[weaponID] = true
	return true
}

func (wt *WeaponTracker) HasSeenWeapon(weapon *common.Equipment) bool {
	if weapon == nil {
		return false
	}
	return wt.seenWeapons[weapon.UniqueID()]
}

func (wt *WeaponTracker) RegisterExistingWeapon(weapon *common.Equipment) {
	if weapon == nil {
		return
	}
	wt.seenWeapons[weapon.UniqueID()] = true
}

// RegisterDrop 记录武器被丢弃
func (wt *WeaponTracker) RegisterDrop(weapon *common.Equipment, playerSteamID uint64) {
	if weapon == nil {
		return
	}
	weaponID := weapon.UniqueID()
	wt.seenWeapons[weaponID] = true
	wt.droppedWeapons[weaponID] = playerSteamID
}

// IsPickupFromGround 判断是否为捡起地上的武器
func (wt *WeaponTracker) IsPickupFromGround(weapon *common.Equipment, playerSteamID uint64) bool {
	if weapon == nil {
		return false
	}
	weaponID := weapon.UniqueID()

	// 必须在dropped列表中
	prevOwner, isDropped := wt.droppedWeapons[weaponID]
	if !isDropped {
		return false
	}

	// 不能是捡自己丢的
	if prevOwner == playerSteamID {
		return false
	}

	// 捡起后从dropped列表移除
	delete(wt.droppedWeapons, weaponID)
	return true
}

// 判断是否为手榴弹
func isGrenadeType(eqType common.EquipmentType) bool {
	switch eqType {
	case common.EqFlash, common.EqSmoke, common.EqHE,
		common.EqMolotov, common.EqIncendiary, common.EqDecoy:
		return true
	}
	return false
}

// 计算玩家持有的某类手榴弹数量
func countGrenadeType(player *common.Player, eqType common.EquipmentType) int {
	if player == nil {
		return 0
	}
	count := 0
	for _, weapon := range player.Weapons() {
		if weapon != nil && weapon.Type == eqType {
			count++
		}
	}
	return count
}

type MoneyData struct {
	RoundMoney map[string]map[string]map[string]int `json:"-"`
}

var allMoneyData = &MoneyData{
	RoundMoney: make(map[string]map[string]map[string]int, 30),
}

var rawMoneyData = &MoneyData{
	RoundMoney: make(map[string]map[string]map[string]int, 30),
}

var equipmentPrices = map[string]int{
	"ak47": 2700, "m4a1": 3100, "m4a1_silencer": 2900, "awp": 4750,
	"famas": 2050, "galilar": 1800, "ssg08": 1700, "aug": 3300,
	"sg556": 3000, "scar20": 5000, "g3sg1": 5000,
	"mp9": 1250, "mac10": 1050, "ump45": 1200, "p90": 2350,
	"bizon": 1400, "mp7": 1500, "mp5sd": 1500,
	"nova": 1050, "xm1014": 2000, "mag7": 1300, "sawedoff": 1100,
	"m249": 5200, "negev": 1700,
	"deagle": 700, "p250": 300, "tec9": 500, "fn57": 500,
	"cz75a": 500, "elite": 300, "revolver": 600, "hkp2000": 200,
	"usp_silencer": 200, "glock": 200,
	"smokegrenade": 300, "flashbang": 200, "hegrenade": 300,
	"molotov": 400, "incgrenade": 600, "decoy": 50,
	"vest": 650, "vesthelm": 1000, "defuser": 400, "taser": 200,
}

func recordPlayerStartMoney(player *common.Player, roundNum int) {
	if player == nil {
		return
	}
	recordPlayerMoney(allMoneyData, player, roundNum)
	recordPlayerMoney(rawMoneyData, player, roundNum)
}

func recordPlayerMoney(data *MoneyData, player *common.Player, roundNum int) {
	if data == nil || player == nil {
		return
	}

	roundKey := fmt.Sprintf("round%d", roundNum)

	if data.RoundMoney[roundKey] == nil {
		data.RoundMoney[roundKey] = map[string]map[string]int{
			"T":  make(map[string]int, 5),
			"CT": make(map[string]int, 5),
		}
	}

	var teamKey string
	switch player.Team {
	case common.TeamTerrorists:
		teamKey = "T"
	case common.TeamCounterTerrorists:
		teamKey = "CT"
	default:
		return
	}

	data.RoundMoney[roundKey][teamKey][player.Name] = player.Money()
}

func adjustMoneyForInitialInventory(roundPurchases *RoundPurchaseData, roundNum int) {
	roundKey := fmt.Sprintf("round%d", roundNum)

	if allMoneyData.RoundMoney[roundKey] == nil {
		return
	}

	for _, teamKey := range []string{"T", "CT"} {
		moneyMap, ok := allMoneyData.RoundMoney[roundKey][teamKey]
		if !ok {
			continue
		}

		var teamData map[string]*PlayerPurchaseData
		if teamKey == "T" {
			teamData = roundPurchases.T
		} else {
			teamData = roundPurchases.CT
		}

		for playerName, originalMoney := range moneyMap {
			playerData, exists := teamData[playerName]
			if !exists {
				continue
			}

			initialCost := calculateInventoryCostWithFilter(playerData.InitialInventory)
			purchaseCost := getPurchaseCost(playerData.Purchases)
			totalRequired := initialCost + purchaseCost

			if originalMoney < totalRequired {
				allMoneyData.RoundMoney[roundKey][teamKey][playerName] = totalRequired
			}
		}
	}
}

func getPurchaseCost(purchases []PurchaseRecord) int {
	cost := 0
	for _, record := range purchases {
		if (record.Action == ActionPurchase || record.Action == ActionBuyDrop) && !shouldFilterWeapon(record.Item) {
			cost += getEquipmentPrice(record.Item)
		}
	}
	return cost
}

func getEquipmentPrice(itemName string) int {
	if price, ok := equipmentPrices[itemName]; ok {
		return price
	}
	return 0
}

func calculateInventoryCostWithFilter(inventory []string) int {
	totalCost := 0
	for _, item := range inventory {
		if !shouldFilterWeapon(item) {
			totalCost += getEquipmentPrice(item)
		}
	}
	return totalCost
}

func saveMoneyData() error {
	return saveMoneyDataFile(filepath.Join(outputBaseDir, "money.json"), allMoneyData)
}

func saveRawMoneyData() error {
	return saveMoneyDataFile(filepath.Join(outputBaseDir, "money_raw.json"), rawMoneyData)
}

func saveMoneyDataFile(outputFile string, moneyData *MoneyData) error {
	os.MkdirAll(outputBaseDir, 0755)
	if moneyData == nil {
		return fmt.Errorf("金钱数据为空")
	}

	roundNums := make([]int, 0, len(moneyData.RoundMoney))
	for key := range moneyData.RoundMoney {
		var num int
		fmt.Sscanf(key, "round%d", &num)
		roundNums = append(roundNums, num)
	}
	sort.Ints(roundNums)

	orderedData := make(map[string]map[string]map[string]int, len(roundNums))
	for _, num := range roundNums {
		key := fmt.Sprintf("round%d", num)
		orderedData[key] = moneyData.RoundMoney[key]
	}

	jsonData, err := json.MarshalIndent(orderedData, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}

	if err := os.WriteFile(outputFile, jsonData, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}

	ilog.InfoLogger.Printf("金钱数据已保存到: %s", outputFile)
	return nil
}

func getEquipmentSlot(eqType common.EquipmentType) string {
	switch eqType {
	case common.EqP2000, common.EqGlock, common.EqP250, common.EqDeagle,
		common.EqFiveSeven, common.EqTec9, common.EqCZ, common.EqUSP,
		common.EqRevolver, common.EqDualBerettas:
		return "pistol"
	case common.EqMP7, common.EqMP9, common.EqMP5, common.EqUMP,
		common.EqP90, common.EqBizon, common.EqMac10:
		return "smg"
	case common.EqAK47, common.EqM4A4, common.EqM4A1, common.EqGalil,
		common.EqFamas, common.EqAUG, common.EqSG556:
		return "rifle"
	case common.EqAWP, common.EqScout, common.EqScar20, common.EqG3SG1:
		return "sniper"
	case common.EqXM1014, common.EqMag7, common.EqSawedOff, common.EqNova,
		common.EqM249, common.EqNegev:
		return "heavy"
	case common.EqFlash, common.EqSmoke, common.EqHE,
		common.EqMolotov, common.EqIncendiary, common.EqDecoy:
		return "grenade"
	case common.EqKevlar, common.EqHelmet, common.EqDefuseKit:
		return "gear"
	case common.EqZeus:
		return "zeus"
	case common.EqKnife, common.EqWorld:
		return "knife"
	default:
		return "unknown"
	}
}

func getEquipmentName(weapon *common.Equipment) string {
	if weapon == nil {
		return ""
	}

	nameMap := map[common.EquipmentType]string{
		common.EqGlock: "glock", common.EqP2000: "hkp2000", common.EqUSP: "usp_silencer",
		common.EqP250: "p250", common.EqDeagle: "deagle", common.EqFiveSeven: "fn57",
		common.EqTec9: "tec9", common.EqCZ: "cz75a", common.EqRevolver: "revolver",
		common.EqDualBerettas: "elite",
		common.EqMP7:          "mp7", common.EqMP9: "mp9", common.EqMP5: "mp5sd",
		common.EqUMP: "ump45", common.EqP90: "p90", common.EqBizon: "bizon",
		common.EqMac10: "mac10",
		common.EqAK47:  "ak47", common.EqM4A4: "m4a1", common.EqM4A1: "m4a1_silencer",
		common.EqGalil: "galilar", common.EqFamas: "famas", common.EqAUG: "aug",
		common.EqSG556: "sg556",
		common.EqAWP:   "awp", common.EqScout: "ssg08", common.EqScar20: "scar20",
		common.EqG3SG1:  "g3sg1",
		common.EqXM1014: "xm1014", common.EqMag7: "mag7", common.EqSawedOff: "sawedoff",
		common.EqNova: "nova",
		common.EqM249: "m249", common.EqNegev: "negev",
		common.EqFlash: "flashbang", common.EqSmoke: "smokegrenade", common.EqHE: "hegrenade",
		common.EqMolotov: "molotov", common.EqIncendiary: "incgrenade", common.EqDecoy: "decoy",
		common.EqKevlar: "vest", common.EqHelmet: "vesthelm", common.EqDefuseKit: "defuser",
		common.EqZeus: "taser", common.EqBomb: "c4", common.EqKnife: "knife",
	}

	if name, ok := nameMap[weapon.Type]; ok {
		return name
	}

	return normalizeWeaponName(weapon.String())
}

func normalizeWeaponName(name string) string {
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, "-", "")
	name = strings.ReplaceAll(name, " ", "")

	replacements := map[string]string{
		"ak47": "ak47", "m4a4": "m4a1", "m4a1s": "m4a1_silencer",
		"usps": "usp_silencer", "glock18": "glock", "deserteagle": "deagle",
		"ssg08": "ssg08", "kevlar": "vest", "kevlar+helmet": "vesthelm",
		"defusekit": "defuser", "flashbang": "flashbang",
		"smokegrenade": "smokegrenade", "hegrenade": "hegrenade",
	}

	if normalized, ok := replacements[name]; ok {
		return normalized
	}

	return name
}

func shouldFilterWeapon(weaponName string) bool {
	filtered := map[string]bool{
		"glock": true, "hkp2000": true, "usp_silencer": true,
		"knife": true, "c4": true,
	}
	return filtered[weaponName]
}

func shouldFilterFromInventory(weaponName string) bool {
	return weaponName == "knife" || weaponName == "c4"
}

func isPrimaryWeapon(weaponName string) bool {
	primaryWeapons := map[string]bool{
		"ak47": true, "m4a1": true, "m4a1_silencer": true, "galilar": true,
		"famas": true, "aug": true, "sg556": true,
		"awp": true, "ssg08": true, "scar20": true, "g3sg1": true,
		"mp9": true, "mac10": true, "mp7": true, "ump45": true,
		"p90": true, "bizon": true, "mp5sd": true,
		"nova": true, "xm1014": true, "mag7": true, "sawedoff": true,
		"m249": true, "negev": true,
	}
	return primaryWeapons[weaponName]
}

func getFullInventory(player *common.Player) []string {
	if player == nil {
		return []string{}
	}

	inventory := []string{}
	weaponsSeen := make(map[string]bool, 10)

	for _, weapon := range player.Weapons() {
		if weapon == nil {
			continue
		}

		weaponName := getEquipmentName(weapon)
		if weaponName != "" && !weaponsSeen[weaponName] {
			inventory = append(inventory, weaponName)
			weaponsSeen[weaponName] = true
		}
	}

	if player.HasHelmet() {
		if !weaponsSeen["vesthelm"] {
			inventory = append(inventory, "vesthelm")
			weaponsSeen["vesthelm"] = true
		}
	} else if player.Armor() > 0 {
		if !weaponsSeen["vest"] {
			inventory = append(inventory, "vest")
			weaponsSeen["vest"] = true
		}
	}

	if player.HasDefuseKit() && !weaponsSeen["defuser"] {
		inventory = append(inventory, "defuser")
	}

	return inventory
}

func getFinalInventory(player *common.Player) []string {
	if player == nil {
		return []string{}
	}

	inventory := []string{}
	weaponsSeen := make(map[string]int, 10)

	for _, weapon := range player.Weapons() {
		if weapon == nil {
			continue
		}

		weaponName := getEquipmentName(weapon)
		if weaponName == "" || shouldFilterFromInventory(weaponName) {
			continue
		}

		// 闪光弹允许最多2个
		if weaponName == "flashbang" {
			if weaponsSeen["flashbang"] < 2 {
				inventory = append(inventory, weaponName)
				weaponsSeen["flashbang"]++
			}
		} else {
			// 其他武器去重
			if weaponsSeen[weaponName] == 0 {
				inventory = append(inventory, weaponName)
				weaponsSeen[weaponName] = 1
			}
		}
	}

	// 护甲检查
	if player.HasHelmet() {
		if weaponsSeen["vesthelm"] == 0 {
			inventory = append(inventory, "vesthelm")
			weaponsSeen["vesthelm"] = 1
		}
	} else if player.Armor() > 0 {
		if weaponsSeen["vest"] == 0 {
			inventory = append(inventory, "vest")
			weaponsSeen["vest"] = 1
		}
	}

	// 拆弹器
	if player.HasDefuseKit() && weaponsSeen["defuser"] == 0 {
		inventory = append(inventory, "defuser")
	}

	return inventory
}

func optimizeInitialInventory(playerData *PlayerPurchaseData) []string {
	secondaryPistols := map[string]bool{
		"p250": true, "deagle": true, "fn57": true, "tec9": true,
		"cz75a": true, "revolver": true, "elite": true,
	}

	primaryWeaponCount := 0

	for _, item := range playerData.InitialInventory {
		if isPrimaryWeapon(item) {
			primaryWeaponCount++
		}
	}

	for _, record := range playerData.Purchases {
		if !isPrimaryWeapon(record.Item) {
			continue
		}

		switch record.Action {
		case ActionPurchase, ActionPickup:
			primaryWeaponCount++
		case ActionDrop:
			primaryWeaponCount--
		}
	}

	shouldRemoveSecondary := primaryWeaponCount >= 1

	optimized := make([]string, 0, len(playerData.InitialInventory))
	for _, item := range playerData.InitialInventory {
		if shouldRemoveSecondary && secondaryPistols[item] {
			continue
		}
		optimized = append(optimized, item)
	}

	return optimized
}

func savePurchaseData(data AllRoundsPurchaseData) error {
	if err := savePurchaseDataRaw(data); err != nil {
		return err
	}

	return savePurchaseDataOptimized(data)
}

func savePurchaseDataRaw(data AllRoundsPurchaseData) error {
	outputFile := filepath.Join(outputBaseDir, "purchases_raw.json")
	os.MkdirAll(outputBaseDir, 0755)

	orderedData := orderRoundData(data)

	jsonData, err := json.MarshalIndent(orderedData, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}

	if err := os.WriteFile(outputFile, jsonData, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}

	ilog.InfoLogger.Printf("原始购买数据已保存到: %s", outputFile)
	return nil
}

func savePurchaseDataOptimized(data AllRoundsPurchaseData) error {
	outputFile := filepath.Join(outputBaseDir, "purchases.json")

	if recordMode == "late_start" {
		return savePurchaseDataSimplified(data)
	}

	orderedData := make(map[string]*RoundPurchaseData)
	roundNums := extractAndSortRounds(data)

	for _, num := range roundNums {
		key := fmt.Sprintf("round%d", num)

		optimizedRound := &RoundPurchaseData{
			T:  make(map[string]*PlayerPurchaseData, len(data[key].T)),
			CT: make(map[string]*PlayerPurchaseData, len(data[key].CT)),
		}

		for teamKey, sourceTeam := range map[string]map[string]*PlayerPurchaseData{
			"T":  data[key].T,
			"CT": data[key].CT,
		} {
			var targetTeam map[string]*PlayerPurchaseData
			if teamKey == "T" {
				targetTeam = optimizedRound.T
			} else {
				targetTeam = optimizedRound.CT
			}

			for playerName, playerData := range sourceTeam {
				targetTeam[playerName] = &PlayerPurchaseData{
					InitialInventory:      optimizeInitialInventory(playerData),
					Purchases:             playerData.Purchases,
					FreezetimeEndGrenades: playerData.FreezetimeEndGrenades,
				}
			}
		}

		orderedData[key] = optimizedRound
	}

	jsonData, err := json.MarshalIndent(orderedData, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}

	if err := os.WriteFile(outputFile, jsonData, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}

	return nil
}

func savePurchaseDataSimplified(data AllRoundsPurchaseData) error {
	outputFile := filepath.Join(outputBaseDir, "purchases.json")

	simplified := make(map[string]map[string]map[string][]string)

	roundNums := extractAndSortRounds(data)
	for _, num := range roundNums {
		key := fmt.Sprintf("round%d", num)
		simplified[key] = map[string]map[string][]string{
			"T":  make(map[string][]string),
			"CT": make(map[string][]string),
		}

		for playerName, playerData := range data[key].T {
			simplified[key]["T"][playerName] = playerData.InitialInventory
		}

		for playerName, playerData := range data[key].CT {
			simplified[key]["CT"][playerName] = playerData.InitialInventory
		}
	}

	jsonData, err := json.MarshalIndent(simplified, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化失败: %w", err)
	}

	if err := os.WriteFile(outputFile, jsonData, 0644); err != nil {
		return fmt.Errorf("写入文件失败: %w", err)
	}

	ilog.InfoLogger.Printf("购买数据已保存: %s", outputFile)
	return nil
}

func extractAndSortRounds(data AllRoundsPurchaseData) []int {
	roundNums := make([]int, 0, len(data))
	for key := range data {
		var num int
		fmt.Sscanf(key, "round%d", &num)
		roundNums = append(roundNums, num)
	}
	sort.Ints(roundNums)
	return roundNums
}

func orderRoundData(data AllRoundsPurchaseData) map[string]*RoundPurchaseData {
	roundNums := extractAndSortRounds(data)
	orderedData := make(map[string]*RoundPurchaseData, len(roundNums))

	for _, num := range roundNums {
		key := fmt.Sprintf("round%d", num)
		orderedData[key] = data[key]
	}

	return orderedData
}

// 处理buyTime期间的购买
func processBuyTimeInventory(weaponName string, currentInventory []string) (bool, []string) {
	// 过滤掉默认装备
	if shouldFilterWeapon(weaponName) {
		return false, currentInventory
	}

	// 统计当前装备情况
	hasPrimary := false
	hasAWP := false
	primaryIndex := -1
	pistolIndex := -1

	for i, item := range currentInventory {
		if isPrimaryWeapon(item) {
			hasPrimary = true
			primaryIndex = i
			if item == "awp" {
				hasAWP = true
			}
		}
		if isSecondaryPistol(item) {
			pistolIndex = i
		}
	}

	// 处理主武器购买
	if isPrimaryWeapon(weaponName) {
		if hasPrimary {
			// 替换现有主武器
			newInventory := make([]string, 0, len(currentInventory))
			for i, item := range currentInventory {
				if i != primaryIndex {
					newInventory = append(newInventory, item)
				}
			}
			newInventory = append(newInventory, weaponName)
			return true, newInventory
		}
		// 没有主武器，直接添加
		return true, append(currentInventory, weaponName)
	}

	// 处理手枪购买
	if isSecondaryPistol(weaponName) {
		// 没有主武器，可以买手枪
		if !hasPrimary {
			if pistolIndex >= 0 {
				// 替换现有手枪
				newInventory := make([]string, 0, len(currentInventory))
				for i, item := range currentInventory {
					if i != pistolIndex {
						newInventory = append(newInventory, item)
					}
				}
				newInventory = append(newInventory, weaponName)
				return true, newInventory
			}
			// 没有手枪，直接添加
			return true, append(currentInventory, weaponName)
		}

		// 主武器是AWP，可以买手枪
		if hasAWP {
			if pistolIndex >= 0 {
				// 替换现有手枪
				newInventory := make([]string, 0, len(currentInventory))
				for i, item := range currentInventory {
					if i != pistolIndex {
						newInventory = append(newInventory, item)
					}
				}
				newInventory = append(newInventory, weaponName)
				return true, newInventory
			}
			// 没有手枪，直接添加
			return true, append(currentInventory, weaponName)
		}

		// 非AWP主武器，不买手枪
		return false, currentInventory
	}

	// 处理投掷物
	if isGrenadeWeapon(weaponName) {
		grenadeCount := make(map[string]int)
		totalGrenades := 0

		for _, item := range currentInventory {
			if isGrenadeWeapon(item) {
				grenadeCount[item]++
				totalGrenades++
			}
		}

		// 总数限制：4个
		if totalGrenades >= 4 {
			return false, currentInventory
		}

		// 闪光限制：2个
		if weaponName == "flashbang" {
			if grenadeCount["flashbang"] >= 2 {
				return false, currentInventory
			}
			return true, append(currentInventory, weaponName)
		}

		// 其他投掷物限制：1个
		if grenadeCount[weaponName] >= 1 {
			return false, currentInventory
		}

		return true, append(currentInventory, weaponName)
	}

	// 处理护甲
	if weaponName == "vest" || weaponName == "vesthelm" {
		// 移除旧护甲，添加新护甲
		newInventory := make([]string, 0, len(currentInventory))
		for _, item := range currentInventory {
			if item != "vest" && item != "vesthelm" {
				newInventory = append(newInventory, item)
			}
		}
		newInventory = append(newInventory, weaponName)
		return true, newInventory
	}

	// 处理拆弹器和Zeus
	if weaponName == "defuser" || weaponName == "taser" {
		// 检查是否已有
		for _, item := range currentInventory {
			if item == weaponName {
				return false, currentInventory
			}
		}
		return true, append(currentInventory, weaponName)
	}

	// 其他装备直接添加
	return true, append(currentInventory, weaponName)
}

// isSecondaryPistol 判断是否为副手枪（非默认手枪）
func isSecondaryPistol(weaponName string) bool {
	secondaryPistols := map[string]bool{
		"p250":     true,
		"deagle":   true,
		"fn57":     true,
		"tec9":     true,
		"cz75a":    true,
		"revolver": true,
		"elite":    true,
	}
	return secondaryPistols[weaponName]
}

// isGrenadeWeapon 判断是否为投掷物
func isGrenadeWeapon(weaponName string) bool {
	grenades := map[string]bool{
		"flashbang":    true,
		"smokegrenade": true,
		"hegrenade":    true,
		"molotov":      true,
		"incgrenade":   true,
		"decoy":        true,
	}
	return grenades[weaponName]
}
