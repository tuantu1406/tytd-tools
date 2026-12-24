package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var hubCode = regexp.MustCompile(`(?i)Mã [0-9]+`)
var hubTimeout = regexp.MustCompile(`Không có phản hồi cho [0-9]+`)

func hubText(s string) string {
	s = strings.ReplaceAll(s, "máy chủ trả mã 0", "thành công")
	s = hubTimeout.ReplaceAllString(s, "Máy chủ chưa trả lời, hãy kiểm tra lại tiến độ")
	return hubCode.ReplaceAllString(s, "Máy chủ từ chối, hãy kiểm tra điều kiện nhận")
}

type hubLog struct {
	Seq, At             int64
	ID, Action, Message string
	Event               hubKey
	OK                  bool
}
type hubJob struct {
	Request      hubRequest
	Done, Failed int
}
type hubQueue struct {
	mu            sync.Mutex
	jobs          []*hubJob
	current       *hubJob
	running, stop bool
	revision, seq int64
	logs          []hubLog
	change        chan struct{}
}

func (q *hubQueue) signal() {
	if q.change != nil {
		close(q.change)
	}
	q.change = make(chan struct{})
}
func (q *hubQueue) log(id string, k hubKey, action, msg string, ok bool) {
	q.record(id, k, action, msg, ok, true)
}
func (q *hubQueue) record(id string, k hubKey, action, msg string, ok, job bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if job && q.current != nil {
		q.current.Done++
		if !ok {
			q.current.Failed++
		}
	}
	q.seq++
	q.logs = append(q.logs, hubLog{q.seq, time.Now().UnixMilli(), id, action, hubText(msg), k, ok})
	if len(q.logs) > 5000 {
		q.logs = append([]hubLog(nil), q.logs[500:]...)
	}
	q.signal()
}
func (d hubRequest) period(id string) hubKey {
	if d.Periods != nil {
		return d.Periods[id]
	}
	return d.Event
}

type hubUnique struct {
	ID     string
	Event  hubKey
	Action string
	Index  int
	Target string
}

