package parser

import (
	"testing"

	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

func resetRawDropTestState() {
	allBuyDrops = make([]BuyDropRecord, 0)
	allWeaponDrops = make([]WeaponDropRecord, 0)
	recentRawPurchases = make(map[rawPurchaseKey]rawPurchaseEvent)
	pendingWeaponDrops = make(map[string][]int)
	purchaseObservation = make(map[uint64]purchaseObservationState)
	moneySpendEvidenceByPlayer = make(map[uint64][]moneySpendEvidence)
	recentInferredPurchases = make(map[rawPurchaseKey]inferredPurchaseEvidence)
	pendingInventoryAdditions = make(map[uint64][]inventoryAdditionEvidence)
	currentRoundPurchases = &RoundPurchaseData{
		T: make(map[string]*PlayerPurchaseData), CT: make(map[string]*PlayerPurchaseData),
	}
}

func TestRawEventsDetectDirectBuyDropAndReceiver(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 1001, Name: "buyer", Team: common.TeamTerrorists}
	receiver := &common.Player{SteamID64: 1002, Name: "receiver", Team: common.TeamTerrorists}

	rememberRawPurchase(1, buyer, "ak47", 100, 5.0, -10.0)
	recordRawWeaponDrop(1, buyer, "ak47", 101, 5.0, -10.0, true)

	if len(allWeaponDrops) != 1 || len(allBuyDrops) != 1 {
		t.Fatalf("expected one weapon drop and one buy-drop, got drops=%d buyDrops=%d", len(allWeaponDrops), len(allBuyDrops))
	}
	if allBuyDrops[0].Detection != "direct_buy_drop_candidate" {
		t.Fatalf("unexpected detection: %q", allBuyDrops[0].Detection)
	}

	wasPurchase, matchedDrop := recordRawWeaponPickup(receiver, "ak47", 1, 110, 5.07, -9.93)
	if wasPurchase || !matchedDrop {
		t.Fatalf("expected receiver pickup to match the pending drop, purchase=%v matched=%v", wasPurchase, matchedDrop)
	}
	if allWeaponDrops[0].ReceiverSteamID != receiver.SteamID64 || allBuyDrops[0].ReceiverSteamID != receiver.SteamID64 {
		t.Fatal("receiver was not propagated to both drop records")
	}
}

func TestRawEventsDistinguishPurchaseThenManualDrop(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 2001, Name: "buyer", Team: common.TeamCounterTerrorists}

	rememberRawPurchase(2, buyer, "m4a1", 200, 6.0, -9.0)
	if !markRawPurchasePickup(buyer, "m4a1", 201) {
		t.Fatal("expected buyer pickup to attach to the recent purchase")
	}
	recordRawWeaponDrop(2, buyer, "m4a1", 202, 6.0, -9.0, true)

	if len(allBuyDrops) != 0 {
		t.Fatalf("manual drop of an owned purchase must not count as buy-drop: %+v", allBuyDrops)
	}
	if len(allWeaponDrops) != 1 || allWeaponDrops[0].Detection != "purchase_then_drop" {
		t.Fatalf("expected ordinary purchase_then_drop evidence, got %+v", allWeaponDrops)
	}
}

func TestRawEventsDetectDirectBuyDropWithoutItemRemove(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 2501, Name: "buyer", Team: common.TeamTerrorists}
	receiver := &common.Player{SteamID64: 2502, Name: "receiver", Team: common.TeamTerrorists}

	rememberRawPurchase(4, buyer, "ak47", 400, 4.0, -11.0)
	wasPurchase, matchedDrop := recordRawWeaponPickup(receiver, "ak47", 4, 403, 4.02, -10.98)

	if wasPurchase || !matchedDrop {
		t.Fatalf("expected teammate pickup to infer donated purchase, purchase=%v matched=%v", wasPurchase, matchedDrop)
	}
	if len(allBuyDrops) != 1 || len(allWeaponDrops) != 1 {
		t.Fatalf("expected inferred buy-drop and drop records, got buyDrops=%d drops=%d", len(allBuyDrops), len(allWeaponDrops))
	}
	if allBuyDrops[0].Detection != "direct_buy_drop_no_item_remove" {
		t.Fatalf("unexpected detection: %q", allBuyDrops[0].Detection)
	}
	if allBuyDrops[0].ReceiverSteamID != receiver.SteamID64 {
		t.Fatal("receiver missing from inferred donation")
	}
}

func TestRawEventsDoNotClassifyOrdinaryDropAsBuyDrop(t *testing.T) {
	resetRawDropTestState()
	player := &common.Player{SteamID64: 3001, Name: "player", Team: common.TeamTerrorists}

	recordRawWeaponDrop(3, player, "awp", 300, 15.0, 1.0, false)

	if len(allWeaponDrops) != 1 {
		t.Fatalf("expected one ordinary drop, got %d", len(allWeaponDrops))
	}
	if len(allBuyDrops) != 0 {
		t.Fatalf("ordinary drop was incorrectly classified as buy-drop: %+v", allBuyDrops)
	}
	if allWeaponDrops[0].Detection != "item_remove" || allWeaponDrops[0].RecentPurchase {
		t.Fatalf("unexpected ordinary drop record: %+v", allWeaponDrops[0])
	}
}

