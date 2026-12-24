package tytd_go

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

type tmOffer struct {
	ID                                   int32
	Name, Price, Reward, Param, Recharge string
	Limit, Left                          int64
	Free, Blocked                        bool
}

var tmZero = regexp.MustCompile(`^([1-9][0-9]*=)?0$`)

func tmOfferOf(m *proto.ActivityMallTempMsg, e *giEvent) tmOffer {
	id := m.GetId()
	n := int64(m.GetBuyLimit())
	if n < 1 {
		n = 1
	}
	left := n - e.MallBought[id] - e.MallAdds[id]
	if left < 0 {
		left = 0
	}
	price := strings.TrimSpace(m.GetPrice())
	r := m.GetRechargeId()
	ok := id > 0 && tmZero.MatchString(price) && m.GetPriceAdd() == 0 && (r == "" || r == "0") && (m.GetFundParam() == "" || m.GetFundParam() == "0") && !strings.HasPrefix(strings.TrimSpace(m.GetParam()), "3|")
	return tmOffer{id, m.GetName(), price, m.GetReward(), m.GetParam(), r, n, left, ok, m.GetPriceAdd() != 0 || m.GetFundParam() != "" && m.GetFundParam() != "0" || m.GetBuyLimit() <= 0}
}
func (p *EventPlayer) tmSupply(d tmCmd) (any, error) {
	e, aid, err := p.godIslandActivity(GIEventPeak)
	if err != nil {
		return nil, err
	}
	if d.Scope == "" || d.Scope != p.tmSeat().scope() || aid != d.Activity {
		return nil, fmt.Errorf("Trận đã đổi")
	}
	if (d.Action == "jade" || d.Action == "essence" || d.Action == "speed" || d.Action == "autospeed") && !d.Paid {
		return nil, fmt.Errorf("Chưa xác nhận chi phí")
	}
	if d.Action == "autorefill" && d.Count != 0 {
		switch d.Level {
		case 0:
			d.Recover = false
		case 36, 50, 75, 100:
		default:
			return nil, fmt.Errorf("Mức hồi không hợp lệ")
		}
	}
	if d.Action == "autorefill" || d.Action == "periodic" || d.Action == "autospeed" || d.Action == "off" {
		return p.tmTimer(e, d)
	}
	p.GodIslandMu.Lock()
	if e.TMWorking || len(e.MallPending) > 0 {
		p.GodIslandMu.Unlock()
		return nil, fmt.Errorf("Chờ phản hồi lệnh trước")
	}
	e.TMWorking = true
	p.GodIslandMu.Unlock()
	defer func() { p.GodIslandMu.Lock(); e.TMWorking = false; p.GodIslandMu.Unlock() }()
	if d.Action == "ballsync" || d.Action == "useall" {
		if err := p.tmFreshBall(e, d); err != nil {
			return nil, err
		}
		if d.Action == "ballsync" {
			return p.tmRead(time.Now()), nil
		}
	}
	switch d.Action {
	case "rank", "hour", "records", "useall":
		return p.tmGifts(d, e)
	}
	check := func() bool { return d.Scope == p.tmSeat().scope() && p.Running }
	wait := func(done func() bool) bool {
		for i := 0; i < 70; i++ {
			time.Sleep(100 * time.Millisecond)
			p.GodIslandMu.Lock()
			ok := done()
			p.GodIslandMu.Unlock()
			if ok {
				return true
			}
		}
		return false
	}
	start := time.Now()
	if d.Action == "garden" {
		p.giSend(e, GOD_ISLAND_PLANT_INFO_CMD, SERVER_GOD_ISLAND_PLANT_INFO, &proto.GodIslandGamePlantInfoReqMsg{ActivityId: aid})
		if !wait(func() bool { return e.TMPlant.After(start) }) || !check() {
			return nil, fmt.Errorf("Chưa nhận dữ liệu Tụ Linh Đàn")
		}
		p.GodIslandMu.Lock()
		pending := time.Since(e.tmClaimAt) < 15*time.Second
		ripe := e.PlantCanReceive == 1
		p.GodIslandMu.Unlock()
		if pending {
			return nil, fmt.Errorf("Vừa yêu cầu thu quả, không gửi lặp")
		}
		if !ripe {
			return "Đã kiểm tra Tụ Linh Đàn, chưa có quả chín", nil
		}
		p.giSendPlantFruits(e)
		if !wait(func() bool { return e.tmClaimDone.After(start) }) {
			return nil, fmt.Errorf("Chưa xác nhận thu quả")
		}
		p.GodIslandMu.Lock()
		ret, reward := e.tmClaimRet, e.tmClaimReward
		p.GodIslandMu.Unlock()
		if ret != 0 {
			return nil, fmt.Errorf("Tụ Linh Đàn bị từ chối · mã %d", ret)
		}
		return "Đã nhận quả · " + reward, nil
	}
	p.giSend(e, ACTIVITY_GET_DATA_CMD, SERVER_ACTIVITY_DETAIL, &proto.ReqGetActivityDetail{ActivityId: aid})
	if !wait(func() bool { return e.TMMall.After(start) }) || !check() {
		p.GodIslandMu.Lock()
		defer p.GodIslandMu.Unlock()
		return nil, fmt.Errorf("Chưa nhận bảng giá mới, không mua · %s", e.TMShopStatus)
	}
	p.GodIslandMu.Lock()
	var offers []tmOffer
	for _, m := range e.MallRows {
		offers = append(offers, tmOfferOf(m, e))
	}
	milestones := append([]tmMilestone(nil), e.tmMilestones...)
	params := e.TMParams
	p.GodIslandMu.Unlock()
	if d.Action == "speed" {
		p.GodIslandMu.Lock()
		ok := tmSpeedReady(e.TMParams, e.SpeedUp, e.TMArrival-time.Now().UnixMilli()) && e.Moving && e.RouteTo == d.Target && d.Target > 0 && e.SpeedUp == d.Count && time.Since(e.AccelPressAt) >= giAccelDedupGap && time.Since(e.TMSeen) < 10*time.Second
		p.GodIslandMu.Unlock()
		if !ok {
			return nil, fmt.Errorf("Chỉ tăng tốc khi còn ít nhất 10 giây và đúng chặng")
		}
		return "Đã gửi tăng tốc", p.GodIslandAccelerate(GIEventPeak)
	}
	if d.Action == "catalog" {
		return obj{"jade": tmPriceList(offers, "jade", d), "essence": tmPriceList(offers, "essence", d), "liquids": p.tmRead(time.Now()).LiquidIDs, "offers": offers, "params": params, "milestones": milestones}, nil
	}
	switch d.Action {
	case "quick", "milestones", "donate":
		return p.tmGifts(d, e)
	}
	if (d.Action != "free" && d.Action != "jade" && d.Action != "essence") || !tmFocused() {
		return nil, fmt.Errorf("Không thể nhận gói")
	}
	sort.SliceStable(offers, func(i, j int) bool { return offers[i].ID < offers[j].ID })
	if d.Action != "free" {
		bill := tmPriceList(offers, d.Action, d)
		if d.Quote == "" || d.Quote != bill.Key || bill.Total <= 0 {
			return nil, fmt.Errorf("Giá hoặc lượt mua thay đổi, hãy xem lại bảng giá")
		}
	}
	tierBlocked := false
	seen := map[int32]bool{}
	total := 0
	failed := 0
	for _, o := range offers {
		tier := strings.HasPrefix(o.Param, "6|")
		if tier && tierBlocked || seen[o.ID] || !tmAllowedOffer(o, d.Action) || o.Left <= 0 {
			continue
		}
		seen[o.ID] = true
		count := int32(1)
		if d.Action == "essence" {
			count = min(int32(o.Left), 100)
		}
		for j := int64(0); j < o.Left; j += int64(count) {
			count = min(count, int32(o.Left-j))
			if !check() {
				return nil, fmt.Errorf("Đã đổi trận")
			}
			p.GodIslandMu.Lock()
			valid := false
			for _, m := range e.MallRows {
				if m.GetId() == o.ID {
					r := tmOfferOf(m, e)
					valid = tmAllowedOffer(r, d.Action) && r.Left >= int64(count) && r.Price == o.Price && r.Reward == o.Reward
					break
				}
			}
			if !valid || len(e.MallPending) != 0 || e.ActivityID != aid || time.Since(e.TMMall) > time.Minute {
				p.GodIslandMu.Unlock()
				break
			}
			e.TMBuy = time.Time{}
			before := e.MallAdds[o.ID]
			e.MallPending = append(e.MallPending, o.ID)
			p.GodIslandMu.Unlock()
			p.giSend(e, ACTIVITY_BUY_GOODS_CMD, SERVER_ACTIVITY_BUY_GOODS, &proto.ReqBuyActivityGoods{ActivityId: aid, MallId: o.ID, Count: int64(count)})
			if !wait(func() bool { return len(e.MallPending) == 0 && e.TMBuy.After(start) }) {
				return nil, fmt.Errorf("Nhận %d gói, còn lệnh chưa xác nhận", total)
			}
			p.GodIslandMu.Lock()
			ok := e.MallAdds[o.ID] > before
			if ok && count > 1 {
				e.MallAdds[o.ID] += int64(count) - 1
			}
			p.GodIslandMu.Unlock()
			if !ok {
				if tier {
					tierBlocked = true
				}
				failed++
				break
			}
			total += int(count)
		}
	}
	return fmt.Sprintf("Đã nhận %d lượt · %d bị từ chối", total, failed), nil
}

