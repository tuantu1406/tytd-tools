package tytd_go

import (
	"fmt"
	"strconv"
	"time"
)

func tmObjective(v tmView, d tmCmd) int32 {
	switch d.Action {
	case "home":
		return v.Home
	case "lead":
		for _, h := range v.People {
			if h.ID == d.Lead && h.Union == v.Own {
				if h.To != 0 {
					return h.To
				}
				return h.From
			}
		}
		return 0
	case "optimal":
		if v.Cities[v.Home].Fight {
			return v.Home
		}
		var best int32
		quality := func(id int32) int64 {
			c := v.Cities[id]
			var s int64
			if c.Fight {
				s += 1 << 35
			}
			if c.Owner != "0" {
				s += 1 << 34
			}
			if hp, ok := v.Detail[id]; ok {
				s += (1 << 32) - int64(hp.HP)
			}
			return s
		}
		for id, c := range v.Cities {
			if !v.Reach[id] || c.Owner == "" || c.Owner == v.Own || v.Friends[c.Owner] || v.Detail[id].Dead {
				continue
			}
			if best == 0 || quality(id) > quality(best) || quality(id) == quality(best) && id < best {
				best = id
			}
		}
		return best
	}
	return d.Goal
}
func (p *EventPlayer) tmStrategy(d tmCmd, check bool, leader *EventPlayer) error {
	e, aid, err := p.godIslandActivity(GIEventPeak)
	if err != nil {
		return err
	}
	if d.Scope == "" || p.tmSeat().scope() != d.Scope || d.Activity != aid {
		return fmt.Errorf("Đã đổi trận")
	}
	v := p.tmSnapshot(false)
	if d.Action != "halt" && v.Timers["defend"] {
		return fmt.Errorf("Dừng thủ mỏ trước khi đổi chiến thuật")
	}
	if d.Action != "halt" {
		if !v.Ready || v.MapTime == 0 || v.Epoch-v.MapTime > 12000 {
			return fmt.Errorf("Chờ bản đồ")
		}
		if d.Action == "route" && (tmRoads[d.Goal] == nil || v.Cities[d.Goal].Owner == "") {
			return fmt.Errorf("Sai thành")
		}
		if d.Action == "lead" {
			id, err := strconv.ParseUint(d.Lead, 10, 64)
			if err != nil || id == 0 || id == p.UID {
				return fmt.Errorf("Kiểm tra UID lead")
			}
		}
	}
	if check {
		return nil
	}
	p.GodIslandMu.Lock()
	defer p.GodIslandMu.Unlock()
	if e.tmTimers == nil {
		e.tmTimers = map[string]chan struct{}{}
	}
	if old := e.tmTimers["route"]; old != nil {
		close(old)
		delete(e.tmTimers, "route")
	}
	e.tmStrategyStatus = ""
	if d.Action == "halt" {
		return nil
	}
	ch := make(chan struct{})
	e.tmTimers["route"] = ch
	e.tmStrategyStatus = "Đã nhận chiến thuật"
	go p.tmTravel(e, d, ch, v.Reject, leader)
	return nil
}
func (p *EventPlayer) tmTravel(e *giEvent, d tmCmd, ch chan struct{}, reject int64, leader *EventPlayer) {
	timer := time.NewTicker(1500 * time.Millisecond)
	defer timer.Stop()
	status := func(s string) {
		p.GodIslandMu.Lock()
		defer p.GodIslandMu.Unlock()
		if e.tmTimers["route"] == ch {
			e.tmStrategyStatus = s
		}
	}
	defer func() {
		p.GodIslandMu.Lock()
		defer p.GodIslandMu.Unlock()
		if e.tmTimers["route"] == ch {
			delete(e.tmTimers, "route")
		}
	}()
	recovering := false
	var prev string
	var at time.Time
	for {
		if !p.Running || p.tmSeat().scope() != d.Scope {
			return
		}
		v := p.tmSnapshot(true)
		if v.scope() != d.Scope || v.Out {
			return
		}
		if v.Reject != reject {
			status("Đã ngừng · " + v.Reason)
			return
		}
		goal := tmObjective(v, d)
		if leader != nil {
			goal = 0
			if leader.Running && leader.tmSeat().scope() == d.Scope {
				lv := leader.tmRead(time.Now())
				if lv.Ready && lv.UID == d.Lead && lv.Own == v.Own && lv.Epoch-lv.Seen < 12000 {
					goal = lv.Location
					if lv.Moving {
						goal = lv.Route
					}
				}
			}
		}
		if goal == 0 && !v.aboveMin() {
			goal = v.Home
		}
		if goal == 0 {
			status("Chờ mục tiêu · " + d.Action)
		} else {
			if !v.Moving && !v.Dead && v.Location == v.Home && v.Power < tmGoal(v.Max, d.Level) && (!v.BallKnown || v.Epoch-v.BallTime >= 75000) {
				if err := p.tmFreshBall(e, d); err == nil {
					v = p.tmSnapshot(false)
				} else {
					status(err.Error())
				}
			}
			plan := tmMissionAt(v, goal, d.PvP, recovering, d.Level)
			recovering = plan.Recover
			status(fmt.Sprintf("%s → %d · %s", d.Action, goal, plan.Reason))
			if plan.Done && d.Action == "route" {
				return
			}
			if plan.Action != "" {
				key := fmt.Sprint(plan.Action, plan.Next, "/", v.Location, "/", v.Power)
				if key == prev && time.Since(at) > 18*time.Second {
					status("Đã ngừng · chưa xác nhận chặng")
					return
				}
				if key != prev {
					cmd := tmCmd{Level: d.Level, Activity: v.Activity, Scope: d.Scope, Action: plan.Action, Auto: true, From: v.Location, Goal: goal, Target: plan.Next, Owner: v.Cities[plan.Next].Owner, Recover: recovering, PvP: d.PvP, travel: ch}
					if err := p.tmExecute(cmd); err != nil {
						status(err.Error())
					} else {
						prev = key
						at = time.Now()
					}
				}
			} else if v.Moving || plan.Done {
				prev = ""
			}
		}
		select {
		case <-p.ctx.Done():
			return
		case <-ch:
			return
		case <-timer.C:
		}
	}
}
