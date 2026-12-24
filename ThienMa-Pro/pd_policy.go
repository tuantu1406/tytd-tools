package tytd_go

import (
	"fmt"
	"strings"
	"time"
	"tytd_go/internal/model"
)

type pdPolicy struct {
	mouse, chop, priority, days                string
	noPeach, noBottle, noCrystal, jade, donate bool
}

func pdParseHours(raw string, max int) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	bad := fmt.Errorf("Nhập tối đa %d khung dạng 08:00-11:30, không trùng giờ bắt đầu và kết thúc", max)
	parts := strings.Split(raw, ",")
	if len(parts) > max {
		return "", bad
	}
	for i, part := range parts {
		pair := strings.Split(part, "-")
		if len(pair) != 2 {
			return "", bad
		}
		for j, v := range pair {
			t, e := time.Parse("15:04", strings.TrimSpace(v))
			if e != nil {
				return "", bad
			}
			pair[j] = t.Format("15:04")
		}
		if pair[0] == pair[1] {
			return "", bad
		}
		parts[i] = strings.Join(pair, "-")
	}
	return strings.Join(parts, ","), nil
}
func pdInHours(csv string, now time.Time) bool {
	if csv == "" {
		return true
	}
	hm := now.In(chuotScheduleZone()).Format("15:04")
	for _, v := range strings.Split(csv, ",") {
		if len(v) != 11 {
			continue
		}
		a, b := v[:5], v[6:]
		if a < b && hm >= a && hm < b || a > b && (hm >= a || hm < b) {
			return true
		}
	}
	return false
}
func (p *Player) policy() pdPolicy {
	if v := p.pdRules.Load(); v != nil {
		return *v
	}
	return pdPolicy{}
}
func (p *Player) setPolicy(u *model.User) {
	p.pdRules.Store(&pdPolicy{u.PDMouseHours, u.PDChopHours, u.PDPriority, u.PDEventDays, u.PDNoPeach, u.PDNoBottle, u.PDNoCrystal, u.PDJade, u.PDDonate})
}
func (r pdPolicy) pick(min, order map[string]int, old bool) bool {
	if r.noPeach {
		delete(min, "peach")
	}
	if r.noBottle {
		delete(min, "bottle")
	}
	if r.noCrystal {
		delete(min, "luuly")
	}
	switch r.priority {
	case "peach", "bottle", "luuly":
		order[r.priority] = 0
		return true
	case "none":
		return false
	}
	return old
}
func (r pdPolicy) allows(price string) bool {
	if r.jade && strings.HasPrefix(price, "100000=") && pdPower(strings.TrimPrefix(price, "100000=")) {
		return true
	}
	price = strings.TrimSpace(price)
	if price == "0" {
		return true
	}
	id, v, ok := strings.Cut(price, "=")
	if !ok || v != "0" || id == "" {
		return false
	}
	for _, d := range id {
		if d < '0' || d > '9' {
			return false
		}
	}
	return true
}
func (p *Player) mouseAllowed() bool {
	return !p.pdPaused.Load() && p.ChuotRun && pdInHours(p.policy().mouse, time.Now())
}
func (p *Player) chopAllowed() bool {
	return !p.pdHeld.Load() && !p.pdPaused.Load() && pdInHours(p.policy().chop, time.Now())
}

func (p *Player) pdEventDay() bool {
	return !p.pdPaused.Load() && pdDay(p.policy().days, time.Now().In(chuotScheduleZone()).Weekday())
}
func (p *Player) pdOn(k string) bool { return p.pdBlocked.Load()&pdBits[k] == 0 }
