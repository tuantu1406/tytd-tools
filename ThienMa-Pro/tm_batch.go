package tytd_go

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
)

var eventImportMu sync.Mutex

type eventLine struct {
	Line               int
	Server             int
	Status             string
	Valid              bool
	username, password string
}

func eventKey(name string, server int) string {
	return fmt.Sprintf("%d/%s", server, strings.ToLower(strings.TrimSpace(name)))
}
func parseEventLines(raw, defaultServer string, seen map[string]bool) []eventLine {
	var out []eventLine
	for i, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		x := eventLine{Line: i + 1, Status: "Cần tài khoản và mật khẩu, mỗi dòng 2 hoặc 3 cột"}
		sep := "|"
		if strings.Contains(line, "\t") {
			sep = "\t"
		}
		fields := strings.Split(line, sep)
		if len(fields) == 2 || len(fields) == 3 {
			name := stripInvisible(strings.TrimSpace(fields[0]))
			pass := fields[1]
			sv := defaultServer
			if len(fields) == 3 && strings.TrimSpace(fields[2]) != "" {
				sv = fields[2]
			}
			server, err := parseServerID(strings.TrimSpace(sv))
			k := eventKey(name, server)
			switch {
			case name == "" || strings.TrimSpace(pass) == "":
				x.Status = "Thiếu tài khoản hoặc mật khẩu"
			case err != nil:
				x.Status = "Thiếu server hoặc server không hợp lệ"
			case seen[k]:
				x.Status = "Trùng tài khoản và server, bỏ qua"
				x.Server = server
			default:
				x.username = name
				x.password = pass
				x.Server = server
				x.Valid = true
				x.Status = "Có thể thêm"
				seen[k] = true
			}
		}
		out = append(out, x)
	}
	return out
}
func (t *TeleBot) eventBatch(w http.ResponseWriter, r *http.Request, id int64) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(s string) { w.WriteHeader(400); json.NewEncoder(w).Encode(obj{"error": s}) }
	if r.Header.Get("X-TM") != "1" {
		fail("Hãy tải lại trang")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host && o != "https://"+r.Host {
		fail("Sai nguồn")
		return
	}
	raw := r.PostFormValue("rows")
	if len(raw) > 1024*1024 {
		fail("Danh sách vượt quá 1 MB")
		return
	}
	eventImportMu.Lock()
	defer eventImportMu.Unlock()
	leader := fmt.Sprint(id)
	fleet, err := t.tmFleet(id, "")
	if err != nil {
		fail("Không đọc được danh sách đội")
		return
	}
	seen := map[string]bool{}
	for _, f := range fleet {
		seen[eventKey(f.Ev.Username, f.Ev.ServerID)] = true
	}
	rows := parseEventLines(raw, r.PostFormValue("server"), seen)
	if len(rows) == 0 || len(rows) > 500 {
		fail("Nhập từ 1 đến 500 dòng mỗi lần")
		return
	}
	commit := r.PostFormValue("commit") == "1"
	count := 0
	ids := []string{}
	db := t.ydb.GetDB()
	for i := range rows {
		x := &rows[i]
		if !x.Valid {
			continue
		}
		if commit {
			eu := model.EventUser{ID: model.GenerateRandomEventUserID(db), LeaderID: leader, Username: x.username, Password: x.password, ServerID: x.Server}
			if db.Create(&eu).Error != nil {
				x.Status = "Không lưu được"
				x.Valid = false
				continue
			}
			x.Status = "Đã lưu"
			if r.PostFormValue("login") == "1" {
				ids = append(ids, eu.ID)
				x.Status = "Đã lưu, chờ đăng nhập"
			}
		}
		count++
	}
	if len(ids) > 0 {
		go func() {
			for i, uid := range ids {
				if i > 0 {
					time.Sleep(1500 * time.Millisecond)
				}
				if _, ok := t.getOwnedEventUser(uid, id); ok {
					t.startEventPlayerLogin(uid, id, func(string) {})
				}
			}
		}()
	}
	json.NewEncoder(w).Encode(obj{"rows": rows, "count": count, "saved": commit})
}
