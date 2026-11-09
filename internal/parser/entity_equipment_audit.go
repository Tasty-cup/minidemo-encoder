package parser

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	common "github.com/markus-wa/demoinfocs-golang/v4/pkg/demoinfocs/common"
)

// EntityEquipmentObservation records a high-level demoinfocs event and the
// concrete weapon entity, unlike raw item_remove/item_pickup, which normally
// provide only a classname. The entity ID is evidence, NOT an instruction to
// create/delete objects during a live bot replay.
type EntityEquipmentObservation struct {
	Round          int        `json:"round"`
	Tick           int        `json:"tick"`
	Event          string     `json:"event"` // item_drop or item_pickup
	WeaponUniqueID int64      `json:"weapon_unique_id"`
	Item           string     `json:"item"`
	PlayerName     string     `json:"player_name"`
	PlayerSteamID  uint64     `json:"player_steamid"`
	Team           string     `json:"team"`
	PlayerAlive    bool       `json:"player_alive"`
	PlayerPosition [3]float64 `json:"player_position"` // player, not weapon entity position
}

type EntityEquipmentTransfer struct {
	Round           int    `json:"round"`
	Category        string `json:"category"` // weapon, objective, equipment
	WeaponUniqueID  int64  `json:"weapon_unique_id"`
	Item            string `json:"item"`
	DropTick        int    `json:"drop_tick"`
	PickupTick      int    `json:"pickup_tick"`
	DropperName     string `json:"dropper_name"`
	DropperSteamID  uint64 `json:"dropper_steamid"`
	ReceiverName    string `json:"receiver_name"`
	ReceiverSteamID uint64 `json:"receiver_steamid"`
	FromTeam        string `json:"from_team"`
	ToTeam          string `json:"to_team"`
	DropperAlive    bool   `json:"dropper_alive"`
	Evidence        string `json:"evidence"` // same_weapon_entity
}

type EntityEquipmentEvidence struct {
	SchemaVersion      int                          `json:"schema_version"`
	Map                string                       `json:"map"`
	Demo               string                       `json:"demo"`
	Mode               string                       `json:"mode"`
	Source             string                       `json:"source"`
	Observations       []EntityEquipmentObservation `json:"observations"`
	VerifiedTransfers  []EntityEquipmentTransfer    `json:"verified_transfers"`
	WeaponTransfers    int                          `json:"weapon_transfers"`
	ObjectiveTransfers int                          `json:"objective_transfers"`
	OtherTransfers     int                          `json:"other_transfers"`
	SelfPickups        int                          `json:"self_pickups"`
	UnpairedDrops      int                          `json:"unpaired_drops"`
	UnpairedPickups    int                          `json:"unpaired_pickups"`
	AmbiguousEntityIDs int                          `json:"ambiguous_entity_ids"`
}

// An audit is only written to the staged mode output. It is deliberately not
// consumed by bot_replay until actual live-world reconciliation is designed.
type entityEquipmentAudit struct {
	events []EntityEquipmentObservation
}

func newEntityEquipmentAudit() *entityEquipmentAudit {
	return &entityEquipmentAudit{events: make([]EntityEquipmentObservation, 0, 256)}
}

func (a *entityEquipmentAudit) observe(round, tick int, event string, player *common.Player, weapon *common.Equipment) {
	if a == nil || round < 1 || player == nil || weapon == nil || isGrenadeType(weapon.Type) {
		return
	}
	item := getEquipmentName(weapon)
	if item == "" || (event != "item_drop" && event != "item_pickup") {
		return
	}
	pos := player.Position()
	a.add(EntityEquipmentObservation{
		Round: round, Tick: tick, Event: event, WeaponUniqueID: weapon.UniqueID(),
		Item: item, PlayerName: player.Name, PlayerSteamID: player.SteamID64,
		Team: teamNameForPlayer(player), PlayerAlive: player.IsAlive(),
		PlayerPosition: [3]float64{pos.X, pos.Y, pos.Z},
	})
}

func (a *entityEquipmentAudit) add(event EntityEquipmentObservation) {
	if a != nil {
		a.events = append(a.events, event)
	}
}

func (a *entityEquipmentAudit) discardRound(round int) {
	if a == nil || round < 1 {
		return
	}
	retained := a.events[:0]
	for _, event := range a.events {
		if event.Round != round {
			retained = append(retained, event)
		}
	}
	a.events = retained
}

type equipmentEntityKey struct {
	round  int
	entity int64
}

func sameEquipmentActor(a, b EntityEquipmentObservation) bool {
	if a.PlayerSteamID != 0 && b.PlayerSteamID != 0 {
		return a.PlayerSteamID == b.PlayerSteamID
	}
	return a.PlayerName != "" && a.PlayerName == b.PlayerName
}

