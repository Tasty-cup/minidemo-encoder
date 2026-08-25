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

	wasPurchase, matchedDrop := recordRawWeaponPickup(receiver, "ak47", 110, 5.07, -9.93)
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

	if len(allBuyDrops) != 1 {
		t.Fatalf("expected one buy-drop, got %d", len(allBuyDrops))
	}
	if allBuyDrops[0].Detection != "purchase_then_drop" {
		t.Fatalf("expected purchase_then_drop, got %q", allBuyDrops[0].Detection)
	}
}

func TestRawEventsDetectDirectBuyDropWithoutItemRemove(t *testing.T) {
	resetRawDropTestState()
	buyer := &common.Player{SteamID64: 2501, Name: "buyer", Team: common.TeamTerrorists}
	receiver := &common.Player{SteamID64: 2502, Name: "receiver", Team: common.TeamTerrorists}

	rememberRawPurchase(4, buyer, "ak47", 400, 4.0, -11.0)
	wasPurchase, matchedDrop := recordRawWeaponPickup(receiver, "ak47", 403, 4.02, -10.98)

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

func TestNormalizeEventItemName(t *testing.T) {
	tests := map[string]string{
		"weapon_ak47":        "ak47",
		"weapon_m4a1_silencer": "m4a1_silencer",
		"item_assaultsuit":   "vesthelm",
		"fiveseven":          "fn57",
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
