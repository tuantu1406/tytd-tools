package tytd_go

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
)

var hubTurboRunner = struct {
	mu      sync.Mutex
	running bool
	status  string
	cancel  context.CancelFunc
}{}

func hubTurboState() (bool, string) {
	hubTurboRunner.mu.Lock()
	defer hubTurboRunner.mu.Unlock()
	return hubTurboRunner.running, hubTurboRunner.status
}

// eventSpec defines one dedicated event page under /ev/<Slug>.
type eventSpec struct {
	Slug        string
	ActType     int32 // 0 for permanent / non-activity features
	AltType     int32 // optional secondary type (e.g. 346 for Holy Land)
	Name        string
	Category    string // "war" | "gameplay" | "permanent" | "daily"
	MapURL      string // optional full-screen map mini-app URL
	Desc        string
	Mode        string // "persist" | "live" | "oneshot" | "map" | "welfare" | "unified"
	Ready       bool
	SupportsWel bool
	ItemLabel   string
}

var coreEventCatalog = []eventSpec{
	// --- War, Exploration & Map Events (Phase 1 + Phase 2 + Existing) ---
	{Slug: "tyloo", ActType: 345, Name: "Thần Khư Cấm Địa", Category: "war", Desc: "Thám hiểm tầng tự động, né địch mạnh PvP, rèn bảo vật, đầy túi rút lui bảo toàn & nhận linh thạch.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Dùng bình thể lực"},
	{Slug: "congthanh", ActType: 60, Name: "Công Thành Chiến Bang", Category: "war", Desc: "Chọn bang địch tấn công, xây thành giữ máu bang, tế lễ, mở kho báu & nhận thành tựu.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Phát triển thành"},
	{Slug: "loandaubang", ActType: 53, Name: "Loạn Đấu Bang", Category: "war", Desc: "Nhận quà mốc (Cá nhân, Thành tựu Bang, Quỹ, BXH), mua gói Free & Tiên Ngọc, đánh tối ưu theo hệ số vòng & lực chiến lấy tối đa điểm.", Mode: "live", Ready: true, SupportsWel: true, ItemLabel: "Dùng Lệnh Loạn Đấu"},
	{Slug: "tuthanh", ActType: 131, Name: "Tứ Thánh Bảo Vực", Category: "war", Desc: "Xả thể lực xử lý Bẫy/Quái/12 ô/Đường ẩn, Như Ý Bàn nhặt Mảnh Đỏ & dropdown cướp bang địch.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Dùng bình thể lực"},
	{Slug: "thuongco", ActType: 175, Name: "Chiến Trường Thượng Cổ", Category: "war", Desc: "Điểm danh, mua gói ngọc, xuất chiến 3 phân thân, chiếm lãnh địa thấp→cao & quét Boss free không dùng chuông.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Cống hiến vật phẩm"},
	{Slug: "dainao", ActType: 305, Name: "Đại Náo Thiên Cung", Category: "war", Desc: "Chọn Boss/Thiên Tướng & phân thân khiêu chiến, quét nhanh, tế lễ, nhận quà ô chiếm & thành tựu.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Dùng bình thể lực"},
	{Slug: "ngukhoi", ActType: 321, Name: "Ngự Khôi Tranh Phong", Category: "war", Desc: "Xả thể lực rèn đồ 3 lượt (ưu tiên 4 đồ ngoại hình), tối ưu xếp ô lực chiến & dropdown khiêu chiến bang.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Dùng bình thể lực"},
	{Slug: "thuongdo", ActType: 150, Name: "Thương Đồ Tiên Vực", Category: "war", MapURL: "/thuongdo", Desc: "Tự chạy thuyền buôn có lãi, tưới & nhận linh dịch tự động, nhận mốc & dropdown khiêu chiến bang 19:00–22:00.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Dùng lệnh khiêu chiến"},
	{Slug: "luanhoi", ActType: 172, Name: "Bí Cảnh Luân Hồi", Category: "war", MapURL: "/luanhoi", Desc: "Tự chạy xe thư thương, nhận mốc, mua gói free/QC/tiên ngọc & bản đồ chiến sự.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "tiencanh", ActType: 186, Name: "Tiên Cảnh Vị Ương", Category: "war", Desc: "Cuốc bản đồ khám phá, tưới cây bang, hỗ trợ đồng đội & mua gói Tiên Ngọc.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "thuongminh", ActType: 349, Name: "Thương Minh Yêu Vực", Category: "war", MapURL: "/seawarwar", Desc: "Tự chạy free, rèn bảo thạch ưu tiên sát thương cuối, nhận linh dịch & bản đồ.", Mode: "persist", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "conlon", ActType: 199, Name: "Tranh Bá Côn Lôn", Category: "war", MapURL: "/kunlun", Desc: "Bản đồ chiến trường Côn Lôn thời gian thực (HUD hỗ trợ tăng tốc / ăn quả / hồi sinh item).", Mode: "map", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi / Gói Tiên Ngọc"},
	{Slug: "bacminh", ActType: 332, Name: "Đỉnh Bắc Minh", Category: "war", MapURL: "/bacminh", Desc: "Bản đồ chiến trường Đỉnh Bắc Minh thời gian thực (HUD hỗ trợ tăng tốc / ăn quả / hồi sinh item).", Mode: "map", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi / Gói Tiên Ngọc"},
	{Slug: "bonglai", ActType: 68, Name: "Tiên Đảo Bồng Lai", Category: "war", MapURL: "/bonglai", Desc: "Bản đồ đảo Bồng Lai trực tiếp — chạm thành để hành quân/tấn công + HUD dùng item.", Mode: "map", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi / Gói Tiên Ngọc"},
	{Slug: "thienma", ActType: 333, Name: "Thiên Ma Cổ Vực", Category: "war", MapURL: "/thienma", Desc: "Bản đồ Thiên Ma Cổ Vực trực tiếp — điều khiển hàng loạt acc sự kiện + HUD dùng item.", Mode: "map", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi / Gói Tiên Ngọc"},
	{Slug: "cuuu", ActType: 95, AltType: 346, Name: "Tranh Bá Cửu U / Di Tích", Category: "war", MapURL: "/cuuu", Desc: "Bản đồ Cửu U / Di Tích trực tiếp và lệnh hành quân/tấn công/hồi sinh item bang chiến.", Mode: "map", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi / Gói Tiên Ngọc"},

	// --- Existing Gameplay Events ---
	{Slug: "luyendan", ActType: 190, Name: "Đại Hội Luyện Đan", Category: "gameplay", Desc: "Quét quà FREE 0 Ngọc (Bái lạy, gói 0đ, mốc nạp bang, NV ngày) & chia đều 3 loại vé Vòng 2 từ dàn Clone cho nhiều Acc Chính đua Top 10.", Mode: "live", Ready: true, SupportsWel: true, ItemLabel: "Xả vé Thử Đan"},
	{Slug: "taydu", ActType: 311, Name: "Tây Du Phục Ma", Category: "gameplay", Desc: "Tự động spam ải chính tuyến Tây Du Phục Ma theo từng tài khoản hoặc toàn bộ.", Mode: "live", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "luyenkhi", ActType: 119, Name: "Đại Hội Luyện Khí", Category: "gameplay", Desc: "Tự chơi ván Luyện Khí Đại Hội (tối ưu thuật toán, không tự kết toán).", Mode: "oneshot", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "thanlong", ActType: 130, Name: "Triệu Hồi Thần Long", Category: "gameplay", Desc: "Tự chơi ghép cầu Thần Long (1 ván mỗi lần bấm).", Mode: "oneshot", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "bigchess", ActType: 341, Name: "Tiên Dịch Phá Trận", Category: "gameplay", Desc: "Engine cờ lớn Tiên Dịch Phá Trận (đã tích hợp sẵn lõi tính điểm).", Mode: "welfare", Ready: true, SupportsWel: true, ItemLabel: "Mua gói Tiên Ngọc / Quét mốc"},
	{Slug: "dangioi", ActType: 355, Name: "Đan Giới", Category: "gameplay", Desc: "Tự trồng/thu hoạch Đan Giới luôn chạy nền tự động khi tài khoản treo game.", Mode: "welfare", Ready: true, SupportsWel: true, ItemLabel: "Quét phúc lợi Đan Giới"},

	// --- Core Daily Features ---
	{Slug: "chuot", ActType: 0, Name: "Phúc Địa (Auto Chuột)", Category: "daily", Desc: "Điều khiển bật/tắt tự chạy chuột cho từng acc hoặc toàn bộ tài khoản.", Mode: "live", Ready: true, ItemLabel: "Dùng lượt chuột"},
	{Slug: "tulinh", ActType: 0, Name: "Trận Tụ Linh", Category: "daily", Desc: "Tự động thu năng lượng Tụ Linh (cấu hình bền vững theo từng tài khoản).", Mode: "persist", Ready: true, ItemLabel: "Thu năng lượng Tụ Linh"},
	{Slug: "maohiem", ActType: 0, Name: "Mạo Hiểm / Lục Đạo / Yêu Tháp", Category: "daily", Desc: "Bật/tắt nhanh vòng lặp Mạo Hiểm cho nhiều tài khoản cùng lúc.", Mode: "live", Ready: true, ItemLabel: "Chạy Mạo Hiểm"},
	{Slug: "chatcay", ActType: 0, Name: "Chặt Cây (Tiên Thụ)", Category: "daily", Desc: "Điều khiển chặt cây tự động (tự nhận diện cấp cây) cho toàn bộ tài khoản.", Mode: "live", Ready: true, ItemLabel: "Chặt cây (dùng đào)"},
	{Slug: "doiten", ActType: 0, Name: "Đổi Tên Nhân Vật", Category: "daily", Desc: "Đổi tên nhân vật thật trong game (20008) hàng loạt theo mẫu / tiền tố-hậu tố / danh sách, khóa 0 Ngọc mặc định & tự nối số khi trùng tên.", Mode: "live", Ready: true, ItemLabel: "Thẻ Đổi Tên (100012)"},
	{Slug: "phapbao", ActType: 0, Name: "Mở Rương Pháp Bảo / Chí Bảo", Category: "daily", Desc: "Quét rương tự chọn Pháp Bảo & Tạo Hóa Chí Bảo từ cũ → mới, tổng hợp với mảnh trong túi và mở đúng số rương tối thiểu rồi kích hoạt 1 chạm.", Mode: "live", Ready: true, ItemLabel: "Rương Pháp Bảo / Chí Bảo"},
	{Slug: "daily", ActType: 0, Name: "Daily Hàng Ngày (Đào · Dị Thú · Thư · Yêu Vương)", Category: "daily", Desc: "Mua Đào Tiên Cửa Hàng Bang (0 Ngọc), đánh đủ 5 lượt Dị Thú Xâm Lược, nhận nhanh tất cả Thư và quét Yêu Vương (Miễn phí + Ngọc) lấy Đào Tiên.", Mode: "live", Ready: true, ItemLabel: "Chạy Daily 4 mục"},
}

func allEventSpecs() []eventSpec {
	out := make([]eventSpec, 0, len(coreEventCatalog)+len(unifiedEventDefs))
	out = append(out, coreEventCatalog...)
	for _, d := range unifiedEventDefs {
		lbl := d.ItemLabel
		if lbl == "" {
			lbl = "Dùng vật phẩm sự kiện"
		}
		out = append(out, eventSpec{
			Slug:        d.Slug,
			ActType:     d.ActType,
			Name:        d.Name,
			Category:    d.Category,
			Desc:        d.Desc,
			Mode:        "unified",
			Ready:       true,
			SupportsWel: true,
			ItemLabel:   lbl,
		})
	}
	return out
}

func findEventSpec(slug string) (*eventSpec, bool) {
	for _, sp := range allEventSpecs() {
		if sp.Slug == slug {
			cp := sp
			return &cp, true
		}
	}
	return nil, false
}

// allManagedAccounts returns the root owner + all member accounts of leaderID.
func (t *TeleBot) allManagedAccounts(leaderID string) []model.User {
	d := t.ydb.GetDB()
	var list []model.User
	if root, err := model.GetUser(d, leaderID); err == nil && root != nil {
		if root.Username != "" {
			list = append(list, *root)
		}
	}
	if members, err := model.GetMembersByLeader(d, leaderID); err == nil {
		list = append(list, members...)
	}
	return list
}

func (t *TeleBot) eventWindowFromAccounts(accs []model.User, actType, altType int32) (open bool, window string) {
	if actType == 0 {
		return true, "Thường trực"
	}
	nowMs := time.Now().UnixMilli()
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		v, ok := t.session.Load(id)
		if !ok {
			continue
		}
		p, ok := v.(*Player)
		if !ok || !p.Running {
			continue
		}
		for _, e := range p.ActList.snapshot() {
			if e.Type == actType || (altType > 0 && e.Type == altType) {
				if e.BeginTime <= nowMs && nowMs < e.EndTime {
					return true, fmt.Sprintf("%s → %s",
						time.UnixMilli(e.BeginTime).In(ictZone).Format("02/01 15:04"),
						time.UnixMilli(e.EndTime).In(ictZone).Format("02/01 15:04"))
				}
			}
		}
	}
	return false, "Chưa mở (hoặc chưa có acc online)"
}

func eventAccountToggleState(slug string, actType int32, u model.User, p *Player) (enabled bool, useItem bool, detail string) {
	online := p != nil && p.Running
	ef := u.GetEventFlag(slug)
	useItem = ef.UseItem

	switch slug {
	case "tyloo":
		enabled = u.AutoTyloo
		if online {
			detail = p.TylooStatusLine()
		}
	case "congthanh":
		enabled = u.AutoUnionAreaWar
		if online {
			detail = p.Phase2StatusLine(uawActivityType)
		}
	case "tuthanh":
		enabled = u.AutoMonopoly
		if online {
			detail = p.Phase2StatusLine(monoActivityType)
		}
	case "thuongco":
		enabled = u.AutoWarSeason
		if online {
			detail = p.Phase2StatusLine(wsActivityType)
		}
	case "dainao":
		enabled = u.AutoHeavenBattle
		if online {
			detail = p.Phase2StatusLine(hbActivityType)
		}
	case "ngukhoi":
		enabled = u.AutoPuppetWarfare
		if online {
			detail = p.Phase2StatusLine(puppetActivityType)
		}
	case "thuongdo":
		enabled = u.AutoSkyTrade
		useItem = useItem || u.AutoSkyTradeSpeed
		if online && u.AutoSkyTradeSpeed {
			detail = "Tự chạy thuyền + Dùng item tăng tốc 21:58"
		}
	case "luanhoi":
		enabled = u.AutoRebornTrial
	case "tiencanh":
		enabled = u.AutoTienCanh
	case "thuongminh":
		enabled = u.AutoSeaWar
	case "tulinh":
		enabled = u.AutoGather
	case "taydu":
		if online {
			enabled = p.Xiyou
		}
	case "chuot":
		if online {
			enabled = p.ChuotRun
		} else {
			enabled = u.AutoMouse
		}
	case "maohiem":
		if online {
			enabled = p.Maohiem
		}
	case "chatcay":
		if online {
			enabled = p.Peach
		}
	case "luyenkhi":
		if online {
			if _, err := p.csActiveID(); err == nil {
				detail = "Đang mở ván Luyện Khí"
			} else {
				detail = "Chưa mở mùa"
			}
		}
	case "thanlong":
		if online {
			enabled = p.cbIsRunning()
			if enabled {
				detail = "Đang chạy ván…"
			}
		}
	default:
		enabled = ef.Auto
		if online {
			detail = p.UnifiedStatusLine(slug, actType)
		}
	}
	if detail == "" {
		if online {
			detail = "Đang online"
		} else {
			detail = "Offline"
		}
	}
	return enabled, useItem, detail
}

// webEventCatalogOrPage serves /ev (Hub) and /ev/<slug> (Dedicated Event UI).
func (t *TeleBot) webEventCatalogOrPage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User) {
	leaderID := fmt.Sprintf("%d", chatID)
	slug := strings.Trim(strings.TrimPrefix(r.URL.Path, "/ev"), "/")
	if slug == "" {
		if r.Method == http.MethodPost {
			act := r.FormValue("action")
			if act == "turbo_all_open" {
				msg := t.webEventHubTurboAll(chatID, leaderID)
				t.webRedirectMsg(w, r, "/ev", msg)
				return
			}
			if act == "turbo_stop" {
				hubTurboRunner.mu.Lock()
				if hubTurboRunner.cancel != nil {
					hubTurboRunner.cancel()
				}
				hubTurboRunner.mu.Unlock()
				t.webRedirectMsg(w, r, "/ev", "Đã gửi lệnh dừng Turbo Quét Nhanh.")
				return
			}
		}
		t.webEventHub(w, r, chatID, u, leaderID)
		return
	}
	switch slug {
	case "tyloo":
		t.webTylooPage(w, r, chatID, u, leaderID)
		return
	case "tuthanh":
		t.webMonopolyPage(w, r, chatID, u, leaderID)
		return
	case "luyendan":
		t.webPharmacyPage(w, r, chatID, u, leaderID)
		return
	case "doiten":
		t.webRenamePage(w, r, chatID, u, leaderID)
		return
	case "ngukhoi":
		t.webPuppetPage(w, r, chatID, u, leaderID)
		return
	case "thuongdo":
		t.webSkyTradePage(w, r, chatID, u, leaderID)
		return
	case "chientruong", "thuongco":
		t.webWarSeasonPage(w, r, chatID, u, leaderID)
		return
	case "dainao":
		t.webHeavenBattlePage(w, r, chatID, u, leaderID)
		return
	case "congthanh":
		t.webUnionAreaWarPage(w, r, chatID, u, leaderID)
		return
	case "taydu":
		t.webXiYouPage(w, r, chatID, u, leaderID)
		return
	case "peakduel":
		t.webPeakDuelPage(w, r, chatID, u, leaderID)
		return
	case "tiencanh":
		t.webWeYoundPage(w, r, chatID, u, leaderID)
		return
	case "loandaulinhthu":
		t.webPetsFightPage(w, r, chatID, u, leaderID)
		return
	case "loandaubang":
		t.webUnionBattlePage(w, r, chatID, u, leaderID)
		return
	case "thiluyendetu":
		t.webPupilRoguePage(w, r, chatID, u, leaderID)
		return
	case "phapbao":
		t.webTreasurePage(w, r, chatID, u, leaderID)
		return
	case "daily":
		t.webDailySuitePage(w, r, chatID, u, leaderID)
		return
	}
	spec, ok := findEventSpec(slug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		msg := t.webEventDetailAction(r, chatID, leaderID, spec)
		t.webRedirectMsg(w, r, "/ev/"+spec.Slug, msg)
		return
	}
	t.webEventDetail(w, r, chatID, u, leaderID, spec)
}

func (t *TeleBot) webEventHub(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	accs := t.allManagedAccounts(leaderID)
	type card struct {
		Spec      eventSpec
		Open      bool
		Window    string
		EnabledN  int
		ItemN     int
		OnlineN   int
		TotalAccs int
	}
	var openCards, warCards, gameCards, permCards, dailyCards []card
	allSpecs := allEventSpecs()
	for _, sp := range allSpecs {
		open, win := t.eventWindowFromAccounts(accs, sp.ActType, sp.AltType)
		enN, itemN, onN := 0, 0, 0
		for _, a := range accs {
			var p *Player
			if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
				if v, ok := t.session.Load(id); ok {
					if pl, ok := v.(*Player); ok && pl.Running {
						p = pl
						onN++
					}
				}
			}
			en, ui, _ := eventAccountToggleState(sp.Slug, sp.ActType, a, p)
			if en {
				enN++
			}
			if ui {
				itemN++
			}
		}
		c := card{Spec: sp, Open: open, Window: win, EnabledN: enN, ItemN: itemN, OnlineN: onN, TotalAccs: len(accs)}
		if open && sp.ActType > 0 {
			openCards = append(openCards, c)
		}
		switch sp.Category {
		case "war":
			warCards = append(warCards, c)
		case "gameplay":
			gameCards = append(gameCards, c)
		case "permanent":
			permCards = append(permCards, c)
		case "daily":
			dailyCards = append(dailyCards, c)
		}
	}
	turboRun, turboStatus := hubTurboState()
	t.webRender(w, r, "event_hub", chatID, u, webCSRFOf(r), map[string]any{
		"OpenCards":   openCards,
		"WarCards":    warCards,
		"GameCards":   gameCards,
		"PermCards":   permCards,
		"DailyCards":  dailyCards,
		"TotalAccs":   len(accs),
		"TotalSpecs":  len(allSpecs),
		"TurboRun":    turboRun,
		"TurboStatus": turboStatus,
	})
}

// webEventHubTurboAll fans out a safe 0-Jade turbo sweep across all online accounts
// (max 40 concurrent) covering every currently open event + daily welfare so the
// entire fleet completes in well under 5 minutes.
func (t *TeleBot) webEventHubTurboAll(chatID int64, leaderID string) string {
	accs := t.allManagedAccounts(leaderID)
	var players []*Player
	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				players = append(players, pl)
			}
		}
	}
	if len(players) == 0 {
		return "!!Chưa có tài khoản nào đang online để chạy Turbo."
	}
	hubTurboRunner.mu.Lock()
	if hubTurboRunner.running {
		hubTurboRunner.mu.Unlock()
		return "!!Turbo Quét Nhanh đang chạy, hãy bấm ⏹ Dừng nếu muốn hủy."
	}
	ctx, cancel := context.WithCancel(context.Background())
	hubTurboRunner.running = true
	hubTurboRunner.cancel = cancel
	hubTurboRunner.status = fmt.Sprintf("⚡ Đang chạy Turbo: 0/%d acc (40 song song)…", len(players))
	hubTurboRunner.mu.Unlock()

	go func() {
		defer func() {
			hubTurboRunner.mu.Lock()
			hubTurboRunner.running = false
			hubTurboRunner.cancel = nil
			hubTurboRunner.mu.Unlock()
		}()
		start := time.Now()
		sem := make(chan struct{}, 40)
		var wg sync.WaitGroup
		var doneMu sync.Mutex
		doneN := 0
		for _, pl := range players {
			if ctx.Err() != nil {
				break
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(p *Player) {
				defer wg.Done()
				defer func() { <-sem }()
				if ctx.Err() == nil {
					if _, ok := p.activeIDForType(pharmacyActivityType); ok {
						_ = p.PharmacySafeWelfare()
					}
				}
				if ctx.Err() == nil {
					if _, ok := p.activeIDForType(unionBattleActType); ok {
						_ = p.UnionBattleBuyPacks(true, false)
						_ = p.UnionBattleRunOptimalFight(UBFightOpts{OpenBuffMode: 0, MaxRounds: 10})
						_ = p.UnionBattleClaimMilestones()
					}
				}
				if ctx.Err() == nil {
					if _, ok := p.activeIDForType(381); ok {
						_ = p.PeakDuelRunWelfare()
					}
				}
				for _, actTy := range []int32{131, 321, 305, 60, 175} {
					if ctx.Err() != nil {
						break
					}
					if _, ok := p.activeIDForType(actTy); ok {
						_ = p.RunPhase2Welfare(actTy)
					}
				}
				if ctx.Err() == nil {
					if _, ok := p.activeIDForType(tylooActivityType); ok {
						_ = p.TylooRunWelfare()
					}
				}
				if ctx.Err() == nil {
					if _, ok := p.activeIDForType(pupilRogueActType); ok {
						_ = p.PupilRogueWelfareAndPacks(true, false)
						_, _ = p.PupilRogueUpgradeAllSects()
					}
				}
				doneMu.Lock()
				doneN++
				curDone := doneN
				doneMu.Unlock()
				hubTurboRunner.mu.Lock()
				hubTurboRunner.status = fmt.Sprintf("⚡ Đang chạy Turbo: %d/%d acc (%s)…", curDone, len(players), time.Since(start).Round(time.Second))
				hubTurboRunner.mu.Unlock()
			}(pl)
		}
		wg.Wait()
		finalMsg := fmt.Sprintf("⚡ Turbo Quét Nhanh xong %d/%d acc trong %s!", doneN, len(players), time.Since(start).Round(time.Second))
		hubTurboRunner.mu.Lock()
		hubTurboRunner.status = finalMsg
		hubTurboRunner.mu.Unlock()
		t.pushNotify(chatID, finalMsg)
	}()
	return fmt.Sprintf("⚡ Đang chạy Turbo Quét Nhanh (0 Ngọc, 40 acc song song) cho %d acc online…", len(players))
}

