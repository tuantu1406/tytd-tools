package tytd_go

import (
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"sort"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

func pdInt(b []byte, field protowire.Number) (uint64, bool) {
	for len(b) > 0 {
		n, t, k := protowire.ConsumeTag(b)
		if k < 0 {
			break
		}
		b = b[k:]
		if n == field && t == protowire.VarintType {
			v, l := protowire.ConsumeVarint(b)
			return v, l > 0
		}
		l := protowire.ConsumeFieldValue(n, t, b)
		if l < 0 {
			break
		}
		b = b[l:]
	}
	return 0, false
}
func pdBytes(b []byte, field protowire.Number) []byte {
	_, v := tylooExtractFieldBytes(b, field)
	return v
}
func (p *Player) pdMark(key, msg string) {
	p.pdStates.Store(key, time.Now().In(chuotScheduleZone()).Format("15:04:05")+" · "+msg)
}
func (p *Player) pdSummary() []string {
	var a []string
	p.pdStates.Range(func(k, v any) bool { a = append(a, k.(string)+" · "+v.(string)); return true })
	sort.Strings(a)
	return a
}
func (p *Player) pdHold(msg string) { p.pdHeld.Store(true); p.pdMark("Trang bị", msg) }
func pdPower(s string) bool {
	if s == "" || strings.Trim(s, "0") == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func (p *Player) pdCanProcess(drops []chopEquipDrop) bool {
	if !p.pdResolve.Load() || p.pdPaused.Load() || p.pdHeld.Load() {
		p.pdHold("Giữ đồ, chưa cho phép phân giải")
		return false
	}
	if p.AutoEquipPower {
		for _, d := range drops {
			if d.ID <= 0 || d.EquipID <= 0 || !pdPower(p.getFightValue()) || !pdPower(d.FightValue) {
				p.pdHold("Thiếu Yêu Lực để so sánh, giữ đồ")
				return false
			}
		}
	}
	return true
}
func (p *Player) pdObserve(kind string, b []byte) {
	var key string
	switch kind {
	case SERVER_HOMELAND_DISPATCH:
		key = "Chuột"
	case SERVER_RANK_BATTLE_CHALLENGE:
		key = "Đấu Pháp"
	case SERVER_TASK_GET_REWARD:
		key = "Nhiệm vụ"
	case SERVER_BANG_NHANQUA_SOINOI:
		key = "Rương bang"
	case SERVER_EQUIP_DEAL_RESP:
		key = "Xử lý đồ"
	case SERVER_MALL_BUY_GOODS, SERVER_ACTIVITY_BUY_GOODS:
		key = "Mua gói"
	case SERVER_CHAT_CAY:
		key = "Chặt cây"
	default:
		return
	}
	ret, ok := pdInt(b, 1)
	if !ok {
		p.pdMark(key, "Chưa có mã kết quả")
		return
	}
	if ret != 0 {
		msg := fmt.Sprintf("Máy chủ trả mã %d", ret)
		if ret == 1623 {
			msg = "Chưa đủ điều kiện (1623)"
		} else if ret == 1 && kind == SERVER_TASK_GET_REWARD {
			msg = "Hệ thống chưa mở (1)"
		}
		p.pdMark(key, msg)
		return
	}
	msg := "Máy chủ chấp nhận"
	switch kind {
	case SERVER_HOMELAND_DISPATCH:
		msg = "Đã nhận lệnh, chưa xác nhận thu xong"
	case SERVER_RANK_BATTLE_CHALLENGE:
		msg = "Đã nhận trận, chưa rõ thắng thua"
		if win, found := pdInt(pdBytes(b, 2), 2); found {
			if win == 1 {
				msg = "Thắng"
			} else if win == 0 {
				msg = "Thua"
			}
		}
	case SERVER_CHAT_CAY:
		_, drops := parseDreamRespDrops(b)
		msg = fmt.Sprintf("Đã chặt · %d món trang bị", len(drops))
	}
	p.pdMark(key, msg)
}
func (r pdPolicy) pdPack(m *proto.ActivityMallTempMsg) bool {
	if m == nil || m.GetId() <= 0 || m.GetPriceAdd() != 0 {
		return false
	}
	blank := func(x string) bool { return x == "" || x == "0" }
	if !blank(m.GetRechargeId()) || !blank(m.GetFundParam()) || !blank(m.GetParam()) {
		return false
	}
	return r.allows(m.GetPrice())
}
