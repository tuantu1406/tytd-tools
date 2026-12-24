package tytd_go

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
)

//go:embed event_catalog.json
var hubCatalog []byte

//go:embed event_hub.html
var hubHTML string

func hubVisibleCatalog(raw []byte) []byte {
	var rows []struct {
		Type   *int32 `json:"type"`
		Name   string `json:"name"`
		Code   string `json:"code"`
		Source string `json:"source"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return []byte("[]")
	}
	out := rows[:0]
	for _, row := range rows {
		if row.Type == nil || *row.Type != 343 {
			out = append(out, row)
		}
	}
	result, _ := json.Marshal(out)
	return result
}

var exposedHubCatalog = hubVisibleCatalog(hubCatalog)

type hubKey struct {
	ID, Type, Child, Group int32
	Start, End             int64
}

func hubID(e activityEntry) hubKey {
	return hubKey{e.ActivityID, e.Type, e.ChildType, e.GroupType, e.BeginTime, e.EndTime}
}

type hubOp struct {
	Label string
	Cmd   int
}

// The action index is resolved server-side. Structured requests use handlers in event_*.go.
// Only indices are accepted from the browser. No arbitrary protocol or payload.
var hubOps = map[int32][]hubOp{
	145: {{"Bái kiến", 214531}, {"Nhận quà phe", 214502}},
	146: {{"Thu linh khí", 214603}},
	192: {{"Bái kiến", 219213}, {"Nhận xu dự đoán", 219218}},
	195: {{"Nhận thưởng điều kiện", 219503}, {"Nhận thưởng tiến độ", 219505}},
	305: {{"Bái kiến", 230539}},
	349: {{"Bái kiến", 234926}, {"Nhận quà bang", 234915}},
	110: {{"Bái kiến", 211022}, {"Nhận quà yến tiệc", 211002}, {"Nhận thưởng lớn", 211008}},
	108: {{"Mở 1 ô sương mù / lên tầng", 210824}, {"Thám hiểm hết thể lực (tối đa 15 bước)", 210824}, {"Hỗ trợ đồng đội (Cứu bẫy + Đánh phụ + Nhận thưởng)", 210851}, {"Tự ghép đội Clone + Clone (2 người/đội)", 210803}, {"Nhận rương tầng thưởng / Qua tầng", 210823}, {"Dùng 1 vật phẩm hồi thể lực", 210841}, {"Dùng 5 vật phẩm hồi thể lực", 210841}},
	60:  {{"Bái kiến", 206016}, {"Nhận thưởng dự đoán", 206026}},
	150: {{"Báo hàng khan hiếm", 215024}, {"Nhận Huyền Tinh", 215013}, {"Giao dịch một chặng", 215005}, {"Giao dịch chuỗi (tối đa 3 chặng)", 215005}},
	175: {{"Điểm danh chiến trường", 217537}, {"Bái kiến", 217541}, {"Khiêu chiến 1 lượt miễn phí", 217538}, {"Nhận rương bang", 217534}},
	186: {{"Tìm Boss nhanh", 218602}, {"Mở rương tầng thưởng", 218615}, {"Bái kiến", 218612}},
	311: {{"Đánh 1 lượt miễn phí", 231101}, {"Đánh tối đa 5 lượt miễn phí", 231101}},
	321: {{"Bái kiến", 232109}, {"Nhận phúc lợi bang", 232129}, {"Đổ xúc xắc một lần", 232103}, {"Đổ xúc xắc tối đa 5 lần", 232103}},
	50:  {{"Khám phá một lần ×1", 25013}, {"Khám phá tối đa 5 lượt", 25013}},
	170: {{"Nhận gốc và lãi đáo hạn", 217003}},
	25:  {{"Quay 1 vé", 21013}, {"Quay 10 vé", 21013}},
	329: {{"Nhận xu dự đoán", 232910}, {"Bái kiến", 232958}},
	372: {{"Bái kiến", 237224}, {"Nhận thưởng Đạo Đài ngày", 237225}, {"Rút 1 vé Linh Khế", 237201}, {"Leo tối đa 10 ải", 237210}, {"Nâng đều đội · ghép 1 thú dự bị", 237203}, {"Rút 10 vé Linh Khế", 237201}, {"Nâng Dãy Nguồn Cội một cấp", 237202}},
	59:  {{"Bái kiến", 205931}}, 61: {{"Bái kiến", 206113}, {"Nhận xu dự đoán", 206110}},
	68:  {{"Bái kiến", 206809}, {"Thu quả", 206838}, {"Nhận tinh thể", 206841}},
	119: {{"Nhận thưởng luyện khí", 2011905}},
	131: {{"Tế lễ", 213142}, {"Nhận thưởng dự đoán", 213148}, {"Đổ xúc xắc một lần", 213103}, {"Đổ xúc xắc tối đa 5 lần", 213103}},
	155: {{"Nhận kinh nghiệm treo máy", 215506}, {"Qua ải kế", 215507}},
	159: {{"Nhận thưởng dự đoán", 215939}}, 172: {{"Bái kiến", 217203}},
	173: {{"Bắt đầu trận", 217312}}, 199: {{"Bái kiến", 219907}, {"Thí luyện thành", 219920}, {"Nhận tinh thể", 219922}},
	301: {{"Bắt đầu trận", 230112}}, 304: {{"Khiêu chiến Boss", 230431}, {"Nhận thưởng thí luyện", 230428}}, 326: {{"Vào trận", 232602}},
	333: {{"Bái kiến", 206809}, {"Thu quả", 206838}, {"Nhận tinh thể", 206841}, {"Quà tích lũy", 233309}},
	344: {{"Khiêu chiến", 234402}}, 345: {{"Bái kiến", 234503}, {"Mở 1 ô bằng thể lực", 234513}, {"Mở tối đa 5 ô bằng thể lực", 234513}}, 364: {{"Càn quét", 236408}}, 366: {{"Trận cuối", 236605}}, 390: {{"Bái kiến", 239012}},
}

type hubState struct {
	targets      map[hubKey][]hubTarget
	capabilities map[hubKey]hubCapability
	warGroup     int64
	mu           sync.Mutex
	busy         bool
	finished     chan struct{}
	waiting      int32
	reply        chan *proto.ActivityCommonData
	logs         map[hubKey]string
	touched      map[hubKey]time.Time
	loops        map[hubKey]context.CancelFunc
}

func (p *EventPlayer) hubDetail(b []byte) {
	s := &p.hub
	s.mu.Lock()
	id, ch := s.waiting, s.reply
	s.mu.Unlock()
	if ch == nil {
		return
	}
	var r proto.RspGetActivityDetail
	if pb.Unmarshal(b, &r) != nil || r.GetRet() != 0 || r.GetActivity().GetActivityId() != id {
		return
	}
	select {
	case ch <- r.GetActivity():
	default:
	}
}

var errHubTimeout = errors.New("Chưa nhận chi tiết đúng kỳ")

func hubDetailMatches(k hubKey, a *proto.ActivityCommonData) bool {
	mc := a.GetDetailConfig().GetCommonConfig().GetMainConfig()
	return a.GetActivityId() == k.ID && mc != nil && mc.GetActivityId() == k.ID && mc.GetType() == k.Type &&
		(mc.ChildType == nil || mc.GetChildType() == k.Child) && (mc.GroupType == nil || mc.GetGroupType() == k.Group) &&
		(mc.GetBeginTime() <= 0 || mc.GetBeginTime() == k.Start) && (mc.GetEndTime() <= 0 || mc.GetEndTime() == k.End)
}
func (p *EventPlayer) hubPull(ctx context.Context, k hubKey) (*proto.ActivityCommonData, error) {
	if ctx.Err() != nil || !hubActive(p, k, "inspect") {
		return nil, fmt.Errorf("Kỳ hoặc phiên đã đổi")
	}
	s := &p.hub
	ch := make(chan *proto.ActivityCommonData, 1)
	s.mu.Lock()
	s.waiting = k.ID
	s.reply = ch
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.waiting = 0; s.reply = nil; s.mu.Unlock() }()
	body, err := activityPollFrame(k.ID)
	if err != nil {
		return nil, err
	}
	p.write(pack.Pack(ACTIVITY_GET_DATA_CMD, body, p.UID))
	select {
	case a := <-ch:
		if !hubDetailMatches(k, a) {
			return nil, fmt.Errorf("Thiếu cấu hình đúng kỳ")
		}
		p.rememberHubConfig(k, a)
		return a, nil
	case <-time.After(6 * time.Second):
		return nil, errHubTimeout
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.ctx.Done():
		return nil, fmt.Errorf("Đã ngắt phiên")
	}
}

type hubAccount struct {
	ID, Name, Clan, ClanID, Group string
	Server                        int
	Online                        bool
}
type hubEvent struct {
	Targets, Missions, Welfare bool
	Detail                     bool
	hubKey
	Phase       string
	Show, Close int64
	Members     []string
	Status      map[string]string
	Auto        []string
	Actions     []string
	Page, Mode  string
}

func hubActive(p *EventPlayer, k hubKey, action string) bool {
	if k.Type == 343 || p == nil || !p.Running || p.ctx == nil || p.ctx.Err() != nil {
		return false
	}
	// This check runs before every request. Lookup by ID instead of sorting
	// and copying the complete calendar for every account and every operation.
	p.ActList.mu.Lock()
	e, ok := p.ActList.entries[k.ID]
	p.ActList.mu.Unlock()
	if !ok || hubID(e) != k {
		return false
	}
	phase := e.status(time.Now())
	return phase == "active" || action == "inspect" && phase != "none" || action == "claim" && phase == "reward"
}

var hubPageIndex = sync.OnceValue(func() map[int32]eventSpec {
	idx := map[int32]eventSpec{}
	for _, sp := range allEventSpecs() {
		for _, t := range []int32{sp.ActType, sp.AltType} {
			if _, ok := idx[t]; !ok && t > 0 && t != 343 {
				idx[t] = sp
			}
		}
	}
	return idx
})

func hubAdd(rows map[hubKey]*hubEvent, p *EventPlayer, id string, now time.Time) {
	for _, a := range p.ActList.snapshot() {
		if a.ActivityID <= 0 || a.Type <= 0 || a.Type == 343 {
			continue
		}
		k := hubID(a)
		row := rows[k]
		phase := a.status(now)
		if phase == "none" {
			continue
		}
		if row == nil {
			row = &hubEvent{Targets: hasTargets(k.Type) || k.Type == 26, Missions: hasTasks(k.Type), Welfare: len(hubGifts[k.Type]) > 0 || k.Type == 100 || k.Type == 175 || k.Type == 108, Detail: hubInfo[k.Type] > 0 || k.Type == 150, hubKey: k, Show: a.BeginShowTime, Close: a.EndShowTime, Phase: phase, Status: map[string]string{}}
			for _, op := range hubOps[k.Type] {
				row.Actions = append(row.Actions, op.Label)
			}
			if sp, ok := hubPageIndex()[k.Type]; ok {
				row.Page = "/ev/" + sp.Slug
				row.Mode = sp.Mode
			}
			if k.Type == 333 {
				row.Page = "/thienma?multi=1"
			}
			rows[k] = row
		}
		row.Members = append(row.Members, id)
		p.hub.mu.Lock()
		cap := p.hub.capabilities[k]
		row.Missions = row.Missions || cap.tasks
		row.Welfare = row.Welfare || cap.free
		if msg := p.hub.logs[k]; msg != "" {
			row.Status[id] = msg
		}
		if p.hub.loops[k] != nil {
			row.Auto = append(row.Auto, id)
		}
		p.hub.mu.Unlock()
	}
}

type hubRequest struct {
	report    func(hubKey, string, bool)
	sweep     bool
	scheduled bool
	Target    string
	Event     hubKey
	Periods   map[string]hubKey
	IDs       []string
	Action    string
	Index     int
	Confirm   bool
}

func (t *TeleBot) hubPage(w http.ResponseWriter, r *http.Request, owner int64, _ *model.User) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; script-src 'unsafe-inline'; style-src 'self' 'unsafe-inline'; frame-ancestors 'self';base-uri 'none'")
	if r.URL.Path == "/su-kien" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(hubHTML))
		return
	}
	if r.Header.Get("X-Hub") != "1" || r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host && r.Header.Get("Origin") != "https://"+r.Host {
		http.Error(w, "Sai nguồn", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == "GET" && r.URL.Query().Get("catalog") == "1" {
		_, _ = w.Write(exposedHubCatalog)
		return
	}
	if op := r.URL.Query().Get("queue"); op != "" {
		t.hubQueueAPI(w, r, owner, op)
		return
	}
	fleet, err := t.tmFleet(owner, "")
	if err != nil {
		http.Error(w, "Không đọc được đội", 500)
		return
	}
	known := map[string]*EventPlayer{}
	accounts := []hubAccount{}
	rows := map[hubKey]*hubEvent{}
	now := time.Now()
	for _, f := range fleet {
		u := f.Ev
		if _, dup := known[u.ID]; dup {
			continue
		}
		id, err := strconv.ParseInt(u.ID, 10, 64)
		if err != nil {
			continue
		}
		x, _ := t.session.Load(id)
		ep := tmPlayer(x)
		known[u.ID] = ep
		if r.Method != "GET" {
			continue
		}
		name := u.IngameName
		if name == "" {
			name = "TK " + u.ID
		}
		clan, cid := ep.pdClan()
		accounts = append(accounts, hubAccount{ID: u.ID, Name: name, Server: int(u.ServerID), Clan: clan, ClanID: cid, Online: ep != nil})
		if ep != nil {
			hubAdd(rows, ep, u.ID, now)
		}
	}
	if r.Method == "GET" {
		list := make([]*hubEvent, 0, len(rows))
		for _, row := range rows {
			list = append(list, row)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].End == list[j].End {
				return list[i].ID < list[j].ID
			}
			return list[i].End < list[j].End
		})
		tmWriteBatch(w, r, obj{"accounts": accounts, "events": list, "now": now.UnixMilli()}, true)
		return
	}
	var d hubRequest
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&d) != nil || !hubValid(d) {
		http.Error(w, "Kiểm tra thao tác và kỳ sự kiện", 400)
		return
	}
	seen := map[string]bool{}
	for _, id := range d.IDs {
		if _, ok := known[id]; !ok || seen[id] {
			http.Error(w, "Tài khoản trùng hoặc ngoài đội", 400)
			return
		}
		seen[id] = true
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	enc := json.NewEncoder(w)
	out := make(chan obj, len(d.IDs))
	for _, id := range d.IDs {
		go func(id string) {
			ep := known[id]
			msg := "Tài khoản đã ngắt"
			ok := false
			if ep != nil {
				request := d
				request.report = func(k hubKey, s string, ok bool) {
					v, _ := t.hubQueues.LoadOrStore(owner, &hubQueue{})
					v.(*hubQueue).record(id, k, "welfare", s, ok, false)
				}
				if d.Periods != nil {
					request.Event = d.Periods[id]
				}
				msg, ok = ep.hubStart(r.Context(), request)
			}
			v, _ := t.hubQueues.LoadOrStore(owner, &hubQueue{})
			v.(*hubQueue).record(id, d.period(id), d.Action, msg, ok, false)
			var targets []hubTarget
			if ok && d.Action == "targets" && ep != nil {
				ep.hub.mu.Lock()
				targets = ep.hub.targets[d.period(id)]
				ep.hub.mu.Unlock()
			}
			out <- obj{"targets": targets, "id": id, "message": msg, "ok": ok}
		}(id)
	}
	for range d.IDs {
		select {
		case row := <-out:
			if enc.Encode(row) != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		case <-r.Context().Done():
			return
		}
	}
}
func hubValid(d hubRequest) bool {
	if len(d.IDs) == 0 || len(d.IDs) > 500 || d.Event.ID <= 0 || d.Event.Type <= 0 || d.Event.Type == 343 {
		return false
	}
	if d.Periods != nil {
		if len(d.Periods) != len(d.IDs) {
			return false
		}
		for _, id := range d.IDs {
			k, ok := d.Periods[id]
			if !ok || k.ID <= 0 || k.Type != d.Event.Type || k.Child != d.Event.Child {
				return false
			}
		}
	}
	switch d.Action {
	case "targets":
		return hasTargets(d.Event.Type) || d.Event.Type == 26
	case "selectGift":
		return d.Event.Type == 26 && d.Confirm && d.Target != "" && len(d.Target) <= 256
	case "challenge":
		return d.Confirm && hasTargets(d.Event.Type) && d.Target != "" && len(d.Target) < 40
	case "mission":
		return d.Confirm
	case "welfare":
		return d.Confirm
	case "detail":
		return hubInfo[d.Event.Type] > 0 || d.Event.Type == 150
	case "inspect", "stop":
		return true
	case "free", "claim", "auto":
		return d.Confirm
	case "play":
		return d.Confirm && d.Index >= 0 && d.Index < len(hubOps[d.Event.Type])
	}
	return false
}

var hubSlots = make(chan struct{}, 64)

func (p *EventPlayer) hubStart(ctx context.Context, d hubRequest) (string, bool) {
	s := &p.hub
	k := d.Event
	if k.Type == 343 {
		return "Đã bỏ qua sự kiện", false
	}
	s.mu.Lock()
	if d.Action == "stop" {
		if stop := s.loops[k]; stop != nil {
			stop()
			delete(s.loops, k)
		}
		if s.logs != nil {
			s.logs[k] = "Đã tắt lịch"
		}
		s.mu.Unlock()
		return "Đã tắt lịch nhận mốc", true
	}
	if s.logs == nil {
		s.logs = map[hubKey]string{}
		s.touched = map[hubKey]time.Time{}
		s.loops = map[hubKey]context.CancelFunc{}
	}
	if d.Action == "auto" {
		if s.loops[k] != nil {
			s.mu.Unlock()
			return "Lịch đã bật", true
		}
		if !hubActive(p, k, "auto") {
			s.mu.Unlock()
			return "Kỳ không còn mở", false
		}
		cycle, cancel := context.WithCancel(p.ctx)
		s.loops[k] = cancel
		s.mu.Unlock()
		go func() {
			defer cancel()
			for {
				if cycle.Err() != nil {
					return
				}
				if !hubActive(p, k, "auto") {
					s.mu.Lock()
					if cycle.Err() == nil {
						delete(s.loops, k)
						s.logs[k] = "Đã kết thúc kỳ"
					}
					s.mu.Unlock()
					return
				}
				task := hubRequest{Event: k, Action: "welfare", Confirm: true, scheduled: true}
				msg, ok := p.hubStart(cycle, task)
				if d.report != nil && cycle.Err() == nil {
					d.report(k, msg, ok)
				}
				wait := min(10*time.Minute, time.Until(time.UnixMilli(k.End)))
				select {
				case <-cycle.Done():
					return
				case <-time.After(wait):
				}
			}
		}()
		return "Đã bật phúc lợi mỗi 10 phút", true
	}
	// A scheduled cycle or a queued task must wait its turn on this account.
	// Never retry a command once it has gone over the wire.
	for {
		cool := d.Action != "inspect" && d.Action != "targets" && time.Since(s.touched[k]) < 3*time.Second
		if !s.busy && !cool {
			break
		}
		busy, finished := s.busy, s.finished
		wait := time.Until(s.touched[k].Add(3 * time.Second))
		s.mu.Unlock()
		if !d.scheduled {
			if busy {
				return "Đang xử lý lệnh sự kiện trước", false
			}
			return "Vừa gửi lệnh, chờ cập nhật", false
		}
		var timer *time.Timer
		var tick <-chan time.Time
		if !busy {
			timer = time.NewTimer(max(time.Duration(0), wait))
			tick = timer.C
		}
		select {
		case <-finished:
		case <-tick:
		case <-ctx.Done():
		case <-p.ctx.Done():
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil || !hubActive(p, k, d.Action) {
			return "Kỳ hoặc phiên đã kết thúc", false
		}
		s.mu.Lock()
	}
	if d.Action != "inspect" && d.Action != "targets" {
		s.touched[k] = time.Now()
	}
	s.busy = true
	s.finished = make(chan struct{})
	s.mu.Unlock()
	msg, err := p.hubRun(ctx, d)
	if err != nil {
		msg = strings.TrimSpace(msg + " " + err.Error())
	}
	s.mu.Lock()
	msg = hubText(msg)
	s.busy = false
	close(s.finished)
	s.finished = nil
	if ctx.Err() == nil {
		s.logs[k] = msg
	}
	s.mu.Unlock()
	return msg, err == nil
}

type hubOptions struct {
	Pools             []hubGiftPool
	Free, Goals       []int32
	Counts            map[int32]int64
	Total, Done, Shop int
}

func hubChoices(a *proto.ActivityCommonData) hubOptions {
	opts := hubOptions{Counts: map[int32]int64{}}
	cc := a.GetDetailConfig().GetCommonConfig()
	owned := map[int32]int64{}
	ambiguous := map[int32]bool{}
	for _, v := range a.GetMallBuyCountList() {
		id := v.GetMallId()
		if n, exists := owned[id]; exists && n != v.GetCount() {
			ambiguous[id] = true
		}
		owned[id] = v.GetCount()
	}
	// Conflicting rows must not turn a paid pack into a free purchase.
	config := map[int32]*proto.ActivityMallConfig{}
	for _, c := range cc.GetMallConfig() {
		id := c.GetMallTempMsg().GetId()
		if prev := config[id]; prev != nil && !pb.Equal(prev, c) {
			ambiguous[id] = true
		}
		config[id] = c
	}
	seen := map[int32]bool{}
	for _, c := range cc.GetMallConfig() {
		m := c.GetMallTempMsg()
		if m == nil {
			continue
		}
		opts.Shop++
		id := m.GetId()
		limit := m.GetBuyLimit()
		if id <= 0 || ambiguous[id] || seen[id] || limit <= 0 || owned[id] < 0 || owned[id] >= int64(limit) || c.GetBuyUnlockType() != 0 || c.GetBuyUnlock() != 0 {
			continue
		}
		price := strings.TrimSpace(m.GetPrice())
		if m.GetCategory() != 0 || (!tmZero.MatchString(price) && price != "=0") || m.GetPriceAdd() != 0 || m.GetReward() == "" || m.GetVipLimit() != 0 {
			continue
		}
		if r := m.GetRechargeId(); r != "" && r != "0" {
			continue
		}
		if r := c.GetFundParam(); r != "" && r != "0" {
			continue
		}
		if r := m.GetFundParam(); r != "" && r != "0" {
			continue
		}
		if r := m.GetParam(); r != "" && r != "0" {
			continue
		}
		if cc.GetMainConfig().GetType() == 26 && strings.Contains(m.GetReward(), ";") {
			g, valid := hubPool(m)
			if !valid {
				continue
			}
			seen[id] = true
			opts.Pools = append(opts.Pools, g)
			if !g.ready(a.GetPlayerData()) {
				continue
			}
		}
		opts.Counts[id] = int64(limit) - owned[id]
		opts.Free = append(opts.Free, id)
		seen[id] = true
	}
	progress := map[int32]*proto.ActivityConditionData{}
	for _, r := range a.GetConditionDataList() {
		progress[r.GetConditionId()] = r
	}
	seen = map[int32]bool{}
	for _, c := range cc.GetConditionConfig() {
		id := c.GetConditionId()
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		opts.Total++
		r := progress[id]
		if r == nil {
			continue
		}
		if r.GetIsGetReward() {
			opts.Done++
			continue
		}
		if c.GetRewards() == "" {
			continue
		}
		if hubMet(c, r) {
			opts.Goals = append(opts.Goals, id)
		}
	}
	return opts
}
func (p *EventPlayer) hubRun(ctx context.Context, d hubRequest) (string, error) {
	select {
	case hubSlots <- struct{}{}:
		defer func() { <-hubSlots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	k := d.Event
	valid := func() bool { return ctx.Err() == nil && hubActive(p, k, d.Action) }
	if !valid() {
		return "", fmt.Errorf("Kỳ đã đổi hoặc chưa mở")
	}
	if k.Type == 26 && (d.Action == "targets" || d.Action == "selectGift") {
		return p.hubOptional(ctx, d)
	}
	if d.Action == "targets" || d.Action == "challenge" {
		return p.hubChallenge(ctx, d)
	}
	if d.Action == "mission" || d.Action == "welfare" {
		return p.hubWelfare(ctx, d)
	}
	if d.Action == "detail" {
		if k.Type == 150 {
			return p.hubTradePreview(ctx, k)
		}
		return p.hubSpecial(ctx, k, 0)
	}
	if d.Action == "play" {
		op := hubOps[k.Type][d.Index]
		if k.Type == 25 {
			return p.hubDraw(ctx, k, d.Index)
		}
		if op.Cmd == 232103 || op.Cmd == 213103 {
			if d.Index == 3 {
				return p.hubRollLoop(ctx, k, 5)
			}
			return p.hubRoll(ctx, k)
		}
		if op.Cmd == 234513 {
			if d.Index == 2 {
				return p.hubTylooLoop(ctx, k, 5)
			}
			return p.hubTyloo(ctx, k)
		}
		if op.Cmd == 237201 {
			if d.Index == 5 {
				return p.hubPetDraw(ctx, k, 10)
			}
			return p.hubPetDraw(ctx, k, 1)
		}
		if op.Cmd == 237203 {
			return p.hubBreed(ctx, k)
		}
		if op.Cmd == 215024 {
			return p.hubPortReport(ctx, k)
		}
		if op.Cmd == 215005 {
			if d.Index == 3 {
				return p.hubTradeChain(ctx, k, 3)
			}
			return p.hubTrade(ctx, k)
		}
		if k.Type == 108 {
			return p.hubDragonAction(ctx, k, d.Index)
		}
		if k.Type == 186 && (op.Cmd == 218602 || op.Cmd == 218615) {
			return p.hubIsland(ctx, k, op.Cmd)
		}
		if k.Type == 175 {
			return p.hubWar(ctx, k, op.Cmd)
		}
		if k.Type == 311 && op.Cmd == 231101 {
			if d.Index == 1 {
				return p.hubXiLoop(ctx, k, 5)
			}
			return p.hubXi(ctx, k)
		}
		if k.Type == 50 {
			if d.Index == 1 {
				return p.hubExploreLoop(ctx, k, 5)
			}
			return p.hubSpecial(ctx, k, op.Cmd)
		}
		if k.Type == 170 || k.Type == 372 && op.Cmd != 237225 {
			return p.hubSpecial(ctx, k, op.Cmd)
		}
		_, err := p.hubSend(ctx, k, op.Cmd, hubBody(k.ID))
		if err != nil {
			return op.Label + " ·", err
		}
		return op.Label + " · thành công", nil
	}
	return p.hubCommon(ctx, d)
}
func (p *EventPlayer) hubCommon(ctx context.Context, d hubRequest) (message string, resultErr error) {
	k := d.Event
	valid := func() bool { return ctx.Err() == nil && hubActive(p, k, d.Action) }
	if !valid() {
		return "", fmt.Errorf("Kỳ đã đổi")
	}
	data, err := p.hubPull(ctx, k)
	if d.Action == "inspect" && errors.Is(err, errHubTimeout) && valid() {
		data, err = p.hubPull(ctx, k)
	}
	if err != nil {
		return "", err
	}
	if !valid() {
		return "", fmt.Errorf("Kỳ vừa thay đổi")
	}
	return p.hubApplyCommon(ctx, d, data)
}
func (p *EventPlayer) hubApplyCommon(ctx context.Context, d hubRequest, data *proto.ActivityCommonData) (message string, resultErr error) {
	k := d.Event
	valid := func() bool { return ctx.Err() == nil && hubActive(p, k, d.Action) }
	if !valid() || !hubDetailMatches(k, data) {
		return "", fmt.Errorf("Chi tiết không còn thuộc kỳ này")
	}
	var err error
	opts := hubChoices(data)
	if d.Action == "claim" && k.End > 0 && time.Now().UnixMilli() >= k.End {
		defer func() {
			ranks, e := p.hubRanks(ctx, k, data)
			message += ranks
			resultErr = errors.Join(resultErr, e)
		}()
	}
	var personalEnd int64
	if k.Type == 104 {
		var e error
		personalEnd, e = hubPersonalEnd(k, data)
		if e != nil {
			return "", e
		}
		if personalEnd > 0 && time.Now().UnixMilli() >= personalEnd {
			return "Quà cá nhân đã hết hạn", nil
		}
		if d.Action == "inspect" && personalEnd > 0 {
			return fmt.Sprintf("Gói cá nhân đến %s · gói 0đ %d/%d", time.UnixMilli(personalEnd).In(ictZone).Format("15:04 02/01"), len(opts.Free), opts.Shop), nil
		}
	}
	if d.Action == "inspect" && k.Type == 26 {
		selected := 0
		for _, m := range tmFields(data.GetPlayerData()) {
			if m.n != 1 {
				continue
			}
			for _, v := range tmFields(m.b) {
				if v.n == 2 && v.b != nil {
					selected++
				}
			}
		}
		return fmt.Sprintf("Đã chọn %d ô quà · gói 0đ %d/%d", selected, len(opts.Free), opts.Shop), nil
	}
	if (k.Type == 18 || k.Type == 21) && d.Action != "free" {
		return p.hubFund(k, data, d.Action == "inspect", len(opts.Free))
	}
	if d.Action == "inspect" && k.Type == 25 {
		item, n, known := p.hubTickets(data)
		balance := "chưa có dữ liệu"
		if known {
			balance = strconv.FormatInt(n, 10)
		}
		return fmt.Sprintf("Đã quay %d · còn %s vé · mốc %d/%d · gói 0đ %d", hubNumber(tmFields(data.GetPlayerData()), 2), balance, opts.Done, opts.Total, len(opts.Free)) + hubTicketSummary(data, opts, item), nil
	}
	if (k.Type == 13 || k.Type == 99 || k.Type == 107) && d.Action != "free" {
		id, msg, err := hubSignPlan(k, data, time.Now())
		if err != nil {
			return "", err
		}
		if d.Action == "inspect" {
			return fmt.Sprintf("%s · đã nhận %d/%d · gói 0đ %d", msg, opts.Done, opts.Total, len(opts.Free)), nil
		}
		if id == 0 {
			return msg, nil
		}
		if !hubActive(p, k, "play") || ctx.Err() != nil {
			return "", fmt.Errorf("Ngoài thời gian điểm danh")
		}
		cmd, body := hubSignFrame(k, id)
		if cmd == 0 {
			return "", fmt.Errorf("Thiếu lệnh điểm danh")
		}
		if _, err = p.tmRequest(cmd, body, ""); err != nil {
			return msg + " ·", err
		}
		return msg + " · máy chủ xác nhận", nil
	}
	if d.Action == "inspect" {
		return fmt.Sprintf("Mốc đã nhận %d/%d · đủ tiến độ %d · gói 0đ %d/%d", opts.Done, opts.Total, len(opts.Goals), len(opts.Free), opts.Shop), nil
	}
	// Claim known milestones individually first. A batch sweep can already
	// settle them, making a subsequent direct request look like a failure.
	if d.sweep && d.Action == "claim" {
		defer func() {
			if !valid() {
				resultErr = errors.Join(resultErr, fmt.Errorf("Kỳ đã đổi"))
				return
			}
			message += p.hubSweep(ctx, k, data)
		}()
	}
	ids := opts.Goals
	cmd := 21004
	label := "mốc"
	if d.Action == "free" {
		ids = opts.Free
		cmd = 21005
		label = "gói 0đ"
	}
	if len(ids) == 0 {
		return "Chưa có " + label + " đủ điều kiện", nil
	}
	done := 0
	var failures []string
	for i, id := range ids {
		if i > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(160 * time.Millisecond):
			}
		}
		if !valid() || personalEnd > 0 && time.Now().UnixMilli() >= personalEnd {
			return fmt.Sprintf("Đã nhận %d ·", done), fmt.Errorf("Kỳ hoặc phiên đã đổi")
		}
		body := tmArg(tmArg(nil, 1, int64(k.ID)), 2, int64(id))
		if cmd == 21005 {
			body = tmArg(body, 3, opts.Counts[id])
		}
		route := cmd
		if cmd == 21004 {
			for _, c := range data.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
				if c.GetConditionId() == id && (c.GetType() == 84 || id >= 20000) {
					route = 21045
					break
				}
			}
		}
		if _, err = p.tmRequest(route, body, ""); err != nil {
			failures = append(failures, fmt.Sprintf("%s %d · %s", label, id, hubText(err.Error())))
			continue
		}
		done++
	}
	summary := fmt.Sprintf("Đã nhận %d/%d %s", done, len(ids), label)
	if len(failures) > 0 {
		return summary + " ·", errors.New(strings.Join(failures, "; "))
	}
	return summary, nil
}

func (p *EventPlayer) hubTickets(data *proto.ActivityCommonData) (int, int64, bool) {
	item := 0
	for _, cfg := range data.GetDetailConfig().GetCommonConfig().GetParamConfig() {
		if cfg.GetParam() != "LUCKYDRAW_ITEM_ID" {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(cfg.GetValue()))
		if err != nil || id <= 0 || id == 100000 || item != 0 && item != id {
			return 0, 0, false
		}
		item = id
	}
	if item == 0 {
		return 0, 0, false
	}
	s := &p.tmStock
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.eventDirty[item] {
		return item, 0, false
	}
	// Like BagMgr.getGoodsNum, an absent item is zero after bag sync.
	return item, s.eventItems[item], s.eventItems != nil
}
func (p *EventPlayer) hubDraw(ctx context.Context, k hubKey, index int) (string, error) {
	if k.Type != 25 || index < 0 || index > 1 {
		return "", fmt.Errorf("Sai lệnh quay")
	}
	data, err := p.hubPull(ctx, k)
	if err != nil {
		return "", err
	}
	item, n, known := p.hubTickets(data)
	times := int64(1)
	if index == 1 {
		times = 10
	}
	if !known {
		return "", fmt.Errorf("Chưa đồng bộ số vé trong túi")
	}
	if n < times {
		return fmt.Sprintf("Bỏ qua · còn %d/%d vé", n, times), nil
	}
	if ctx.Err() != nil || !hubActive(p, k, "play") {
		return "", fmt.Errorf("Kỳ quay đã đổi")
	}
	s := &p.tmStock
	s.mu.Lock()
	if s.eventDirty[item] {
		s.mu.Unlock()
		return "", fmt.Errorf("Cần đồng bộ lại túi sau lần quay chưa có phản hồi")
	}
	if s.eventItems[item] < times {
		s.mu.Unlock()
		return "", fmt.Errorf("Số vé vừa thay đổi")
	}
	revision := s.eventRevision[item]
	s.eventItems[item] -= times
	s.mu.Unlock()
	fields, err := p.tmRequest(21013, tmArg(tmArg(nil, 1, int64(k.ID)), 2, times), "")
	if err != nil {
		s.mu.Lock()
		if s.eventRevision[item] == revision {
			if strings.Contains(err.Error(), "Mã ") {
				s.eventItems[item] += times
			} else {
				if s.eventDirty == nil {
					s.eventDirty = map[int]bool{}
				}
				s.eventDirty[item] = true
			}
		}
		s.mu.Unlock()
		return "Chưa xác nhận lượt quay, cần đồng bộ lại túi trước khi quay tiếp ·", err
	}
	count := 0
	for _, r := range fields {
		if r.n == 2 && r.b != nil {
			count++
		}
	}
	return fmt.Sprintf("Máy chủ xác nhận quay %d vé · %d kết quả", times, count), nil
}