func TestMoneyEvidenceDetectsRightClickBuyDrop(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 4001, Name: "buyer", Team: common.TeamTerrorists}
	receiver := &common.Player{SteamID64: 4002, Name: "receiver", Team: common.TeamTerrorists}
	currentRoundPurchases.T[buyer.Name] = &PlayerPurchaseData{InitialInventory: []string{}, Purchases: []PurchaseRecord{}}

	moneySpendEvidenceByPlayer[buyer.SteamID64] = []moneySpendEvidence{{
		Round: 5, Team: "T", BuyerName: buyer.Name, BuyerSteamID: buyer.SteamID64,
		Tick: 500, TimeFromRoundStart: 3.5, TimeAfterFreeze: -11.5, Amount: 2700,
	}}

	recordRawWeaponDrop(5, buyer, "ak47", 503, 3.52, -11.48, true)
	if len(allBuyDrops) != 1 || allBuyDrops[0].Detection != "right_click_buy_drop" {
		t.Fatalf("expected money-backed right-click buy-drop, got %+v", allBuyDrops)
	}
	if allBuyDrops[0].PurchaseTick != 500 || allBuyDrops[0].MoneySpent != 2700 {
		t.Fatalf("purchase timing/money not preserved: %+v", allBuyDrops[0])
	}
	if len(currentRoundPurchases.T[buyer.Name].Purchases) != 1 || currentRoundPurchases.T[buyer.Name].Purchases[0].Action != ActionBuyDrop {
		t.Fatalf("expected one buy_dropped purchase action, got %+v", currentRoundPurchases.T[buyer.Name].Purchases)
	}

	_, matched := recordRawWeaponPickup(receiver, "ak47", 5, 510, 3.58, -11.42)
	if !matched || allBuyDrops[0].ReceiverSteamID != receiver.SteamID64 {
		t.Fatal("right-click receiver was not linked")
	}
}

func TestMoneyEvidenceDoesNotRelabelOwnedPurchaseManualDrop(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 5001, Name: "buyer", Team: common.TeamCounterTerrorists}
	receiver := &common.Player{SteamID64: 5002, Name: "receiver", Team: common.TeamCounterTerrorists}
	currentRoundPurchases.CT[buyer.Name] = &PlayerPurchaseData{
		InitialInventory: []string{},
		Purchases:        []PurchaseRecord{{Time: 2.0, Item: "m4a1", Slot: "rifle", Action: ActionPurchase}},
	}
	recentInferredPurchases[rawPurchaseKey{SteamID: buyer.SteamID64, Item: "m4a1"}] = inferredPurchaseEvidence{
		Round: 6, Team: "CT", BuyerName: buyer.Name, BuyerSteamID: buyer.SteamID64,
		Item: "m4a1", Tick: 600, TimeFromRoundStart: 2.0, TimeAfterFreeze: -13.0, Amount: 3100,
	}

	recordRawWeaponDrop(6, buyer, "m4a1", 900, 4.3, -10.7, true)
	if len(allBuyDrops) != 0 {
		t.Fatalf("manual drop must not be classified before a receiver is known: %+v", allBuyDrops)
	}
	_, matched := recordRawWeaponPickup(receiver, "m4a1", 6, 910, 4.38, -10.62)
	if !matched || len(allBuyDrops) != 0 {
		t.Fatalf("already owned and purchased weapon must remain an ordinary transfer, got %+v", allBuyDrops)
	}
}

func TestBuyWindowTransferWithoutMoneyIsNotBuyDrop(t *testing.T) {
	resetRawDropTestState()
	owner := &common.Player{SteamID64: 6001, Name: "owner", Team: common.TeamTerrorists}
	receiver := &common.Player{SteamID64: 6002, Name: "receiver", Team: common.TeamTerrorists}

	recordRawWeaponDrop(7, owner, "awp", 700, 5.0, -10.0, true)
	_, matched := recordRawWeaponPickup(receiver, "awp", 7, 710, 5.08, -9.92)
	if !matched {
		t.Fatal("expected ordinary weapon transfer to be linked")
	}
	if len(allBuyDrops) != 0 {
		t.Fatalf("transfer without purchase money was falsely classified: %+v", allBuyDrops)
	}
}

func TestPurchasePricesMatch2023CSGO(t *testing.T) {
	if got := getEquipmentPrice("famas"); got != 2050 {
		t.Fatalf("FAMAS price: expected 2050, got %d", got)
	}
	if got := getEquipmentPrice("galilar"); got != 1800 {
		t.Fatalf("Galil AR price: expected 1800, got %d", got)
	}
	if got := purchasePriceForAddition("vesthelm", map[string]int{"vest": 1}); got != 350 {
		t.Fatalf("helmet upgrade price: expected 350, got %d", got)
	}
	if isDonateWeapon("flashbang") || isDonateWeapon("smokegrenade") || isDonateWeapon("vest") {
		t.Fatal("grenades/gear must not be inferred as right-click weapon donations")
	}
	if !isDonateWeapon("ak47") || !isDonateWeapon("p250") {
		t.Fatal("normal guns must be eligible for right-click donation inference")
	}
}

func TestNormalizeEventItemName(t *testing.T) {
	tests := map[string]string{
		"weapon_ak47":          "ak47",
		"weapon_m4a1_silencer": "m4a1_silencer",
		"item_assaultsuit":     "vesthelm",
		"fiveseven":            "fn57",
	}
	for input, expected := range tests {
		if got := normalizeEventItemName(input); got != expected {
			t.Fatalf("normalize %q: expected %q, got %q", input, expected, got)
		}
	}
}

func TestRegisterDropMakesWeaponAvailableForGroundPickupTracking(t *testing.T) {
	weapon := common.NewEquipment(common.EqAK47)
	tracker := NewWeaponTracker()

	tracker.RegisterDrop(weapon, 1001)
	if !tracker.HasSeenWeapon(weapon) {
		t.Fatal("dropped weapon was not marked as seen")
	}
	if !tracker.IsPickupFromGround(weapon, 1002) {
		t.Fatal("dropped weapon was not recognized when another player picked it up")
	}
}