func (t *TeleBot) webEventDetail(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string, spec *eventSpec) {
	accs := t.allManagedAccounts(leaderID)
	open, win := t.eventWindowFromAccounts(accs, spec.ActType, spec.AltType)

	type accRow struct {
		U       model.User
		Online  bool
		Enabled bool
		UseItem bool
		Detail  string
	}
	var rows []accRow
	onlineN, enabledN, itemN := 0, 0, 0
	for _, a := range accs {
		var p *Player
		if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(id); ok {
				if pl, ok := v.(*Player); ok && pl.Running {
					p = pl
					onlineN++
				}
			}
		}
		en, ui, det := eventAccountToggleState(spec.Slug, spec.ActType, a, p)
		if en {
			enabledN++
		}
		if ui {
			itemN++
		}
		rows = append(rows, accRow{U: a, Online: p != nil, Enabled: en, UseItem: ui, Detail: det})
	}
	t.webRender(w, r, "event_detail", chatID, u, webCSRFOf(r), map[string]any{
		"Spec":     spec,
		"Open":     open,
		"Window":   win,
		"Rows":     rows,
		"OnlineN":  onlineN,
		"EnabledN": enabledN,
		"ItemN":    itemN,
		"TotalN":   len(rows),
	})
}

func (t *TeleBot) setEventToggleForAccount(slug string, a *model.User, on bool) bool {
	d := t.ydb.GetDB()
	var p *Player
	if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running {
				p = pl
			}
		}
	}
	switch slug {
	case "tyloo":
		a.AutoTyloo = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoTyloo = on
		}
		return true
	case "congthanh":
		a.AutoUnionAreaWar = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoUnionAreaWar = on
		}
		return true
	case "tuthanh":
		a.AutoMonopoly = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoMonopoly = on
		}
		return true
	case "thuongco":
		a.AutoWarSeason = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoWarSeason = on
		}
		return true
	case "dainao":
		a.AutoHeavenBattle = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoHeavenBattle = on
		}
		return true
	case "ngukhoi":
		a.AutoPuppetWarfare = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoPuppetWarfare = on
		}
		return true
	case "thuongdo":
		a.AutoSkyTrade = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoSkyTrade = on
		}
		return true
	case "luanhoi":
		a.AutoRebornTrial = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoRebornTrial = on
		}
		return true
	case "tiencanh":
		a.AutoTienCanh = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoTienCanh = on
		}
		return true
	case "thuongminh":
		a.AutoSeaWar = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoSeaWar = on
		}
		return true
	case "tulinh":
		a.AutoGather = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.AutoGather = on
		}
		return true
	case "taydu":
		if p != nil {
			if on {
				armXiyou(p)
			} else {
				p.Xiyou = false
			}
			return true
		}
		return false
	case "chuot":
		a.AutoMouse = on
		_ = model.CreateUser(d, a)
		if p != nil {
			p.ChuotRun = on
		}
		return true
	case "maohiem":
		if p != nil {
			p.Maohiem = on
			return true
		}
		return false
	case "chatcay":
		if p != nil {
			p.Peach = on
			return true
		}
		return false
	default:
		a.SetEventFlag(slug, func(f *model.EventFlag) { f.Auto = on })
		_ = model.CreateUser(d, a)
		if p != nil {
			p.SetSingleEventFlag(slug, func(f *model.EventFlag) { f.Auto = on })
		}
		return true
	}
}

