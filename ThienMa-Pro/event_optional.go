package tytd_go

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"strconv"
	"strings"
	"sync"
	"tytd_go/internal/proto"
)

type hubGiftPool struct {
	id        int32
	key, name string
	slots     []map[int]string
}

var hubItemLookup = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	var rows [][][]string
	raw, err := pdFiles.ReadFile("phucdia/lookup.json")
	if err == nil && json.Unmarshal(raw, &rows) == nil && len(rows) > 0 {
		for _, r := range rows[0] {
			if len(r) >= 2 && r[0] != "" && r[1] != "" {
				m[r[0]] = r[1]
			}
		}
	}
	return m
})

// OptionalMgr sorts the visible items but writes the original zero-based
// indices. Retain these even for filtered entries. Never assume unlocks.
func hubPool(m *proto.ActivityMallTempMsg) (hubGiftPool, bool) {
	parts := strings.Split(m.GetReward(), ";")
	if len(parts) < 2 || len(parts) > 33 || m.GetId() <= 0 {
		return hubGiftPool{}, false
	}
	sum := sha256.Sum256([]byte(m.GetReward()))
	g := hubGiftPool{id: m.GetId(), name: strings.TrimSpace(m.GetName()), key: fmt.Sprintf("%d/%x", m.GetId(), sum[:8])}
	if g.name == "" {
		g.name = fmt.Sprintf("Gói quà %d", g.id)
	}
	for _, slot := range parts[1:] {
		pool := map[int]string{}
		for idx, line := range strings.Split(slot, "|") {
			reward, lock, _ := strings.Cut(strings.TrimSpace(line), ",")
			if lock != "" {
				continue
			}
			code, amount, valid := strings.Cut(reward, "=")
			id, e := strconv.ParseInt(code, 10, 32)
			n, err := strconv.ParseInt(amount, 10, 64)
			if !valid || e != nil || err != nil || id <= 0 || n <= 0 {
				continue
			}
			label := hubItemLookup()[code]
			if label == "" {
				label = "Vật phẩm " + code
			}
			pool[idx] = fmt.Sprintf("%s ×%d", label, n)
		}
		if len(pool) == 0 {
			return hubGiftPool{}, false
		}
		g.slots = append(g.slots, pool)
	}
	return g, true
}
func hubCurrentPicks(data []byte, id int32) (map[int]int, bool) {
	out := map[int]int{}
	for _, row := range tmFields(data) {
		if row.n != 1 || row.b == nil {
			continue
		}
		body := tmFields(row.b)
		if hubNumber(body, 1) != int64(id) {
			continue
		}
		for _, f := range body {
			if f.n != 2 || f.b == nil {
				continue
			}
			ix, option := -1, -1
			for _, v := range tmFields(f.b) {
				if v.b != nil {
					continue
				}
				if v.n == 1 {
					ix = int(v.i)
				}
				if v.n == 2 {
					option = int(v.i)
				}
			}
			if ix < 0 || option < 0 {
				continue
			}
			if _, ok := out[ix]; ok {
				return nil, false
			}
			out[ix] = option
		}
	}
	return out, true
}
func (g hubGiftPool) ready(data []byte) bool {
	picks, ok := hubCurrentPicks(data, g.id)
	if !ok || len(picks) != len(g.slots) {
		return false
	}
	for i, slot := range g.slots {
		choice, ok := picks[i]
		if !ok || slot[choice] == "" {
			return false
		}
	}
	return true
}
func (g hubGiftPool) request(activity int32, target string) ([]byte, error) {
	prefix := g.key + "/"
	if !strings.HasPrefix(target, prefix) {
		return nil, fmt.Errorf("Danh sách quà vừa thay đổi")
	}
	choices := strings.Split(strings.TrimPrefix(target, prefix), ".")
	if len(choices) != len(g.slots) {
		return nil, fmt.Errorf("Cần chọn đủ từng ô quà")
	}
	body := hubBody(g.id)
	for i, s := range choices {
		v, e := strconv.Atoi(s)
		if e != nil || v < 0 || g.slots[i][v] == "" || s != strconv.Itoa(v) {
			return nil, fmt.Errorf("Lựa chọn không khả dụng")
		}
		item := tmArg(tmArg(nil, 1, int64(i)), 2, int64(v))
		body = protowire.AppendBytes(protowire.AppendTag(body, 2, protowire.BytesType), item)
	}
	return protowire.AppendBytes(protowire.AppendTag(hubBody(activity), 2, protowire.BytesType), body), nil
}
func (p *EventPlayer) hubOptional(ctx context.Context, d hubRequest) (string, error) {
	k := d.Event
	if k.Type != 26 {
		return "", fmt.Errorf("Sai loại quà tự chọn")
	}
	a, e := p.hubPull(ctx, k)
	if e != nil {
		return "", e
	}
	pools := hubChoices(a).Pools
	if d.Action == "targets" {
		var choices []hubTarget
		for _, g := range pools {
			for i, slot := range g.slots {
				for ix, name := range slot {
					choices = append(choices, hubTarget{fmt.Sprintf("%s/%d/%d", g.key, i, ix), g.name + " · " + name})
				}
			}
		}
		p.hub.mu.Lock()
		if p.hub.targets == nil {
			p.hub.targets = map[hubKey][]hubTarget{}
		}
		p.hub.targets[k] = choices
		p.hub.mu.Unlock()
		return fmt.Sprintf("%d gói 0đ có thể chọn quà", len(pools)), nil
	}
	if d.Action != "selectGift" || !d.Confirm {
		return "", fmt.Errorf("Cần xác nhận chọn quà")
	}
	for _, g := range pools {
		if !strings.HasPrefix(d.Target, g.key+"/") {
			continue
		}
		b, e := g.request(k.ID, d.Target)
		if e != nil {
			return "", e
		}
		result, e := p.hubSend(ctx, k, 21014, b)
		if e != nil {
			return "Chưa lưu được lựa chọn", e
		}
		if reply := hubBytes(result, 2); len(reply) > 0 {
			raw := protowire.AppendBytes(protowire.AppendTag(nil, 1, protowire.BytesType), reply)
			picks, ok := hubCurrentPicks(raw, g.id)
			valid := ok && len(picks) == len(g.slots)
			parts := strings.Split(strings.TrimPrefix(d.Target, g.key+"/"), ".")
			for i, want := range parts {
				n, exists := picks[i]
				if !exists || strconv.Itoa(n) != want {
					valid = false
				}
			}
			if !valid {
				return "", fmt.Errorf("Lựa chọn trả về chưa khớp, cần đọc lại")
			}
		}
		return "Đã lưu lựa chọn · dùng Nhận gói 0đ để lấy quà", nil
	}
	return "", fmt.Errorf("Gói không còn miễn phí hoặc các ô đã thay đổi")
}
