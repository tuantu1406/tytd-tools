package tytd_go

import (
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
)

// GodIsland.proto, Bag.proto and ActivityBase.proto, as shipped with the H5 client.
type tmStock struct {
	clanID        uint64
	clanName      string
	clanKnown     bool
	mu            sync.Mutex
	pending       map[string]chan []byte
	stock         map[int]int64
	eventItems    map[int]int64
	eventRevision map[int]uint64
	eventDirty    map[int]bool
	last          map[int]time.Time
}
type tmField struct {
	n int
	i int64
	b []byte
}

func tmFields(data []byte) []tmField {
	var out []tmField
	for len(data) > 0 {
		n, t, k := protowire.ConsumeTag(data)
		if k < 0 {
			return nil
		}
		data = data[k:]
		m := protowire.ConsumeFieldValue(n, t, data)
		if m < 0 {
			return nil
		}
		switch t {
		case protowire.VarintType:
			x, _ := protowire.ConsumeVarint(data)
			out = append(out, tmField{n: int(n), i: int64(x)})
		case protowire.BytesType:
			b, _ := protowire.ConsumeBytes(data)
			out = append(out, tmField{n: int(n), b: b})
		}
		data = data[m:]
	}
	return out
}
func tmArg(b []byte, n int, v int64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, protowire.Number(n), protowire.VarintType), uint64(v))
}
func (p *EventPlayer) tmInbox(code string, b []byte) bool {
	if code == SERVER_WS_BASE_DATA {
		if gid := hubNumber(tmFields(b), 1); gid > 0 {
			p.hub.mu.Lock()
			p.hub.warGroup = gid
			p.hub.mu.Unlock()
		}
	}
	if code == SERVER_ACTIVITY_DETAIL {
		p.hubDetail(b)
	}
	s := &p.tmStock
	if code == "0065" || code == SERVER_CLAN_INFO || code == SERVER_CLAN_INFO_2 {
		p.pdClanUpdate(code, b)
	}
	if code == "4652" {
		p.resources.observe(b)
	}
	if code == "012d" {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.stock == nil {
			s.stock = map[int]int64{}
		}
		for _, f := range tmFields(b) {
			if f.n != 1 {
				continue
			}
			id := 0
			n := int64(-1)
			for _, item := range tmFields(f.b) {
				if item.n == 1 {
					id = int(item.i)
				}
				if item.n == 2 {
					if x, err := strconv.ParseInt(string(item.b), 10, 64); err == nil {
						n = x
					}
				}
			}
			if id > 0 && n >= 0 {
				if s.eventItems == nil {
					s.eventItems = map[int]int64{}
				}
				s.eventItems[id] = n
				if s.eventRevision == nil {
					s.eventRevision = make(map[int]uint64)
				}
				s.eventRevision[id]++
				if s.eventDirty != nil {
					delete(s.eventDirty, id)
				}
			}
			if n >= 0 && (id == 100000 || id == 105342 || id == 105343) {
				s.stock[id] = n
			}
		}
		return false
	}
	s.mu.Lock()
	ch := s.pending[code]
	if ch != nil {
		delete(s.pending, code)
	}
	s.mu.Unlock()
	if ch == nil {
		return false
	}
	ch <- append([]byte(nil), b...)
	return true
}
func (p *EventPlayer) tmBag() map[int]int64 {
	s := &p.tmStock
	s.mu.Lock()
	defer s.mu.Unlock()
	bag := map[int]int64{}
	for k, v := range s.stock {
		bag[k] = v
	}
	return bag
}
func (p *EventPlayer) tmCall(d tmCmd, cmd int, args ...int64) ([]tmField, error) {
	if p.tmSeat().scope() != d.Scope || p.tmSeat().Activity != d.Activity || !p.Running {
		return nil, fmt.Errorf("Phiên đã đổi")
	}
	msg := tmArg(nil, 1, int64(d.Activity))
	for i, a := range args {
		msg = tmArg(msg, i+2, a)
	}
	return p.tmRequest(cmd, msg, d.Scope)
}
func (p *EventPlayer) tmRequest(cmd int, msg []byte, scope string) ([]tmField, error) {
	code := fmt.Sprintf("%04x", cmd%100000)
	if cmd < 100000 {
		code = fmt.Sprintf("%04x", cmd-20000)
	}
	s := &p.tmStock
	s.mu.Lock()
	if s.pending == nil {
		s.pending = map[string]chan []byte{}
		s.last = map[int]time.Time{}
	}
	if s.pending[code] != nil || time.Since(s.last[cmd]) < 50*time.Millisecond {
		s.mu.Unlock()
		return nil, fmt.Errorf("Đang chờ máy chủ")
	}
	ch := make(chan []byte, 1)
	s.pending[code] = ch
	s.last[cmd] = time.Now()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.pending[code] == ch {
			delete(s.pending, code)
		}
		s.mu.Unlock()
	}()

	p.write(pack.Pack(fmt.Sprintf("%08x", cmd), msg, p.UID))
	select {
	case <-p.ctx.Done():
		return nil, fmt.Errorf("Đã ngắt kết nối")
	case <-time.After(5 * time.Second):
		return nil, fmt.Errorf("Không có phản hồi cho %d", cmd)
	case b := <-ch:
		if scope != "" && p.tmSeat().scope() != scope {
			return nil, fmt.Errorf("Đã đổi trận")
		}
		fields := tmFields(b)
		for _, f := range fields {
			if f.n == 1 && f.b == nil {
				if f.i != 0 {
					return nil, fmt.Errorf("Mã %d", f.i)
				}
				return fields, nil
			}
		}
		return nil, fmt.Errorf("Thiếu kết quả máy chủ")
	}
}

