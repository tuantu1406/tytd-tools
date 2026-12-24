package tytd_go

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
)

// Read only routing keys. Keep both delegation and local-owner checks on each batch.
func (t *TeleBot) tmAllowedIDs(id int64) (map[string]int64, error) {
	db := t.ydb.GetDB()
	owner := strconv.FormatInt(id, 10)
	var ev, normal []string
	if err := db.Model(&model.EventUser{}).Where("leader_id = ?", owner).Pluck("id", &ev).Error; err != nil {
		return nil, err
	}
	q := db.Model(&model.User{}).Where("deputy_of = ?", owner)
	if t.PersonalMode && id == t.localRootID() {
		q = q.Or("leader_id = ?", owner)
	}
	if err := q.Pluck("id", &normal).Error; err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(ev)+len(normal))
	for _, s := range append(ev, normal...) {
		if k, e := strconv.ParseInt(s, 10, 64); e == nil {
			out[s] = k
		}
	}
	return out, nil
}

var tmZipPool = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return z }}

func tmWriteBatch(w http.ResponseWriter, r *http.Request, data obj, large bool) {
	if large {
		w.Header().Add("Vary", "Accept-Encoding")
		for _, item := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
			if strings.TrimSpace(item) != "gzip" {
				continue
			}
			w.Header().Set("Content-Encoding", "gzip")
			z := tmZipPool.Get().(*gzip.Writer)
			z.Reset(w)
			_ = json.NewEncoder(z).Encode(data)
			_ = z.Close()
			z.Reset(nil)
			tmZipPool.Put(z)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(data)
}
func tmSupplyBatchValid(req tmBulk) bool {
	if req.CheckOnly || req.Scope == "" || len(req.Commands) == 0 || len(req.Commands) > 500 {
		return false
	}
	action := req.Commands[0].Action
	switch action {
	case "hour", "records", "quick", "milestones", "donate", "ballsync", "useall", "autorefill", "free", "catalog", "garden", "speed", "jade", "essence", "autospeed", "periodic", "off":
	default:
		return false
	}
	seen := map[string]bool{}
	for _, d := range req.Commands {
		if d.Scope != req.Scope || d.Activity <= 0 || d.Action != action || seen[d.Account] || d.Account == "" {
			return false
		}
		seen[d.Account] = true
	}
	return true
}

type tmReceipt struct {
	Account string
	Result  any
	Error   string
	Ms      int64
}

func (t *TeleBot) tmSupplies(w http.ResponseWriter, r *http.Request, id int64, req tmBulk) {
	if !tmSupplyBatchValid(req) {
		http.Error(w, "Đội hoặc thao tác không hợp lệ", 400)
		return
	}
	ids, err := t.tmAllowedIDs(id)
	if err != nil {
		http.Error(w, "Không đọc được đội", 500)
		return
	}
	for _, d := range req.Commands {
		if _, ok := ids[d.Account]; !ok {
			http.Error(w, "Tài khoản ngoài đội", 403)
			return
		}
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	fl, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	begin := time.Now()
	out := make(chan tmReceipt, len(req.Commands))
	jobs := make(chan tmCmd, len(req.Commands))
	for _, d := range req.Commands {
		jobs <- d
	}
	close(jobs)
	limit := 24
	switch req.Commands[0].Action {
	case "speed", "off", "autorefill", "autospeed", "periodic":
		limit = 100
	}
	for range min(limit, len(req.Commands)) {
		go func() {
			for d := range jobs {
				if r.Context().Err() != nil {
					return
				}
				rec := tmReceipt{Account: d.Account}
				x, _ := t.session.Load(ids[d.Account])
				p := tmPlayer(x)
				if p == nil || p.tmSeat().scope() != req.Scope {
					rec.Error = "Đã đổi trận hoặc mất kết nối"
				} else {
					result, err := p.tmSupply(d)
					if err != nil {
						rec.Error = err.Error()
					} else {
						rec.Result = result
					}
				}
				rec.Ms = time.Since(begin).Milliseconds()
				out <- rec
			}
		}()
	}
	last := time.Time{}
	for range req.Commands {
		select {
		case <-r.Context().Done():
			return
		case rec := <-out:
			if enc.Encode(rec) != nil {
				return
			}
			if fl != nil && time.Since(last) > 25*time.Millisecond {
				fl.Flush()
				last = time.Now()
			}
		}
	}
}
