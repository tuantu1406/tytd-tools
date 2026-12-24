package tytd_go

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

// Count calendar days from the actual opening in Vietnam. Good Fortune uses the first unfinished day.
// The client uses different values for paid repairs. Never send those here.
func hubSignPlan(k hubKey, a *proto.ActivityCommonData, now time.Time) (int32, string, error) {
	if k.Type == 13 {
		return hubLoginSign(k, a, now)
	}
	if a.GetActivityId() != k.ID || (k.Type != 99 && k.Type != 107) {
		return 0, "", fmt.Errorf("Sai kỳ điểm danh")
	}
	day := now.In(ictZone)
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, ictZone)
	today := 0
	if k.Type == 99 {
		if k.Start <= 0 || now.UnixMilli() < k.Start || k.End > 0 && now.UnixMilli() >= k.End {
			return 0, "", fmt.Errorf("Thiếu ngày mở hoặc ngoài kỳ điểm danh")
		}
		d := time.UnixMilli(k.Start).In(ictZone)
		first := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, ictZone)
		today = int(start.Sub(first)/(24*time.Hour)) + 1
	}
	if k.Type == 107 {
		last := hubNumber(tmFields(a.GetPlayerData()), 3)
		if last >= start.UnixMilli() {
			return 0, "Hôm nay đã điểm danh", nil
		}
	}
	progress := map[int32]*proto.ActivityConditionData{}
	for _, r := range a.GetConditionDataList() {
		progress[r.GetConditionId()] = r
	}
	target := int32(0)
	best := 0
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
		id := c.GetConditionId()
		// The template ID can differ from the live activity. hubPull already
		// checked the enclosing activity and main config. Use their ID on send.
		if id <= 0 || len(c.GetParam()) == 0 {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(c.GetParam()[0]))
		if err != nil || n < 1 {
			continue
		}
		r := progress[id]
		if k.Type == 99 {
			if n != today {
				continue
			}
			if r.GetIsGetReward() {
				return 0, "Hôm nay đã điểm danh", nil
			}
		} else {
			if r.GetIsGetReward() {
				continue
			}
			if v, err := strconv.Atoi(r.GetValue()); err == nil && v >= n {
				continue
			}
		}
		if best == 0 || n < best {
			best = n
			target = id
		} else if best == n && target != id {
			return 0, "", fmt.Errorf("Trùng mốc điểm danh")
		}
	}
	if target == 0 {
		return 0, "Không có mốc điểm danh miễn phí phù hợp", nil
	}
	return target, fmt.Sprintf("Điểm danh miễn phí ngày %d", best), nil
}
func hubSignFrame(k hubKey, id int32) (int, []byte) {
	if id <= 0 {
		return 0, nil
	}
	b := tmArg(tmArg(nil, 1, int64(k.ID)), 2, int64(id))
	switch k.Type {
	case 13:
		return 21004, b
	case 99:
		return 209901, tmArg(b, 3, 0)
	case 107:
		return 210701, tmArg(b, 3, 1)
	}
	return 0, nil
}

// SignInView.RefreshState reads the final progress value, then indexes
// conditionConfig in its original order. No calendar or paid repair here.
func hubLoginSign(k hubKey, a *proto.ActivityCommonData, now time.Time) (int32, string, error) {
	if k.Type != 13 || !hubDetailMatches(k, a) || k.Start > now.UnixMilli() || k.End > 0 && now.UnixMilli() >= k.End {
		return 0, "", fmt.Errorf("Ngoài kỳ điểm danh đăng nhập")
	}
	rows := a.GetConditionDataList()
	cfg := a.GetDetailConfig().GetCommonConfig().GetConditionConfig()
	if len(rows) == 0 || len(cfg) == 0 {
		return 0, "Chưa có dữ liệu ngày đăng nhập", nil
	}
	day, e := strconv.Atoi(strings.TrimSpace(rows[len(rows)-1].GetValue()))
	if e != nil {
		return 0, "", fmt.Errorf("Chưa đọc được ngày đăng nhập")
	}
	if day < 1 {
		day = 1
	}
	if day > len(cfg) {
		day = len(cfg)
	}
	c := cfg[day-1]
	if c.GetConditionId() <= 0 || len(c.GetParam()) == 0 || c.GetRewards() == "" {
		return 0, "", fmt.Errorf("Cấu hình điểm danh chưa đủ")
	}
	need, e := strconv.ParseInt(strings.TrimSpace(c.GetParam()[0]), 10, 64)
	if e != nil || need < 1 {
		return 0, "", fmt.Errorf("Thiếu ngưỡng đăng nhập")
	}
	var row *proto.ActivityConditionData
	for _, r := range rows {
		if r.GetConditionId() == c.GetConditionId() {
			if row != nil {
				return 0, "", fmt.Errorf("Dữ liệu ngày đăng nhập bị trùng")
			}
			row = r
		}
	}
	if row == nil {
		return 0, "Chưa có tiến độ đăng nhập hôm nay", nil
	}
	if row.GetIsGetReward() {
		return 0, fmt.Sprintf("Đã nhận quà ngày %d", day), nil
	}
	value, e := strconv.ParseInt(strings.TrimSpace(row.GetValue()), 10, 64)
	if e != nil || value < need {
		return 0, fmt.Sprintf("Chưa đủ điều kiện nhận quà ngày %d", day), nil
	}
	return c.GetConditionId(), fmt.Sprintf("Điểm danh miễn phí ngày %d", day), nil
}
