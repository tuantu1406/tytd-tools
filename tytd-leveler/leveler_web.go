package tytd_go

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
)

//go:embed leveler_ui.html
var levelerUIHTML []byte

// RunLevelerWeb starts the standalone multi-account Lv 1 -> #100073 Web UI server.
func RunLevelerWeb(bind, savePath, webPass string) {
	mgr := NewLevelerManager(savePath)
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(levelerUIHTML)
	})

	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(mgr.Snapshot())
	})

	mux.HandleFunc("/api/import/file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseMultipartForm(20 << 20); err != nil {
			lvJSONErr(w, "Lỗi tải file: "+err.Error())
			return
		}
		file, hdr, err := r.FormFile("file")
		if err != nil {
			lvJSONErr(w, "Chưa chọn file Excel/CSV")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 20<<20))
		if err != nil {
			lvJSONErr(w, "Không đọc được file: "+err.Error())
			return
		}
		defGroup := strings.TrimSpace(r.FormValue("group"))
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		var rows []LevelerImportRow
		if ext == ".xlsx" {
			rows, err = ParseLevelerXLSX(data)
		} else {
			rows, err = ParseLevelerCSV(data, defGroup)
		}
		if err != nil {
			lvJSONErr(w, err.Error())
			return
		}
		added, updated := mgr.ImportRows(rows)
		mgr.addLog("", "Hệ thống", fmt.Sprintf("Nhập file %s: +%d mới, %d cập nhật", hdr.Filename, added, updated))
		lvJSONOK(w, map[string]any{"added": added, "updated": updated})
	})

	mux.HandleFunc("/api/import/sheet", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			URL   string `json:"url"`
			Group string `json:"group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Dữ liệu không hợp lệ")
			return
		}
		rows, err := FetchLevelerGoogleSheet(req.URL, req.Group)
		if err != nil {
			lvJSONErr(w, err.Error())
			return
		}
		added, updated := mgr.ImportRows(rows)
		mgr.addLog("", "Hệ thống", fmt.Sprintf("Nhập Google Sheet: +%d mới, %d cập nhật", added, updated))
		lvJSONOK(w, map[string]any{"added": added, "updated": updated})
	})

	mux.HandleFunc("/api/import/text", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Text  string `json:"text"`
			Group string `json:"group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Dữ liệu không hợp lệ")
			return
		}
		rows, err := ParseLevelerCSV([]byte(req.Text), req.Group)
		if err != nil {
			lvJSONErr(w, err.Error())
			return
		}
		added, updated := mgr.ImportRows(rows)
		mgr.addLog("", "Hệ thống", fmt.Sprintf("Nhập nhanh: +%d mới, %d cập nhật", added, updated))
		lvJSONOK(w, map[string]any{"added": added, "updated": updated})
	})

	mux.HandleFunc("/api/export/csv", func(w http.ResponseWriter, r *http.Request) {
		grp := strings.TrimSpace(r.URL.Query().Get("group"))
		all := mgr.AllAccountsSnapshot()
		var filtered []*LevelerAccount
		for _, a := range all {
			if grp == "" || a.Group == grp {
				filtered = append(filtered, a)
			}
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="tytd_leveler_accounts.csv"`)
		_, _ = w.Write(ExportLevelerCSV(filtered))
	})

	mux.HandleFunc("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Action string   `json:"action"` // start, stop, logout, check, uncheck, delete
			IDs    []string `json:"ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Dữ liệu không hợp lệ")
			return
		}
		switch req.Action {
		case "start":
			n := mgr.StartAccounts(req.IDs)
			lvJSONOK(w, map[string]any{"count": n})
		case "stop":
			n := mgr.StopAccounts(req.IDs, false)
			lvJSONOK(w, map[string]any{"count": n})
		case "logout":
			n := mgr.StopAccounts(req.IDs, true)
			lvJSONOK(w, map[string]any{"count": n})
		case "check":
			mgr.SetChecked(req.IDs, true)
			lvJSONOK(w, map[string]any{"ok": true})
		case "uncheck":
			mgr.SetChecked(req.IDs, false)
			lvJSONOK(w, map[string]any{"ok": true})
		case "delete":
			for _, id := range req.IDs {
				mgr.DeleteAccount(id)
			}
			lvJSONOK(w, map[string]any{"ok": true})
		default:
			lvJSONErr(w, "Lệnh không hỗ trợ")
		}
	})

	mux.HandleFunc("/api/group", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Action string `json:"action"` // add, delete
			Name   string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Dữ liệu không hợp lệ")
			return
		}
		switch req.Action {
		case "add":
			if strings.TrimSpace(req.Name) != "" {
				mgr.AddGroup(req.Name)
			}
		case "delete":
			mgr.DeleteGroup(req.Name)
		}
		lvJSONOK(w, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Scope  string        `json:"scope"` // global or single
			AccID  string        `json:"accId"`
			Config LevelerConfig `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Cấu hình không hợp lệ")
			return
		}
		mgr.UpdateConfig(req.Scope, req.AccID, req.Config)
		lvJSONOK(w, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/proxies/assign", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Group     string `json:"group"`
			ProxyText string `json:"proxyText"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			lvJSONErr(w, "Dữ liệu proxy không hợp lệ")
			return
		}
		lines := strings.Split(req.ProxyText, "\n")
		n := mgr.AssignProxies(strings.TrimSpace(req.Group), lines)
		mgr.addLog("", "Hệ thống", fmt.Sprintf("Đã chia Proxy cho %d tài khoản (nhóm: %s)", n, req.Group))
		lvJSONOK(w, map[string]any{"assigned": n})
	})

	mux.HandleFunc("/api/unions/fetch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			AccID    string `json:"accId"`
			ServerID int    `json:"serverId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		list, sv, err := mgr.FetchUnionList(strings.TrimSpace(req.AccID), req.ServerID)
		if err != nil {
			lvJSONErr(w, err.Error())
			return
		}
		mgr.addLog("", "Hệ thống", fmt.Sprintf("Đã tải %d Bang tại SV %d", len(list), sv))
		lvJSONOK(w, map[string]any{"unions": list, "serverId": sv})
	})

	var handler http.Handler = mux
	if webPass != "" {
		want := []byte(webPass)
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, pass, ok := r.BasicAuth()
			if !ok || subtle.ConstantTimeCompare([]byte(pass), want) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="TYTD Leveler"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		})
	}

	log.Printf("[leveler] Web UI Cày Acc Lv1 -> #100081 (Mở Sự Kiện) chạy tại http://%s (state: %s)", bind, savePath)
	if err := http.ListenAndServe(bind, handler); err != nil {
		log.Fatalf("[leveler] lỗi khởi chạy web server: %v", err)
	}
}

func lvJSONOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func lvJSONErr(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
