package tytd_go

import (
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"sync"
	"time"
	"tytd_go/internal/proto"
)

// The same coordinates on two different maps, guilds or periods must
// never compete with each other. This short-lived reservation covers
// dispatch plus the delay until the guild's next board update.
type hubDigSite struct {
	key                hubKey
	clan               string
	floor, board, x, y int32
}
type hubDigStore struct {
	mu    sync.Mutex
	cells map[hubDigSite]time.Time
}

var hubDigs hubDigStore

func (s *hubDigStore) pick(k hubKey, clan string, uid uint64, b *hubScene, skip map[[2]int32]bool, now time.Time) (int32, int32, bool) {
	if b == nil || b.scene == nil || b.grid == nil || b.scene.GetMapId() == 0 {
		return 0, 0, false
	}
	site := hubDigSite{key: k, clan: clan, floor: b.scene.GetFloor(), board: b.scene.GetMapId()}
	if clan == "" || clan == "0" {
		site.clan = fmt.Sprintf("self-%d", uid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cells == nil {
		s.cells = map[hubDigSite]time.Time{}
	}
	for loc, until := range s.cells {
		if !until.After(now) {
			delete(s.cells, loc)
		}
	}
	x, y, ok := b.grid.smartExploreTarget(b.px, b.py, uid, b.mates, func(x, y int32) bool {
		site.x, site.y = x, y
		_, busy := s.cells[site]
		return busy || skip[[2]int32{x, y}]
	})
	if ok {
		site.x, site.y = x, y
		s.cells[site] = now.Add(10 * time.Second)
	}
	return x, y, ok
}

func hubMates(raw []tmField, floor int32, uid uint64) []wyPosLite {
	var out []wyPosLite
	for _, r := range raw {
		if r.n != 4 || len(r.b) == 0 {
			continue
		}
		var m proto.WeYoundUnionMemberMsg
		if pb.Unmarshal(r.b, &m) != nil || m.GetPos() == nil || m.GetFloor() != floor || m.GetAppearance().GetPlayerId() == int64(uid) {
			continue
		}
		out = append(out, wyPosLite{x: m.GetPos().GetX(), y: m.GetPos().GetY()})
	}
	return out
}
func hubCanDig(sc *proto.WeYoundSceneMsg, cfg *proto.WeYoundConfigSync, now time.Time) (bool, string) {
	pd := sc.GetPlayer()
	if pd == nil || sc.MapId == nil || sc.GetMapId() == 0 {
		return false, "Chưa có tầng để tìm kiếm"
	}
	if hubUnixMillis(pd.GetTrapEndTime()) > now.UnixMilli() {
		return false, "Đang mắc bẫy, chờ giải cứu"
	}
	var active *proto.WeYoundMapConfigMsg
	maxFloor := int32(0)
	for _, row := range cfg.GetMapConfig() {
		if row.GetFloor() == sc.GetFloor() {
			active = row
		}
		maxFloor = max(maxFloor, row.GetFloor())
	}
	if active == nil && maxFloor >= 10 && sc.GetFloor() > maxFloor {
		for _, row := range cfg.GetMapConfig() {
			if row.GetFloor() == maxFloor-10+sc.GetFloor()%10 {
				active = row
				break
			}
		}
	}
	if active != nil && active.MapId != nil && active.GetMapId() != sc.GetMapId() {
		return false, "Bản đồ tầng vừa thay đổi, cần đồng bộ lại"
	}
	for _, buff := range pd.GetBuff() {
		if buff.GetCount() <= 0 || buff.GetBuffId() <= 0 {
			continue
		}
		for _, kind := range cfg.GetBuffConfig() {
			if kind.GetId() == buff.GetBuffId() && kind.GetType() == 1 {
				return true, ""
			}
		}
	}
	cost := int32(1)
	if active != nil && active.Cost != nil && active.GetCost() >= 0 {
		cost = active.GetCost()
	}
	if pd.GetHp() < cost {
		return false, fmt.Sprintf("Còn %d thể lực, cần %d để khám phá", pd.GetHp(), cost)
	}
	return true, ""
}
