package tytd_go

import (
	"testing"
)

func TestDragonHomePickNextTilePriority(t *testing.T) {
	// 1) Visible missing Key1 MUST be picked before any fog tile!
	stKey := dhExploreState{
		Floor: 3,
		Exits: []dhPos{{X: 5, Y: 5}},
		Tiles: []dhTile{
			{Pos: dhPos{X: 1, Y: 1}, Type: dhTileBlank},
			{Pos: dhPos{X: 2, Y: 1}, Type: dhTileFog},
			{Pos: dhPos{X: 0, Y: 4}, Type: dhTileKey1},
		},
	}
	pos, label, ok := dhPickNextTile(stKey)
	if !ok || pos != (dhPos{X: 0, Y: 4}) || label != "chìa khóa 1" {
		t.Fatalf("expected visible Key1 (0,4), got %+v (%s, ok=%v)", pos, label, ok)
	}

	// 2) When no visible key exists, pick adjacent fog tile closest to exitPosition (5,5)!
	stFog := dhExploreState{
		Floor: 3,
		Exits: []dhPos{{X: 5, Y: 5}},
		Tiles: []dhTile{
			{Pos: dhPos{X: 2, Y: 2}, Type: dhTileBlank},
			{Pos: dhPos{X: 1, Y: 2}, Type: dhTileFog}, // adj, dist = 7
			{Pos: dhPos{X: 3, Y: 2}, Type: dhTileFog}, // adj, dist = 5 (closest adj!)
			{Pos: dhPos{X: 5, Y: 4}, Type: dhTileFog}, // NOT adj to revealed tile
		},
	}
	pos2, _, ok2 := dhPickNextTile(stFog)
	if !ok2 || pos2 != (dhPos{X: 3, Y: 2}) {
		t.Fatalf("expected adjacent fog closest to exit (3,2), got %+v (ok=%v)", pos2, ok2)
	}
}

func TestDragonHomeHubRegistered(t *testing.T) {
	if ops := hubOps[108]; len(ops) < 7 || ops[5].Cmd != dhCmdReplenishStrength || ops[6].Cmd != dhCmdReplenishStrength {
		t.Fatalf("expected hubOps[108] to include stamina buttons (210841), got %+v", ops)
	}
}

func TestDragonHomeTeamMsgAndAgreeEncode(t *testing.T) {
	if dhMaxTeamMembers != 2 {
		t.Fatalf("DragonHome max team size must be 2 (verified from remoteDragonHome.js), got %d", dhMaxTeamMembers)
	}
	// TeamMsg: field 1=teamId (555), field 3=captainId (1001), field 4=member (x2)
	var msg []byte
	msg = tmArg(msg, 1, 555)
	msg = tmArg(msg, 3, 1001)
	msg = append(msg, 0x22, 0x02, 0x08, 0x01) // field 4 (bytes len 2)
	msg = append(msg, 0x22, 0x02, 0x08, 0x02) // field 4 (bytes len 2)
	tid, cid, cnt := dhParseTeamMsg(msg)
	if tid != 555 || cid != 1001 || cnt != 2 {
		t.Fatalf("unexpected team parse: tid=%d cid=%d cnt=%d", tid, cid, cnt)
	}

	agree := dhEncodeTeamAgreeReq(9065837, 710076123, true)
	fs := tmFields(agree)
	if hubNumber(fs, 1) != 9065837 || hubNumber(fs, 2) != 710076123 || hubNumber(fs, 3) != 1 {
		t.Fatalf("unexpected agree encode: %+v", fs)
	}
}