func tmAllowedOffer(o tmOffer, mode string) bool {
	switch mode {
	case "free":
		return o.Free
	case "jade", "essence":
		_, ok := tmOfferLine(o, mode)
		return ok
	}
	return false
}
func (p *EventPlayer) tmTimer(e *giEvent, d tmCmd) (any, error) {
	p.GodIslandMu.Lock()
	defer p.GodIslandMu.Unlock()
	if d.Action == "autorefill" && e.tmDefend != nil {
		select {
		case <-e.tmDefend:
		default:
			return nil, fmt.Errorf("Xoay tua đang tự hồi vừa đủ")
		}
	}
	if e.tmTimers == nil {
		e.tmTimers = map[string]chan struct{}{}
	}
	for name, ch := range e.tmTimers {
		if d.Action == "off" || name == d.Action {
			close(ch)
			delete(e.tmTimers, name)
		}
	}
	if d.Action == "off" {
		e.tmStrategyStatus = ""
	}
	if d.Action == "off" || d.Count == 0 {
		e.tmLastStatus = "Đã tắt tự động"
		return "Đã tắt tự động", nil
	}
	if d.Action == "periodic" && d.Count != 5 && d.Count != 60 {
		return nil, fmt.Errorf("Sai chu kỳ")
	}
	ch := make(chan struct{})
	e.tmTimers[d.Action] = ch
	if d.Action == "periodic" {
		e.tmPeriod = d.Count
		e.tmGarden = d.Recover
	}
	go func() {
		defer func() {
			p.GodIslandMu.Lock()
			if e.tmTimers[d.Action] == ch {
				delete(e.tmTimers, d.Action)
			}
			p.GodIslandMu.Unlock()
		}()
		if d.Action == "autorefill" {
			p.tmRecoverCycle(e, d, ch)
			return
		}
		interval := time.Duration(d.Count) * time.Minute
		if d.Action == "autospeed" {
			interval = 3 * time.Second
		}
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		lastArrival := int64(0)
		for {
			select {
			case <-ch:
				return
			case <-p.ctx.Done():
				return
			case <-timer.C:
			}
			if p.tmSeat().scope() != d.Scope {
				return
			}
			timer.Reset(interval)
			cmd := d
			if d.Action == "autospeed" {
				p.GodIslandMu.Lock()
				arrival := e.TMArrival
				valid := e.Moving && arrival-time.Now().UnixMilli() >= 10000 && arrival != lastArrival && e.SpeedUp < 10
				cmd.Action = "speed"
				cmd.Target = e.RouteTo
				cmd.Count = e.SpeedUp
				p.GodIslandMu.Unlock()
				if !valid {
					continue
				}
				lastArrival = arrival
			} else {
				cmd.Action = "free"
			}
			msg, err := p.tmSupply(cmd)
			if d.Action == "periodic" {
				cmd.Action = "hour"
				g, ge := p.tmSupply(cmd)
				if ge != nil {
					g = ge.Error()
				}
				msg = fmt.Sprint(msg, " · ", g)
			}
			if d.Action == "periodic" && d.Recover {
				select {
				case <-ch:
					return
				default:
				}
				cmd.Action = "garden"
				g, ge := p.tmSupply(cmd)
				if ge != nil {
					g = ge.Error()
				}
				msg = fmt.Sprint(msg, " · ", g)
			}
			if err != nil {
				msg = err.Error()
			}
			p.GodIslandMu.Lock()
			e.tmLastStatus = fmt.Sprint(msg)
			p.GodIslandMu.Unlock()
		}
	}()
	return "Đã bật cho phiên đang kết nối", nil
}