func entityEquipmentCategory(item string) string {
	switch item {
	case "c4":
		return "objective"
	case "defuser", "vest", "vesthelm", "taser":
		return "equipment"
	default:
		return "weapon"
	}
}

func (a *entityEquipmentAudit) build(mapName, demoName, mode string) EntityEquipmentEvidence {
	result := EntityEquipmentEvidence{
		SchemaVersion: 1, Map: mapName, Demo: demoName, Mode: mode,
		Source:            "demoinfocs.ItemDrop+ItemPickup (weapon.UniqueID)",
		Observations:      []EntityEquipmentObservation{},
		VerifiedTransfers: []EntityEquipmentTransfer{},
	}
	if a == nil {
		return result
	}
	result.Observations = append(result.Observations, a.events...)
	sort.SliceStable(result.Observations, func(i, j int) bool {
		left, right := result.Observations[i], result.Observations[j]
		if left.Round != right.Round {
			return left.Round < right.Round
		}
		if left.Tick != right.Tick {
			return left.Tick < right.Tick
		}
		if left.Event != right.Event {
			return left.Event == "item_drop"
		}
		if left.WeaponUniqueID != right.WeaponUniqueID {
			return left.WeaponUniqueID < right.WeaponUniqueID
		}
		return left.PlayerSteamID < right.PlayerSteamID
	})

	pending := map[equipmentEntityKey]EntityEquipmentObservation{}
	ambiguous := map[equipmentEntityKey]bool{}
	// Exact duplicates from a demo are ignored for pairing, but retained as
	// observations so unusual parser behavior can be diagnosed later.
	seen := map[EntityEquipmentObservationKey]bool{}
	pairedDrops, pairedPickups := 0, 0
	drops, pickups := 0, 0
	for _, evt := range result.Observations {
		signature := EntityEquipmentObservationKey{evt.Round, evt.Tick, evt.Event, evt.WeaponUniqueID, evt.PlayerSteamID, evt.PlayerName}
		if seen[signature] {
			continue
		}
		seen[signature] = true
		if evt.Event == "item_drop" {
			drops++
		} else if evt.Event == "item_pickup" {
			pickups++
		}
		if evt.WeaponUniqueID == 0 || evt.Round <= 0 {
			continue
		}
		key := equipmentEntityKey{evt.Round, evt.WeaponUniqueID}
		if evt.Event == "item_drop" {
			if _, previouslyDropped := pending[key]; previouslyDropped {
				// A missing intermediate pickup means identity is no longer
				// sufficient to infer a clean transfer. Never invent one.
				ambiguous[key] = true
			}
			pending[key] = evt
			continue
		}
		drop, ok := pending[key]
		if !ok || ambiguous[key] || evt.Tick < drop.Tick {
			continue
		}
		delete(pending, key)
		pairedDrops++
		pairedPickups++
		if sameEquipmentActor(drop, evt) {
			result.SelfPickups++
			continue
		}
		// Without two distinct SteamIDs, the weapon entity proves a pickup,
		// not exactly which real player it should be replayed onto.
		if drop.PlayerSteamID == 0 || evt.PlayerSteamID == 0 || drop.PlayerSteamID == evt.PlayerSteamID {
			continue
		}
		category := entityEquipmentCategory(evt.Item)
		switch category {
		case "weapon":
			result.WeaponTransfers++
		case "objective":
			result.ObjectiveTransfers++
		default:
			result.OtherTransfers++
		}
		result.VerifiedTransfers = append(result.VerifiedTransfers, EntityEquipmentTransfer{
			Round: evt.Round, WeaponUniqueID: evt.WeaponUniqueID, Item: evt.Item,
			Category: category,
			DropTick: drop.Tick, PickupTick: evt.Tick,
			DropperName: drop.PlayerName, DropperSteamID: drop.PlayerSteamID,
			ReceiverName: evt.PlayerName, ReceiverSteamID: evt.PlayerSteamID,
			FromTeam: drop.Team, ToTeam: evt.Team, DropperAlive: drop.PlayerAlive,
			Evidence: "same_weapon_entity",
		})
	}
	result.AmbiguousEntityIDs = len(ambiguous)
	result.UnpairedDrops = drops - pairedDrops
	result.UnpairedPickups = pickups - pairedPickups
	return result
}

type EntityEquipmentObservationKey struct {
	Round, Tick    int
	Event          string
	WeaponUniqueID int64
	PlayerSteamID  uint64
	PlayerName     string
}

func (a *entityEquipmentAudit) write(path, mapName, demoName, mode string) (EntityEquipmentEvidence, error) {
	manifest := a.build(mapName, demoName, mode)
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return manifest, fmt.Errorf("serialize entity equipment evidence: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
		return manifest, fmt.Errorf("write entity equipment evidence: %w", err)
	}
	return manifest, nil
}