type tmRankLine struct {
	ID, Name    string
	Rank, Score int64
}

func (p *EventPlayer) tmRanking(d tmCmd) (any, error) {
	v := p.tmSeat()
	fields, err := p.tmCall(d, 206802, int64(v.Floor), int64(v.Group))
	if err != nil {
		return nil, err
	}
	var result []tmRankLine
	for _, f := range fields {
		if f.n == 2 && f.i != int64(v.Group) || f.n == 3 && f.i != int64(v.Floor) {
			return nil, fmt.Errorf("Sai nhóm hoặc tầng")
		}
		if f.n != 4 {
			continue
		}
		var line tmRankLine
		for _, r := range tmFields(f.b) {
			switch r.n {
			case 1:
				line.ID = fmt.Sprint(r.i)
			case 2:
				line.Name = string(r.b)
			case 5:
				line.Rank = r.i
			case 6:
				line.Score = r.i
			}
		}
		if line.ID != "" {
			result = append(result, line)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("Chưa có bảng điểm")
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Rank == result[j].Rank {
			return result[i].Score > result[j].Score
		}
		return result[i].Rank < result[j].Rank
	})
	return result, nil
}

type tmMilestone struct {
	ID         int32
	Need, Have int64
	Done       bool
	Reward     string
}

func tmMilestones(a *proto.ActivityCommonData) []tmMilestone {
	progress := map[int32]*proto.ActivityConditionData{}
	for _, r := range a.GetConditionDataList() {
		progress[r.GetConditionId()] = r
	}
	var out []tmMilestone
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
		if c.GetType() != 84 || len(c.GetParam()) == 0 || c.GetConditionId() <= 0 {
			continue
		}
		r := progress[c.GetConditionId()]
		need, _ := strconv.ParseInt(c.GetParam()[0], 10, 64)
		have, _ := strconv.ParseInt(r.GetValue(), 10, 64)
		out = append(out, tmMilestone{c.GetConditionId(), need, have, r.GetIsGetReward(), c.GetRewards()})
	}
	return out
}
func tmReward(fields []tmField) string {
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			return string(f.b)
		}
	}
	return "đã nhận"
}
func (p *EventPlayer) tmGifts(d tmCmd, e *giEvent) (any, error) {
	switch d.Action {
	case "rank":
		return p.tmRanking(d)
	case "hour":
		p.GodIslandMu.Lock()
		n := e.tmPool
		p.GodIslandMu.Unlock()
		if n <= 0 {
			return "Chưa tích lũy đủ", nil
		}
		fields, err := p.tmCall(d, 233309)
		if err != nil {
			return nil, err
		}
		p.GodIslandMu.Lock()
		e.tmPool = 0
		p.GodIslandMu.Unlock()
		return "Quà tích lũy · " + tmReward(fields), nil
	case "records":
		var history []string
		for _, cmd := range []int{206852, 206813} {
			fields, err := p.tmCall(d, cmd)
			if err != nil {
				return nil, err
			}
			title := "Phát"
			if cmd == 206813 {
				title = "Nhận"
			}
			for _, f := range fields {
				if f.n != 2 {
					continue
				}
				text := title
				for _, part := range tmFields(f.b) {
					if part.n == 1 || part.n == 2 {
						text += " · " + string(part.b)
					}
				}
				history = append(history, text)
			}
		}
		if len(history) == 0 {
			return "Chưa có lịch sử", nil
		}
		return strings.Join(history, "\n"), nil
	case "milestones":
		p.GodIslandMu.Lock()
		list := append([]tmMilestone(nil), e.tmMilestones...)
		p.GodIslandMu.Unlock()
		n := 0
		for _, r := range list {
			if r.Done || r.Need <= 0 || r.Have < r.Need {
				continue
			}
			if n > 0 {
				time.Sleep(90 * time.Millisecond)
			}
			if _, err := p.tmCall(d, 21045, int64(r.ID)); err != nil {
				return nil, fmt.Errorf("Đã nhận %d mốc · %w", n, err)
			}
			n++
		}
		return fmt.Sprintf("Đã nhận %d/%d mốc Nạp Bang · không nạp tiền", n, len(list)), nil
	case "donate":
		if !d.Paid {
			return nil, fmt.Errorf("Cần xác nhận Huyền Tinh")
		}
		p.GodIslandMu.Lock()
		ids := append([]int32(nil), e.LiquidIDs...)
		p.GodIslandMu.Unlock()
		n := int64(0)
		bag := p.tmRead(time.Now()).Bag
		seen := map[int32]bool{}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			qty := bag[int(id)]
			if qty <= 0 || qty > 100000 || qty > d.Items[int(id)] {
				continue
			}
			if n > 0 {
				time.Sleep(100 * time.Millisecond)
			}
			for j := int64(0); j < qty; j++ {
				if j > 0 {
					time.Sleep(100 * time.Millisecond)
				}
				if _, err := p.tmCall(d, 206851, int64(id), 1); err != nil {
					return nil, fmt.Errorf("Đã phát %d · %w", n, err)
				}
				n++
			}
		}
		return fmt.Sprintf("Đã phát %d Huyền Tinh", n), nil
	case "quick":
		p.GodIslandMu.Lock()
		quick := e.TMParams["GODISLAND_QUICK_CLICK"] == "0"
		p.GodIslandMu.Unlock()
		if !quick {
			return nil, fmt.Errorf("Chưa đủ điều kiện nhận nhanh")
		}
		fields, err := p.tmCall(d, 206839, 0)
		if err != nil {
			return nil, err
		}
		return "Phúc lợi · " + tmReward(fields), nil
	case "useall":
		v := p.tmRead(time.Now())
		owned := p.tmBag()[105342]
		if !d.Paid || owned <= 0 || v.BallMax <= v.Ball || !v.BallKnown || v.Epoch-v.BallTime > 75000 {
			return nil, fmt.Errorf("Kiểm tra lại túi và sức chứa Bóng")
		}
		count := min(owned, (v.BallMax-v.Ball)/5, int64(d.Count))
		if count > int64(d.Count) || count <= 0 {
			return nil, fmt.Errorf("Bóng không còn chỗ")
		}
		p.tmCache.mu.Lock()

		if time.Since(p.tmCache.lastAction) < 5*time.Second {
			p.tmCache.mu.Unlock()
			return nil, fmt.Errorf("Vừa dùng vật phẩm")
		}
		p.tmCache.lastAction = time.Now()
		p.tmCache.mu.Unlock()
		fields, err := p.tmCall(d, 206837, count)
		if err != nil {
			return nil, err
		}
		var cur, maxVal *string
		for _, f := range fields {
			val := string(f.b)
			if f.n == 3 {
				cur = &val
			}
			if f.n == 4 {
				maxVal = &val
			}
		}
		p.giCacheBallPower(e, cur, maxVal)
		return fmt.Sprintf("Dùng %d Quy Linh · %s", count, tmReward(fields)), nil
	}
	return nil, fmt.Errorf("Lệnh không hợp lệ")
}
