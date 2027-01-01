package tytd_go

import (
	"embed"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"

	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"
)

//go:embed phucdia/*
var pdFiles embed.FS

type obj = map[string]any
type pdBridge struct {
	liveMu   sync.Mutex
	liveJSON []byte
	liveAt   time.Time
	t        *TeleBot
	mu       sync.Mutex
	logs     map[string][]string
	totals   map[string]int
}

func (t *TeleBot) pdRoutes(m *http.ServeMux) {
	b := &pdBridge{t: t, logs: map[string][]string{}}
	if c, e := model.GetConfig(t.ydb.GetDB(), "pd.login_gap_sec"); e == nil && c != nil {
		var sec float64
		if json.Unmarshal([]byte(c.Value), &sec) == nil && sec >= 0.2 {
			SetLoginGapSec(sec)
		}
	}
	for _, file := range []string{"public.html", "app.js", "app.css", "theme.css", "cai_dat.json", "lookup.html", "lookup.js", "lookup.json"} {
		route := "/static/" + file
		if file == "public.html" {
			route = "/phucdia"
		}
		m.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'self'; form-action 'self'")
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFileFS(w, r, pdFiles, "phucdia/"+file)
		})
	}
	m.HandleFunc("/api/", b.api)
	m.HandleFunc("/ws/live", b.live)
}
func (b *pdBridge) note(id, msg string) {
	if b.totals == nil {
		b.totals = map[string]int{}
	}
	b.totals[id]++
	lines := append(b.logs[id], time.Now().Format("15:04:05")+"  "+msg)
	if len(lines) > 100 {
		lines = lines[len(lines)-100:]
	}
	b.logs[id] = lines
}
func (b *pdBridge) list() ([]model.User, error) {
	return model.GetMembersByLeader(b.t.ydb.GetDB(), fmt.Sprint(b.t.localRootID()))
}
func pdRole(u model.User) string {
	if u.PDClone {
		return "clone"
	}
	return "tv"
}
func (b *pdBridge) status(rows []model.User) obj {
	a := []obj{}
	for _, u := range rows {
		id, _ := strconv.ParseInt(u.ID, 10, 64)
		v, ok := b.t.session.Load(id)
		online := ok && sessionRunning(v)
		state := "offline"
		if online {
			state = "online"
			if u.PDPause {
				state = "tạm dừng"
			}
		} else if ok {
			state = "đang kết nối"
		} else if !u.LastLoginFail.IsZero() {
			state = "đăng nhập thất bại"
		}
		uid := ""
		if u.GameUID != 0 {
			uid = fmt.Sprint(u.GameUID)
		}
		ep := tmPlayer(v)
		clan, clanID := ep.pdClan()
		var capVal, ngocVal, daoVal any = "", "", ""
		yeuLuc := ""
		if pl, okP := v.(*Player); okP && online {
			lv, jd, pc, fv, hasBag := pl.pdLiveStats()
			if lv > 0 {
				capVal = lv
			}
			if hasBag {
				ngocVal = jd
				daoVal = pc
			}
			yeuLuc = fv
		}
		a = append(a, obj{"ten_bang": clan, "id_bang": clanID, "cap": capVal, "ngoc": ngocVal, "dao": daoVal, "yeu_luc": yeuLuc, "resourcesOn": ep.resourceState()["on"] == true, "resourcesReady": ep != nil, "tk": pdAccountKey(u.Username, u.ServerID), "user": u.Username, "sv": u.ServerID, "uid": uid, "ten_nv": u.IngameName, "ten_moi": u.PDName, "nhom_id": pdGroup(u), "loai": pdRole(u), "online": online, "dang_chay": online, "tam_dung": u.PDPause, "trang_thai": state, "loi": !online && !ok && !u.LastLoginFail.IsZero()})
	}
	return obj{"acc": a}
}
func (b *pdBridge) liveSnapshot() ([]byte, error) {
	b.liveMu.Lock()
	defer b.liveMu.Unlock()
	if time.Since(b.liveAt) < 3*time.Second {
		return b.liveJSON, nil
	}
	var rows []model.User
	err := b.t.ydb.GetDB().Select("ID", "Username", "ServerID", "GameUID", "IngameName", "PDName", "PDGroup", "PDClone", "PDPause", "LastLoginFail").Where("leader_id = ?", fmt.Sprint(b.t.localRootID())).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(b.status(rows))
	if err == nil {
		b.liveAt = time.Now()
		b.liveJSON = data
	}
	return data, err
}
func (b *pdBridge) live(w http.ResponseWriter, r *http.Request) {
	c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer c.Close()
	for {
		data, err := b.liveSnapshot()
		if err != nil {
			return
		}
		c.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if c.WriteMessage(websocket.TextMessage, data) != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

type pdRow struct {
	Tk, Mk, Loai string
	Sv           any
}

func pdAccountKey(username string, serverID int) string {
	if serverID > 0 {
		return fmt.Sprintf("%s@%d", username, serverID)
	}
	return username
}

func pdGroup(u model.User) string {
	if u.PDGroup == "" {
		return "local"
	}
	return u.PDGroup
}

type pdInput struct {
	Nhom, Mo string
	TVMax    any `json:"tv_max"`
	CloneMax any `json:"clone_max"`

	Tk, Mk, Loai, Ten, Action string
	Sv                        any
	Sec                       float64 `json:"sec"`
	New                       *string `json:"tk_moi"`
	Name                      *string `json:"ten_moi"`
	Tks                       []string
	Dong                      []pdRow
	Patch, Cfg                obj
	Ds                        []struct {
		Ten string   `json:"ten"`
		Tks []string `json:"tks"`
	}
}

var pdBits = map[string]int64{"autoDoKiep": 1, "autoNhanQuaCay": 2, "autoGiamCay": 4, "autoCuuuSchedule": 8, "autoUnionTask": 16, "autoUnionBounty": 32, "autoUnionDaily": 64, "autoUnionTreasure": 128, "autoFreeSpin": 256, "autoElixirWater": 512, "autoYard": 1024, "autoPupilTrain": 2048, "autoPhapTacThaiSo": 4096, "danGioiAutoLoop": 8192, "rbt_tree": 16384, "rbt_shop": 32768, "rbt_reward": 65536, "rbt_rank": 131072, "wy_tree": 262144, "wy_shop": 524288, "wy_gift": 1048576, "wy_reward": 2097152, "wy_help": 4194304, "tm_ll": 8388608, "sw_shop": 16777216, "ty_welfare": 33554432, "ty_explore": 67108864, "autoUnionShopPeach": 134217728, "autoInvade5": 268435456, "autoMailClaimAll": 536870912, "autoWildBossPeach": 1073741824, "autoMainTask": 2147483648}

func (p *Player) pdWait(bit int64) bool {
	for p.pdPaused.Load() || p.pdBlocked.Load()&bit != 0 {
		select {
		case <-p.ctx.Done():
			return false
		case <-time.After(time.Second):
		}
	}
	return true
}
func pdConfig(u model.User) obj {
	equip := "khong"
	if u.AutoEquipPower {
		equip = "yl"
	}
	cfg := obj{"pd_week": u.PDWeek, "pd_start": u.ChuotStartSchedule, "pd_stop": u.ChuotStopSchedule, "pd_in": u.LoginSchedule, "pd_out": u.LogoutSchedule, "dao": u.MinPeachLevel, "binh": u.MinBottleLevel, "cc": u.PDPeach, "cc_thay": equip, "ty": u.PDTower, "tn": u.AutoGather, "pd_mouse": u.AutoMouse, "pd_login": u.AutoLogin, "bc": u.AutoRebornTrial, "ct": u.AutoUnionAreaWar, "nk": u.AutoPuppetWarfare, "vu": u.AutoTienCanh, "pd_tyloo": u.AutoTyloo, "pd_monopoly": u.AutoMonopoly, "pd_trade": u.AutoSkyTrade, "pd_war": u.AutoWarSeason, "pd_sea": u.AutoSeaWar, "pd_heaven": u.AutoHeavenBattle}
	for key, bit := range pdBits {
		cfg[key] = u.PDDisabled&bit == 0
	}
	cfg["cc_moc"] = u.PDLimit
	if u.PDLimit == 0 {
		cfg["cc_moc"] = 3000
	}
	cfg["cc_vc"] = u.PDUnlimited
	cfg["pd_task"] = u.PDTaskChop
	cfg["dao_bat"] = !u.PDNoPeach
	cfg["binh_bat"] = !u.PDNoBottle
	cfg["pd_crystal"] = !u.PDNoCrystal
	cfg["uu"] = u.PDPriority
	cfg["pd_mouse_hours"] = u.PDMouseHours
	cfg["pd_chop_hours"] = u.PDChopHours
	cfg["pd_jade"] = u.PDJade
	cfg["pd_event_days"] = u.PDEventDays
	cfg["pd_donate"] = u.PDDonate
	cfg["pd_resolve"] = u.PDResolve
	return cfg
}
func pdPatch(u *model.User, d obj) error {
	flags := map[string]*bool{"pd_resolve": &u.PDResolve, "pd_donate": &u.PDDonate, "cc_vc": &u.PDUnlimited, "pd_task": &u.PDTaskChop, "cc": &u.PDPeach, "ty": &u.PDTower, "pd_mouse": &u.AutoMouse, "pd_login": &u.AutoLogin, "tn": &u.AutoGather, "bc": &u.AutoRebornTrial, "ct": &u.AutoUnionAreaWar, "nk": &u.AutoPuppetWarfare, "vu": &u.AutoTienCanh, "pd_tyloo": &u.AutoTyloo, "pd_monopoly": &u.AutoMonopoly, "pd_trade": &u.AutoSkyTrade, "pd_war": &u.AutoWarSeason, "pd_sea": &u.AutoSeaWar, "pd_heaven": &u.AutoHeavenBattle}
	for k, x := range d {
		if bit, ok := pdBits[k]; ok {
			value, valid := x.(bool)
			if !valid {
				return fmt.Errorf("Giá trị không hợp lệ")
			}
			if value {
				u.PDDisabled &^= bit
			} else {
				u.PDDisabled |= bit
			}
			continue
		}
		if k == "cc_moc" {
			n, err := strconv.Atoi(fmt.Sprint(x))
			if err != nil || n < 500 || n > 100000 || n%500 != 0 {
				return fmt.Errorf("Mốc chặt phải là bội của 500")
			}
			u.PDLimit = n
			continue
		}
		if p, ok := flags[k]; ok {
			v, ok := x.(bool)
			if !ok {
				return fmt.Errorf("Cần giá trị bật/tắt")
			}
			*p = v
			continue
		}
		switch k {
		case "pd_mouse_hours", "pd_chop_hours":
			raw, ok := x.(string)
			if !ok || len(raw) > 80 {
				return fmt.Errorf("Khung giờ không hợp lệ")
			}
			limit := 1
			if k == "pd_mouse_hours" {
				limit = 3
			}
			v, e := pdParseHours(raw, limit)
			if e != nil {
				return e
			}
			if k == "pd_mouse_hours" {
				u.PDMouseHours = v
			} else {
				u.PDChopHours = v
			}
		case "uu":
			v, ok := x.(string)
			if !ok || (v != "" && v != "none" && v != "peach" && v != "bottle" && v != "luuly") {
				return fmt.Errorf("Ưu tiên không hợp lệ")
			}
			u.PDPriority = v
		case "dao_bat", "binh_bat", "pd_crystal", "pd_jade":
			v, ok := x.(bool)
			if !ok {
				return fmt.Errorf("Cần giá trị bật/tắt")
			}
			switch k {
			case "dao_bat":
				u.PDNoPeach = !v
			case "binh_bat":
				u.PDNoBottle = !v
			case "pd_crystal":
				u.PDNoCrystal = !v
			case "pd_jade":
				u.PDJade = v
			}
		case "pd_event_days", "pd_week":
			v, ok := x.(string)
			if !ok || len(v) > 7 || strings.Trim(v, "1234567") != "" {
				return fmt.Errorf("Ngày không hợp lệ")
			}
			for _, d := range v {
				if strings.Count(v, string(d)) > 1 {
					return fmt.Errorf("Trùng thứ")
				}
			}
			if k == "pd_week" {
				u.PDWeek = v
			} else {
				u.PDEventDays = v
			}
		case "pd_start", "pd_stop", "pd_in", "pd_out":
			raw, valid := x.(string)
			if !valid || len(raw) > 120 {
				return fmt.Errorf("Lịch không hợp lệ")
			}
			value := ""
			if strings.TrimSpace(raw) != "" {
				v, err := parseChuotTimes(strings.Split(strings.ReplaceAll(raw, " ", ""), ","))
				if err != nil {
					return err
				}
				value = v
			}
			dest := map[string]*string{"pd_start": &u.ChuotStartSchedule, "pd_stop": &u.ChuotStopSchedule, "pd_in": &u.LoginSchedule, "pd_out": &u.LogoutSchedule}
			*dest[k] = value
		case "dao", "binh":
			v, e := strconv.Atoi(fmt.Sprint(x))
			if e != nil || v < 1 || v > 5 {
				return fmt.Errorf("Ngưỡng từ 1 đến 5")
			}
			if k == "dao" {
				u.MinPeachLevel = v
			} else {
				u.MinBottleLevel = v
			}
		case "cc_thay":
			if x != "khong" && x != "yl" {
				return fmt.Errorf("Chỉ hỗ trợ tăng Yêu Lực hoặc không thay")
			}
			u.AutoEquipPower = x == "yl"
		default:
			return fmt.Errorf("Tùy chọn chưa được hỗ trợ: %s", k)
		}
	}
	return nil
}
func pdApply(p *Player, u *model.User) {
	p.setPolicy(u)
	p.pdResolve.Store(u.PDResolve)
	p.pdPaused.Store(u.PDPause)
	p.pdBlocked.Store(u.PDDisabled)
	p.pdTask.Store(u.PDTaskChop)
	if u.PDResolve && !u.PDPause && p.pdHeld.Swap(false) {
		p.setChopStop(false)
		go p.write(pack.Pack(S_GET_UNDEAL_EQUIP, []byte{}, p.UID))
	}
	limit := u.PDLimit
	if limit == 0 {
		limit = 3000
	}
	if u.PDUnlimited {
		limit = 0
	}
	p.pdLimit.Store(int32(limit))
	p.Peach = u.PDPeach && !u.PDPause
	p.Yeuthap = u.PDTower && !u.PDPause
	p.AutoEquipPower = u.AutoEquipPower
	if u.PDPause {
		p.ChuotRun = false
		p.AutoGather = false
		p.AutoSkyTrade = false
		p.AutoRebornTrial = false
		p.AutoTienCanh = false
		p.AutoSeaWar = false
		p.AutoTyloo = false
		p.AutoUnionAreaWar = false
		p.AutoMonopoly = false
		p.AutoWarSeason = false
		p.AutoHeavenBattle = false
		p.AutoPuppetWarfare = false
	}
}
func (b *pdBridge) api(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	send := func(x any) { json.NewEncoder(w).Encode(x) }
	fail := func(s string) { w.WriteHeader(400); send(obj{"loi": s}) }
	if r.Header.Get("X-PD-Local") != "1" {
		fail("Yêu cầu không hợp lệ")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host && o != "https://"+r.Host {
		fail("Sai nguồn")
		return
	}
	var d pdInput
	if r.Method != "GET" && r.ContentLength != 0 {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024*1024)).Decode(&d) != nil {
			fail("Dữ liệu không hợp lệ")
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	db := b.t.ydb.GetDB()
	rows, e := b.list()
	if e != nil {
		fail("Không đọc được tài khoản")
		return
	}
	by := map[string]model.User{}
	bareCount := map[string]int{}
	byBare := map[string]model.User{}
	for _, u := range rows {
		by[pdAccountKey(u.Username, u.ServerID)] = u
		bareCount[u.Username]++
		byBare[u.Username] = u
	}
	lookup := func(key string) (model.User, bool) {
		if u, ok := by[key]; ok {
			return u, true
		}
		if bareCount[key] == 1 {
			return byBare[key], true
		}
		return model.User{}, false
	}
	read := func(k string, out any) {
		if c, e := model.GetConfig(db, "pd."+k); e == nil {
			json.Unmarshal([]byte(c.Value), out)
		}
	}
	save := func(k string, v any) bool {
		buf, _ := json.Marshal(v)
		if model.SetConfig(db, "pd."+k, string(buf)) != nil {
			fail("Không lưu được dữ liệu")
			return false
		}
		return true
	}
	path := r.URL.Path

	names := map[string]string{"local": "Cá nhân"}
	read("groups", &names)
	limits := map[string]map[string]int{}
	read("limits", &limits)
	group := "local"
	if rest, ok := strings.CutPrefix(path, "/api/groups/"); ok {
		g, end, _ := strings.Cut(rest, "/")
		if names[g] == "" {
			fail("Không tìm thấy nhóm")
			return
		}
		group = g
		path = "/api/groups/local/" + end
	}
	count := func(g, role string) int {
		n := 0
		for _, u := range by {
			if pdGroup(u) == g && (role == "" || role == pdRole(u)) {
				n++
			}
		}
		return n
	}
	limit := func(g, role string) int {
		if n := limits[g][role]; n > 0 {
			return n
		}
		return 65
	}
	if path == "/api/admin/groups" || strings.HasPrefix(path, "/api/admin/groups/") {
		g := strings.TrimPrefix(path, "/api/admin/groups/")
		if r.Method == "POST" {
			g = fmt.Sprintf("g%d", time.Now().UnixNano())
		} else if names[g] == "" {
			fail("Nhóm không tồn tại")
			return
		}
		switch r.Method {
		case "DELETE":
			if g == "local" || count(g, "") > 0 {
				fail("Chỉ xoá được nhóm phụ trống")
				return
			}
			delete(names, g)
			delete(limits, g)
		case "POST", "PUT":
			name := strings.TrimSpace(d.Ten)
			if name == "" {
				fail("Cần tên nhóm")
				return
			}
			for key, n := range names {
				if n == name && key != g {
					fail("Tên nhóm đã có")
					return
				}
			}
			caps := map[string]int{"tong": 65}
			for role, raw := range map[string]any{"tv": d.TVMax, "clone": d.CloneMax} {
				n := 65
				if raw != nil && raw != "" {
					n, _ = strconv.Atoi(fmt.Sprint(raw))
				}
				if n < 1 || n > 65 || n < count(g, role) {
					fail("Giới hạn không hợp lệ")
					return
				}
				caps[role] = n
			}
			names[g] = name
			limits[g] = caps
		default:
			fail("Không hỗ trợ")
			return
		}
		if save("groups", names) && save("limits", limits) {
			send(obj{"id": g})
		}
		return
	}
	cmd := r.Method + " " + path
	ok := obj{"ok": true}
	switch cmd {
	case "GET /api/auth/me":
		ids := []string{"local"}
		all := obj{}
		for k := range names {
			if k != "local" {
				ids = append(ids, k)
			}
			var sets []obj
			read("sets."+k, &sets)
			all[k] = sets
		}
		sort.Strings(ids[1:])
		send(obj{"loai": "lead", "user": "TYTD", "nhom_ids": ids, "nhom_ten": names, "bo_acc": all, "gioi_han": limits})
		return
	case "GET /api/acc/progress":
		u, ok := lookup(r.URL.Query().Get("tk"))
		if !ok {
			fail("Không tìm thấy tài khoản")
			return
		}
		id, err := strconv.ParseInt(u.ID, 10, 64)
		if err != nil {
			fail("ID không hợp lệ")
			return
		}
		v, _ := b.t.session.Load(id)
		pl, ok := v.(*Player)
		if !ok || pl == nil || !sessionRunning(pl) {
			send(obj{"online": false})
			return
		}
		send(pdProgress(pl))
		return
	case "GET /api/acc/status":
		send(b.status(rows))
		return
	case "GET /api/acc/defaults":
		send(obj{"tv": obj{}, "clone": obj{}})
		return
	case "GET /api/su-kien/mo":
		mo := obj{}
		details := obj{}
		now := time.Now()
		for _, u := range rows {
			id, _ := strconv.ParseInt(u.ID, 10, 64)
			v, _ := b.t.session.Load(id)
			if !sessionRunning(v) {
				continue
			}
			st := obj{}
			for k, n := range map[string]int32{"bc": 172, "ct": 60, "tmcv": 333, "nktp": 321, "tdtv": 150, "tkcd": 345, "ttbv": 131, "dbm": 332, "sea": 349, "tcvu": 186, "war": 175, "heaven": 305} {
				if webActOpen(v, n, now) {
					mo[k] = true
					st[k] = true
				}
			}
			details[pdAccountKey(u.Username, u.ServerID)] = st
		}
		send(obj{"mo": mo, "details": details})
		return
	case "GET /api/login-gap":
		send(obj{"sec": GetLoginGapSec()})
		return
	case "PUT /api/login-gap":
		if d.Sec < 0.2 || d.Sec > 60 {
			fail("Số giây giãn cách phải từ 0.2 đến 60 giây")
			return
		}
		v := SetLoginGapSec(d.Sec)
		if save("login_gap_sec", v) {
			send(obj{"ok": true, "sec": v})
		}
		return
	case "GET /api/me/tich":
		t := obj{}
		read("choice", &t)
		mo := "local"
		read("active", &mo)
		send(obj{"mo": mo, "tich": t})
		return
	case "PUT /api/me/tich":
		if d.Nhom == "" {
			d.Nhom = "local"
		}
		if names[d.Nhom] == "" {
			fail("Nhóm không hợp lệ")
			return
		}
		t := obj{}
		read("choice", &t)
		t[d.Nhom] = d.Tks
		if d.Mo != "" && !save("active", d.Mo) {
			return
		}
		if save("choice", t) {
			send(ok)
		}
		return
	case "PUT /api/groups/local/bo":
		if save("sets."+group, d.Ds) {
			send(obj{"ds": d.Ds})
		}
		return
	case "GET /api/groups/local/presets", "POST /api/groups/local/presets":
		presets := obj{}
		read("presets."+group, &presets)
		if r.Method == "POST" {
			if d.Ten == "" || pdPatch(&model.User{}, d.Cfg) != nil {
				fail("Mẫu không hợp lệ")
				return
			}
			presets[d.Ten] = obj{"cfg": d.Cfg, "loai": d.Loai}
			if !save("presets."+group, presets) {
				return
			}
		}
		send(obj{"mau": presets})
		return
	case "POST /api/groups/local/accounts", "POST /api/groups/local/accounts-dan":
		single := strings.HasSuffix(path, "accounts")
		if single {
			d.Dong = []pdRow{{d.Tk, d.Mk, d.Loai, d.Sv}}
		}
		errs := []string{}
		added := 0
		for i, row := range d.Dong {
			tk := strings.TrimSpace(row.Tk)
			sv, err := parseServerID(fmt.Sprint(row.Sv))
			if sv > 0 {
				tk = strings.TrimSuffix(tk, fmt.Sprintf("@%d", sv))
			}
			key := pdAccountKey(tk, sv)
			if _, dup := by[key]; dup || tk == "" || row.Mk == "" || err != nil || sv <= 0 || strings.Contains(tk, "/") || tk == "__proto__" || tk == "constructor" || count(group, "") >= 65 || count(group, d.Loai) >= limit(group, d.Loai) {
				errs = append(errs, fmt.Sprintf("dòng %d: kiểm tra TK, MK, server, trùng TK+SV hoặc giới hạn 65", i+1))
				continue
			}
			u := model.User{ID: model.GenerateRandomUserID(db), Username: tk, Password: row.Mk, ServerID: sv, LeaderID: fmt.Sprint(b.t.localRootID()), PDGroup: group, PDClone: d.Loai == "clone", VipLevel: 2, VipExpireAt: time.Now().AddDate(50, 0, 0), MinPeachLevel: 4, MinBottleLevel: 2, MinLuuLyLevel: 6, AutoMouse: true}
			if model.CreateUser(db, &u) != nil {
				errs = append(errs, fmt.Sprintf("dòng %d: không lưu được", i+1))
				continue
			}
			by[key] = u
			added++
			b.note(u.ID, "Đã thêm, chưa đăng nhập")
		}
		if single && len(errs) > 0 {
			fail(errs[0])
			return
		}
		send(obj{"ok": true, "them": added, "sua": 0, "loi": errs, "bao": "Đã thêm. Bấm Chạy để đăng nhập."})
		return
	}
	if strings.HasPrefix(path, "/api/acc/") && strings.HasSuffix(path, "/logs") && r.Method == "GET" {
		u, _ := lookup(strings.TrimSuffix(strings.TrimPrefix(path, "/api/acc/"), "/logs"))
		send(b.history(u.ID, r.URL.Query().Get("sau")))
		return
	}
	if tk, yes := strings.CutPrefix(path, "/api/groups/local/accounts/"); yes {
		u, found := lookup(tk)
		if !found || pdGroup(u) != group {
			fail("Không tìm thấy tài khoản")
			return
		}
		id, _ := strconv.ParseInt(u.ID, 10, 64)
		if _, on := b.t.session.Load(id); on {
			fail("Đăng xuất tài khoản trước khi sửa hoặc xoá")
			return
		}
		switch r.Method {
		case "DELETE":
			e = model.DeleteUser(db, u.ID)
			if e == nil {
				b.t.agForgetUser(b.t.localRootID(), u.ID)
			}
		case "PUT":
			nextUser := u.Username
			nextSv := u.ServerID
			if d.Sv != nil {
				n, err := parseServerID(fmt.Sprint(d.Sv))
				if err != nil || n <= 0 {
					fail("Server không hợp lệ")
					return
				}
				nextSv = n
			}
			if d.New != nil && *d.New != tk {
				next := strings.TrimSpace(*d.New)
				next = strings.TrimSuffix(next, fmt.Sprintf("@%d", u.ServerID))
				if nextSv > 0 {
					next = strings.TrimSuffix(next, fmt.Sprintf("@%d", nextSv))
				}
				if next == "" || strings.Contains(next, "/") || next == "__proto__" || next == "constructor" {
					fail("Tên không hợp lệ")
					return
				}
				nextUser = next
			}
			if existing, dup := by[pdAccountKey(nextUser, nextSv)]; dup && existing.ID != u.ID {
				fail("Trùng tài khoản và server đã có")
				return
			}
			if nextUser != u.Username || nextSv != u.ServerID {
				u.Username = nextUser
				u.ServerID = nextSv
				u.GameUID = 0
				u.IngameName = ""
				u.LastLoginFail = time.Time{}
			}
			if d.Name != nil {
				u.PDName = *d.Name
			}
			if d.Mk != "" {
				u.Password = d.Mk
				u.LastLoginFail = time.Time{}
			}
			if d.Loai != "" {
				if d.Loai != pdRole(u) && count(group, d.Loai) >= limit(group, d.Loai) {
					fail("Nhóm đã đủ số lượng")
					return
				}
				u.PDClone = d.Loai == "clone"
			}
			e = model.UpdateUser(db, &u)
		default:
			fail("Lệnh không hỗ trợ")
			return
		}
		if e != nil {
			fail("Không cập nhật được tài khoản")
			return
		}
		send(ok)
		return
	}
	if cmd != "POST /api/acc/action" && cmd != "PATCH /api/acc/config" && cmd != "POST /api/acc/configs" {
		fail("Chức năng này chưa có trên bản cá nhân")
		return
	}
	chosen := []model.User{}
	cfg := obj{}
	ids := []string{}
	for _, tk := range d.Tks {
		u, found := lookup(tk)
		if _, dup := cfg[tk]; !found || dup {
			fail("Danh sách đã thay đổi, hãy tải lại")
			return
		}
		chosen = append(chosen, u)
		ids = append(ids, u.ID)
		settings := pdConfig(u)
		key, _ := strconv.ParseInt(u.ID, 10, 64)
		session, _ := b.t.session.Load(key)
		settings["pd_resources"] = tmPlayer(session).resourceState()["on"] == true
		cfg[tk] = obj{"cfg": settings, "sv": u.ServerID, "loai": pdRole(u)}
	}
	if len(chosen) == 0 {
		fail("Chưa chọn tài khoản")
		return
	}
	if cmd == "POST /api/acc/configs" {
		send(obj{"acc": cfg})
		return
	}
	if val, exists := d.Patch["pd_resources"]; exists && r.Method == "PATCH" {
		on, valid := val.(bool)
		if !valid || len(d.Patch) != 1 {
			fail("Cấu hình Tài nguyên không hợp lệ")
			return
		}
		applied := []string{}
		for i, u := range chosen {
			key, err := strconv.ParseInt(u.ID, 10, 64)
			if err != nil {
				continue
			}
			x, _ := b.t.session.Load(key)
			p := tmPlayer(x)
			if p == nil {
				continue
			}
			p.setResources(on)
			applied = append(applied, d.Tks[i])
		}
		if len(applied) == 0 {
			fail("Hãy đăng nhập tài khoản trước khi bật Tài nguyên")
			return
		}
		ok["applied"] = applied
		send(ok)
		return
	}
	action := d.Action
	if r.Method == "PATCH" {
		action = "cfg"
	} else if action != "start" && action != "stop" && action != "logout_acc" {
		fail("Sai lệnh")
		return
	}
	if action != "logout_acc" {
		for i := range chosen {
			u := &chosen[i]
			if action == "cfg" {
				if err := pdPatch(u, d.Patch); err != nil {
					fail(err.Error())
					return
				}
			} else {
				u.PDPause = action == "stop"
			}
		}
		e = pdSaveDiff(db, fmt.Sprint(b.t.localRootID()), by, chosen, action == "cfg")
		if e != nil {
			fail("Không ghi được cấu hình")
			return
		}
		for _, u := range chosen {
			id, _ := strconv.ParseInt(u.ID, 10, 64)
			b.t.patchMemberLivePlayer(u.ID, &u)
			b.t.patchAutoGates(id, func(p *Player) {
				p.ChuotRun = u.AutoMouse && chuotLoginRun(true, u.ChuotStartSchedule, u.ChuotStopSchedule, time.Now())
				pdApply(p, &u)
			})
			b.note(u.ID, map[string]string{"start": "Yêu cầu chạy", "stop": "Tạm dừng các mục đã tích hợp", "cfg": "Đã cập nhật cấu hình"}[action])
		}
	}
	if action == "start" || action == "logout_acc" {
		if action == "start" && len(ids) > 0 {
			// Manual re-login by owner clears the 3-minute fail cooldown immediately
			// so failed accounts can be retried right away without waiting 3 minutes.
			_ = db.Model(&model.User{}).Where("id IN ?", ids).Update("last_login_fail", time.Time{}).Error
		}
		f := url.Values{"action": {map[string]string{"start": "login_all", "logout_acc": "logout_all"}[action]}, "scope": {"checked"}, "targets": ids}
		id := b.t.localRootID()
		msg := b.t.webMemberAction(&http.Request{Method: "POST", Form: f, PostForm: f}, id, fmt.Sprint(id))
		if strings.HasPrefix(msg, "!!") {
			fail(msg[2:])
			return
		}
		ok["bao"] = msg
	}
	send(ok)
}

func pdDay(days string, d time.Weekday) bool {
	return days == "" || strings.Contains(days, strconv.Itoa((int(d)+6)%7+1))
}

func (b *pdBridge) history(id, after string) obj {
	lines := b.logs[id]
	n := b.totals[id]
	start := n - len(lines)
	reset := false
	if after != "" {
		i, err := strconv.Atoi(after)
		if err == nil && i >= start && i <= n {
			lines = lines[i-start:]
		} else {
			reset = true
		}
	}
	return obj{"log": lines, "dau": start, "cuoi": n, "moi": reset}
}
func pdProgress(p *Player) obj {
	p.TaskMu.Lock()
	rows := make([][3]string, 0, len(p.tasks))
	synced := p.taskSynced
	for id, e := range p.tasks {
		if e == nil || e.data == nil {
			continue
		}
		rows = append(rows, [3]string{fmt.Sprint(id), e.data.GetValue(), fmt.Sprint(e.data.GetState())})
	}
	p.TaskMu.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	return obj{"updates": p.pdSummary(), "held": p.pdHeld.Load(), "online": true, "synced": synced, "tasks": rows, "chops": p.pdChops.Load(), "limit": p.pdLimit.Load(), "paused": p.pdPaused.Load()}
}
