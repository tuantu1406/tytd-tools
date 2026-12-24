package tytd_go

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"tytd_go/internal/proto"
)

// Rules shared by the H5 fund progress widgets and task list. In
// particular a task's type is independent from its enclosing activity type.
func hubThreshold(c *proto.ActivityConditionConfig) (int64, bool) {
	p := c.GetParam()
	number := func(i int) (int64, bool) {
		if i >= len(p) {
			return 0, false
		}
		n, e := strconv.ParseInt(strings.TrimSpace(p[i]), 10, 64)
		return n, e == nil && n >= 0
	}
	switch c.GetType() {
	case 3, 31, 52, 27, 131, 55, 400, 85, 505:
		return 1, true
	case 70, 171:
		n, ok := number(1)
		return n, ok && n > 0
	case 431:
		hi, a := number(0)
		lo, b := number(1)
		if !a || !b || hi > (math.MaxInt64-lo)/10000 {
			return 0, false
		}
		n := hi*10000 + lo
		return n, n > 0
	default:
		n, ok := number(0)
		return n, ok && n > 0
	}
}
func hubMet(c *proto.ActivityConditionConfig, r *proto.ActivityConditionData) bool {
	if c == nil || r == nil || r.GetIsGetReward() {
		return false
	}
	threshold, ok := hubThreshold(c)
	if !ok {
		return false
	}
	raw := strings.TrimSpace(r.GetValue())
	switch c.GetType() {
	case 3, 31, 52, 27, 131, 55, 400:
		if strings.EqualFold(raw, "true") {
			return true
		}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	return err == nil && value >= threshold
}

func hubFundFrame(k hubKey) []byte {
	if k.ID <= 0 {
		return nil
	}
	body := tmArg(nil, 1, int64(k.ID))
	switch k.Type {
	case 18:
		return body
	case 21:
		return tmArg(body, 2, 43)
	}
	return nil
}

func hubFundProgress(k hubKey, a *proto.ActivityCommonData) (ready, claimed, total int) {
	rows := map[int32]*proto.ActivityConditionData{}
	for _, r := range a.GetConditionDataList() {
		rows[r.GetConditionId()] = r
	}
	seen := map[int32]bool{}
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
		id := c.GetConditionId()
		if id <= 0 || seen[id] || k.Type == 21 && c.GetType() != 43 {
			continue
		}
		seen[id] = true
		total++
		row := rows[id]
		if row == nil {
			continue
		}
		if row.GetIsGetReward() {
			claimed++
			continue
		}
		if hubMet(c, row) {
			ready++
		}
	}
	return
}

func (p *EventPlayer) hubFund(k hubKey, a *proto.ActivityCommonData, inspect bool, free int) (string, error) {
	ready, claimed, total := hubFundProgress(k, a)
	status := fmt.Sprintf("Quỹ đã nhận %d/%d · đủ tiến độ %d · gói 0đ %d", claimed, total, ready, free)
	if inspect {
		return status, nil
	}
	if total == 0 {
		return "", fmt.Errorf("Thiếu cấu hình quỹ")
	}
	if ready == 0 {
		return "Chưa thấy mốc quỹ đủ tiến độ", nil
	}
	body := hubFundFrame(k)
	if body == nil {
		return "", fmt.Errorf("Sai loại quỹ")
	}
	if _, err := p.tmRequest(21010, body, ""); err != nil {
		return "Nhận quỹ ·", err
	}
	return "Máy chủ xác nhận nhận thưởng quỹ", nil
}

// Count only advertised ticket sources. A successful sweep is not proof
// of an inventory change. Never infer bag balance from configured rewards.
func hubTicketSummary(a *proto.ActivityCommonData, opts hubOptions, item int) string {
	if item <= 0 || int64(item) > math.MaxInt32 {
		return ""
	}
	ready, free, claimed := map[int32]bool{}, map[int32]bool{}, map[int32]bool{}
	for _, id := range opts.Goals {
		ready[id] = true
	}
	for _, id := range opts.Free {
		free[id] = true
	}
	for _, v := range a.GetConditionDataList() {
		if v.GetIsGetReward() {
			claimed[v.GetConditionId()] = true
		}
	}
	var available, waiting, packs int
	cc := a.GetDetailConfig().GetCommonConfig()
	for _, c := range cc.GetConditionConfig() {
		id := c.GetConditionId()
		if id <= 0 || claimed[id] || kuRewardCountFor(c.GetRewards(), int32(item)) <= 0 {
			continue
		}
		claimed[id] = true
		if ready[id] {
			available++
		} else {
			waiting++
		}
	}
	for _, c := range cc.GetMallConfig() {
		m := c.GetMallTempMsg()
		if free[m.GetId()] && kuRewardCountFor(m.GetReward(), int32(item)) > 0 {
			packs++
			delete(free, m.GetId())
		}
	}
	return fmt.Sprintf(" · Nguồn vé theo cấu hình · %d mốc đủ điều kiện, %d mốc chưa xác nhận, %d gói 0đ", available, waiting, packs)
}
