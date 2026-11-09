package parser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func observedWeapon(round, tick int, kind string, entity int64, item string, id uint64, name, team string, alive bool) EntityEquipmentObservation {
	return EntityEquipmentObservation{
		Round: round, Tick: tick, Event: kind, WeaponUniqueID: entity,
		Item: item, PlayerSteamID: id, PlayerName: name,
		Team: team, PlayerAlive: alive,
	}
}

func TestEntityAuditIdentifiesExactlySameWeaponAcrossTeams(t *testing.T) {
	a := newEntityEquipmentAudit()
	// Two indistinguishable AWP drops at the same time must never be paired
	// based on classname, proximity, team, or "most recent drop".
	a.add(observedWeapon(3, 128, "item_drop", 1002, "awp", 111, "DropperA", "CT", true))
	a.add(observedWeapon(3, 128, "item_drop", 1001, "awp", 222, "DropperB", "CT", true))
	a.add(observedWeapon(3, 170, "item_pickup", 1001, "awp", 333, "Receiver", "T", true))
	// A purchase doesn't have an earlier drop with the same unique ID.
	a.add(observedWeapon(3, 190, "item_pickup", 9001, "ak47", 444, "Buyer", "T", true))
	got := a.build("de_inferno", "match", "full")
	if len(got.VerifiedTransfers) != 1 {
		t.Fatalf("only one same-ID handoff is provable: %+v", got.VerifiedTransfers)
	}
	tr := got.VerifiedTransfers[0]
	if tr.WeaponUniqueID != 1001 || tr.DropperSteamID != 222 || tr.ReceiverSteamID != 333 ||
		tr.FromTeam != "CT" || tr.ToTeam != "T" || tr.DropTick != 128 || tr.PickupTick != 170 ||
		tr.Evidence != "same_weapon_entity" {
		t.Fatalf("unexpected inferred weapon identity: %+v", tr)
	}
	if got.UnpairedDrops != 1 || got.UnpairedPickups != 1 {
		t.Fatalf("unobserved transfers must remain explicitly unresolved: %+v", got)
	}
}

func TestEntityAuditNeverCallsDeathDropAnIntentionalCommand(t *testing.T) {
	a := newEntityEquipmentAudit()
	a.add(observedWeapon(1, 120, "item_drop", 5, "ak47", 111, "Dead", "T", false))
	a.add(observedWeapon(1, 150, "item_pickup", 5, "ak47", 222, "Opposition", "CT", true))
	tr := a.build("de_mirage", "match", "full").VerifiedTransfers
	if len(tr) != 1 || tr[0].DropperAlive {
		t.Fatalf("a death drop is not a voluntary IN_DROP action: %+v", tr)
	}
}

func TestEntityAuditCountsC4SeparatelyFromGuns(t *testing.T) {
	a := newEntityEquipmentAudit()
	a.add(observedWeapon(1, 100, "item_drop", 7, "c4", 111, "BombHolder", "T", true))
	a.add(observedWeapon(1, 120, "item_pickup", 7, "c4", 222, "BombReceiver", "T", true))
	a.add(observedWeapon(1, 130, "item_drop", 8, "ak47", 111, "Gunner", "T", true))
	a.add(observedWeapon(1, 140, "item_pickup", 8, "ak47", 222, "Receiver", "T", true))
	result := a.build("de_inferno", "match", "full")
	if result.WeaponTransfers != 1 || result.ObjectiveTransfers != 1 ||
		result.OtherTransfers != 0 || len(result.VerifiedTransfers) != 2 {
		t.Fatalf("bomb and gun ownership must be distinguished: %+v", result)
	}
	if result.VerifiedTransfers[0].Category != "objective" ||
		result.VerifiedTransfers[1].Category != "weapon" {
		t.Fatalf("incorrect entity categories: %+v", result.VerifiedTransfers)
	}
}

func TestEntityAuditSelfRegrabNotConfusedWithTransfer(t *testing.T) {
	a := newEntityEquipmentAudit()
	a.add(observedWeapon(1, 200, "item_drop", 7, "awp", 111, "Alpha", "T", true))
	a.add(observedWeapon(1, 220, "item_pickup", 7, "awp", 111, "Alpha", "T", true))
	got := a.build("de_dust2", "match", "full")
	if got.SelfPickups != 1 || len(got.VerifiedTransfers) != 0 || got.UnpairedDrops != 0 {
		t.Fatalf("self-pickup was incorrectly reported as a teammate transfer: %+v", got)
	}
}

func TestEntityAuditRejectsAmbiguousAndZeroWeaponEntities(t *testing.T) {
	a := newEntityEquipmentAudit()
	a.add(observedWeapon(1, 210, "item_drop", 9, "ak47", 111, "A", "CT", true))
	a.add(observedWeapon(1, 211, "item_drop", 9, "ak47", 222, "B", "CT", true))
	a.add(observedWeapon(1, 212, "item_pickup", 9, "ak47", 333, "C", "CT", true))
	a.add(observedWeapon(1, 215, "item_drop", 0, "awp", 111, "A", "CT", true))
	a.add(observedWeapon(1, 218, "item_pickup", 0, "awp", 333, "C", "CT", true))
	a.add(observedWeapon(2, 210, "item_drop", 9, "ak47", 111, "A", "CT", true))
	a.add(observedWeapon(2, 212, "item_pickup", 9, "ak47", 333, "C", "CT", true))
	got := a.build("de_inferno", "fixture", "pregame")
	if len(got.VerifiedTransfers) != 1 || got.VerifiedTransfers[0].Round != 2 ||
		got.AmbiguousEntityIDs != 1 {
		t.Fatalf("ambiguous or zero-ID weapons paired incorrectly: %+v", got)
	}
}

func TestEntityAuditDropsInvalidRoundOnRestart(t *testing.T) {
	a := newEntityEquipmentAudit()
	a.add(observedWeapon(1, 10, "item_drop", 1, "awp", 111, "Warmup", "CT", true))
	a.add(observedWeapon(2, 20, "item_drop", 2, "awp", 111, "Actual", "CT", true))
	a.discardRound(1)
	got := a.build("de_inferno", "fixture", "full")
	if len(got.Observations) != 1 || got.Observations[0].Round != 2 {
		t.Fatalf("discarded warmup/restart round leaked into output: %+v", got)
	}
}

func TestEntityAuditSerializeAndEmptyContract(t *testing.T) {
	a := newEntityEquipmentAudit()
	path := filepath.Join(t.TempDir(), "entity_equipment_evidence.json")
	manifest, err := a.write(path, "de_inferno", "match", "full")
	if err != nil {
		t.Fatal(err)
	}
	if manifest.SchemaVersion != 1 || manifest.VerifiedTransfers == nil || manifest.Observations == nil {
		t.Fatalf("empty equipment audit must still have explicit JSON arrays: %+v", manifest)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]interface{}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["verified_transfers"].([]interface{}); !ok {
		t.Fatalf("JSON transfers not array: %s", raw)
	}
	if _, ok := body["observations"].([]interface{}); !ok {
		t.Fatalf("JSON observations not array: %s", raw)
	}
}
