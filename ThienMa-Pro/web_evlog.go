package tytd_go

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
)

const maxEvLogEntries = 150

// EventLogEntry is one timestamped line shown in the live UI activity log panel.
type EventLogEntry struct {
	Time  string `json:"time"`
	Text  string `json:"text"`
	Level string `json:"level"` // "ok" | "err" | "info"
}

var (
	evLogMu    sync.Mutex
	evLogStore = map[int64][]EventLogEntry{}
)

func classifyEvLogLevel(msg string) string {
	low := strings.ToLower(msg)
	if strings.HasPrefix(msg, "!!") ||
		strings.Contains(low, "lỗi") ||
		strings.Contains(low, "timeout") ||
		strings.Contains(low, "từ chối") ||
		strings.Contains(low, "thất bại") ||
		strings.Contains(low, "chưa mở") {
		return "err"
	}
	if strings.Contains(low, "đã ") ||
		strings.Contains(low, "xong") ||
		strings.Contains(low, "thành công") ||
		strings.Contains(low, "nhận quà") {
		return "ok"
	}
	return "info"
}

// recordEventLog appends one entry into the per-chat ring buffer (ICT UTC+7).
func recordEventLog(chatID int64, msg string) {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return
	}
	entry := EventLogEntry{
		Time:  time.Now().In(ictZone).Format("15:04:05"),
		Text:  msg,
		Level: classifyEvLogLevel(msg),
	}
	evLogMu.Lock()
	buf := evLogStore[chatID]
	buf = append(buf, entry)
	if len(buf) > maxEvLogEntries {
		buf = buf[len(buf)-maxEvLogEntries:]
	}
	evLogStore[chatID] = buf
	evLogMu.Unlock()
}

func getEventLogs(chatID int64) []EventLogEntry {
	evLogMu.Lock()
	defer evLogMu.Unlock()
	buf := evLogStore[chatID]
	out := make([]EventLogEntry, len(buf))
	copy(out, buf)
	return out
}

func clearEventLogs(chatID int64) {
	evLogMu.Lock()
	delete(evLogStore, chatID)
	evLogMu.Unlock()
}

func (t *TeleBot) webEventLogs(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"logs": getEventLogs(chatID),
	})
}

func (t *TeleBot) webEventLogsClear(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clearEventLogs(chatID)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}
