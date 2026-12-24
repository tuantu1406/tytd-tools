package tytd_go

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

type tmLine struct {
	ID                int32
	Unit, Count, Gems int64
}
type tmBill struct {
	Lines []tmLine
	Total int64
	Key   string
}

func tmOfferLine(o tmOffer, mode string) (tmLine, bool) {
	var l tmLine
	if o.ID <= 0 || o.Blocked || o.Limit <= 0 || o.Limit > 100000 || o.Recharge != "" && o.Recharge != "0" || strings.HasPrefix(strings.TrimSpace(o.Param), "3|") {
		return l, false
	}
	currency, price, ok := strings.Cut(o.Price, "=")
	if !ok || !(mode == "jade" && currency == "100000" || mode == "essence" && currency == "105343") {
		return l, false
	}
	unit, err := strconv.ParseInt(price, 10, 32)
	if err != nil || unit <= 0 {
		return l, false
	}
	for _, p := range strings.Split(o.Reward, "|") {
		id, qty, ok := strings.Cut(p, "=")
		if id != "105342" || !ok {
			continue
		}
		gems, err := strconv.ParseInt(qty, 10, 32)
		if err != nil || gems <= 0 {
			return l, false
		}
		return tmLine{o.ID, unit, o.Left, gems}, true
	}
	return l, false
}
func tmPriceList(offers []tmOffer, mode string, d tmCmd) tmBill {
	var b tmBill
	seen := map[int32]bool{}
	for _, o := range offers {
		l, ok := tmOfferLine(o, mode)
		if !ok || l.Count <= 0 || l.Count > o.Limit || seen[o.ID] {
			continue
		}
		seen[o.ID] = true
		b.Lines = append(b.Lines, l)
		b.Total += l.Unit * l.Count
	}
	sort.Slice(b.Lines, func(i, j int) bool { return b.Lines[i].ID < b.Lines[j].ID })
	raw, _ := json.Marshal([]any{d.Scope, d.Account, d.Activity, mode, b.Lines})
	b.Key = fmt.Sprintf("%x", sha256.Sum256(raw))
	return b
}
func tmGoal(maximum int64, level int32) int64 {
	if level == 36 {
		return maximum/20*7 + maximum%20*7/20 + 1
	}
	if level != 50 && level != 75 {
		return maximum
	}
	return maximum/100*int64(level) + (maximum%100*int64(level)+99)/100
}
func tmNeeded(v tmView, level int32, owned int64) int64 {
	if !v.Known || !v.BallKnown || level == 0 || owned <= 0 || v.Ball < 0 || v.BallMax <= v.Ball {
		return 0
	}
	missing := tmGoal(v.Max, level) - v.Power - v.Ball
	if missing <= 0 {
		return 0
	}
	return min((missing-1)/5+1, (v.BallMax-v.Ball)/5, owned, 100000)
}
func (p *EventPlayer) tmFreshBall(e *giEvent, d tmCmd) error {
	current := func() bool {
		p.GodIslandMu.Lock()
		defer p.GodIslandMu.Unlock()
		return e.ActivityID == d.Activity && e.BallKnown && time.Since(e.TMBallSeen) < 75*time.Second
	}
	if current() {
		return nil
	}
	p.giSend(e, GOD_ISLAND_BALL_INFO_CMD, SERVER_GOD_ISLAND_BALL_INFO, &proto.GodIslandGameSpiritualBallInfoReqMsg{ActivityId: d.Activity})
	for i := 0; i < 50; i++ {
		select {
		case <-p.ctx.Done():
			return fmt.Errorf("Đã ngắt phiên")
		case <-time.After(100 * time.Millisecond):
		}
		if current() && p.tmSeat().scope() == d.Scope {
			return nil
		}
	}
	return fmt.Errorf("Máy chủ chưa đồng bộ Bóng")
}

func tmSpeedReady(params map[string]string, used int32, remaining int64) bool {
	// The confirmation advertises this tariff, ratio and cap. Require matching live values.
	limit, err := strconv.ParseInt(params["GODISLAND_SPEEDUP_LIMIT"], 10, 32)
	seconds, e := strconv.ParseInt(params["GODISLAND_SPEEDUP_MIN_TIME"], 10, 32)
	return err == nil && e == nil && seconds > 0 && params["GODISLAND_SPEEDUP_COST"] == "100000=10" && params["GODISLAND_SPEEDUP_RATE"] == "500" && used >= 0 && int64(used) < min(limit, 10) && remaining >= max(seconds, 10)*1000
}