func (t *TeleBot) setEventUseItemForAccount(slug string, a *model.User, on bool) {
	d := t.ydb.GetDB()
	a.SetEventFlag(slug, func(f *model.EventFlag) { f.UseItem = on })
	if slug == "thuongdo" {
		a.AutoSkyTradeSpeed = on
	}
	_ = model.CreateUser(d, a)
	if id, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
		if v, ok := t.session.Load(id); ok {
			if p, ok := v.(*Player); ok {
				p.SetSingleEventFlag(slug, func(f *model.EventFlag) { f.UseItem = on })
				if slug == "thuongdo" {
					p.AutoSkyTradeSpeed = on
				}
			}
		}
	}
}

func (t *TeleBot) webEventDetailAction(r *http.Request, chatID int64, leaderID string, spec *eventSpec) string {
	accs := t.allManagedAccounts(leaderID)
	act := r.FormValue("action")
	accID := strings.TrimSpace(r.FormValue("acc_id"))
	itemCount, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("count")))
	if itemCount <= 0 {
		itemCount = 1
	}

	findAcc := func() *model.User {
		for i := range accs {
			if accs[i].ID == accID {
				return &accs[i]
			}
		}
		return nil
	}

	switch act {
	case "toggle_all_on", "toggle_all_off":
		on := act == "toggle_all_on"
		cnt := 0
		for i := range accs {
			if t.setEventToggleForAccount(spec.Slug, &accs[i], on) {
				cnt++
			}
		}
		stateStr := "BẬT"
		if !on {
			stateStr = "TẮT"
		}
		return fmt.Sprintf("Đã %s Auto %s cho %d tài khoản", stateStr, spec.Name, cnt)

	case "toggle_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		on := r.FormValue("on") == "1"
		if !t.setEventToggleForAccount(spec.Slug, a, on) {
			return "!!" + a.Username + " cần đang online để bật công tắc này"
		}
		if on {
			return "Đã BẬT Auto " + spec.Name + " cho " + a.Username
		}
		return "Đã TẮT Auto " + spec.Name + " cho " + a.Username

	case "toggle_item_all_on", "toggle_item_all_off":
		on := act == "toggle_item_all_on"
		for i := range accs {
			t.setEventUseItemForAccount(spec.Slug, &accs[i], on)
		}
		stateStr := "BẬT"
		if !on {
			stateStr = "TẮT"
		}
		return fmt.Sprintf("Đã %s Dùng Item %s cho %d tài khoản", stateStr, spec.Name, len(accs))

	case "toggle_item_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		on := r.FormValue("on") == "1"
		t.setEventUseItemForAccount(spec.Slug, a, on)
		if on {
			return "Đã BẬT Dùng Item " + spec.Name + " cho " + a.Username
		}
		return "Đã TẮT Dùng Item " + spec.Name + " cho " + a.Username

	case "use_item_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		v, ok := t.session.Load(id)
		p, okP := v.(*Player)
		if !ok || !okP || !p.Running {
			return "!!" + a.Username + " chưa online"
		}
		go func() {
			res := p.UseEventItem(spec.Slug, int32(itemCount))
			t.pushNotify(chatID, a.Username+": "+res)
		}()
		return fmt.Sprintf("Đang dùng item (×%d) %s cho %s…", itemCount, spec.Name, a.Username)

	case "use_item_all":
		started := 0
		for _, a := range accs {
			id, err := strconv.ParseInt(a.ID, 10, 64)
			if err != nil {
				continue
			}
			v, ok := t.session.Load(id)
			p, okP := v.(*Player)
			if !ok || !okP || !p.Running {
				continue
			}
			started++
			go func(pl *Player, un string) {
				res := pl.UseEventItem(spec.Slug, int32(itemCount))
				t.pushNotify(chatID, un+": "+res)
			}(p, a.Username)
		}
		if started == 0 {
			return "!!không có tài khoản nào đang online để dùng item"
		}
		return fmt.Sprintf("Đang dùng item (×%d) %s cho %d tài khoản online…", itemCount, spec.Name, started)

	case "welfare_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		v, ok := t.session.Load(id)
		p, okP := v.(*Player)
		if !ok || !okP || !p.Running {
			return "!!" + a.Username + " chưa online"
		}
		go func() {
			var res string
			if spec.Slug == "tyloo" {
				res = p.TylooRunWelfare()
			} else if spec.Mode == "unified" {
				res = p.RunUnifiedEvent(spec.Slug)
			} else if spec.ActType > 0 {
				res = p.RunPhase2Welfare(spec.ActType)
			} else {
				res = "Đã đồng bộ " + spec.Name
			}
			t.pushNotify(chatID, a.Username+" ("+spec.Name+"): "+res)
		}()
		return "Đang chạy " + spec.Name + " cho " + a.Username + "…"

	case "welfare_all":
		started := 0
		for _, a := range accs {
			id, err := strconv.ParseInt(a.ID, 10, 64)
			if err != nil {
				continue
			}
			v, ok := t.session.Load(id)
			p, okP := v.(*Player)
			if !ok || !okP || !p.Running {
				continue
			}
			started++
			go func(pl *Player, un string) {
				var res string
				if spec.Slug == "tyloo" {
					res = pl.TylooRunWelfare()
				} else if spec.Mode == "unified" {
					res = pl.RunUnifiedEvent(spec.Slug)
				} else if spec.ActType > 0 {
					res = pl.RunPhase2Welfare(spec.ActType)
				} else {
					res = "Đã đồng bộ " + spec.Name
				}
				t.pushNotify(chatID, un+" ("+spec.Name+"): "+res)
			}(p, a.Username)
		}
		if started == 0 {
			return "!!không có tài khoản nào đang online"
		}
		return fmt.Sprintf("Đang chạy %s cho %d tài khoản online…", spec.Name, started)

	case "missions_all":
		if spec.ActType <= 0 {
			return "!!tính năng thường trực không có bảng nhiệm vụ sự kiện"
		}
		started := 0
		for _, a := range accs {
			id, err := strconv.ParseInt(a.ID, 10, 64)
			if err != nil {
				continue
			}
			v, ok := t.session.Load(id)
			p, okP := v.(*Player)
			if !ok || !okP || !p.Running {
				continue
			}
			started++
			go func(pl *Player, un string) {
				t.pushNotify(chatID, un+" ("+spec.Name+"): "+pl.DoEventDailyMissions(spec.ActType))
			}(p, a.Username)
		}
		if started == 0 {
			return "!!không có tài khoản nào đang online"
		}
		return fmt.Sprintf("Đang làm nhiệm vụ & nhận thành tựu %s cho %d tài khoản online…", spec.Name, started)

	case "run_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		v, ok := t.session.Load(id)
		p, okP := v.(*Player)
		if !ok || !okP || !p.Running {
			return "!!" + a.Username + " chưa online"
		}
		switch spec.Slug {
		case "luyenkhi":
			return t.lkStartWeb(p, id, chatID)
		case "thanlong":
			started, busy := p.cbStartOnce()
			if started {
				return "Đang chạy 1 ván Thần Long cho " + a.Username
			}
			if busy {
				return "!!" + a.Username + " đang có thao tác chờ server"
			}
			return "!!" + a.Username + " đang chạy Thần Long rồi"
		}
		return "!!sự kiện này không hỗ trợ chạy 1 lần"

	case "login_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		t.stopPlayerForChatID(id)
		if t.startPlayerLogin(id, func(string) {}) {
			return "Đang đăng nhập " + a.Username + "…"
		}
		return "!!không đăng nhập được " + a.Username

	case "logout_one":
		a := findAcc()
		if a == nil {
			return "!!không tìm thấy tài khoản"
		}
		id, _ := strconv.ParseInt(a.ID, 10, 64)
		if t.stopPlayerForChatID(id) {
			return "Đã đăng xuất " + a.Username
		}
		return "!!" + a.Username + " đang offline"

	case "login_all":
		started := 0
		for _, a := range accs {
			id, err := strconv.ParseInt(a.ID, 10, 64)
			if err != nil {
				continue
			}
			if v, ok := t.session.Load(id); ok && sessionRunning(v) {
				continue
			}
			if t.startPlayerLogin(id, func(string) {}) {
				started++
			}
		}
		return fmt.Sprintf("Đang đăng nhập %d tài khoản…", started)
	}
	return "!!thao tác không hợp lệ"
}
