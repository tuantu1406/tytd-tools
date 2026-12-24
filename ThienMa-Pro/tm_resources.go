package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type tmResources struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	gen    uint64
	status string
	boss   int64
}

func (s *tmResources) observe(data []byte) {
	for _, f := range tmFields(data) {
		if f.n == 4 {
			var boss, used int64
			for _, k := range tmFields(f.b) {
				switch k.n {
				case 1:
					boss = k.i
				case 2, 3:
					used += k.i
				}
			}
			if used != 0 {
				boss = 0
			}
			s.mu.Lock()
			s.boss = boss
			s.mu.Unlock()
		}
	}
}
func (p *EventPlayer) resourceState() obj {
	if p == nil {
		return nil
	}
	s := &p.resources
	s.mu.Lock()
	defer s.mu.Unlock()
	return obj{"on": s.cancel != nil, "text": s.status}
}
func (p *EventPlayer) setResources(on bool) {
	s := &p.resources
	s.mu.Lock()
	defer s.mu.Unlock()
	if on == (s.cancel != nil) {
		return
	}
	s.gen++
	if !on {
		s.cancel()
		s.cancel = nil
		s.status = "Đã tắt"
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	s.cancel = cancel
	s.status = "Đang chờ lượt"
	go p.resourceLoop(ctx, s.gen)
}

type tmResTask struct {
	name string
	cmd  int
	body []byte
}

func resourceTasks(boss int64) []tmResTask {
	var b []byte
	if boss > 0 {
		b = tmArg(tmArg(nil, 1, boss), 2, 1)
	}
	return []tmResTask{{"Tiên Cung", 24802, tmArg(tmArg(nil, 1, 0), 2, 1)}, {"Du Ngoạn", 20653, tmArg(nil, 1, 1)}, {"Đạo Đồ", 218004, b}, {"Yêu Vương", 20732, nil}, {"Dị Thú", 21401, nil}, {"Trấn Yêu", 20763, nil}, {"Pháp Tắc", 209103, nil}}
}

var resourceSlots = make(chan struct{}, 12)

func nextResourceDay(now time.Time) time.Time {
	day := now.In(ictZone)
	next := time.Date(day.Year(), day.Month(), day.Day(), 0, 5, 0, 0, ictZone)
	if !next.After(day) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}
func (p *EventPlayer) resourceLoop(ctx context.Context, gen uint64) {
	s := &p.resources
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1200 * time.Millisecond):
		}
		s.mu.Lock()
		boss := s.boss
		s.mu.Unlock()
		result := ""
		for _, a := range resourceTasks(boss) {
			if ctx.Err() != nil {
				return
			}
			msg := ""
			if a.cmd == 218004 && a.body == nil {
				msg = "chưa có ải đủ điều kiện"
			} else {
				select {
				case <-ctx.Done():
					return
				case resourceSlots <- struct{}{}:
				}
				if ctx.Err() != nil {
					<-resourceSlots
					return
				}
				fields, err := p.tmRequest(a.cmd, a.body, "")
				<-resourceSlots
				msg = "OK"
				if err != nil {
					msg = err.Error()
				} else if a.cmd == 20732 {
					msg = "chưa thắng"
					for _, f := range fields {
						if f.n == 3 && f.i == 1 {
							msg = "thắng"
						}
					}
				}
			}
			if result != "" {
				result += " · "
			}
			result += a.name + " " + msg
			s.mu.Lock()
			if s.gen != gen {
				s.mu.Unlock()
				return
			}
			s.status = result
			s.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(350 * time.Millisecond):
			}
		}
		s.mu.Lock()
		if s.gen != gen {
			s.mu.Unlock()
			return
		}
		next := nextResourceDay(time.Now())
		s.status = result + " · Lượt sau " + next.Format("15:04 02/01")
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}
func (t *TeleBot) resourceAPI(w http.ResponseWriter, r *http.Request, id int64) {
	var req struct {
		Accounts []string
		On       *bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&req) != nil || req.On == nil || len(req.Accounts) == 0 {
		http.Error(w, "Không có đội", 400)
		return
	}
	fleet, err := t.tmFleet(id, "")
	if err != nil {
		http.Error(w, "Không đọc được đội", 400)
		return
	}
	allowed := map[string]bool{}
	for _, row := range fleet {
		allowed[row.Ev.ID] = true
	}
	players := []*EventPlayer{}
	for _, a := range req.Accounts {
		k, err := strconv.ParseInt(a, 10, 64)
		if err != nil || !allowed[a] {
			http.Error(w, "Kiểm tra lại đội", 400)
			return
		}
		delete(allowed, a)
		x, _ := t.session.Load(k)
		if p := tmPlayer(x); p != nil {
			players = append(players, p)
		}
	}
	for _, p := range players {
		p.setResources(*req.On)
	}
	fmt.Fprintf(w, "{\"count\":%d}", len(players))
}