func (q *hubQueue) add(batch []hubRequest, allowed map[string]int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(batch) == 0 || len(batch)+len(q.jobs) > 600 {
		return fmt.Errorf("Chọn từ 1 tới 600 lệnh")
	}
	seen := map[hubUnique]bool{}
	var pending []*hubJob
	for _, j := range append(append([]*hubJob{}, q.jobs...), q.current) {
		if j != nil {
			d := j.Request
			for _, id := range d.IDs {
				seen[hubUnique{id, d.period(id), d.Action, d.Index, d.Target}] = true
			}
		}
	}
	for _, d := range batch {
		// Do not let irrelevant UI fields create distinct copies of one command.
		if d.Action != "play" {
			d.Index = 0
		}
		if d.Action != "challenge" && d.Action != "selectGift" {
			d.Target = ""
		}
		if !hubValid(d) || d.Action == "targets" {
			return fmt.Errorf("Kiểm tra kỳ và thao tác")
		}
		ids := []string{}
		periods := map[string]hubKey{}
		for _, id := range d.IDs {
			if _, ok := allowed[id]; !ok {
				return fmt.Errorf("Tài khoản ngoài đội")
			}
			k := d.period(id)
			key := hubUnique{id, k, d.Action, d.Index, d.Target}
			if !seen[key] {
				seen[key] = true
				ids = append(ids, id)
				periods[id] = k
			}
		}
		if len(ids) == 0 {
			continue
		}
		d.IDs = ids
		d.Periods = periods
		pending = append(pending, &hubJob{Request: d})
	}
	if len(pending) == 0 {
		return fmt.Errorf("Lệnh đã có trong hàng đợi")
	}
	if q.running {
		return fmt.Errorf("Đang chạy, hãy dừng sau lệnh hiện tại trước khi thêm")
	}
	q.jobs = append(q.jobs, pending...)
	q.revision++
	q.signal()
	return nil
}
func (q *hubQueue) advance() *hubJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.current = nil
	if q.stop || len(q.jobs) == 0 {
		q.stop = false
		q.running = false
	} else {
		q.current = q.jobs[0]
		q.jobs = q.jobs[1:]
	}
	q.revision++
	q.signal()
	return q.current
}
func (q *hubQueue) run(t *TeleBot, owner int64) {
	for j := q.advance(); j != nil; j = q.advance() {
		d := j.Request
		allowed, err := t.tmAllowedIDs(owner)
		var wg sync.WaitGroup
		for _, id := range d.IDs {
			uid, ok := allowed[id]
			if err != nil || !ok {
				q.log(id, d.period(id), d.Action, "Không còn quyền điều khiển", false)
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				req := d
				req.Event = d.period(id)
				req.report = func(k hubKey, s string, ok bool) { q.record(id, k, "welfare", s, ok, false) }
				x, _ := t.session.Load(uid)
				p := tmPlayer(x)
				if p == nil {
					q.log(id, req.Event, req.Action, "Tài khoản ngoại tuyến", false)
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
				defer cancel()
				req.scheduled = true
				msg, ok := p.hubStart(ctx, req)
				q.log(id, req.Event, req.Action, msg, ok)
			}()
		}
		wg.Wait()
	}
}
func (q *hubQueue) snapshot(after int64) (obj, <-chan struct{}, int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.change == nil {
		q.signal()
	}
	var logs []hubLog
	for i := len(q.logs) - 1; i >= 0 && q.logs[i].Seq > after; i-- {
		logs = append(logs, q.logs[i])
	}
	jobs := []obj{}
	for _, j := range append([]*hubJob{q.current}, q.jobs...) {
		if j == nil {
			continue
		}
		d := j.Request
		jobs = append(jobs, obj{"Event": d.Event, "IDs": d.IDs, "Action": d.Action, "Index": d.Index, "Target": d.Target, "Done": j.Done, "Failed": j.Failed, "Current": j == q.current})
	}
	return obj{"Running": q.running, "Stop": q.stop, "Jobs": jobs, "Revision": q.revision, "Seq": q.seq, "Logs": logs}, q.change, q.seq
}
func (q *hubQueue) control(op string, rev int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch op {
	case "start":
		if q.running || len(q.jobs) == 0 || q.revision != rev {
			return fmt.Errorf("Hàng đợi đã đổi hoặc đang chạy, kiểm tra lại")
		}
		q.running = true
		q.stop = false
	case "stop":
		q.stop = q.running
	case "clear":
		if rev != q.revision {
			return fmt.Errorf("Hàng đợi đã thay đổi")
		}
		q.jobs = nil
		q.stop = q.running
	default:
		return fmt.Errorf("Thao tác không hợp lệ")
	}
	q.revision++
	q.signal()
	return nil
}
func (t *TeleBot) hubQueueAPI(w http.ResponseWriter, r *http.Request, owner int64, op string) {
	value, _ := t.hubQueues.LoadOrStore(owner, &hubQueue{})
	q := value.(*hubQueue)
	if (op == "stream" || op == "state") && r.Method == "GET" {
		var after int64
		fmt.Sscan(r.URL.Query().Get("after"), &after)
		w.Header().Set("Content-Type", "application/x-ndjson")
		for {
			s, notify, last := q.snapshot(after)
			if json.NewEncoder(w).Encode(s) != nil || op == "state" {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			after = last
			select {
			case <-r.Context().Done():
				return
			case <-time.After(12 * time.Second):
			case <-notify:
				time.Sleep(250 * time.Millisecond)
			}
		}
	}
	var in struct {
		Batch    []hubRequest
		Revision int64
		IDs      []string
		Confirm  bool
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&in) != nil {
		http.Error(w, "Yêu cầu không hợp lệ", 400)
		return
	}
	var err error
	if op == "add" || op == "login" {
		allowed, e := t.tmAllowedIDs(owner)
		if e != nil {
			http.Error(w, "Không đọc được đội", 500)
			return
		}
		if op == "login" {
			if !in.Confirm || len(in.IDs) == 0 || len(in.IDs) > 500 {
				http.Error(w, "Kiểm tra danh sách", 400)
				return
			}
			seen := map[string]bool{}
			for _, id := range in.IDs {
				uid, ok := allowed[id]
				v, live := t.session.Load(uid)
				if !ok || live && sessionRunning(v) || seen[id] {
					http.Error(w, "Có tài khoản ngoài đội hoặc đã kết nối", 409)
					return
				}
				seen[id] = true
			}
			msg, e := t.hubReconnect(owner, in.IDs)
			if e != nil {
				http.Error(w, e.Error(), 409)
				return
			}
			json.NewEncoder(w).Encode(obj{"Message": msg})
			return
		}
		err = q.add(in.Batch, allowed)
	} else {
		if op == "start" && !in.Confirm {
			http.Error(w, "Cần xác nhận", 400)
			return
		}
		err = q.control(op, in.Revision)
		if err == nil && op == "start" {
			go q.run(t, owner)
		}
	}
	if err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	json.NewEncoder(w).Encode(obj{"OK": true})
}

// Login only the selected offline accounts. The legacy event "login_all"
// would open the entire fleet, including accounts outside the selection.
func hubLoginPlan(ids []string, fleet []eventFleetRow) ([]string, []eventFleetRow, error) {
	index := map[string]eventFleetRow{}
	for _, r := range fleet {
		if _, dup := index[r.Ev.ID]; dup {
			return nil, nil, fmt.Errorf("Trùng định danh tài khoản sự kiện")
		}
		index[r.Ev.ID] = r
	}
	var regular []string
	var special []eventFleetRow
	for _, id := range ids {
		r, ok := index[id]
		if !ok {
			regular = append(regular, id)
			continue
		}
		if r.Deputy && (r.Usr == nil || r.Usr.ID != id) {
			return nil, nil, fmt.Errorf("Thông tin ủy quyền đã đổi")
		}
		special = append(special, r)
	}
	return regular, special, nil
}
func (t *TeleBot) hubReconnect(owner int64, ids []string) (string, error) {
	lead := fmt.Sprint(owner)
	fleet, err := t.eventFleetOf(lead)
	if err != nil {
		return "", fmt.Errorf("Không đọc được danh sách sự kiện")
	}
	regular, special, err := hubLoginPlan(ids, fleet)
	if err != nil {
		return "", err
	}
	var parts []string
	if len(regular) > 0 {
		if !t.PersonalMode || owner != t.localRootID() {
			return "", fmt.Errorf("Cần tải lại danh sách được ủy quyền")
		}
		f := url.Values{"action": {"login_all"}, "scope": {"checked"}, "targets": regular}
		msg := t.webMemberAction(&http.Request{Method: "POST", Form: f, PostForm: f}, owner, lead)
		if strings.HasPrefix(msg, "!!") {
			return "", fmt.Errorf("%s", strings.TrimPrefix(msg, "!!"))
		}
		parts = append(parts, msg)
	}
	if len(special) > 0 {
		started := 0
		notify := func(string) {}
		for _, r := range special {
			id, e := strconv.ParseInt(r.Ev.ID, 10, 64)
			if e != nil {
				continue
			}
			if v, ok := t.session.Load(id); ok && sessionRunning(v) {
				continue
			}
			if t.getRunningCount()+started >= t.getMaxPlayers() {
				break
			}
			if r.Deputy {
				if t.startEventPlayerLoginForDeputy(r.Usr, owner, notify) {
					started++
				}
			} else if t.startEventPlayerLogin(r.Ev.ID, owner, notify) {
				started++
			}
		}
		parts = append(parts, fmt.Sprintf("Đã gửi yêu cầu kết nối %d/%d tài khoản sự kiện", started, len(special)))
	}
	return strings.Join(parts, " · "), nil
}
