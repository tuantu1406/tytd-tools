package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"sync"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestHubScoutNoDuplicateAcrossAccounts(t *testing.T) {
	var digs hubDigStore
	key := hubKey{ID: 123, Type: 186, Group: 5}
	b := &hubScene{scene: &proto.WeYoundSceneMsg{MapId: pb.Int32(101), Floor: pb.Int32(1)}, grid: wyBuildGrid([][]int32{{wyTileBase, wyTileFog}}, nil)}
	now := time.Now()
	winners := make(chan bool, 126)
	var wg sync.WaitGroup
	for i := 1; i <= 126; i++ {
		wg.Add(1)
		go func(uid uint64) {
			defer wg.Done()
			if _, _, ok := digs.pick(key, "g1", uid, b, nil, now); ok {
				winners <- true
			}
		}(uint64(i))
	}
	wg.Wait()
	if len(winners) != 1 {
		t.Fatal("concurrent winners", len(winners))
	}
	if _, _, ok := digs.pick(key, "g2", 3, b, nil, now); !ok {
		t.Fatal("other guild")
	}
	other := key
	other.Group++
	if _, _, ok := digs.pick(other, "g1", 5, b, nil, now); !ok {
		t.Fatal("other period")
	}
	if _, _, ok := digs.pick(key, "g1", 1, b, nil, now.Add(11*time.Second)); !ok {
		t.Fatal("expired")
	}
}
func TestHubScoutStaminaAndTrap(t *testing.T) {
	now := time.Now()
	player := &proto.WeYoundPlayerMsg{Hp: pb.Int32(2)}
	scene := &proto.WeYoundSceneMsg{MapId: pb.Int32(101), Floor: pb.Int32(1), Player: player}
	cfg := &proto.WeYoundConfigSync{BuffConfig: []*proto.WeYoundBuffConfigMsg{{Id: pb.Int32(44), Type: pb.Int32(1)}}, MapConfig: []*proto.WeYoundMapConfigMsg{{Floor: pb.Int32(1), MapId: pb.Int32(101), Cost: pb.Int32(3)}}}
	if ok, _ := hubCanDig(scene, cfg, now); ok {
		t.Fatal("low stamina")
	}
	player.Buff = []*proto.WeYoundBuffMsg{{BuffId: pb.Int32(44), Count: pb.Int32(1)}}
	if ok, _ := hubCanDig(scene, cfg, now); !ok {
		t.Fatal("free dig")
	}
	player.TrapEndTime = pb.Int64(now.Unix() + 30)
	if ok, _ := hubCanDig(scene, cfg, now); ok {
		t.Fatal("trap")
	}
	player.TrapEndTime = pb.Int64(now.UnixMilli() - 50)
	scene.MapId = pb.Int32(0)
	if ok, _ := hubCanDig(scene, cfg, now); ok {
		t.Fatal("bonus floor")
	}
	scene.MapId = pb.Int32(102)
	if ok, _ := hubCanDig(scene, cfg, now); ok {
		t.Fatal("stale map")
	}
}
