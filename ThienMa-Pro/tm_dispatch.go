package tytd_go

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type tmBulk struct {
	Stage, SecondStage    int32
	StageCount            int
	SecondGoal            int32
	Mode                  string
	Goal                  int32
	WaveSize, StaggerSec  int
	AllowFruit            *bool
	HomeFirst, RelaySpeed bool
	Scope                 string
	Commands              []tmCmd
	CheckOnly             bool
}
type tmReply struct {
	Account string
	Error   string `json:",omitempty"`
	State   obj    `json:",omitempty"`
	Queued  bool   `json:",omitempty"`
	Elapsed int64
}

func (t *TeleBot) tmDispatch(id int64, req tmBulk, state bool) ([]tmReply, error) {
	if len(req.Commands) == 0 || len(req.Commands) > 500 || req.Scope == "" {
		return nil, fmt.Errorf("Đội không hợp lệ")
	}
	seen := make(map[string]bool, len(req.Commands))
	for _, d := range req.Commands {
		if d.Scope != req.Scope || d.Account == "" || seen[d.Account] {
			return nil, fmt.Errorf("Sai trận hoặc tài khoản trùng")
		}
		seen[d.Account] = true
		if !state {
			switch d.Action {
			case "route", "lead", "home", "optimal", "halt", "fight", "guard", "move", "return", "fruit", "heal":
			default:
				return nil, fmt.Errorf("Lệnh đội không hợp lệ")
			}
		}
	}
	allowed, err := t.tmAllowedIDs(id)
	if err != nil {
		return nil, fmt.Errorf("Không đọc được đội")
	}
	var leaders map[string]*EventPlayer
	for _, cmd := range req.Commands {
		if !state && cmd.Action == "lead" {
			leaders = map[string]*EventPlayer{}
			for _, uid := range allowed {
				x, _ := t.session.Load(uid)
				l := tmPlayer(x)
				if l != nil && l.tmSeat().scope() == req.Scope {
					leaders[strconv.FormatUint(l.UID, 10)] = l
				}
			}
			break
		}
	}
	results := make([]tmReply, len(req.Commands))
	var wg sync.WaitGroup
	begin := time.Now()
	for i, d := range req.Commands {
		wg.Add(1)
		go func(i int, d tmCmd) {
			defer wg.Done()
			r := &results[i]
			r.Account = d.Account
			defer func() { r.Elapsed = time.Since(begin).Microseconds() }()
			k, ok := allowed[d.Account]
			if !ok {
				r.Error = "Tài khoản ngoài đội"
				return
			}
			x, _ := t.session.Load(k)
			p := tmPlayer(x)
			if p == nil || p.tmSeat().scope() != req.Scope {
				r.Error = "Đã đổi trận hoặc mất kết nối"
				return
			}
			if state {
				v := p.tmPollView()
				if v.scope() != req.Scope {
					r.Error = "Trận đã đổi"
					return
				}
				a, why := tmDecide(v, d.Target)
				r.State = obj{"scope": req.Scope, "view": v, "plan": tmMission(v, d.Goal, d.PvP, d.Recover), "action": a, "reason": why}
				return
			}
			if !req.CheckOnly && (d.Action == "halt" || d.Action == "return") {
				relayHalt(relayKey{t, id, req.Scope})
			}
			switch d.Action {
			case "route", "lead", "home", "optimal", "halt":
				leader := leaders[d.Lead]
				if d.Action != "lead" {
					leader = nil
				}
				if err := p.tmStrategy(d, req.CheckOnly, leader); err != nil {
					r.Error = err.Error()
					return
				}
				r.Queued = !req.CheckOnly
				return
			}
			if err := p.tmSubmit(d, req.CheckOnly); err != nil {
				r.Error = err.Error()
				return
			}
			r.Queued = !req.CheckOnly
		}(i, d)
	}
	wg.Wait()
	return results, nil
}
func (t *TeleBot) tmBulkAPI(w http.ResponseWriter, r *http.Request, id int64) {
	start := time.Now()
	var req tmBulk
	enc := json.NewEncoder(w)
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&req) != nil {
		w.WriteHeader(400)
		_ = enc.Encode(obj{"error": "Lệnh không hợp lệ"})
		return
	}
	kind := r.URL.Query().Get("bulk")
	if kind == "defend" {
		t.relayAPI(w, id, req)
		return
	}
	if kind == "supplies" {
		t.tmSupplies(w, r, id, req)
		return
	}
	if kind != "state" && kind != "orders" {
		w.WriteHeader(400)
		_ = enc.Encode(obj{"error": "Sai loại lệnh"})
		return
	}
	results, err := t.tmDispatch(id, req, r.URL.Query().Get("bulk") == "state")
	if err != nil {
		w.WriteHeader(400)
		_ = enc.Encode(obj{"error": err.Error()})
		return
	}
	tmWriteBatch(w, r, obj{"results": results, "ms": time.Since(start).Milliseconds(), "us": time.Since(start).Microseconds()}, kind == "state" && len(results) >= 3)
}

// While the latest map is still valid, refresh it off the response path.
// Each player owns its own snapshot. Never share state between battles.
func (p *EventPlayer) tmPollView() tmView {
	c := &p.tmCache
	c.mu.Lock()
	now := time.Now()
	if c.stamp.IsZero() || c.scope != p.tmSeat().scope() {
		c.mu.Unlock()
		return p.tmSnapshot(true)
	}
	refresh := !c.refreshing && now.Sub(c.lastMap) >= 2*time.Second
	if refresh {
		c.refreshing = true
	}
	v := p.tmRead(now)
	if v.scope() == c.scope && now.Sub(c.stamp) < 12*time.Second {
		v.Cities = c.cities
		v.MapTime = tmMS(c.stamp)
	}
	c.mu.Unlock()
	if refresh {
		go func() { p.tmSnapshot(true); c.mu.Lock(); c.refreshing = false; c.mu.Unlock() }()
	}
	v.Reach = tmReach(v)
	return v
}
