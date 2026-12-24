package tytd_go

import (
	_ "embed"
	"encoding/json"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/proto"
)

//go:embed tm-map.json
var tmGeometry []byte

//go:embed tm-multi.html
var tmMulti string

//go:embed tm-panel.html
var tmPage string

// Only the embedded panel template enters srcdoc. User data stays outside the HTML.
var tmDashboard = func() string {
	page, _ := json.Marshal(tmPage)
	return strings.Replace(tmMulti, "/*TM_PANEL*/null", string(page), 1)
}()

func tmFocused() bool { return os.Getenv("TYTD_EVENT_ALL") != "1" }
func (p *EventPlayer) tmAck(e *giEvent, label string, ret int32) {
	p.GodIslandMu.Lock()
	defer p.GodIslandMu.Unlock()
	e.TMNotice = fmt.Sprintf("%s · máy chủ trả mã %d", label, ret)
	e.TMAt = time.Now()
	if ret != 0 {
		if ret == 6802 {
			e.TMNotice = label + " · ngoài thời gian chiến đấu (6802)"
		} else if ret == 6803 {
			e.TMNotice = label + " · không đủ Linh Lực (6803)"
		}
		e.TMReject++
		e.TMReason = e.TMNotice
	}
}

type tmNode struct {
	ID          int32
	Owner, Name string
	Fight       bool
}
type tmRow struct {
	ID      int32
	HP, Max int32
	Dead    bool
	Seen    int64
}
type tmPerson struct {
	ID, Name, Union, Side string
	From, To              int32
	Arrival               int64
}

// A direct order may cross friendly territory but never captures another city on the way.
func tmReach(v tmView) map[int32]bool {
	start := v.Location
	if start == 0 {
		start = v.Home
	}
	reachable := map[int32]bool{start: true}
	queue := []int32{start}
	for len(queue) > 0 {
		a := queue[0]
		queue = queue[1:]
		for b := range tmRoads[a] {
			c, ok := v.Cities[b]
			if !ok || reachable[b] || c.Owner == "" || v.Detail[b].Dead {
				continue
			}
			if v.Cities[a].Owner != v.Own && c.Owner != v.Own {
				continue
			}
			reachable[b] = true
			if c.Owner == v.Own {
				queue = append(queue, b)
			}
		}
	}
	return reachable
}

func (v tmView) aboveMin() bool {
	return v.Known && v.Max > 0 && v.Power > v.Max/20*7+v.Max%20*7/20
}

type tmView struct {
	LiquidIDs                                          []int32
	Strategy                                           string
	Bag                                                map[int]int64
	Pool, PoolMax, BallMax                             int64
	UID                                                string
	Period                                             int32
	Garden                                             bool
	Strength, SupplyStatus                             string
	Timers                                             map[string]bool
	Arrival                                            int64
	SpeedUp, Rank                                      int32
	Reach                                              map[int32]bool
	Reject                                             int64
	Reason                                             string
	Friends                                            map[string]bool
	AutoCity                                           int32
	Epoch                                              int64
	Activity, Group, Floor, Home, Location, Route      int32
	Own                                                string
	Power, Max, Ball                                   int64
	Ready, Moving, Dead, Out, Active, Known, BallKnown bool
	Seen, MapTime, BallTime, NoticeAt                  int64
	Notice                                             string
	Front                                              []int32
	Cities                                             map[int32]tmNode
	Detail                                             map[int32]tmRow
	People                                             []tmPerson
}

func (v tmView) scope() string {
	if v.Activity <= 0 || v.Own == "" || v.Own == "0" || v.Home <= 0 {
		return ""
	}
	return fmt.Sprintf("%d/%d/%d/%s/%d", v.Activity, v.Group, v.Floor, v.Own, v.Home)
}
func (p *EventPlayer) tmSeat() tmView {
	p.GodIslandMu.Lock()
	defer p.GodIslandMu.Unlock()
	if e := p.GiEvents[GIEventPeak]; e != nil {
		return tmView{Activity: e.ActivityID, Group: e.Group, Floor: e.Floor, Own: fmt.Sprint(e.Union), Home: e.Home}
	}
	return tmView{}
}

type tmCache struct {
	refreshing                             bool
	previous                               string
	prevPower, prevBall, prevReject        int64
	scope                                  string
	mu                                     sync.Mutex
	lastMap, lastDetail, lastAction, stamp time.Time
	cities                                 map[int32]tmNode
	act, group, floor                      int32
}