// Resume only the city where the surviving unit took damage.
func (p *EventPlayer) tmRecoverCycle(e *giEvent, d tmCmd, ch chan struct{}) {
	var last tmView
	var goal int32
	var owner string
	var seen int64
	var used, drank, retreat bool
	var deadline time.Time
	tick := time.NewTicker(6 * time.Second)
	defer tick.Stop()
	status := func(msg string) { p.GodIslandMu.Lock(); e.tmLastStatus = msg; p.GodIslandMu.Unlock() }
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ch:
			return
		case <-tick.C:
		}
		if p.tmSeat().scope() != d.Scope {
			return
		}
		v := p.tmSnapshot(true)
		if v.Timers["route"] {
			goal = 0
			last = v
			continue
		}
		if !v.Ready || !v.Known || v.Max <= 0 || v.Moving || v.Dead || v.Out || v.Power <= 0 || v.Location == 0 {
			last = v
			continue
		}
		if goal == 0 {
			if v.aboveMin() || v.Location == v.Home || (v.AutoCity != v.Location && (!last.Known || last.Location != v.Location || last.AutoCity != v.Location)) {
				last = v
				continue
			}
			goal = v.Location
			owner = v.Cities[goal].Owner
			seen = v.Reject
			used = false
			drank = false
			retreat = false
			deadline = time.Now().Add(4 * time.Minute)
		}
		last = v
		if time.Now().After(deadline) || v.Cities[goal].Owner != owner || v.Reject != seen || v.Location != goal && v.Location != v.Home {
			goal = 0
			status("Dừng hồi tự động vì trạng thái thay đổi")
			continue
		}
		cmd := tmCmd{Activity: v.Activity, Scope: d.Scope, From: v.Location, Target: v.Home, Goal: v.Home, GoalOwner: v.Own, Owner: v.Own, Exact: true}
		if v.Location == v.Home && (!v.BallKnown || v.Epoch-v.BallTime >= 75000) {
			if err := p.tmFreshBall(e, d); err != nil {
				status(err.Error())
			}
			continue
		}
		cmd.Level = d.Level
		need := tmNeeded(v, d.Level, v.Bag[105342])
		if v.Location == goal {
			if retreat {
				continue
			}
			cmd.Action = "return"
			retreat = true
		} else if v.Power < tmGoal(v.Max, d.Level) && v.BallKnown && v.Ball > 0 && !drank {
			cmd.Action = "heal"
			drank = true
		} else if need > 0 && !used && d.Recover {
			cmd.Action = "fruit"
			cmd.Count = int32(need)
			used = true
			drank = false
		} else if v.aboveMin() {
			cmd.Action = "fight"
			cmd.Target = goal
			cmd.Goal = goal
			cmd.GoalOwner = owner
			cmd.Owner = owner
			if v.AutoCity == goal {
				cmd.Action = "move"
			} else if owner == "0" {
				cmd.Action = "guard"
			} else if owner == v.Own {
				cmd.Action = "move"
			}
			goal = 0
		} else {
			status("Chờ hồi trên 35%")
			continue
		}
		select {
		case <-ch:
			return
		default:
		}
		if err := p.tmExecute(cmd); err != nil {
			status(err.Error())
			goal = 0
		} else {
			status(fmt.Sprintf("Tự bổ sung · %s → %d", cmd.Action, cmd.Target))
		}
	}
}
