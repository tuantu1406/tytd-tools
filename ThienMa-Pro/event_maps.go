package tytd_go

import (
	"context"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
	"sort"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

func hubDecodeFields(f []tmField, m pb.Message) error {
	var b []byte
	for _, v := range f {
		if v.b == nil {
			b = tmArg(b, v.n, v.i)
		} else {
			b = protowire.AppendBytes(protowire.AppendTag(b, protowire.Number(v.n), protowire.BytesType), v.b)
		}
	}
	return pb.Unmarshal(b, m)
}
func (p *EventPlayer) hubTrade(ctx context.Context, k hubKey) (string, error) {
	send := func(code int, b []byte) ([]tmField, error) { return p.hubSend(ctx, k, code, b) }
	snap, err := p.hubMarket(ctx, k)
	if err != nil {
		return "", err
	}
	pd := snap.GetPlayerData()
	ship := pd.GetAirshipInfo()
	port := ship.GetSourcePort()
	if ship == nil || port <= 0 {
		return "", fmt.Errorf("Chưa cập cảng")
	}
	if ship.GetTargetPort() != 0 {
		return "Đang đi tới cảng, chờ cập bến", nil
	}
	if snap.GetEvent().GetEventType() != 0 {
		if _, err = send(215009, hubBody(k.ID)); err != nil {
			return "Chưa nhận báo cáo cập cảng", err
		}
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		snap, err = p.hubMarket(ctx, k)
		if err != nil {
			return "Đã nhận cập cảng, cần đọc lại giá", err
		}
		pd = snap.GetPlayerData()
		ship = pd.GetAirshipInfo()
		if ship.GetSourcePort() != port || ship.GetTargetPort() != 0 {
			return "", fmt.Errorf("Vị trí thuyền vừa đổi")
		}
	}
	plan, err := p.hubRoute(ctx, k, snap)
	if err != nil {
		return "", err
	}
	if plan.action == stWait {
		return "Chưa có chuyến có lãi", nil
	}
	done := 0
	deal := func(gid int32, n int64, mode int32) error {
		if gid <= 0 || n <= 0 {
			return fmt.Errorf("Số lượng hàng không hợp lệ")
		}
		if done > 0 && !hubWait(ctx) {
			return ctx.Err()
		}
		b, e := pb.Marshal(skyTradeDealReq(k.ID, port, gid, n, mode))
		if e != nil {
			return e
		}
		if _, e = send(215005, b); e == nil {
			done++
		}
		return e
	}
	if plan.action == stSellAt {
		for _, g := range pd.GetGoods() {
			if g.GetNum() > 0 {
				if err = deal(g.GetGoodsId(), g.GetNum(), stModeSell); err != nil {
					return fmt.Sprintf("Đã bán %d loại", done), err
				}
			}
		}
		return fmt.Sprintf("Đã bán %d loại hàng tại cảng", done), nil
	}
	if plan.destPort <= 0 || plan.destPort == port || stMarket(snap.GetPortGoods(), plan.destPort) == nil {
		return "", fmt.Errorf("Không xác định được cảng đích")
	}
	if plan.action == stBuyMove {
		if plan.profit <= 0 || len(plan.buys) == 0 {
			return "Chưa có lô hàng sinh lời", nil
		}
		for _, g := range plan.buys {
			if err = deal(g.goodsID, g.qty, stModeBuy); err != nil {
				return fmt.Sprintf("Đã mua %d loại, chưa rời bến", done), err
			}
		}
	} else if plan.action != stMoveSell {
		return "", fmt.Errorf("Chưa có lộ trình hợp lệ")
	}
	if _, err = send(215004, hubBody(k.ID, int64(plan.destPort))); err != nil {
		return "Chưa rời bến", err
	}
	return fmt.Sprintf("Đang tới cảng %d · lãi dự kiến %d", plan.destPort-stWirePortBase, plan.profit), nil
}

// hubTradeChain executes up to maxLegs sequential steps (e.g. sell at port
// then re-read updated capital/prices to buy & sail the next profitable leg).
// Never spends speedup items and stops immediately once sailing or unprofitable.
func (p *EventPlayer) hubTradeChain(ctx context.Context, k hubKey, maxLegs int) (string, error) {
	if k.Type != 150 || maxLegs < 1 {
		return "", fmt.Errorf("Sai lệnh giao dịch chuỗi")
	}
	var notes []string
	for leg := 0; leg < maxLegs; leg++ {
		if leg > 0 && !hubWait(ctx) {
			return fmt.Sprintf("Chuỗi %d bước · %s", leg, notes[len(notes)-1]), ctx.Err()
		}
		msg, err := p.hubTrade(ctx, k)
		if err != nil {
			if len(notes) > 0 {
				return fmt.Sprintf("Chuỗi %d bước (%s) · %s", len(notes), notes[len(notes)-1], msg), err
			}
			return msg, err
		}
		notes = append(notes, msg)
		// Continue chaining only if we just sold cargo in port; once sailing or
		// waiting (no profitable route), stop cleanly.
		if !strings.HasPrefix(msg, "Đã bán ") {
			break
		}
	}
	if len(notes) == 1 {
		return notes[0], nil
	}
	return fmt.Sprintf("Chuỗi %d bước · %s", len(notes), notes[len(notes)-1]), nil
}

type hubScene struct {
	mates  []wyPosLite
	scene  *proto.WeYoundSceneMsg
	grid   *wyGrid
	px, py int32
	opened map[[2]int32]bool
}

func (p *EventPlayer) hubBoard(ctx context.Context, k hubKey) (*hubScene, error) {
	f, e := p.hubSend(ctx, k, 218601, hubBody(k.ID, 0))
	if e != nil {
		return nil, e
	}
	var sc proto.WeYoundSceneMsg
	if pb.Unmarshal(hubBytes(f, 2), &sc) != nil || sc.MapId == nil || sc.GetPlayer().GetPos() == nil {
		return nil, fmt.Errorf("Chưa nhận bản đồ tầng")
	}
	pos := sc.GetPlayer().GetPos()
	grid := wyBuildGrid(wyMapBase(int(sc.GetMapId()), int32(hubNumber(f, 4))), wyViewToCells(sc.GetView()))
	if grid == nil {
		return nil, fmt.Errorf("Thiếu cấu hình tầng %d", sc.GetFloor())
	}
	raw := tmFields(hubBytes(f, 2))
	b := &hubScene{scene: &sc, grid: grid, px: pos.GetX(), py: pos.GetY(), opened: map[[2]int32]bool{}, mates: hubMates(raw, sc.GetFloor(), p.UID)}
	for _, r := range raw {
		if r.n == 7 {
			v := tmFields(r.b)
			b.opened[[2]int32{int32(hubNumber(v, 1)), int32(hubNumber(v, 2))}] = true
		}
	}
	return b, nil
}
func (b *hubScene) bosses(uid uint64) []hubTarget {
	var out []hubTarget
	for _, m := range b.scene.GetMonster() {
		if m.GetId() <= 0 || m.GetDefeat() || m.GetEventConfigId() != 0 || parseBlood(m.GetRemainBloods()) <= 0 || wyMyAttack(m, uid) {
			continue
		}
		for _, c := range b.scene.GetView() {
			if c.GetEvent().GetObjId() == m.GetId() && c.GetPos() != nil {
				out = append(out, hubTarget{fmt.Sprint(m.GetId()), fmt.Sprintf("Boss tầng %d · (%d, %d)", b.scene.GetFloor(), c.GetPos().GetX(), c.GetPos().GetY())})
				break
			}
		}
	}
	return out
}
func (p *EventPlayer) hubWalk(ctx context.Context, k hubKey, b *hubScene, x, y int32) error {
	path := b.grid.movePath(b.px, b.py, x, y)
	if len(path) < 2 {
		return fmt.Errorf("Chưa có đường tiếp cận")
	}
	wp := path[len(path)-2]
	if wp[0] == b.px && wp[1] == b.py {
		return nil
	}
	_, err := p.hubSend(ctx, k, 218603, wyPosBody(k.ID, wp[0], wp[1]))
	return err
}
func (p *EventPlayer) hubAttackBoss(ctx context.Context, k hubKey, b *hubScene, id string) (string, error) {
	for _, m := range b.bosses(p.UID) {
		if m.ID == id {
			for _, c := range b.scene.GetView() {
				if fmt.Sprint(c.GetEvent().GetObjId()) == id {
					x, y := c.GetPos().GetX(), c.GetPos().GetY()
					if err := p.hubWalk(ctx, k, b, x, y); err != nil {
						return "", err
					}
					if _, err := p.hubSend(ctx, k, 218604, tmArg(wyPosBody(k.ID, x, y), 4, 1)); err != nil {
						return "", err
					}
					return "Đã đánh " + m.Name, nil
				}
			}
		}
	}
	return "", fmt.Errorf("Boss đã đổi, đã hạ hoặc đã tham chiến")
}
func (b *hubScene) boxes() [][2]int32 {
	var boxes [][2]int32
	if b.scene.MapId == nil || b.scene.GetMapId() != 0 || b.grid == nil {
		return nil
	}
	for _, n := range b.scene.GetPlayer().GetRewardFloors() {
		if n == b.scene.GetFloor() {
			return nil
		}
	}
	for _, c := range b.grid.cells {
		pos := [2]int32{c.x, c.y}
		if c.typ == wyTileBox && !b.opened[pos] {
			boxes = append(boxes, pos)
		}
	}
	sort.Slice(boxes, func(i, j int) bool {
		if boxes[i][1] == boxes[j][1] {
			return boxes[i][0] < boxes[j][0]
		}
		return boxes[i][1] < boxes[j][1]
	})
	return boxes
}
func (p *EventPlayer) hubIsland(ctx context.Context, k hubKey, op int) (string, error) {
	skip := map[[2]int32]bool{}
	var cfg *proto.WeYoundConfigSync
	var floor, board int32
	_, clan := p.pdClan()
	for step := 0; step <= 10; step++ {
		if step > 0 {
			select {
			case <-time.After(300 * time.Millisecond):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		b, err := p.hubBoard(ctx, k)
		if err != nil {
			return "", err
		}
		if op == 218615 {
			boxes := b.boxes()
			if len(boxes) == 0 {
				return "Chưa có rương tầng thưởng khả dụng", nil
			}
			pos := boxes[p.UID%uint64(len(boxes))]
			if _, err = p.hubSend(ctx, k, op, wyPosBody(k.ID, pos[0], pos[1])); err != nil {
				return "", err
			}
			return fmt.Sprintf("Đã mở rương tầng %d", b.scene.GetFloor()), nil
		}
		if b.scene.GetMapId() == 0 {
			return "Đã tới tầng thưởng, chọn mở rương", nil
		}
		if bosses := b.bosses(p.UID); len(bosses) > 0 {
			return bosses[0].Name + " · tải mục tiêu để đánh", nil
		}
		if step == 10 {
			break
		}
		if cfg == nil {
			floor, board = b.scene.GetFloor(), b.scene.GetMapId()
			detail, e := p.hubPull(ctx, k)
			if e != nil {
				return "Cần đồng bộ cấu hình khám phá", e
			}
			cfg = &proto.WeYoundConfigSync{}
			if pb.Unmarshal(detail.GetDetailConfig().GetUniqueConfig(), cfg) != nil || (cfg.GetActivityId() > 0 && cfg.GetActivityId() != k.ID) {
				return "", fmt.Errorf("Cấu hình khám phá không đúng kỳ")
			}
		}
		if b.scene.GetFloor() != floor || b.scene.GetMapId() != board {
			return "Đã đổi tầng, dừng lượt tìm cũ", nil
		}
		if ok, msg := hubCanDig(b.scene, cfg, time.Now()); !ok {
			return msg, nil
		}
		x, y, ok := hubDigs.pick(k, clan, p.UID, b, skip, time.Now())
		if !ok {
			return "Hết ô có thể tiếp cận hoặc đồng đội đang khám phá", nil
		}
		skip[[2]int32{x, y}] = true
		if e := p.hubWalk(ctx, k, b, x, y); e != nil {
			return "", e
		}
		if _, err = p.hubSend(ctx, k, 218602, wyPosBody(k.ID, x, y)); err != nil {
			return "", err
		}
	}
	return "Đã dừng tìm, chưa thấy Boss khả dụng", nil
}