func tmMS(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
func tmPersonOf(pid int64, name string, u, own int64, from, to int32, arrival int64) tmPerson {
	side := "Chưa rõ"
	if u > 0 && own > 0 {
		side = "Khác bang"
		if u == own {
			side = "Cùng bang"
		}
	}
	return tmPerson{fmt.Sprint(pid), name, fmt.Sprint(u), side, from, to, arrival}
}
func (p *EventPlayer) tmRead(now time.Time) tmView { return p.tmReadMode(now, true) }
func (p *EventPlayer) tmReadMode(now time.Time, full bool) tmView {
	v := tmView{Epoch: now.UnixMilli(), Detail: map[int32]tmRow{}}
	if full {
		v.Bag = p.tmBag()
		v.UID = fmt.Sprint(p.UID)
		if p.tmStrength != nil {
			v.Strength = p.tmStrength()
		}
	}
	acts := p.ActList.byType(333)
	p.GodIslandMu.Lock()
	defer p.GodIslandMu.Unlock()
	e := p.GiEvents[GIEventPeak]
	if e == nil {
		return v
	}
	for _, a := range acts {
		if a.ActivityID == e.ActivityID && a.status(now) == "active" && now.Add(time.Minute).UnixMilli() < a.EndTime {
			v.Active = true
		}
	}
	if full {
		v.LiquidIDs = append([]int32(nil), e.LiquidIDs...)
		p.tmStock.mu.Lock()
		for _, id := range v.LiquidIDs {
			v.Bag[int(id)] = p.tmStock.eventItems[int(id)]
		}
		p.tmStock.mu.Unlock()
	}
	v.Activity = e.ActivityID
	v.Group = e.Group
	v.Floor = e.Floor
	v.Home = e.Home
	for id := range tmRoads[v.Home] {
		v.Front = append(v.Front, id)
	}
	sort.Slice(v.Front, func(i, j int) bool { return v.Front[i] < v.Front[j] })
	v.Friends, v.AutoCity = e.TMFriends, e.TMAuto
	v.Location = e.Location
	v.Own = fmt.Sprint(e.Union)
	v.Moving = e.Moving
	v.Out = e.LeftOut
	v.Timers = map[string]bool{}
	if e.tmDefend != nil {
		select {
		case <-e.tmDefend:
		default:
			v.Timers["defend"] = true
		}
	}
	for a := range e.tmTimers {
		v.Timers[a] = true
		if a == "periodic" {
			v.Period = e.tmPeriod
			v.Garden = e.tmGarden
		}
	}
	v.Strategy = e.tmStrategyStatus
	v.SupplyStatus = e.tmLastStatus
	v.Route = e.RouteTo
	v.Arrival = e.TMArrival
	v.SpeedUp = e.SpeedUp
	v.Rank = e.TMRank
	_, v.Dead = e.reviveLeft()
	v.Power = e.PowerCur
	v.Max = e.PowerMax
	v.Ball = e.BallCur
	v.Pool = e.tmPool
	v.PoolMax = e.tmPoolMax
	v.BallMax = e.BallMax
	v.Known = e.PowerKnown
	v.BallKnown = e.BallKnown
	v.Seen = tmMS(e.TMSeen)
	v.BallTime = tmMS(e.TMBallSeen)
	v.NoticeAt = tmMS(e.TMAt)
	v.Notice = e.TMNotice
	v.Reject, v.Reason = e.TMReject, e.TMReason
	v.Ready = v.Active && !e.LeftOut && e.Home > 0 && e.Union > 0 && now.Sub(e.TMSeen) < 12*time.Second
	if !full {
		for id, r := range e.Roster {
			if now.Sub(r.Seen) <= 25*time.Second {
				v.Detail[id] = tmRow{id, r.Cur, r.HP, r.Dead, tmMS(r.Seen)}
			}
		}
		return v
	}
	marching := map[int64]bool{}
	for id, r := range e.Routes {
		if r.Arrival <= v.Epoch {
			continue
		}
		marching[id] = true
		v.People = append(v.People, tmPersonOf(id, r.Name, r.Union, e.Union, r.From, r.To, r.Arrival))
	}
	for id, r := range e.Roster {
		if now.Sub(r.Seen) > 25*time.Second {
			continue
		}
		v.Detail[id] = tmRow{id, r.Cur, r.HP, r.Dead, tmMS(r.Seen)}
		for _, h := range r.Heads {
			if marching[h.PID] {
				continue
			}
			n := p.giNames[h.PID]
			name := h.Name
			if name == "" {
				name = n.Name
			}
			u := int64(0)
			if route, ok := e.Routes[h.PID]; ok && route.To == id && route.Union > 0 && route.Arrival >= now.Add(-giRouteGrace).UnixMilli() && route.Arrival <= r.Seen.UnixMilli() {
				u = route.Union
			}
			v.People = append(v.People, tmPersonOf(h.PID, name, u, e.Union, id, id, 0))
		}
	}

	sort.Slice(v.People, func(i, j int) bool { return v.People[i].ID < v.People[j].ID })
	return v
}
func (p *EventPlayer) tmSnapshot(pull bool) tmView {
	c := &p.tmCache
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	v := p.tmRead(now)
	if c.scope != v.scope() || c.act != v.Activity || c.group != v.Group || c.floor != v.Floor {
		c.scope = v.scope()
		c.act = v.Activity
		c.group = v.Group
		c.floor = v.Floor
		c.cities = nil
		c.stamp = time.Time{}
		c.lastAction = time.Time{}
		c.previous = ""
		c.lastMap = time.Time{}
		c.lastDetail = time.Time{}
	}
	if pull && v.Active && !v.Out && now.Sub(c.lastMap) >= 2*time.Second {
		c.lastMap = now
		// Never hold the command lock during a network round trip.
		scope := c.scope
		c.mu.Unlock()
		raw, err := p.RequestGodIslandMiniMap(GIEventPeak, 2500*time.Millisecond)
		c.mu.Lock()
		if c.scope != scope || !c.lastMap.Equal(now) || p.tmSeat().scope() != scope {
			return p.tmRead(time.Now())
		}
		var reply proto.GodIslandGameMiniMapInfoRespMsg
		if err == nil && pb.Unmarshal(raw, &reply) == nil && reply.GetRet() == 0 && len(reply.GetCityInfo()) > 0 {
			cities := map[int32]tmNode{}
			for _, a := range reply.GetCityInfo() {
				id := a.GetCityId()
				cities[id] = tmNode{id, fmt.Sprint(a.GetBaseData().GetUnionId()), a.GetBaseData().GetUnionName(), a.GetHaveFight()}
			}
			c.cities = cities
			c.stamp = time.Now()
		}
		if now.Sub(c.lastDetail) >= 8*time.Second {
			c.lastDetail = now
			go func() { _, _ = p.RequestGodIslandCityInfo(GIEventPeak, 3*time.Second) }()
		}
	}
	v = p.tmRead(time.Now())
	if v.scope() == c.scope && v.Activity == c.act && v.Group == c.group && v.Floor == c.floor {
		v.Cities = c.cities
		v.Reach = tmReach(v)
		v.MapTime = tmMS(c.stamp)
	}
	return v
}

type tmCmd struct {
	Level                   int32
	Quote                   string
	Lead                    string
	travel                  <-chan struct{}
	Items                   map[int]int64
	Paid                    bool
	Scope                   string
	Goal, From              int32
	PvP, Recover            bool
	Account, Action, Owner  string
	Target, Count, Activity int32
	Auto, Exact             bool
	GoalOwner               string
}

func tmDecide(v tmView, target int32) (string, string) {
	if !v.Ready || v.Epoch-v.MapTime > 12000 {
		return "", "Chờ dữ liệu mới hoặc kỳ đang thi đấu"
	}
	if v.Moving {
		return "", "Đang di chuyển, chờ tới nơi"
	}
	if v.Dead {
		return "", "Chờ hồi sinh"
	}
	if !v.Known || v.Max <= 0 {
		return "", "Chưa có Linh Lực"
	}
	home, ok := v.Cities[v.Home]
	if !ok || home.Owner != v.Own {
		return "", "Cần kiểm tra lại đại bản doanh"
	}
	if v.Location != v.Home && (home.Fight || !v.aboveMin()) {
		return "return", "Nhà đang giao tranh hoặc Linh Lực không quá 35%"
	}
	if v.Location == v.Home && v.Power < v.Max && v.BallKnown && v.Ball > 0 && v.Epoch-v.BallTime < 75000 {
		return "heal", "Hồi ở nhà từ Bóng hiện có"
	}
	if !v.aboveMin() {
		if v.Location == v.Home {
			return "", "Chờ Linh Lực trên 35%"
		}
		if v.Cities[v.Location].Owner == v.Own {
			return "return", "Về nhà hồi đầy trước chặng mới"
		}
		return "", "Chờ kết thúc giao tranh hoặc rút về nhà"
	}
	if home.Fight {
		return "", "Giữ vị trí tại nhà đang giao tranh"
	}

	n, ok := v.Cities[target]
	if !ok {
		return "", "Chọn một điểm trên bản đồ"
	}
	if target == v.Home || n.Owner == v.Own {
		return "", "Điểm của bang mình, không tấn công"
	}
	if n.Owner != "0" || n.Fight {
		return "", "Có bang khác hoặc giao tranh · cần tự quyết định"
	}
	for _, h := range v.People {
		if h.To == target && h.Side != "Cùng bang" {
			return "", "Có người khác hoặc chưa rõ phe tại đích"
		}
	}
	if r, ok := v.Detail[target]; ok && r.Dead {
		return "", "Điểm đã bị phá"
	}
	return "guard", "Điểm chưa có chủ · chỉ đánh Thủ Vệ, không đánh người chơi"
}
func tmValidate(v tmView, d tmCmd) error {
	if d.Scope == "" || d.Scope != v.scope() {
		return fmt.Errorf("Bang hoặc trận đã đổi, lệnh bị hủy")
	}
	if !v.Ready || v.Activity != d.Activity || v.Epoch-v.MapTime > 12000 || v.MapTime == 0 {
		return fmt.Errorf("Dữ liệu cũ hoặc chưa vào kỳ thi đấu")
	}
	if v.Moving || v.Dead {
		return fmt.Errorf("Đang di chuyển hoặc hồi sinh")
	}
	if d.Exact {
		if d.Goal != v.Home && !v.Reach[d.Goal] {
			return fmt.Errorf("Đường tới %d bị chặn, cần mở đường trước", d.Goal)
		}
		if v.Location == 0 && d.Action != "fruit" && d.Action != "heal" {
			return fmt.Errorf("Chưa xác nhận hồi sinh")
		}
		goal, ok := v.Cities[d.Goal]
		if d.Auto || !ok || d.From != v.Location || goal.Owner != d.GoalOwner {
			return fmt.Errorf("Vị trí hoặc chủ thành đã đổi")
		}
		if d.Action == "fruit" || d.Action == "heal" {
			if d.Target != v.Home || d.Owner != v.Own {
				return fmt.Errorf("Sai nhà hồi lực")
			}
		} else if d.Target != d.Goal {
			return fmt.Errorf("Sai thành chỉ định")
		}
		if d.Action == "fight" && (goal.Owner == "0" || v.Friends[goal.Owner]) || d.Action == "guard" && goal.Owner != "0" {
			return fmt.Errorf("Sai loại mục tiêu")
		}
		if d.Action == "move" && d.Target == v.Location || (d.Action == "fight" || d.Action == "guard") && v.AutoCity == d.Target {
			return fmt.Errorf("Đã tới hoặc đang đánh thành này")
		}
	}
	if d.Auto && d.Goal != 0 {
		plan := tmMissionAt(v, d.Goal, d.PvP, d.Recover, d.Level)
		if d.From != v.Location || plan.Action == "" || plan.Action != d.Action || plan.Next != d.Target {
			return fmt.Errorf("Chặng đã thay đổi, kiểm tra lại đường đi")
		}
	} else if d.Auto {
		a, _ := tmDecide(v, d.Target)
		if a == "" || a != d.Action {
			return fmt.Errorf("Trạng thái đã đổi, hãy xem lại gợi ý")
		}
	}
	switch d.Action {
	case "move", "guard", "fight", "return":
		if d.Action != "return" && d.Target != v.Home && !(d.Exact && v.Location == d.Target && (d.Action == "fight" || d.Action == "guard")) && !v.aboveMin() {
			retreat := false
			if d.Auto && d.Goal != 0 && d.Action == "move" {
				retreat = tmMissionAt(v, d.Goal, d.PvP, d.Recover, d.Level).Recover
			}
			if !retreat {
				return fmt.Errorf("Cần trên 35%% Linh Lực trước khi xuất quân")
			}
		}
		n, ok := v.Cities[d.Target]
		if !ok || n.Owner != d.Owner {
			return fmt.Errorf("Chủ thành thay đổi hoặc chưa có dữ liệu")
		}
		if d.Action == "return" && (d.Target != v.Home || n.Owner != v.Own) {
			return fmt.Errorf("Không đúng nhà")
		}
		if d.Action == "fight" || d.Action == "guard" {
			if d.Target == v.Home || n.Owner == v.Own || !v.Known || v.Power <= 0 {
				return fmt.Errorf("Không đánh nhà, thành cùng bang hoặc khi hết lực")
			}
			if d.Action == "fight" && n.Owner == "0" && !n.Fight {
				return fmt.Errorf("Chưa xác nhận đối thủ, chọn Thủ Vệ")
			}
		}
	case "fruit", "heal":
		if (v.Location != v.Home && !(d.Exact && v.Location == 0 && v.Max > 0 && v.Power >= 0 && v.Active && !v.Out)) || !v.Known || !v.BallKnown || v.Epoch-v.BallTime >= 75000 {
			return fmt.Errorf("Cần đứng ở nhà và có dữ liệu Bóng mới")
		}
		if d.Action == "fruit" && (d.Count < 1 || d.Count > 100000 || (v.BallMax > 0 && int64(d.Count) > (v.BallMax-v.Ball)/5) || int64(d.Count) > (v.Max-v.Power-v.Ball+4)/5) {
			return fmt.Errorf("Số ngọc vượt lượng cần hồi hoặc giới hạn 100.000 mỗi lệnh")
		}
		if d.Action == "heal" && (v.Ball <= 0 || v.Power >= v.Max) {
			return fmt.Errorf("Bóng rỗng hoặc đã đầy lực")
		}
	default:
		return fmt.Errorf("Lệnh không hợp lệ")
	}
	return nil
}
func (p *EventPlayer) tmExecute(d tmCmd) error { return p.tmSubmit(d, false) }
func (p *EventPlayer) tmSubmit(d tmCmd, checkOnly bool) error {
	if d.Scope == "" || d.Scope != p.tmSeat().scope() {
		return fmt.Errorf("Bang hoặc trận đã đổi, lệnh bị hủy")
	}
	if !checkOnly && (d.Action == "heal" || d.Action == "fruit") {
		e, aid, err := p.godIslandActivity(GIEventPeak)
		if err != nil || aid != d.Activity {
			return fmt.Errorf("Kỳ đã thay đổi")
		}
		if err = p.tmFreshBall(e, d); err != nil {
			return err
		}
	}
	c := &p.tmCache
	c.mu.Lock()
	if c.scope != d.Scope || time.Since(c.stamp) > 6*time.Second {
		c.mu.Unlock()
		p.tmSnapshot(true)
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	v := p.tmReadMode(time.Now(), d.Auto && d.Goal == 0)
	v.Cities = c.cities
	v.MapTime = tmMS(c.stamp)
	v.Reach = tmReach(v)
	if d.Action == "return" && c.previous == "return" && time.Since(c.lastAction) < 600*time.Millisecond {
		return fmt.Errorf("Đã gửi lệnh rút")
	}
	if d.Action != "return" && time.Since(c.lastAction) < 5*time.Second {
		confirmed := c.prevReject == v.Reject && ((c.previous == "fruit" && v.Ball > c.prevBall && d.Action == "heal") ||
			(c.previous == "heal" && v.Power > c.prevPower && (d.Action == "fruit" || d.Action == "move" || d.Action == "fight" || d.Action == "guard")))
		if !confirmed {
			return fmt.Errorf("Chờ phản hồi lệnh trước")
		}
	}
	if d.Scope != p.tmSeat().scope() || d.Scope != c.scope {
		return fmt.Errorf("Trận đã đổi, cần đồng bộ lại")
	}
	if err := tmValidate(v, d); err != nil {
		return err
	}
	if v.Timers["defend"] && d.travel == nil && d.Action != "return" {
		return fmt.Errorf("Tài khoản đang thủ mỏ, dừng xoay tua trước")
	}
	if d.travel != nil {
		select {
		case <-d.travel:
			return fmt.Errorf("Đã dừng chiến thuật")
		default:
		}
	} else if d.Exact && v.Timers["route"] {
		return fmt.Errorf("Dừng điều quân trước khi ra lệnh mới")
	}
	if checkOnly {
		return nil
	}
	c.previous = d.Action
	c.prevPower = v.Power
	c.prevBall = v.Ball
	c.prevReject = v.Reject
	c.lastAction = time.Now()
	switch d.Action {
	case "move", "return":
		return p.GodIslandMoveTo(GIEventPeak, d.Target)
	case "fight", "guard":
		if d.Exact && v.Location == d.Target {
			ev, aid, err := p.godIslandOrder(GIEventPeak, d.Target)
			if err != nil {
				return err
			}
			p.giSend(ev, GOD_ISLAND_AUTO_ATK_CMD, "1aaf", &proto.GodIslandGameAutoAttackReqMsg{ActivityId: aid, TargetId: d.Target, OnlyNpc: pb.Bool(d.Action == "guard")})
			return nil
		}
		return p.GodIslandAttackTo(GIEventPeak, d.Target, d.Action == "guard")
	case "fruit":
		return p.GodIslandUseFruit(GIEventPeak, d.Count)
	case "heal":
		return p.tmHealTo(GIEventPeak, d.Level)
	}
	return fmt.Errorf("Lệnh không hợp lệ")
}
func (t *TeleBot) tmPanel(w http.ResponseWriter, r *http.Request, _ int64, _ *model.User) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'self'")
	if r.URL.Query().Get("seat") == "" || r.URL.Query().Get("multi") == "1" {
		fmt.Fprint(w, tmDashboard)
		return
	}
	fmt.Fprint(w, tmPage)
}
func (t *TeleBot) tmAPI(w http.ResponseWriter, r *http.Request, id int64, _ *model.User) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	send := func(x any) { _ = json.NewEncoder(w).Encode(x) }
	fail := func(s string) { w.WriteHeader(400); send(obj{"error": s}) }
	if r.Header.Get("X-TM") != "1" {
		fail("Thiếu xác thực trang")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host && o != "https://"+r.Host {
		fail("Sai nguồn")
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		fail("Sai phương thức")
		return
	}
	if r.Method == "POST" && r.URL.Query().Get("resources") == "1" {
		t.resourceAPI(w, r, id)
		return
	}
	if r.Method == "POST" && r.URL.Query().Get("bulk") != "" {
		t.tmBulkAPI(w, r, id)
		return
	}
	var d tmCmd
	if r.Method == "POST" {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&d) != nil || d.Account == "" {
			fail("Chọn tài khoản")
			return
		}
	} else {
		d.Account = r.URL.Query().Get("id")
		n, _ := strconv.ParseInt(r.URL.Query().Get("target"), 10, 32)
		d.Target = int32(n)
	}
	fleet, err := t.tmFleet(id, d.Account)
	if err != nil {
		fail("Không đọc được đội")
		return
	}
	list := []obj{}
	var chosen *EventPlayer
	for _, row := range fleet {
		m := row.Ev
		key, err := strconv.ParseInt(m.ID, 10, 64)
		if err != nil {
			continue
		}
		x, _ := t.session.Load(key)
		p := tmPlayer(x)
		online := p != nil
		name := m.IngameName
		if name == "" {
			name = m.Username
		}
		if d.Account == "" {
			seat := tmView{}
			if online {
				seat = p.tmSeat()
			}
			list = append(list, obj{"resources": p.resourceState(), "id": m.ID, "name": name, "server": m.ServerID, "online": online, "scope": seat.scope(), "group": seat.Group, "floor": seat.Floor, "activity": seat.Activity, "own": seat.Own, "home": seat.Home})
		}
		if online && m.ID == d.Account {
			chosen = p
		}
	}
	if r.Method == "POST" {
		if chosen == nil {
			fail("Tài khoản sự kiện chưa trực tuyến")
			return
		}
		switch d.Action {
		case "rank", "hour", "records", "quick", "milestones", "donate", "ballsync", "useall", "autorefill", "free", "catalog", "garden", "speed", "jade", "essence", "autospeed", "periodic", "off":
			result, err := chosen.tmSupply(d)
			if err != nil {
				fail(err.Error())
				return
			}
			send(obj{"result": result})
			return
		}
		if err := chosen.tmExecute(d); err != nil {
			fail(err.Error())
			return
		}
		send(obj{"queued": true})
		return
	}
	res := obj{"fleet": list, "focused": tmFocused()}
	if d.Account == "" {
		res["geometry"] = json.RawMessage(tmGeometry)
	}
	if chosen != nil {
		v := chosen.tmSnapshot(true)
		a, why := tmDecide(v, d.Target)
		res["scope"] = v.scope()
		res["view"] = v
		res["plan"] = tmMission(v, d.Target, r.URL.Query().Get("pvp") == "1", r.URL.Query().Get("recover") == "1")
		res["action"] = a
		res["reason"] = why
	}
	send(res)
}
