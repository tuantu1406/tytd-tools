package tytd_go

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/proto"

	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

//go:embed elixir_comp.html
var elixirCompHTML string

// Thi Đấu Bang (ELIXIR_COMPETITION, system 358, opcodes 235801..235818).
// Rules & Optimizations:
//   0. Auto-buy max task slots with Tiên Ngọc (235805 S_ELIXIR_BATTLE_ADD_MAXTASKNUM) when enabled.
//   1. Complete ALL >=35pt tasks EXCEPT 501 (Nâng cấp Linh Thực):
//      - 561/543: harvest ripe plots (235506) + plant required grass on empty plots (235504)
//      - 506: submit fulfillable Dược Tiên orders (235515)
//      - 512: buy cheapest public items in Chợ Tiên Tài (235523 -> 235527)
//      - 514: harvest Đan Hữu friends' ripe plots (235518 -> 235562 -> 235540)
//   2. Sweep-delete ALL available <35pt slots (235807) in one pass (NEVER delete >=35pt!).
//   3. Scarcity-aware matching: least-capable accounts (fewest unlocked plants) pick first,
//      and rarest plants are prioritized first.
//   4. Auto-harvest ripe plots before planting task grass (never uproot, never speed items).
//   5. Refresh curTask (235809): uses 3 free refreshes (refreshType=0) first, then gem refresh
//      STRICTLY with refreshType=3 ("Làm mới Bậc Tiên" -> guaranteed >=35pt!).
//   6. Weekend sprint (Sun 04:00..21:55 UTC+7): Thành viên may also take >=35pt when no 50pt exists.

const (
	ecCmdEnter         = 235802
	ecCmdUnionRank     = 235803
	ecCmdTaskList      = 235804
	ecCmdAddMaxTaskNum = 235805
	ecCmdTaskAccept    = 235806
	ecCmdTaskDelete    = 235807
	ecCmdTaskGiveUp    = 235808
	ecCmdTaskRefresh   = 235809
	ecCmdTaskComplete  = 235810
	ecCmdGetBox        = 235816

	ecCmdElixirEnterHome   = 235502
	ecCmdElixirPlant       = 235504
	ecCmdElixirGetGrass    = 235506
	ecCmdElixirPushOrder   = 235515
	ecCmdElixirFriendList  = 235518
	ecCmdMallBuyGoods      = 20601
	ecCmdElixirSellList    = 235523
	ecCmdElixirPushSell    = 235524
	ecCmdElixirDownSell    = 235526
	ecCmdElixirBuySell     = 235527
	ecPeerMarketPwd        = "5120"
	ecCmdElixirDelPlant    = 235537
	ecCmdElixirGetOrder    = 235538
	ecCmdElixirRobLand     = 235540
	ecCmdElixirUnionList   = 235548
	ecCmdElixirEnterOther  = 235562

	ecScoreCloneMin    = 35
	ecScoreMemberMin   = 50
	ecOrder506CapClone = 2
	ecOrder506CapTV    = 4
	ecFreeRefreshLimit = 3
	ecMaxRefreshLimit  = 20
	ecRefreshTypeFree  = 0
	ecRefreshType35Up  = 3 // "Làm mới Bậc Tiên" — chỉ roll ra >=35đ
	ecMaxExtraBuySlots = 6 // ELIXIR_COMPETITION_SELF_BUYTASK has 6 tiers
	ecGiveUpCDMs       = 300_000 // ELIXIR_COMPETITION_SELF_DROP_CD = 300s
)

type ecTaskInfo struct {
	TaskID       int32  `json:"taskId"`
	ConfigID     int32  `json:"configId"`
	CurProgress  int32  `json:"curProgress"`
	Target       int    `json:"target"`
	Score        int    `json:"score"`
	CompleteType int    `json:"completeType"`
	IsPlant      bool   `json:"isPlant"`
	IsHerb       bool   `json:"isHerb"`
	PlantID      int32  `json:"plantId"`
	PlantName    string `json:"plantName"`
	Desc         string `json:"desc"`
	HolderUID    int64  `json:"holderUid"`
	HolderName   string `json:"holderName"`
	DeleteTime   int64  `json:"deleteTime"`
	StartTime    int64  `json:"startTime"`
	SlotID       int32  `json:"slotId"`
	CreateTime   int64  `json:"createTime"`
	Params       string `json:"params"`
	State        string `json:"state"` // available | accepted | refreshing
}

type ecPlayerInfo struct {
	RefreshTimes   int32 `json:"refreshTimes"`
	AcceptTaskNum  int32 `json:"acceptTaskNum"`
	MaxTaskNum     int32 `json:"maxTaskNum"`
	LastGiveUpTime int64 `json:"lastGiveUpTime"`
}

type ecEnterInfo struct {
	BattleLv    int32       `json:"battleLv"`
	State       int32       `json:"state"`
	CurTask     *ecTaskInfo `json:"curTask"`
	Reward      string      `json:"reward"`
	RewardCount int32       `json:"rewardCount"`
	TaskExpired bool        `json:"taskExpired"`
}

type ecTaskListRsp struct {
	Tasks      []ecTaskInfo `json:"tasks"`
	PlayerInfo ecPlayerInfo `json:"playerInfo"`
	CurTask    *ecTaskInfo  `json:"curTask"`
	CanMake    []int32      `json:"canMake"`
	CanPlant   []int32      `json:"canPlant"`
}

type ecPolicy struct {
	AutoBuyMax    bool // 0: mở max lượt nhận NV bằng Tiên Ngọc (235805)
	UseGemRefresh bool // 5: cả Clone và Thành viên dùng lượt đổi ngọc với refreshType=3 (chỉ ra >=35đ, tối đa 20 lượt)
	AutoPlant     bool // 4: tự hái cây chín & trồng cây NV (kể cả cây thiếu của đơn 506)
	AutoWork35    bool // 1: tự làm NV 35đ (chợ 512, đơn 506), trừ 501 & 514
	WeekendSprint bool // 6: CN trước 22:00 cho TV hạ ngưỡng lấy 35đ nếu không có 50đ
	TVAllow35     bool // Thành viên được phép lấy NV 35..49đ khi không có 50đ (ưu tiên 50đ -> 506 4/ngày -> 35đ trồng)
	DeleteDead50  bool // Có xóa NV 50đ không ai trong bot trồng được không (mặc định false để giữ cho TV chơi tay)
	DoAllClone    bool // Chế độ "Clone làm tất cả NV có thể": mở khóa lượt cuối + làm cả NV <35đ trồng được & Chợ Tiên Tài cho Clone (vẫn bỏ 501/506/514)
	DoAllTV       bool // Chế độ "Thành viên làm tất cả NV có thể": mở khóa lượt cuối + làm cả NV <35đ trồng được & Chợ Tiên Tài cho Thành viên (vẫn bỏ 501/506/514)
}

type ecDecision struct {
	Action      string // none | complete | getbox | refresh | delete | accept | work
	TaskID      int32
	PlantID     int32
	CompleteTyp int
	RefreshType int32
	Score       int
	CallTV      bool
	Reason      string
}

type ecSharedPlant struct {
	PlantID      int32    `json:"plantId"`
	PlantName    string   `json:"plantName"`
	TotalCount   int      `json:"totalCount"`
	MemberCount  int      `json:"memberCount"`
	CloneCount   int      `json:"cloneCount"`
	AccountNames []string `json:"accountNames"`
}

type ecMemberState struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Server        int         `json:"server"`
	ClanID        int64       `json:"clanId"`
	ClanName      string      `json:"clanName"`
	IsClone       bool        `json:"isClone"`
	Role          string      `json:"role"` // clone | tv
	Enabled       bool        `json:"enabled"`
	Online        bool        `json:"online"`
	State         int32       `json:"state"`
	BattleLv      int32       `json:"battleLv"`
	RewardCount   int32       `json:"rewardCount"`
	RefreshTimes  int32       `json:"refreshTimes"`
	AcceptTaskNum int32       `json:"acceptTaskNum"`
	MaxTaskNum    int32       `json:"maxTaskNum"`
	CurTask       *ecTaskInfo `json:"curTask"`
	CanPlant      []int32     `json:"canPlant"`
	CanMake       []int32     `json:"canMake"`
	LastAction    string      `json:"lastAction"`
	LastAt        int64       `json:"lastAt"`
}

type ecUnionRankRow struct {
	Rank        int32  `json:"rank"`
	UnionID     int64  `json:"unionId"`
	UnionName   string `json:"unionName"`
	ServerID    int64  `json:"serverId"`
	MemberNum   int32  `json:"memberNum"`
	Score       int32  `json:"score"`
	UpgradeType int32  `json:"upgradeType"` // 1=Thăng hạng, 2=Giữ hạng, 3=Rớt hạng
}

type ecGuildBoard struct {
	UnionID       int64            `json:"unionId"`
	UnionName     string           `json:"unionName"`
	UpdatedAt     int64            `json:"updatedAt"`
	RankUpdatedAt int64            `json:"rankUpdatedAt"`
	MemberCount   int              `json:"memberCount"`
	CloneCount    int              `json:"cloneCount"`
	UnionRanks    []ecUnionRankRow `json:"unionRanks"`
	Tasks         []ecTaskInfo     `json:"tasks"`
	Plants        []ecSharedPlant  `json:"plants"`
	Members       []*ecMemberState `json:"members"`
}

type ecLogEntry struct {
	At      int64  `json:"at"`
	Account string `json:"account"`
	Role    string `json:"role"`
	Clan    string `json:"clan"`
	Message string `json:"message"`
	IsError bool   `json:"isError"`
}

type ecPersistedState struct {
	Enabled      []string       `json:"enabled"`
	AutoRun      bool           `json:"autoRun"`
	IntervalSec  int            `json:"intervalSec"`
	Policy       ecPolicy       `json:"policy"`
	Order506Day  string         `json:"order506Day,omitempty"`
	Order506Done map[string]int `json:"order506Done,omitempty"`
}

type ecHub struct {
	mu           sync.Mutex
	enabled      map[string]bool
	autoRun      bool // persisted master switch (runs in background like daily)
	running      bool
	intervalSec  int
	policy       ecPolicy
	cancel       context.CancelFunc
	lastCycleAt  int64
	guildBoards  map[int64]*ecGuildCache
	memberStates map[string]*ecMemberState
	noDeletePerm map[string]bool
	backoffUntil map[string]time.Time
	order506Day      string
	order506Done     map[string]int
	sellExhaustedDay string
	sellExhausted    map[uint64]bool
	guildPeers       map[int64][]*EventPlayer
	peerCursor       map[int64]int
	logs             []ecLogEntry
	guildLocks   sync.Map // int64 -> *sync.Mutex
}

type ecGuildCache struct {
	UnionID       int64
	UnionName     string
	UpdatedAt     int64
	RankUpdatedAt int64
	UnionRanks    []ecUnionRankRow
	Tasks         []ecTaskInfo
	Reserved      map[int32]time.Time
	GuildSynced   bool // true after >=1 full cycle finished for this guild
	NeedTVWake    bool // true right after a Clone yields a 50pt task for Thành viên
}

func (t *TeleBot) ecLoadState(h *ecHub) {
	if t.ecStatePath == "" {
		return
	}
	raw, err := os.ReadFile(t.ecStatePath)
	if err != nil || len(raw) == 0 {
		return
	}
	var st ecPersistedState
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range st.Enabled {
		if id != "" {
			h.enabled[id] = true
		}
	}
	h.autoRun = st.AutoRun
	if st.IntervalSec >= 5 && st.IntervalSec <= 300 {
		h.intervalSec = st.IntervalSec
	}
	h.policy = st.Policy
	if st.Order506Day != "" && len(st.Order506Done) > 0 {
		h.order506Day = st.Order506Day
		for k, v := range st.Order506Done {
			if v > 0 {
				h.order506Done[k] = v
			}
		}
	}
}

func (t *TeleBot) ecSaveState(h *ecHub) {
	if t.ecStatePath == "" {
		return
	}
	h.mu.Lock()
	var ids []string
	for id, ok := range h.enabled {
		if ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	st := ecPersistedState{
		Enabled:      ids,
		AutoRun:      h.autoRun,
		IntervalSec:  h.intervalSec,
		Policy:       h.policy,
		Order506Day:  h.order506Day,
		Order506Done: h.order506Done,
	}
	h.mu.Unlock()
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	tmp := t.ecStatePath + ".tmp"
	if os.WriteFile(tmp, b, 0644) == nil {
		_ = os.Rename(tmp, t.ecStatePath)
	}
}

func (t *TeleBot) ecAutoResume(ctx context.Context) {
	owner := t.localRootID()
	h := t.ecHub(owner)
	h.mu.Lock()
	want := h.autoRun
	h.mu.Unlock()
	if !want {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Second):
	}
	h.mu.Lock()
	stillWant := h.autoRun && !h.running
	h.mu.Unlock()
	if stillWant {
		t.ecStartLoop(owner)
	}
	<-ctx.Done()
	t.ecStopLoop(owner)
}

func (t *TeleBot) ecHub(owner int64) *ecHub {
	if v, ok := t.ecHubs.Load(owner); ok {
		return v.(*ecHub)
	}
	h := &ecHub{
		enabled:     map[string]bool{},
		intervalSec: 8,
		policy: ecPolicy{
			AutoBuyMax:    true,
			UseGemRefresh: true,
			AutoPlant:     true,
			AutoWork35:    true,
			WeekendSprint: true,
			TVAllow35:     false,
			DeleteDead50:  true,
		},
		guildBoards:  map[int64]*ecGuildCache{},
		memberStates: map[string]*ecMemberState{},
		noDeletePerm: map[string]bool{},
		backoffUntil:  map[string]time.Time{},
		order506Done:  map[string]int{},
		sellExhausted: map[uint64]bool{},
		guildPeers:    map[int64][]*EventPlayer{},
		peerCursor:    map[int64]int{},
	}
	t.ecLoadState(h)
	actual, _ := t.ecHubs.LoadOrStore(owner, h)
	return actual.(*ecHub)
}

func (h *ecHub) guildLock(unionID int64) *sync.Mutex {
	if v, ok := h.guildLocks.Load(unionID); ok {
		return v.(*sync.Mutex)
	}
	m := &sync.Mutex{}
	actual, _ := h.guildLocks.LoadOrStore(unionID, m)
	return actual.(*sync.Mutex)
}

func (h *ecHub) addLog(account, role, clan, msg string, isErr bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append([]ecLogEntry{{
		At:      time.Now().UnixMilli(),
		Account: account,
		Role:    role,
		Clan:    clan,
		Message: msg,
		IsError: isErr,
	}}, h.logs...)
	if len(h.logs) > 200 {
		h.logs = h.logs[:200]
	}
}

func ecNormalizeMs(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < 1_000_000_000_000 {
		return ts * 1000
	}
	return ts
}

func ecHerbName(id int32) string {
	if id <= 0 {
		return ""
	}
	if n, ok := elixirCompHerbNames[id]; ok && n != "" {
		return n
	}
	if n := elixirGrassName(id); n != "" && !strings.HasPrefix(n, "#") {
		return n
	}
	return "Linh Thực"
}

func ecIsSpecialPlantType(ct int) bool {
	return ct == 543 || ct == 544 || ct == 553 || ct == 561
}

func ecIsSpecialHerbType(ct int) bool {
	return ct == 545 || ct == 546 || ct == 554
}

func ecBaseMaxTaskNum(battleLv int32) int32 {
	switch battleLv {
	case 1:
		return 18
	case 2:
		return 15
	case 3:
		return 12
	case 4:
		return 9
	default:
		return 0
	}
}

func ecIsWeekendSprint(now time.Time) bool {
	vn := time.FixedZone("UTC+7", 7*3600)
	t := now.In(vn)
	if t.Weekday() != time.Sunday {
		return false
	}
	mins := t.Hour()*60 + t.Minute()
	return mins >= 4*60 && mins < 21*60+55
}

func ecEnrichTask(t ecTaskInfo, nowMs int64) ecTaskInfo {
	cfg := elixirCompTasks[t.ConfigID]
	t.Score = cfg.Score
	t.Target = cfg.Target
	t.CompleteType = cfg.CompleteType
	t.IsPlant = ecIsSpecialPlantType(cfg.CompleteType)
	t.IsHerb = ecIsSpecialHerbType(cfg.CompleteType)

	if t.IsPlant || t.IsHerb {
		if id, err := strconv.Atoi(strings.TrimSpace(t.Params)); err == nil && id > 0 {
			t.PlantID = int32(id)
		}
	} else if cfg.Param1 > 0 {
		t.PlantID = int32(cfg.Param1)
	}
	if t.IsPlant && t.PlantID > 0 {
		t.PlantName = ecHerbName(t.PlantID)
	}

	switch cfg.CompleteType {
	case 561:
		if t.PlantName != "" {
			t.Desc = fmt.Sprintf("Thu hoạch %d %s", cfg.Target, t.PlantName)
		} else {
			t.Desc = fmt.Sprintf("Thu hoạch %d Linh Thực", cfg.Target)
		}
	case 543:
		if t.PlantName != "" {
			t.Desc = fmt.Sprintf("Thu hoạch %d %s (Tiên Thiên)", cfg.Target, t.PlantName)
		} else {
			t.Desc = fmt.Sprintf("Thu hoạch %d Linh Thực Tiên Thiên", cfg.Target)
		}
	case 501:
		t.Desc = fmt.Sprintf("Nâng cấp Linh Thực %d lần", cfg.Target)
	case 503:
		t.Desc = fmt.Sprintf("Bồi dưỡng %d Linh Thực", cfg.Target)
	case 506:
		t.Desc = fmt.Sprintf("Hoàn thành %d đơn Dược Tiên", cfg.Target)
	case 512:
		t.Desc = fmt.Sprintf("Mua %d lần tại Chợ Tiên Tài", cfg.Target)
	case 514:
		t.Desc = fmt.Sprintf("Thu hái %d Linh Thực Đan Hữu", cfg.Target)
	default:
		if cfg.Target > 0 {
			t.Desc = fmt.Sprintf("Nhiệm vụ Đan Giới (%d điểm · mục tiêu %d)", cfg.Score, cfg.Target)
		} else {
			t.Desc = fmt.Sprintf("Nhiệm vụ Đan Giới (%d điểm)", cfg.Score)
		}
	}

	delMs := ecNormalizeMs(t.DeleteTime)
	switch {
	case delMs > 0:
		// deleteTime is the timestamp WHEN the task was deleted (not respawn time!).
		// Any task with deleteTime > 0 is deleted/refreshing and cannot be accepted (ret=35804).
		t.State = "refreshing"
	case t.HolderUID > 0:
		t.State = "accepted"
	default:
		t.State = "available"
	}
	return t
}

func ecParseTaskInfo(b []byte, nowMs int64) ecTaskInfo {
	var t ecTaskInfo
	for _, f := range tmFields(b) {
		switch f.n {
		case 1:
			t.TaskID = int32(f.i)
		case 2:
			t.ConfigID = int32(f.i)
		case 3:
			t.CurProgress = int32(f.i)
		case 4:
			for _, pf := range tmFields(f.b) {
				if pf.n == 1 && pf.b == nil {
					t.HolderUID = pf.i
				} else if pf.n == 2 && pf.b != nil {
					t.HolderName = strings.TrimSpace(string(pf.b))
				}
			}
		case 5:
			t.DeleteTime = f.i
		case 6:
			t.StartTime = f.i
		case 7:
			t.SlotID = int32(f.i)
		case 8:
			t.CreateTime = f.i
		case 9:
			t.Params = strings.TrimSpace(string(f.b))
		}
	}
	return ecEnrichTask(t, nowMs)
}

func ecParsePlayerInfo(b []byte) ecPlayerInfo {
	var pi ecPlayerInfo
	for _, f := range tmFields(b) {
		switch f.n {
		case 1:
			pi.RefreshTimes = int32(f.i)
		case 2:
			pi.AcceptTaskNum = int32(f.i)
		case 3:
			pi.MaxTaskNum = int32(f.i)
		case 4:
			pi.LastGiveUpTime = f.i
		}
	}
	return pi
}

func ecParseInt32List(fields []tmField, fieldNum int) []int32 {
	var out []int32
	seen := map[int32]bool{}
	add := func(v int32) {
		if v > 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for _, f := range fields {
		if f.n != fieldNum {
			continue
		}
		if f.b == nil {
			add(int32(f.i))
		} else {
			rem := f.b
			for len(rem) > 0 {
				v, n := protowire.ConsumeVarint(rem)
				if n < 0 {
					break
				}
				add(int32(v))
				rem = rem[n:]
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func ecEnter(p *EventPlayer, unionID int64) (*ecEnterInfo, error) {
	msg := tmArg(tmArg(nil, 1, unionID), 2, 1)
	fields, err := p.tmRequest(ecCmdEnter, msg, "")
	if err != nil {
		return nil, err
	}
	nowMs := time.Now().UnixMilli()
	info := &ecEnterInfo{}
	for _, f := range fields {
		switch f.n {
		case 2:
			info.BattleLv = int32(f.i)
		case 3:
			info.State = int32(f.i)
		case 4:
			if len(f.b) > 0 {
				ct := ecParseTaskInfo(f.b, nowMs)
				if ct.TaskID > 0 {
					info.CurTask = &ct
				}
			}
		case 7:
			info.Reward = string(f.b)
		case 8:
			info.RewardCount = int32(f.i)
		case 13:
			info.TaskExpired = f.i != 0
		}
	}
	return info, nil
}

func ecFetchTaskList(p *EventPlayer, unionID int64) (*ecTaskListRsp, error) {
	msg := tmArg(nil, 1, unionID)
	fields, err := p.tmRequest(ecCmdTaskList, msg, "")
	if err != nil {
		return nil, err
	}
	nowMs := time.Now().UnixMilli()
	rsp := &ecTaskListRsp{
		CanMake:  ecParseInt32List(fields, 5),
		CanPlant: ecParseInt32List(fields, 6),
	}
	for _, f := range fields {
		switch f.n {
		case 2:
			if len(f.b) > 0 {
				t := ecParseTaskInfo(f.b, nowMs)
				if t.TaskID > 0 || t.SlotID > 0 {
					rsp.Tasks = append(rsp.Tasks, t)
				}
			}
		case 3:
			if len(f.b) > 0 {
				rsp.PlayerInfo = ecParsePlayerInfo(f.b)
			}
		case 4:
			if len(f.b) > 0 {
				ct := ecParseTaskInfo(f.b, nowMs)
				if ct.TaskID > 0 {
					rsp.CurTask = &ct
				}
			}
		}
	}
	sort.Slice(rsp.Tasks, func(i, j int) bool {
		if rsp.Tasks[i].SlotID != rsp.Tasks[j].SlotID {
			return rsp.Tasks[i].SlotID < rsp.Tasks[j].SlotID
		}
		return rsp.Tasks[i].TaskID < rsp.Tasks[j].TaskID
	})
	return rsp, nil
}

// ecParseUnionRankList decodes ElixirBattleUnionRankRsp (235803):
//   field 2: repeated ElixirBattleUnionRankInfo { rank=1, unionBaseData=2, score=3, upgradeType=4 }
//   UnionBaseData { unionId=1, name=4, serverId=7, memberNum=8 }
func ecParseUnionRankList(fields []tmField) []ecUnionRankRow {
	var out []ecUnionRankRow
	for _, f := range fields {
		if f.n != 2 || len(f.b) == 0 {
			continue
		}
		var row ecUnionRankRow
		for _, sf := range tmFields(f.b) {
			switch sf.n {
			case 1:
				row.Rank = int32(sf.i)
			case 2:
				if len(sf.b) > 0 {
					for _, uf := range tmFields(sf.b) {
						switch uf.n {
						case 1:
							row.UnionID = int64(uf.i)
						case 4:
							row.UnionName = string(uf.b)
						case 7:
							row.ServerID = int64(uf.i)
						case 8:
							row.MemberNum = int32(uf.i)
						}
					}
				}
			case 3:
				row.Score = int32(sf.i)
			case 4:
				row.UpgradeType = int32(sf.i)
			}
		}
		if row.Rank > 0 || row.UnionID > 0 || row.UnionName != "" {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Rank != out[j].Rank {
			return out[i].Rank < out[j].Rank
		}
		return out[i].Score > out[j].Score
	})
	return out
}

func ecFetchUnionRank(p *EventPlayer, unionID int64) ([]ecUnionRankRow, error) {
	msg := tmArg(nil, 1, unionID)
	fields, err := p.tmRequest(ecCmdUnionRank, msg, "")
	if err != nil {
		return nil, err
	}
	return ecParseUnionRankList(fields), nil
}

// ecAddMaxTaskNum buys 1 extra task slot with Tiên Ngọc (235805).
func ecAddMaxTaskNum(p *EventPlayer, unionID int64, battleLv, curMax int32) (*ecPlayerInfo, error) {
	msg := tmArg(tmArg(tmArg(nil, 1, int64(curMax)), 2, int64(battleLv)), 3, unionID)
	fields, err := p.tmRequest(ecCmdAddMaxTaskNum, msg, "")
	if err != nil {
		return nil, err
	}
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			return &v, nil
		}
	}
	return nil, nil
}

// ecBuyMaxTaskSlots buys extra task slots up to base+6 using Tiên Ngọc.
func ecBuyMaxTaskSlots(p *EventPlayer, unionID int64, battleLv int32, pi *ecPlayerInfo) int {
	base := ecBaseMaxTaskNum(battleLv)
	if base <= 0 || pi == nil || pi.MaxTaskNum <= 0 {
		return 0
	}
	targetMax := base + ecMaxExtraBuySlots
	bought := 0
	for pi.MaxTaskNum < targetMax && bought < ecMaxExtraBuySlots {
		next, err := ecAddMaxTaskNum(p, unionID, battleLv, pi.MaxTaskNum)
		if err != nil {
			break
		}
		bought++
		if next != nil && next.MaxTaskNum > pi.MaxTaskNum {
			*pi = *next
		} else {
			pi.MaxTaskNum++
		}
		time.Sleep(150 * time.Millisecond)
	}
	return bought
}

func ecAcceptTask(p *EventPlayer, unionID int64, taskID int32) (*ecTaskInfo, *ecPlayerInfo, error) {
	msg := tmArg(tmArg(nil, 1, unionID), 2, int64(taskID))
	fields, err := p.tmRequest(ecCmdTaskAccept, msg, "")
	if err != nil {
		return nil, nil, err
	}
	nowMs := time.Now().UnixMilli()
	var task *ecTaskInfo
	var pi *ecPlayerInfo
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			t := ecParseTaskInfo(f.b, nowMs)
			task = &t
		} else if f.n == 3 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			pi = &v
		}
	}
	return task, pi, nil
}

func ecDeleteTask(p *EventPlayer, unionID int64, taskID int32) ([]ecTaskInfo, *ecPlayerInfo, error) {
	msg := tmArg(tmArg(nil, 1, unionID), 2, int64(taskID))
	fields, err := p.tmRequest(ecCmdTaskDelete, msg, "")
	if err != nil {
		return nil, nil, err
	}
	nowMs := time.Now().UnixMilli()
	var tasks []ecTaskInfo
	var pi *ecPlayerInfo
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			tasks = append(tasks, ecParseTaskInfo(f.b, nowMs))
		} else if f.n == 3 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			pi = &v
		}
	}
	return tasks, pi, nil
}

func ecGiveUpTask(p *EventPlayer, unionID int64, taskID int32) ([]ecTaskInfo, *ecPlayerInfo, error) {
	msg := tmArg(tmArg(nil, 1, unionID), 2, int64(taskID))
	fields, err := p.tmRequest(ecCmdTaskGiveUp, msg, "")
	if err != nil {
		return nil, nil, err
	}
	nowMs := time.Now().UnixMilli()
	var tasks []ecTaskInfo
	var pi *ecPlayerInfo
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			tasks = append(tasks, ecParseTaskInfo(f.b, nowMs))
		} else if f.n == 3 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			pi = &v
		}
	}
	return tasks, pi, nil
}

// ecRefreshTask sends 235809 (refreshType=0 free, or refreshType=3 "Làm mới Bậc Tiên" >=35đ).
func ecRefreshTask(p *EventPlayer, unionID int64, taskID, refreshType int32) ([]ecTaskInfo, *ecPlayerInfo, error) {
	msg := tmArg(tmArg(tmArg(nil, 1, unionID), 2, int64(taskID)), 3, int64(refreshType))
	fields, err := p.tmRequest(ecCmdTaskRefresh, msg, "")
	if err != nil {
		return nil, nil, err
	}
	nowMs := time.Now().UnixMilli()
	var tasks []ecTaskInfo
	var pi *ecPlayerInfo
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			tasks = append(tasks, ecParseTaskInfo(f.b, nowMs))
		} else if f.n == 3 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			pi = &v
		}
	}
	return tasks, pi, nil
}

func ecCompleteTask(p *EventPlayer, unionID int64, taskID int32) (*ecPlayerInfo, error) {
	msg := tmArg(tmArg(nil, 1, unionID), 2, int64(taskID))
	fields, err := p.tmRequest(ecCmdTaskComplete, msg, "")
	if err != nil {
		return nil, err
	}
	var pi *ecPlayerInfo
	for _, f := range fields {
		if f.n == 3 && len(f.b) > 0 {
			v := ecParsePlayerInfo(f.b)
			pi = &v
		}
	}
	return pi, nil
}

func ecGetBox(p *EventPlayer, unionID int64) (string, int32, error) {
	msg := tmArg(nil, 1, unionID)
	fields, err := p.tmRequest(ecCmdGetBox, msg, "")
	if err != nil {
		return "", 0, err
	}
	var reward string
	var count int32
	for _, f := range fields {
		if f.n == 2 && f.b != nil {
			reward = string(f.b)
		} else if f.n == 3 {
			count = int32(f.i)
		}
	}
	return reward, count, nil
}

// ecCanDoTask: skips 501 (Nâng cấp Linh Thực), 506 (15 đơn Dược Tiên), and 514 (Thu hái Đan Hữu);
// allows plant (561/543) if unlocked, herb if unlocked, and 512 (Chợ Tiên Tài).
func ecCanDoTask(t ecTaskInfo, canPlant, canMake map[int32]bool) bool {
	if t.CompleteType == 501 || t.CompleteType == 506 || t.CompleteType == 514 {
		return false
	}
	if t.IsPlant {
		return t.PlantID > 0 && canPlant[t.PlantID]
	}
	if t.IsHerb {
		return t.PlantID > 0 && canMake[t.PlantID]
	}
	return true
}

// ecCanDoForRole: skips 501, 506, and 514 for ALL accounts.
// Clones and Thành viên only do 512 (Chợ Tiên Tài) and unlocked plant/herb tasks.
func ecCanDoForRole(isClone bool, t ecTaskInfo, canPlant, canMake map[int32]bool) bool {
	if t.CompleteType == 501 || t.CompleteType == 506 || t.CompleteType == 514 {
		return false
	}
	if isClone {
		if t.CompleteType == 512 {
			return true
		}
		if t.IsPlant {
			return t.PlantID > 0 && canPlant[t.PlantID]
		}
		if t.IsHerb {
			return t.PlantID > 0 && canMake[t.PlantID]
		}
		return false
	}
	return ecCanDoTask(t, canPlant, canMake)
}

func ecVNDayKey(now time.Time) string {
	return now.In(time.FixedZone("UTC+7", 7*3600)).Format("2006-01-02")
}

func (h *ecHub) getOrder506Count(uid string, now time.Time) int {
	day := ecVNDayKey(now)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.order506Day != day {
		h.order506Day = day
		h.order506Done = map[string]int{}
	}
	return h.order506Done[uid]
}

func (h *ecHub) incOrder506Count(uid string, now time.Time) {
	day := ecVNDayKey(now)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.order506Day != day {
		h.order506Day = day
		h.order506Done = map[string]int{}
	}
	if h.order506Done == nil {
		h.order506Done = map[string]int{}
	}
	h.order506Done[uid]++
}

// ecGetBoxCooldown tracks per-UID cooldowns when S_ELIXIR_BATTLE_GET_BOX (235810)
// returns Game_Error-35818 ("Hiện không có quà có thể nhận") despite RewardCount > 0,
// preventing accounts from getting stuck in an infinite getbox loop instead of accepting/rolling tasks.
var ecGetBoxCooldown sync.Map // uint64(UID) -> time.Time

func ecIsGetBoxBlocked(uid uint64) bool {
	if v, ok := ecGetBoxCooldown.Load(uid); ok {
		if until, ok := v.(time.Time); ok && time.Now().Before(until) {
			return true
		}
		ecGetBoxCooldown.Delete(uid)
	}
	return false
}

// ecCanAcceptForRoll allows EVERY account (regardless of unlocked plants) to accept
// any available task on the guild board for rolling (235809) and yielding (235808).
// Note: Game_Error-35804 is "Nhiệm vụ này đã hết hiệu lực" (deleted slot), NOT locked plant.
func ecCanAcceptForRoll(t ecTaskInfo, canPlant, canMake map[int32]bool) bool {
	return t.TaskID > 0
}

func ecNextRefreshType(isClone bool, pi ecPlayerInfo, policy ecPolicy) (int32, bool) {
	// Server rule (verified live): first 3 refreshes MUST use refreshType=0 (free).
	if pi.RefreshTimes < ecFreeRefreshLimit {
		return ecRefreshTypeFree, true
	}
	// Both Clones and Thành viên spend gems on Bậc Tiên (refreshType=3 >=35pt) up to 20 rolls.
	if policy.UseGemRefresh && pi.RefreshTimes < ecMaxRefreshLimit {
		return ecRefreshType35Up, true
	}
	return 0, false
}

func ecCanGiveUpNow(pi ecPlayerInfo, nowMs int64) bool {
	lastMs := ecNormalizeMs(pi.LastGiveUpTime)
	return lastMs <= 0 || nowMs >= lastMs+ecGiveUpCDMs
}

// ecAllClonesOutOfRollsLocked reports whether every synced, online, enabled Clone
// in unionID (excluding accounts currently in 35820 backoff) has used up all
// allowed refresh attempts for the day. Caller MUST hold h.mu.
func ecAllClonesOutOfRollsLocked(h *ecHub, unionID int64, guildSynced bool, policy ecPolicy, now time.Time) bool {
	if !guildSynced || unionID <= 0 {
		return false
	}
	limit := int32(ecFreeRefreshLimit)
	if policy.UseGemRefresh {
		limit = int32(ecMaxRefreshLimit)
	}
	for _, m := range h.memberStates {
		if m.ClanID != unionID || !m.Enabled || !m.Online || !m.IsClone {
			continue
		}
		if until := h.backoffUntil[m.ID]; !until.IsZero() && until.After(now) {
			continue
		}
		if m.MaxTaskNum == 0 {
			return false
		}
		if m.RefreshTimes < limit {
			return false
		}
	}
	return true
}

// ecDecideAction is the pure role-based decision engine for Thi Đấu Bang.
func ecDecideAction(
	isClone bool,
	curTask *ecTaskInfo,
	pi ecPlayerInfo,
	rewardCount int32,
	board []ecTaskInfo,
	canPlant map[int32]bool,
	canMake map[int32]bool,
	reserved map[int32]bool,
	plantFreq map[int32]int,
	policy ecPolicy,
	sprint bool,
	canDelete bool,
	nowMs int64,
	tvCanPlantOpt ...map[int32]bool,
) ecDecision {
	var tvCanPlant, cloneCanPlant map[int32]bool
	if len(tvCanPlantOpt) > 0 {
		tvCanPlant = tvCanPlantOpt[0]
	}
	if len(tvCanPlantOpt) > 1 {
		cloneCanPlant = tvCanPlantOpt[1]
	}
	if curTask != nil && curTask.TaskID > 0 && curTask.Target > 0 && int(curTask.CurProgress) >= curTask.Target {
		return ecDecision{
			Action: "complete",
			TaskID: curTask.TaskID,
			Score:  curTask.Score,
			Reason: fmt.Sprintf("Hoàn thành NV %dđ (%s)", curTask.Score, curTask.Desc),
		}
	}
	if rewardCount > 0 {
		return ecDecision{
			Action: "getbox",
			Reason: fmt.Sprintf("Nhận %d rương Thi Đấu Bang", rewardCount),
		}
	}

	canGiveUp := ecCanGiveUpNow(pi, nowMs)
	refType, canRefresh := ecNextRefreshType(isClone, pi, policy)
	doAll := (isClone && policy.DoAllClone) || (!isClone && policy.DoAllTV)

	// --- Handling an active curTask (not yet completed) ---
	if curTask != nil && curTask.TaskID > 0 {
		canDo := ecCanDoForRole(isClone, *curTask, canPlant, canMake)

		// Helper to emit a refresh decision (free 0 for first 3, then gem Bậc Tiên 3 >=35pt).
		makeRefresh := func(suffix string) ecDecision {
			reason := fmt.Sprintf("Đổi miễn phí NV %dđ (%d/%d)%s", curTask.Score, pi.RefreshTimes+1, ecFreeRefreshLimit, suffix)
			if refType == ecRefreshType35Up {
				reason = fmt.Sprintf("Đổi Bậc Tiên (≥35đ) bằng ngọc (%d/%d)%s", pi.RefreshTimes+1, ecMaxRefreshLimit, suffix)
			}
			return ecDecision{
				Action:      "refresh",
				TaskID:      curTask.TaskID,
				RefreshType: refType,
				Score:       curTask.Score,
				Reason:      reason,
			}
		}

		// 1) Reserve-last-slot rule (non-last day of event, i.e. !sprint && !doAll):
		//    If this account is currently holding its final task slot (AcceptTaskNum >= MaxTaskNum) with CurProgress == 0,
		//    NEVER work on it — ONLY roll bad tasks or giveup good tasks (>=35pt) to yield to other accounts!
		holdingLastSlot := !sprint && !doAll && pi.MaxTaskNum > 0 && pi.AcceptTaskNum >= pi.MaxTaskNum
		if curTask.CurProgress == 0 && holdingLastSlot {
			isGood35 := curTask.Score >= ecScoreCloneMin && curTask.CompleteType != 501 && curTask.CompleteType != 506 && curTask.CompleteType != 514
			forTV := curTask.Score >= ecScoreMemberMin && tvCanPlant != nil && tvCanPlant[curTask.PlantID]
			forClone35 := isGood35 && curTask.Score < ecScoreMemberMin && (curTask.CompleteType == 512 || (cloneCanPlant != nil && cloneCanPlant[curTask.PlantID]) || (cloneCanPlant == nil && canDo))
			if forTV || forClone35 || (isGood35 && curTask.Score >= ecScoreMemberMin && cloneCanPlant != nil && cloneCanPlant[curTask.PlantID]) {
				if canGiveUp {
					reason := fmt.Sprintf("Chừa lượt cuối · nhả NV %dđ (%s) lên bảng cho acc khác", curTask.Score, curTask.Desc)
					if forTV {
						reason = fmt.Sprintf("Chừa lượt cuối · nhả NV %dđ (%s) gọi Thành viên ngay", curTask.Score, curTask.Desc)
					} else if forClone35 {
						reason = fmt.Sprintf("Chừa lượt cuối · nhả NV %dđ (%s) lên bảng cho Clone", curTask.Score, curTask.Desc)
					}
					return ecDecision{
						Action: "giveup",
						TaskID: curTask.TaskID,
						Score:  curTask.Score,
						CallTV: forTV,
						Reason: reason,
					}
				}
				return ecDecision{Action: "none", Reason: "Chừa lượt cuối · chờ hồi CD bỏ NV để nhả lên bảng"}
			}
			if canRefresh {
				return makeRefresh(" · chừa lượt cuối")
			}
			if canGiveUp {
				return ecDecision{
					Action: "giveup",
					TaskID: curTask.TaskID,
					Score:  curTask.Score,
					Reason: fmt.Sprintf("Chừa lượt cuối (hết roll) · nhả NV %dđ (%s)", curTask.Score, curTask.Desc),
				}
			}
			return ecDecision{Action: "none", Reason: "Chừa lượt cuối · chờ hồi CD bỏ NV"}
		}

		// 2) Handling unstarted curTask (CurProgress == 0):
		//    In doAll mode for this role, if this account CAN do curTask (plant/herb/512, excluding 501/506/514),
		//    skip yielding/rolling and go straight to step 4 (work on it immediately, even if <35pt!).
		if curTask.CurProgress == 0 && !(doAll && canDo) {
			if isClone && curTask.Score >= ecScoreMemberMin {
				forTV := tvCanPlant != nil && tvCanPlant[curTask.PlantID]
				if forTV {
					if canGiveUp {
						return ecDecision{
							Action: "giveup",
							TaskID: curTask.TaskID,
							Score:  curTask.Score,
							CallTV: true,
							Reason: fmt.Sprintf("Clone nhả NV %dđ (%s) lên bảng · gọi Thành viên làm ngay", curTask.Score, curTask.Desc),
						}
					}
					return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV để nhả 50đ cho Thành viên"}
				}
				if !canDo || tvCanPlant == nil {
					if canRefresh {
						return makeRefresh(" · không TV nào làm được 50đ")
					}
					if canGiveUp {
						return ecDecision{
							Action: "giveup",
							TaskID: curTask.TaskID,
							Score:  curTask.Score,
							Reason: fmt.Sprintf("Hết lượt đổi · nhả NV %dđ (%s) lên bảng (không ai mở cây)", curTask.Score, curTask.Desc),
						}
					}
					return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV 50đ (hết lượt đổi)"}
				}
			}
			if !isClone && curTask.Score >= ecScoreMemberMin && !canDo {
				otherTVHas := tvCanPlant == nil || tvCanPlant[curTask.PlantID]
				if otherTVHas {
					if canGiveUp {
						return ecDecision{
							Action: "giveup",
							TaskID: curTask.TaskID,
							Score:  curTask.Score,
							CallTV: true,
							Reason: fmt.Sprintf("Thành viên nhả NV %dđ (%s) · gọi Thành viên khác làm ngay", curTask.Score, curTask.Desc),
						}
					}
					return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV để nhả 50đ cho Thành viên khác"}
				}
				if canRefresh {
					return makeRefresh(" · không Thành viên nào có cây 50đ này")
				}
				if canGiveUp {
					return ecDecision{
						Action: "giveup",
						TaskID: curTask.TaskID,
						Score:  curTask.Score,
						Reason: fmt.Sprintf("Hết lượt đổi · nhả NV %dđ (%s) lên bảng (không TV nào mở cây)", curTask.Score, curTask.Desc),
					}
				}
				return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV 50đ (hết lượt đổi)"}
			}
			if !isClone && curTask.Score >= ecScoreCloneMin && curTask.Score < ecScoreMemberMin && curTask.CompleteType != 501 && curTask.CompleteType != 506 && curTask.CompleteType != 514 && !sprint && !policy.TVAllow35 {
				forClone := curTask.CompleteType == 512 || cloneCanPlant == nil || cloneCanPlant[curTask.PlantID]
				if forClone {
					if canGiveUp {
						return ecDecision{
							Action: "giveup",
							TaskID: curTask.TaskID,
							Score:  curTask.Score,
							Reason: fmt.Sprintf("Thành viên nhả NV %dđ (%s) lên bảng cho Clone", curTask.Score, curTask.Desc),
						}
					}
					return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV để nhả 35đ cho Clone"}
				}
				if canRefresh {
					return makeRefresh(" · không Clone nào có cây 35đ này")
				}
				if canGiveUp {
					return ecDecision{
						Action: "giveup",
						TaskID: curTask.TaskID,
						Score:  curTask.Score,
						Reason: fmt.Sprintf("Hết lượt đổi · nhả NV %dđ (%s) lên bảng", curTask.Score, curTask.Desc),
					}
				}
				return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV 35đ (hết lượt đổi)"}
			}
			if !canDo && curTask.Score >= ecScoreCloneMin && curTask.CompleteType != 501 && curTask.CompleteType != 506 && curTask.CompleteType != 514 {
				// If this is a 35..49pt task that another Clone in the guild CAN do (Chợ 512 or unlocked plant),
				// IMMEDIATELY yield (giveup) it back to the board for that Clone instead of rerolling & destroying it!
				if curTask.Score < ecScoreMemberMin && (curTask.CompleteType == 512 || (cloneCanPlant != nil && cloneCanPlant[curTask.PlantID]) || (!isClone && cloneCanPlant == nil)) {
					if canGiveUp {
						who := "Thành viên"
						if isClone {
							who = "Clone"
						}
						return ecDecision{
							Action: "giveup",
							TaskID: curTask.TaskID,
							Score:  curTask.Score,
							Reason: fmt.Sprintf("%s nhả NV %dđ (%s) lên bảng cho Clone khác làm", who, curTask.Score, curTask.Desc),
						}
					}
					return ecDecision{Action: "none", Reason: "Đang chờ hồi CD bỏ NV để nhả 35đ cho Clone khác"}
				}
				if canRefresh {
					return makeRefresh(" · chưa mở cây")
				}
				if canGiveUp {
					return ecDecision{
						Action: "giveup",
						TaskID: curTask.TaskID,
						Score:  curTask.Score,
						Reason: fmt.Sprintf("Nhả NV %dđ (%s) lên bảng (acc chưa mở cây)", curTask.Score, curTask.Desc),
					}
				}
			}
		}

		// 3) Refresh bad curTask (<35pt when !doAll, or 501/506/514, or un-doable in doAll) via free (0) then gem Bậc Tiên (3).
		isBadCur := (!doAll && curTask.Score < ecScoreCloneMin) || curTask.CompleteType == 501 || curTask.CompleteType == 506 || curTask.CompleteType == 514 || (doAll && !canDo)
		if curTask.CurProgress == 0 && isBadCur {
			if canRefresh {
				return makeRefresh("")
			}
			if canGiveUp {
				return ecDecision{
					Action: "giveup",
					TaskID: curTask.TaskID,
					Score:  curTask.Score,
					Reason: fmt.Sprintf("Hết lượt đổi · bỏ NV %dđ (%s)", curTask.Score, curTask.Desc),
				}
			}
		}

		// 3) Work on our valid active curTask!
		if canDo {
			if curTask.IsPlant && curTask.PlantID > 0 && policy.AutoPlant {
				return ecDecision{
					Action:      "work",
					TaskID:      curTask.TaskID,
					PlantID:     curTask.PlantID,
					CompleteTyp: curTask.CompleteType,
					Score:       curTask.Score,
					Reason:      fmt.Sprintf("Hái & trồng %s cho NV %dđ", curTask.PlantName, curTask.Score),
				}
			}
			if policy.AutoWork35 && (curTask.CompleteType == 506 || curTask.CompleteType == 512) {
				return ecDecision{
					Action:      "work",
					TaskID:      curTask.TaskID,
					CompleteTyp: curTask.CompleteType,
					Score:       curTask.Score,
					Reason:      fmt.Sprintf("Tự làm NV %dđ (%s)", curTask.Score, curTask.Desc),
				}
			}
		}
		return ecDecision{Action: "none"}
	}

	hasQuota := pi.MaxTaskNum == 0 || pi.AcceptTaskNum < pi.MaxTaskNum
	// Reserve the very last task slot for the final day (Sunday sprint), unless doAll is enabled for this role:
	// on non-last days, when only 1 slot remains (AcceptTaskNum == MaxTaskNum-1),
	// accounts MUST NOT accept a task to work/complete — only accept_roll to roll & yield!
	onLastSlot := !sprint && !doAll && pi.MaxTaskNum > 0 && pi.AcceptTaskNum >= pi.MaxTaskNum-1
	canTakeToWork := hasQuota && !onLastSlot

	findLowestLow := func(requireAcceptable bool) *ecTaskInfo {
		var best *ecTaskInfo
		for i := range board {
			t := &board[i]
			if t.TaskID <= 0 || t.State != "available" || reserved[t.TaskID] {
				continue
			}
			// STRICT RULE #2: ONLY touch tasks < 35 points for delete/roll! Never delete >= 35pt!
			if t.Score <= 0 || t.Score >= ecScoreCloneMin {
				continue
			}
			if requireAcceptable && !ecCanAcceptForRoll(*t, canPlant, canMake) {
				continue
			}
			if best == nil {
				best = t
				continue
			}
			// When accepting to roll, prefer non-plant <35pt tasks first (never hits 35804), then lowest score.
			if requireAcceptable && !t.IsPlant && best.IsPlant {
				best = t
				continue
			}
			if requireAcceptable && t.IsPlant && !best.IsPlant {
				continue
			}
			if t.Score < best.Score || (t.Score == best.Score && t.SlotID < best.SlotID) {
				best = t
			}
		}
		return best
	}

	// Scarcity-aware task picker:
	// - For Clone: STRICTLY prioritizes 512 (Mua 5 lần tại Chợ Tiên Tài, 35đ) first!
	// - Otherwise: highest score -> rarest plant -> slotId.
	// - NEVER picks any plant task that this account cannot plant (ecCanDoTask).
	rarity := func(t *ecTaskInfo) int {
		if !t.IsPlant || t.PlantID <= 0 || len(plantFreq) == 0 {
			return 9999
		}
		if n := plantFreq[t.PlantID]; n > 0 {
			return n
		}
		return 9999
	}

	findAccept := func(minScore, maxScore int, preferMarket512 bool) *ecTaskInfo {
		var best *ecTaskInfo
		for i := range board {
			t := &board[i]
			if t.TaskID <= 0 || t.State != "available" || reserved[t.TaskID] {
				continue
			}
			if t.Score < minScore || (maxScore > 0 && t.Score >= maxScore) {
				continue
			}
			if !ecCanDoForRole(isClone, *t, canPlant, canMake) {
				continue
			}
			if best == nil {
				best = t
				continue
			}
			if preferMarket512 {
				tm, bm := t.CompleteType == 512, best.CompleteType == 512
				if tm != bm {
					if tm {
						best = t
					}
					continue
				}
			}
			if t.Score != best.Score {
				if t.Score > best.Score {
					best = t
				}
				continue
			}
			rt, rb := rarity(t), rarity(best)
			if rt != rb {
				if rt < rb {
					best = t
				}
				continue
			}
			if t.SlotID < best.SlotID {
				best = t
			}
		}
		return best
	}

	if isClone {
		// DoAllClone mode: immediately take ANY doable task (512 -> 35..49pt -> 50pt if no TV has it -> <35pt 28/20pt),
		// still skipping 501/506/514!
		if doAll && canTakeToWork {
			if mkt := findAccept(ecScoreCloneMin, ecScoreMemberMin, true); mkt != nil && mkt.CompleteType == 512 {
				return ecDecision{
					Action:      "accept",
					TaskID:      mkt.TaskID,
					CompleteTyp: mkt.CompleteType,
					Score:       mkt.Score,
					Reason:      fmt.Sprintf("Làm hết NV · Clone nhận Chợ Tiên Tài %dđ (%s)", mkt.Score, mkt.Desc),
				}
			}
			if pick := findAccept(ecScoreCloneMin, ecScoreMemberMin, true); pick != nil {
				return ecDecision{
					Action:      "accept",
					TaskID:      pick.TaskID,
					PlantID:     pick.PlantID,
					CompleteTyp: pick.CompleteType,
					Score:       pick.Score,
					Reason:      fmt.Sprintf("Làm hết NV · Clone nhận NV %dđ (%s)", pick.Score, pick.Desc),
				}
			}
			if pick50 := findAccept(ecScoreMemberMin, 0, false); pick50 != nil && (tvCanPlant == nil || !tvCanPlant[pick50.PlantID]) {
				return ecDecision{
					Action:      "accept",
					TaskID:      pick50.TaskID,
					PlantID:     pick50.PlantID,
					CompleteTyp: pick50.CompleteType,
					Score:       pick50.Score,
					Reason:      fmt.Sprintf("Làm hết NV · Clone nhận NV %dđ (%s)", pick50.Score, pick50.Desc),
				}
			}
			if pickLow := findAccept(1, ecScoreCloneMin, false); pickLow != nil {
				return ecDecision{
					Action:      "accept",
					TaskID:      pickLow.TaskID,
					PlantID:     pickLow.PlantID,
					CompleteTyp: pickLow.CompleteType,
					Score:       pickLow.Score,
					Reason:      fmt.Sprintf("Làm hết NV · Clone nhận NV %dđ (%s)", pickLow.Score, pickLow.Desc),
				}
			}
		}
		// Clone priority 1: IMMEDIATELY grab 35pt "Mua 5 lần tại Chợ Tiên Tài" (512) if available!
		if canTakeToWork {
			if mkt := findAccept(ecScoreCloneMin, ecScoreMemberMin, true); mkt != nil && mkt.CompleteType == 512 {
				return ecDecision{
					Action:      "accept",
					TaskID:      mkt.TaskID,
					CompleteTyp: mkt.CompleteType,
					Score:       mkt.Score,
					Reason:      fmt.Sprintf("Clone ưu tiên nhận NV Chợ Tiên Tài %dđ (%s)", mkt.Score, mkt.Desc),
				}
			}
			// If a 50pt task exists on board that NO Thành viên in the guild can plant, and THIS clone CAN plant it -> take it!
			if tvCanPlant != nil {
				if pick50 := findAccept(ecScoreMemberMin, 0, false); pick50 != nil && !tvCanPlant[pick50.PlantID] {
					return ecDecision{
						Action:      "accept",
						TaskID:      pick50.TaskID,
						PlantID:     pick50.PlantID,
						CompleteTyp: pick50.CompleteType,
						Score:       pick50.Score,
						Reason:      fmt.Sprintf("Clone nhận NV %dđ (%s · không TV nào có cây này)", pick50.Score, pick50.Desc),
					}
				}
			}
		}
		// Clone priority 2: while this clone still has roll attempts, accept a <35pt task and roll Bậc Tiên (≥35pt).
		// (Leader/deputy will NOT delete <35pt until ALL online clones in the guild are out of rolls!)
		if hasQuota && canRefresh {
			rollLabel := fmt.Sprintf("roll miễn phí (%d/%d)", pi.RefreshTimes+1, ecFreeRefreshLimit)
			if refType == ecRefreshType35Up {
				rollLabel = "roll Bậc Tiên (≥35đ)"
			}
			if low := findLowestLow(true); low != nil {
				return ecDecision{
					Action:      "accept_roll",
					TaskID:      low.TaskID,
					RefreshType: refType,
					Score:       low.Score,
					Reason:      fmt.Sprintf("Clone nhận NV %dđ để %s", low.Score, rollLabel),
				}
			}
		}
		// Clone priority 3: take other doable 35..49pt tasks (ONLY plants in canPlant; NEVER 501/506/514; NEVER >=50pt!).
		if canTakeToWork {
			if pick := findAccept(ecScoreCloneMin, ecScoreMemberMin, true); pick != nil {
				return ecDecision{
					Action:      "accept",
					TaskID:      pick.TaskID,
					PlantID:     pick.PlantID,
					CompleteTyp: pick.CompleteType,
					Score:       pick.Score,
					Reason:      fmt.Sprintf("Clone nhận NV %dđ (%s)", pick.Score, pick.Desc),
				}
			}
		}
		// Clone priority 4: if no <35pt and no doable 35pt left, accept ANY remaining dead/unplayable task
		// (501 nâng cấp cây, 506 15 đơn Dược Tiên, 514 hái Đan Hữu, dead 35pt no Clone can plant,
		// or dead 50pt no TV/Clone can plant) to roll into a playable task!
		// Never roll away a playable 50pt for TV, 512 Chợ Tiên Tài, or a playable 35pt for another Clone.
		if hasQuota && canRefresh {
			rollLabel := fmt.Sprintf("roll miễn phí (%d/%d)", pi.RefreshTimes+1, ecFreeRefreshLimit)
			if refType == ecRefreshType35Up {
				rollLabel = "roll Bậc Tiên (≥35đ)"
			}
			var anyPick *ecTaskInfo
			for i := range board {
				t := &board[i]
				if t.TaskID <= 0 || t.State != "available" || reserved[t.TaskID] {
					continue
				}
				if t.Score >= ecScoreMemberMin && (tvCanPlant == nil || tvCanPlant[t.PlantID]) {
					continue
				}
				if t.Score >= ecScoreCloneMin && t.Score < ecScoreMemberMin && t.CompleteType != 501 && t.CompleteType != 506 && t.CompleteType != 514 {
					if t.CompleteType == 512 || (cloneCanPlant != nil && cloneCanPlant[t.PlantID]) || ecCanDoForRole(true, *t, canPlant, canMake) {
						continue
					}
				}
				if !ecCanAcceptForRoll(*t, canPlant, canMake) {
					continue
				}
				if anyPick == nil || t.Score < anyPick.Score || (t.Score == anyPick.Score && t.SlotID < anyPick.SlotID) {
					anyPick = t
				}
			}
			if anyPick != nil {
				return ecDecision{
					Action:      "accept_roll",
					TaskID:      anyPick.TaskID,
					RefreshType: refType,
					Score:       anyPick.Score,
					Reason:      fmt.Sprintf("Clone nhận NV %dđ để %s", anyPick.Score, rollLabel),
				}
			}
		}
		// Clone priority 5: ONLY when all clones are out of rolls (canDelete gated by caller), delete <35pt slots.
		if canDelete {
			if low := findLowestLow(false); low != nil {
				return ecDecision{
					Action: "delete",
					TaskID: low.TaskID,
					Score:  low.Score,
					Reason: fmt.Sprintf("Hết lượt roll toàn bang · xóa NV %dđ", low.Score),
				}
			}
		}
	} else {
		// Thành viên priority 1: take >=50pt tasks that this member CAN plant (rarest plant first!).
		if canTakeToWork {
			if pick := findAccept(ecScoreMemberMin, 0, false); pick != nil {
				return ecDecision{
					Action:      "accept",
					TaskID:      pick.TaskID,
					PlantID:     pick.PlantID,
					CompleteTyp: pick.CompleteType,
					Score:       pick.Score,
					Reason:      fmt.Sprintf("Thành viên nhận NV %dđ (%s)", pick.Score, pick.Desc),
				}
			}
			// DoAllTV mode: immediately take any doable 35..49pt (plant/512) then <35pt (28/20pt) task!
			if doAll {
				if pick35 := findAccept(ecScoreCloneMin, ecScoreMemberMin, false); pick35 != nil {
					return ecDecision{
						Action:      "accept",
						TaskID:      pick35.TaskID,
						PlantID:     pick35.PlantID,
						CompleteTyp: pick35.CompleteType,
						Score:       pick35.Score,
						Reason:      fmt.Sprintf("Làm hết NV · Thành viên nhận NV %dđ (%s)", pick35.Score, pick35.Desc),
					}
				}
				if pickLow := findAccept(1, ecScoreCloneMin, false); pickLow != nil {
					return ecDecision{
						Action:      "accept",
						TaskID:      pickLow.TaskID,
						PlantID:     pickLow.PlantID,
						CompleteTyp: pickLow.CompleteType,
						Score:       pickLow.Score,
						Reason:      fmt.Sprintf("Làm hết NV · Thành viên nhận NV %dđ (%s)", pickLow.Score, pickLow.Desc),
					}
				}
			}
		}
		// Thành viên priority 2: roll <35pt tasks (free 0 for first 3, then gem Bậc Tiên 3 up to 20).
		if hasQuota && canRefresh {
			if low := findLowestLow(true); low != nil {
				label := fmt.Sprintf("roll miễn phí (%d/%d)", pi.RefreshTimes+1, ecFreeRefreshLimit)
				if refType == ecRefreshType35Up {
					label = "roll Bậc Tiên (≥35đ)"
				}
				if onLastSlot {
					label += " · chừa lượt cuối"
				}
				return ecDecision{
					Action:      "accept_roll",
					TaskID:      low.TaskID,
					RefreshType: refType,
					Score:       low.Score,
					Reason:      fmt.Sprintf("Thành viên nhận NV %dđ để %s", low.Score, label),
				}
			}
		}
		// Thành viên priority 3: take doable 35pt tasks when allowed or during Sunday sprint (506 is skipped for all roles).
		if (policy.TVAllow35 || (sprint && policy.WeekendSprint)) && canTakeToWork {
			if pick := findAccept(ecScoreCloneMin, ecScoreMemberMin, false); pick != nil {
				return ecDecision{
					Action:      "accept",
					TaskID:      pick.TaskID,
					PlantID:     pick.PlantID,
					CompleteTyp: pick.CompleteType,
					Score:       pick.Score,
					Reason:      fmt.Sprintf("Thành viên nhận NV %dđ (%s)", pick.Score, pick.Desc),
				}
			}
		}
		// Thành viên priority 4: if still have rolls left (up to 20), accept_roll any remaining bad/unplayable task
		// (501/506/514, or dead 35pt no Clone can plant, or dead 50pt no TV can plant) — NEVER touching playable 50pt for TV,
		// 512 Chợ Tiên Tài, or playable 35pt for Clone!
		if hasQuota && canRefresh {
			rollLabel := fmt.Sprintf("roll miễn phí (%d/%d)", pi.RefreshTimes+1, ecFreeRefreshLimit)
			if refType == ecRefreshType35Up {
				rollLabel = "roll Bậc Tiên (≥35đ)"
			}
			if onLastSlot {
				rollLabel += " · chừa lượt cuối"
			}
			var anyPick *ecTaskInfo
			for i := range board {
				tk := &board[i]
				if tk.TaskID <= 0 || tk.State != "available" || reserved[tk.TaskID] {
					continue
				}
				if tk.Score >= ecScoreMemberMin && (tvCanPlant == nil || tvCanPlant[tk.PlantID] || ecCanDoTask(*tk, canPlant, canMake)) {
					continue
				}
				if tk.Score >= ecScoreCloneMin && tk.Score < ecScoreMemberMin && tk.CompleteType != 501 && tk.CompleteType != 506 && tk.CompleteType != 514 {
					if tk.CompleteType == 512 || cloneCanPlant == nil || cloneCanPlant[tk.PlantID] {
						continue
					}
					if (policy.TVAllow35 || sprint) && ecCanDoTask(*tk, canPlant, canMake) {
						continue
					}
				}
				if !ecCanAcceptForRoll(*tk, canPlant, canMake) {
					continue
				}
				if anyPick == nil || tk.Score < anyPick.Score || (tk.Score == anyPick.Score && tk.SlotID < anyPick.SlotID) {
					anyPick = tk
				}
			}
			if anyPick != nil {
				return ecDecision{
					Action:      "accept_roll",
					TaskID:      anyPick.TaskID,
					RefreshType: refType,
					Score:       anyPick.Score,
					Reason:      fmt.Sprintf("Thành viên nhận NV %dđ để %s", anyPick.Score, rollLabel),
				}
			}
		}
		if canDelete {
			if low := findLowestLow(false); low != nil {
				return ecDecision{
					Action: "delete",
					TaskID: low.TaskID,
					Score:  low.Score,
					Reason: fmt.Sprintf("Hết lượt roll toàn bang · xóa NV %dđ", low.Score),
				}
			}
		}
	}

	return ecDecision{Action: "none"}
}

// ecActivePlantTasks tracks UID -> target grassID while an account holds an active Thi Đấu Bang plant task,
// so player_elixir.go's autoDanGioi loop does not plant unrelated trees over those plots.
var ecActivePlantTasks sync.Map

func ecSetActivePlantTask(uid uint64, grassID int32) {
	if uid == 0 {
		return
	}
	if grassID > 0 {
		ecActivePlantTasks.Store(uid, grassID)
	} else {
		ecActivePlantTasks.Delete(uid)
	}
}

func ecHasActivePlantTask(uid uint64) bool {
	if uid == 0 {
		return false
	}
	v, ok := ecActivePlantTasks.Load(uid)
	return ok && v.(int32) > 0
}

var (
	ecPlantCooldown   sync.Map // uint64(UID) -> time.Time (60s backoff on Mã 30 rate limit)
	ecShop163Cooldown sync.Map // uint64(UID) -> time.Time (10m backoff on Mã 101 out of Xu Đan Giới)
)

// ecWorkPlantTask:
//  1. Harvests ALL ripe plots (235506) first so nothing ripe is wasted.
//  2. Clears unrelated trees (235537, grassId != target) so the account can IMMEDIATELY plant
//     the Thi Đấu Bang task tree instead of waiting hours for old multi-round trees to expire.
//  3. Plants grassID on all empty/cleared plots via tmRequest(235504) and counts ONLY echo-verified plants.
func ecWorkPlantTask(p *EventPlayer, grassID int32) (harvested, planted int, err error) {
	if p == nil || grassID <= 0 {
		return 0, 0, nil
	}
	if v, ok := ecPlantCooldown.Load(p.UID); ok {
		if until, ok2 := v.(time.Time); ok2 && time.Now().Before(until) {
			return 0, 0, nil
		}
	}
	body, err := pb.Marshal(&proto.ElixirEnterHomeReq{PlayerId: pb.Int64(int64(p.UID))})
	if err != nil {
		return 0, 0, err
	}
	fields, err := p.tmRequest(ecCmdElixirEnterHome, body, "")
	if err != nil {
		if strings.Contains(err.Error(), "Mã 30") {
			ecPlantCooldown.Store(p.UID, time.Now().Add(60*time.Second))
			log.Printf("[%s] [EC-Plant] server rate-limit Mã 30 -> tạm nghỉ trồng 60s", p.Username)
			return 0, 0, nil
		}
		return 0, 0, err
	}
	var ripeLots, wrongLots, emptyLots []int32
	for _, f := range fields {
		if f.n != 3 || len(f.b) == 0 {
			continue
		}
		var land proto.ElixirLandInfo
		if pb.Unmarshal(f.b, &land) != nil || land.GetLandId() <= 0 {
			continue
		}
		gid := land.GetGrassId()
		if gid > 0 && land.GetCanAwardRound() > 0 {
			ripeLots = append(ripeLots, land.GetLandId())
		}
		if gid > 0 && gid != grassID {
			wrongLots = append(wrongLots, land.GetLandId())
		}
		if land.GetState() == 0 && gid == 0 {
			emptyLots = append(emptyLots, land.GetLandId())
		}
	}
	for _, lot := range ripeLots {
		gb, _ := pb.Marshal(&proto.ElixirGetGrassReq{LandId: []int32{lot}})
		if _, gerr := p.tmRequest(ecCmdElixirGetGrass, gb, ""); gerr == nil {
			harvested++
			emptyLots = append(emptyLots, lot)
		} else if strings.Contains(gerr.Error(), "Mã 30") {
			ecPlantCooldown.Store(p.UID, time.Now().Add(60*time.Second))
			return harvested, planted, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	// Clear unrelated growing/multi-round trees in small batches so task grass can be planted immediately.
	for i := 0; i < len(wrongLots); i += 12 {
		end := i + 12
		if end > len(wrongLots) {
			end = len(wrongLots)
		}
		batch := wrongLots[i:end]
		db, _ := pb.Marshal(&proto.ElixirDelPlantGrassReq{LandId: batch, OneKey: pb.Bool(false)})
		if _, derr := p.tmRequest(ecCmdElixirDelPlant, db, ""); derr == nil {
			emptyLots = append(emptyLots, batch...)
		} else if strings.Contains(derr.Error(), "Mã 30") {
			ecPlantCooldown.Store(p.UID, time.Now().Add(60*time.Second))
			return harvested, planted, nil
		}
		time.Sleep(220 * time.Millisecond)
	}
	seen := map[int32]bool{}
	for _, lot := range emptyLots {
		if seen[lot] {
			continue
		}
		seen[lot] = true
		pbBody, _ := pb.Marshal(&proto.ElixirPlantGrassReq{
			GrassInfo:    []*proto.ElixirPlantGrassInfo{{LandId: pb.Int32(lot), GrassId: pb.Int32(grassID)}},
			IsPlantElves: pb.Bool(true),
			OneKey:       pb.Bool(false),
		})
		if pf, perr := p.tmRequest(ecCmdElixirPlant, pbBody, ""); perr == nil {
			echoed := false
			for _, f := range pf {
				if f.n == 2 && len(f.b) > 0 {
					echoed = true
					break
				}
			}
			if echoed {
				planted++
			}
		} else if strings.Contains(perr.Error(), "Mã 30") {
			ecPlantCooldown.Store(p.UID, time.Now().Add(60*time.Second))
			return harvested, planted, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return harvested, planted, nil
}

// ecWorkOrderTask submits fulfillable Dược Tiên orders (task 506) via 235515.
func ecWorkOrderTask(p *EventPlayer, maxDo int) (int, error) {
	if p == nil {
		return 0, nil
	}
	body, _ := pb.Marshal(&proto.ElixirEnterHomeReq{PlayerId: pb.Int64(int64(p.UID))})
	fields, err := p.tmRequest(ecCmdElixirEnterHome, body, "")
	if err != nil {
		return 0, err
	}
	// Re-assemble raw ElixirEnterHomeResp bytes? Faster: parse fields directly!
	bag := map[int32]int32{}
	var orderInfo proto.ElixirOrderInfo
	hasOrder := false
	for _, f := range fields {
		if f.n == 2 && len(f.b) > 0 {
			var ui proto.ElixirUserInfo
			if pb.Unmarshal(f.b, &ui) == nil {
				for _, g := range ui.GetGrassInfos() {
					if g.GetGrassId() > 0 {
						bag[g.GetGrassId()] = g.GetNum()
					}
				}
			}
		} else if f.n == 4 && len(f.b) > 0 {
			// ElixirEnterHomeResp.orderInfo is field 4!
			if pb.Unmarshal(f.b, &orderInfo) == nil {
				hasOrder = true
			}
		}
	}
	if !hasOrder {
		// Fallback: query 235538 S_ELIXIR_GET_ORDER_INFO (orderInfo = field 2).
		if oFields, oerr := p.tmRequest(ecCmdElixirGetOrder, nil, ""); oerr == nil {
			for _, f := range oFields {
				if f.n == 2 && len(f.b) > 0 && pb.Unmarshal(f.b, &orderInfo) == nil {
					hasOrder = true
					break
				}
			}
		}
	}
	if !hasOrder {
		return 0, nil
	}
	if maxDo <= 0 || maxDo > 5 {
		maxDo = 5
	}
	orders := orderInfo.GetDestinyOrderInfos()
	submitted := 0
	for idx := len(orders) - 1; idx >= 0; idx-- {
		if submitted >= maxDo {
			break
		}
		ord := orders[idx]
		if ord == nil {
			continue
		}
		need := map[int32]int32{}
		for _, g := range ord.GetGrassInfos() {
			need[g.GetGrassId()] += g.GetNum()
		}
		if len(need) == 0 {
			continue
		}
		ok := true
		for gid, cnt := range need {
			if bag[gid] < cnt {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		reqBody, _ := pb.Marshal(&proto.ElixirPushOrderReq{Type: pb.Int32(1), Index: pb.Int32(int32(idx))})
		if _, err := p.tmRequest(ecCmdElixirPushOrder, reqBody, ""); err == nil {
			for gid, cnt := range need {
				bag[gid] -= cnt
			}
			submitted++
		}
		time.Sleep(150 * time.Millisecond)
	}
	// If no order could be submitted, pick the grass with the largest deficit from the closest order and plant it!
	if submitted == 0 {
		var bestGrass int32
		bestDeficit := int32(0)
		for _, ord := range orders {
			if ord == nil {
				continue
			}
			for _, g := range ord.GetGrassInfos() {
				gid := g.GetGrassId()
				if gid <= 0 || g.GetNum() <= 0 {
					continue
				}
				if _, unlocked := bag[gid]; !unlocked {
					continue
				}
				def := g.GetNum() - bag[gid]
				if def > bestDeficit {
					bestDeficit = def
					bestGrass = gid
				}
			}
		}
		if bestGrass > 0 {
			ecSetActivePlantTask(p.UID, bestGrass)
			_, _, _ = ecWorkPlantTask(p, bestGrass)
		}
	}
	return submitted, nil
}

type ecMarketListing struct {
	PlayerID int64
	Index    int32
	Price    int64
}

// ecShop163Items are the 4 daily items in Chợ Tiên Tài (GameShopDB shopType=163,
// costs 4000 ELIXIR_GOLD_ITEMID=100302 each, daily limit 20 each = 80/day, zero gems).
var ecShop163Items = []int32{1630000001, 1630000002, 1630000003, 1630000004}

func ecIsShop163Blocked(uid uint64) bool {
	if v, ok := ecShop163Cooldown.Load(uid); ok {
		if until, ok2 := v.(time.Time); ok2 && time.Now().Before(until) {
			return true
		}
	}
	return false
}

// ecWorkMarketTask buys from Chợ Tiên Tài (task 512) via S_MALL_BUY_GOODS (20601)
// using shopType=163 (Xu Đan Giới 100302, no Tiên Ngọc). Returns a non-nil error
// whenever fewer than maxBuy items could be bought so callers (clones) can release
// the 512 task back to the guild board for another clone instead of holding it stuck.
func ecWorkMarketTask(p *EventPlayer, maxBuy int) (int, error) {
	if p == nil {
		return 0, nil
	}
	if ecIsShop163Blocked(p.UID) {
		return 0, fmt.Errorf("chợ tiên tài đang tạm nghỉ (hết xu/hết lượt)")
	}
	if maxBuy <= 0 || maxBuy > 5 {
		maxBuy = 5
	}
	// Primary: Chợ Tiên Tài NPC shop (shopType=163, 1 unit per request so each buy counts as 1 time).
	bought := 0
	var lastShopErr error
	outOfGold := false
	for _, mallID := range ecShop163Items {
		for bought < maxBuy {
			if _, err := p.tmRequest(ecCmdMallBuyGoods, wsReqMallBuyGoods(mallID, 1), ""); err == nil {
				bought++
				time.Sleep(150 * time.Millisecond)
			} else {
				if lastShopErr == nil || lastShopErr.Error() == "Đang chờ máy chủ" {
					lastShopErr = err
				}
				if strings.Contains(err.Error(), "Mã 101") {
					outOfGold = true
					break
				}
				time.Sleep(120 * time.Millisecond)
				// Limit reached on this item; try next item.
				break
			}
		}
		if bought >= maxBuy || outOfGold {
			break
		}
	}
	if bought >= maxBuy {
		ecShop163Cooldown.Delete(p.UID)
		log.Printf("[%s] [EC-Shop163] mua %d/%d lần Chợ Tiên Tài (shopType=163) thành công", p.Username, bought, maxBuy)
		return bought, nil
	}
	if lastShopErr != nil {
		// Anti-spam: backoff 10 minutes on Mã 101 (out of Xu Đan Giới) or Mã 304 / daily limit reached
		ecShop163Cooldown.Store(p.UID, time.Now().Add(10*time.Minute))
		log.Printf("[%s] [EC-Shop163] mua %d/%d, 20601 err=%v -> tạm nghỉ mua chợ 10 phút", p.Username, bought, maxBuy, lastShopErr)
		return bought, lastShopErr
	}
	return bought, nil
}

// ecWorkMarketTaskP2P queries the CN P2P Elixir market (235523 -> 235527).
// Currently returns ret=1 ("Hệ thống chưa mở") on VN servers, so kept unused by default.
func ecWorkMarketTaskP2P(p *EventPlayer, maxBuy int) (int, error) {
	if p == nil {
		return 0, nil
	}
	if maxBuy <= 0 || maxBuy > 5 {
		maxBuy = 5
	}
	// Ensure Elixir session is initialized before querying market listings.
	if homeBody, err := pb.Marshal(&proto.ElixirEnterHomeReq{PlayerId: pb.Int64(int64(p.UID))}); err == nil {
		_, _ = p.tmRequest(ecCmdElixirEnterHome, homeBody, "")
		time.Sleep(120 * time.Millisecond)
	}

	nowMs := time.Now().UnixMilli()
	var seenStalls, seenItems int
	seenStates := map[int32]int{}
	collectListings := func(fields []tmField) []ecMarketListing {
		var out []ecMarketListing
		for _, f := range fields {
			if f.n != 2 || len(f.b) == 0 {
				continue
			}
			seenStalls++
			var sellerID int64
			for _, sf := range tmFields(f.b) {
				if sf.n == 1 && len(sf.b) > 0 {
					for _, pf := range tmFields(sf.b) {
						if pf.n == 1 && pf.b == nil {
							sellerID = pf.i
							break
						}
					}
				}
			}
			if sellerID <= 0 || sellerID == int64(p.UID) {
				continue
			}
			for _, sf := range tmFields(f.b) {
				if sf.n != 2 || len(sf.b) == 0 {
					continue
				}
				seenItems++
				var idx, state, grassID, num int32
				var price, endTime int64
				var hasPwd bool
				var hasIdx bool
				for _, it := range tmFields(sf.b) {
					switch it.n {
					case 1:
						idx = int32(it.i)
						hasIdx = true
					case 2:
						state = int32(it.i)
					case 3:
						grassID = int32(it.i)
					case 4:
						num = int32(it.i)
					case 5:
						price = it.i
					case 6:
						endTime = it.i
					case 8:
						hasPwd = it.i != 0
					}
				}
				seenStates[state]++
				// ElixirSellItemInfo.state: 0=locked, 1=empty/unlocked, 2=selling (skip 0/3/4 and expired listings).
				if endTime > 0 && endTime < 1_000_000_000_000 {
					endTime *= 1000
				}
				expired := endTime > 0 && endTime < nowMs
				if hasIdx && grassID > 0 && num > 0 && state != 0 && state != 3 && state != 4 && !expired && !hasPwd && price > 0 {
					out = append(out, ecMarketListing{PlayerID: sellerID, Index: idx, Price: price})
				}
			}
		}
		return out
	}

	var listings []ecMarketListing
	// Omit optional playerId first for global/public Chợ Tiên Tài listings; fall back to playerId=0 if empty.
	if fields, err := p.tmRequest(ecCmdElixirSellList, nil, ""); err == nil {
		listings = collectListings(fields)
	}
	if len(listings) == 0 {
		if fields, err := p.tmRequest(ecCmdElixirSellList, tmArg(nil, 1, 0), ""); err == nil {
			listings = collectListings(fields)
		}
	}
	// Fallback: query union members (235548) and friends (235518) stalls if global list failed or empty.
	if len(listings) == 0 {
		var candidateIDs []int64
		seenID := map[int64]bool{int64(p.UID): true}
		if uFields, uerr := p.tmRequest(ecCmdElixirUnionList, nil, ""); uerr == nil {
			for _, f := range uFields {
				if f.n != 2 || len(f.b) == 0 {
					continue
				}
				for _, uf := range tmFields(f.b) {
					if uf.n == 1 && len(uf.b) > 0 {
						for _, pf := range tmFields(uf.b) {
							if pf.n == 1 && pf.b == nil && pf.i > 0 && !seenID[pf.i] {
								seenID[pf.i] = true
								candidateIDs = append(candidateIDs, pf.i)
							}
						}
					}
				}
			}
		}
		if fFields, ferr := p.tmRequest(ecCmdElixirFriendList, nil, ""); ferr == nil {
			for _, f := range fFields {
				if f.n != 2 || len(f.b) == 0 {
					continue
				}
				for _, ff := range tmFields(f.b) {
					if ff.n == 1 && ff.b == nil && ff.i > 0 && !seenID[ff.i] {
						seenID[ff.i] = true
						candidateIDs = append(candidateIDs, ff.i)
					}
				}
			}
		}
		for i, fid := range candidateIDs {
			if i >= 25 || len(listings) >= maxBuy {
				break
			}
			if sf, serr := p.tmRequest(ecCmdElixirSellList, tmArg(nil, 1, fid), ""); serr == nil {
				listings = append(listings, collectListings(sf)...)
			}
			time.Sleep(120 * time.Millisecond)
		}
	}
	sort.Slice(listings, func(i, j int) bool { return listings[i].Price < listings[j].Price })
	bought := 0
	var lastBuyErr error
	for _, it := range listings {
		if bought >= maxBuy {
			break
		}
		req := tmArg(tmArg(nil, 1, int64(it.Index)), 2, it.PlayerID)
		if _, err := p.tmRequest(ecCmdElixirBuySell, req, ""); err == nil {
			bought++
		} else {
			lastBuyErr = err
		}
		time.Sleep(180 * time.Millisecond)
	}
	if bought == 0 && (seenStalls > 0 || lastBuyErr != nil) {
		log.Printf("[%s] [EC-Market] stalls=%d items=%d states=%v matched=%d bought=0 err=%v", p.Username, seenStalls, seenItems, seenStates, len(listings), lastBuyErr)
	}
	return bought, nil
}

// ecEncodePushSell encodes ElixirPushGrassSellReq (235524):
//
//	1: grassId, 2: num, 3: price, 4: index, 5: passWord (optional).
func ecEncodePushSell(grassID, num, price, index int32, pwd string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(grassID))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(num))
	b = protowire.AppendTag(b, 3, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(price))
	b = protowire.AppendTag(b, 4, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(index))
	if pwd != "" {
		b = protowire.AppendTag(b, 5, protowire.BytesType)
		b = protowire.AppendString(b, pwd)
	}
	return b
}

// ecEncodeBuySell encodes ElixirBuyGrassSellReq (235527):
//
//	1: index, 2: playerId, 3: passWord (optional).
func ecEncodeBuySell(index int32, playerID int64, pwd string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(index))
	b = protowire.AppendTag(b, 2, protowire.VarintType)
	b = protowire.AppendVarint(b, uint64(playerID))
	if pwd != "" {
		b = protowire.AppendTag(b, 3, protowire.BytesType)
		b = protowire.AppendString(b, pwd)
	}
	return b
}

func (h *ecHub) isSellExhausted(uid uint64, now time.Time) bool {
	day := ecVNDayKey(now)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sellExhaustedDay != day {
		h.sellExhaustedDay = day
		h.sellExhausted = map[uint64]bool{}
		return false
	}
	return h.sellExhausted[uid]
}

func (h *ecHub) markSellExhausted(uid uint64, now time.Time) {
	day := ecVNDayKey(now)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sellExhaustedDay != day {
		h.sellExhaustedDay = day
		h.sellExhausted = map[uint64]bool{}
	}
	h.sellExhausted[uid] = true
}

// ecPeerMarketTrade coordinates online guild clones to list 1 cheap herb via 235524
// (protected by ecPeerMarketPwd) and immediately have buyer purchase it via 235527
// to complete task 512 (Mua 5 lần tại Chợ Tiên Tài). Auto-delists via 235526 if buy fails.
func ecPeerMarketTrade(h *ecHub, unionID int64, buyer *EventPlayer, need int) int {
	if h == nil || buyer == nil || !buyer.Running || unionID <= 0 || need <= 0 {
		return 0
	}
	if need > 5 {
		need = 5
	}
	now := time.Now()
	nowMs := now.UnixMilli()

	h.mu.Lock()
	peers := append([]*EventPlayer(nil), h.guildPeers[unionID]...)
	start := h.peerCursor[unionID]
	h.mu.Unlock()
	if len(peers) == 0 {
		return 0
	}

	bought := 0
	triedSellers := 0
	const maxSellersPerBuyer = 8

	for step := 0; step < len(peers) && bought < need && triedSellers < maxSellersPerBuyer; step++ {
		idxPos := (start + step) % len(peers)
		seller := peers[idxPos]
		if seller == nil || !seller.Running || seller.UID == buyer.UID {
			continue
		}
		if h.isSellExhausted(seller.UID, now) {
			continue
		}
		triedSellers++
		h.mu.Lock()
		h.peerCursor[unionID] = (idxPos + 1) % len(peers)
		h.mu.Unlock()

		// 1) Init seller's Elixir home and read herb inventory.
		homeBody, err := pb.Marshal(&proto.ElixirEnterHomeReq{PlayerId: pb.Int64(int64(seller.UID))})
		if err != nil {
			continue
		}
		hFields, err := seller.tmRequest(ecCmdElixirEnterHome, homeBody, "")
		if err != nil {
			continue
		}
		type herbStock struct {
			id  int32
			num int32
		}
		var stocks []herbStock
		for _, f := range hFields {
			if f.n == 2 && len(f.b) > 0 {
				var ui proto.ElixirUserInfo
				if pb.Unmarshal(f.b, &ui) == nil {
					for _, g := range ui.GetGrassInfos() {
						if g.GetGrassId() > 0 && g.GetNum() >= 1 {
							stocks = append(stocks, herbStock{id: g.GetGrassId(), num: g.GetNum()})
						}
					}
				}
			}
		}
		if len(stocks) == 0 {
			continue
		}
		// Prefer herbs with plenty of stock (>=10) and lowest ID (cheapest common quality).
		sort.Slice(stocks, func(i, j int) bool {
			ai, aj := stocks[i].num >= 10, stocks[j].num >= 10
			if ai != aj {
				return ai && !aj
			}
			return stocks[i].id < stocks[j].id
		})
		chosen := stocks[0]

		time.Sleep(120 * time.Millisecond)

		// 2) Query seller's own stall (235523) for quota, free slots, existing listings, and reference prices.
		sFields, serr := seller.tmRequest(ecCmdElixirSellList, tmArg(nil, 1, int64(seller.UID)), "")
		if serr != nil {
			log.Printf("[%s->%s] [EC-PeerMarket] 235523 err=%v", seller.Username, buyer.Username, serr)
			continue
		}
		var pushNum, pushMax int32
		var freeSlots []int32
		type activeSlot struct {
			idx int32
			pwd string
		}
		var existing []activeSlot
		refPrice := map[int32]int32{}
		for _, f := range sFields {
			switch f.n {
			case 2:
				if len(f.b) == 0 {
					continue
				}
				var ownerID int64
				for _, sf := range tmFields(f.b) {
					if sf.n == 1 && len(sf.b) > 0 {
						for _, pf := range tmFields(sf.b) {
							if pf.n == 1 && pf.b == nil {
								ownerID = pf.i
								break
							}
						}
					}
				}
				if ownerID != 0 && ownerID != int64(seller.UID) {
					continue
				}
				for _, sf := range tmFields(f.b) {
					if sf.n != 2 || len(sf.b) == 0 {
						continue
					}
					var sIdx, state, gID, num int32
					var endTime int64
					var hasIdx, hasPwd bool
					var pwd string
					for _, it := range tmFields(sf.b) {
						switch it.n {
						case 1:
							sIdx = int32(it.i)
							hasIdx = true
						case 2:
							state = int32(it.i)
						case 3:
							gID = int32(it.i)
						case 4:
							num = int32(it.i)
						case 6:
							endTime = it.i
						case 7:
							pwd = string(it.b)
						case 8:
							hasPwd = it.i != 0
						}
					}
					if !hasIdx {
						continue
					}
					if endTime > 0 && endTime < 1_000_000_000_000 {
						endTime *= 1000
					}
					expired := endTime > 0 && endTime < nowMs
					if gID == 0 && (state == 0 || state == 1) {
						freeSlots = append(freeSlots, sIdx)
					} else if gID > 0 && num > 0 && !expired && state != 3 && state != 4 {
						if !hasPwd || pwd == ecPeerMarketPwd {
							existing = append(existing, activeSlot{idx: sIdx, pwd: pwd})
						}
					}
				}
			case 3:
				if len(f.b) > 0 {
					for _, uf := range tmFields(f.b) {
						if uf.n == 1 {
							pushNum = int32(uf.i)
						} else if uf.n == 2 {
							pushMax = int32(uf.i)
						}
					}
				}
			case 4:
				if len(f.b) > 0 {
					var gID, num int32
					var tot int64
					for _, df := range tmFields(f.b) {
						if df.n == 1 {
							gID = int32(df.i)
						} else if df.n == 2 {
							num = int32(df.i)
						} else if df.n == 3 {
							tot = df.i
						}
					}
					if gID > 0 && num > 0 && tot > 0 {
						unit := int32(tot / int64(num))
						if unit <= 0 {
							unit = 1
						}
						refPrice[gID] = unit
					}
				}
			}
		}

		// Buy any already-active listing on this seller's stall first.
		buyerBlocked := false
		for _, ex := range existing {
			if bought >= need {
				break
			}
			if _, berr := buyer.tmRequest(ecCmdElixirBuySell, ecEncodeBuySell(ex.idx, int64(seller.UID), ex.pwd), ""); berr == nil {
				bought++
				log.Printf("[%s->%s] [EC-PeerMarket] mua ô sẵn idx=%d thành công (%d/%d)", seller.Username, buyer.Username, ex.idx, bought, need)
			} else {
				log.Printf("[%s->%s] [EC-PeerMarket] 235527 (sẵn idx=%d) err=%v", seller.Username, buyer.Username, ex.idx, berr)
				buyerBlocked = true
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if bought >= need || buyerBlocked {
			break
		}
		if pushMax > 0 && pushNum >= pushMax {
			h.markSellExhausted(seller.UID, now)
			continue
		}
		if len(freeSlots) == 0 {
			freeSlots = []int32{1, 2, 0}
		}

		// 3) List 1 herb via 235524 and immediately buy via 235527 (up to remaining quota & need).
		// Keep seller's last copy if possible.
		sellable := chosen.num
		if sellable > 1 {
			sellable--
		}
		var priceCands []int32
		addPrice := func(v int32) {
			if v <= 0 {
				return
			}
			for _, x := range priceCands {
				if x == v {
					return
				}
			}
			priceCands = append(priceCands, v)
		}
		addPrice(refPrice[chosen.id])
		addPrice(10)
		addPrice(1)
		addPrice(50)
		addPrice(100)

		pwdCands := []string{ecPeerMarketPwd, ""}

		for bought < need && sellable > 0 && (pushMax == 0 || pushNum < pushMax) {
			listed := false
			var listedIdx int32
			var usedPwd string
			var lastPushErr error
			qty := int32(1)
			for _, slot := range freeSlots {
				for _, pwd := range pwdCands {
					for _, price := range priceCands {
						pf, perr := seller.tmRequest(ecCmdElixirPushSell, ecEncodePushSell(chosen.id, qty, price, slot, pwd), "")
						if perr == nil {
							listed = true
							listedIdx = slot
							usedPwd = pwd
							for _, f := range pf {
								if f.n == 2 && len(f.b) > 0 {
									for _, it := range tmFields(f.b) {
										if it.n == 1 && it.i >= 0 {
											listedIdx = int32(it.i)
											break
										}
									}
								}
							}
							break
						}
						lastPushErr = perr
						time.Sleep(80 * time.Millisecond)
					}
					if listed {
						break
					}
				}
				if listed {
					break
				}
			}
			if !listed {
				log.Printf("[%s->%s] [EC-PeerMarket] 235524 thất bại (grass=%d stock=%d push=%d/%d) err=%v", seller.Username, buyer.Username, chosen.id, chosen.num, pushNum, pushMax, lastPushErr)
				break
			}
			pushNum++
			sellable -= qty
			time.Sleep(150 * time.Millisecond)

			if _, berr := buyer.tmRequest(ecCmdElixirBuySell, ecEncodeBuySell(listedIdx, int64(seller.UID), usedPwd), ""); berr == nil {
				bought++
				log.Printf("[%s->%s] [EC-PeerMarket] bán+mua grass=%d idx=%d thành công (%d/%d)", seller.Username, buyer.Username, chosen.id, listedIdx, bought, need)
			} else {
				log.Printf("[%s->%s] [EC-PeerMarket] 235527 err=%v (gỡ lại ô idx=%d)", seller.Username, buyer.Username, berr, listedIdx)
				// Pull the listing back cleanly so no orphan item sits on the market.
				_, _ = seller.tmRequest(ecCmdElixirDownSell, tmArg(nil, 1, int64(listedIdx)), "")
				buyerBlocked = true
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
		if buyerBlocked {
			break
		}
	}
	return bought
}

// ecWorkFriendHarvestTask harvests Đan Hữu / union friends' ripe plots (task 514) via 235502 -> 235518/235548 -> 235562 -> 235540.
func ecWorkFriendHarvestTask(p *EventPlayer, maxRob int) (int, error) {
	if p == nil {
		return 0, nil
	}
	if maxRob <= 0 || maxRob > 5 {
		maxRob = 5
	}
	if homeBody, err := pb.Marshal(&proto.ElixirEnterHomeReq{PlayerId: pb.Int64(int64(p.UID))}); err == nil {
		_, _ = p.tmRequest(ecCmdElixirEnterHome, homeBody, "")
		time.Sleep(120 * time.Millisecond)
	}
	var targets []int64
	seen := map[int64]bool{int64(p.UID): true}
	if fields, err := p.tmRequest(ecCmdElixirFriendList, nil, ""); err == nil {
		for _, f := range fields {
			if f.n != 2 || len(f.b) == 0 {
				continue
			}
			var fid int64
			var canRob bool
			for _, ff := range tmFields(f.b) {
				if ff.n == 1 && ff.b == nil {
					fid = ff.i
				} else if ff.n == 4 && ff.b == nil {
					canRob = ff.i != 0
				}
			}
			if fid > 0 && canRob && !seen[fid] {
				seen[fid] = true
				targets = append(targets, fid)
			}
		}
	}
	// Also check union members with canRob=true (235548).
	if uFields, err := p.tmRequest(ecCmdElixirUnionList, nil, ""); err == nil {
		for _, f := range uFields {
			if f.n != 2 || len(f.b) == 0 {
				continue
			}
			var fid int64
			var canRob bool
			for _, uf := range tmFields(f.b) {
				if uf.n == 1 && len(uf.b) > 0 {
					for _, pf := range tmFields(uf.b) {
						if pf.n == 1 && pf.b == nil {
							fid = pf.i
						}
					}
				} else if uf.n == 3 && uf.b == nil {
					canRob = uf.i != 0
				}
			}
			if fid > 0 && canRob && !seen[fid] {
				seen[fid] = true
				targets = append(targets, fid)
			}
		}
	}
	robbed := 0
	for _, fid := range targets {
		if robbed >= maxRob {
			break
		}
		otherFields, err := p.tmRequest(ecCmdElixirEnterOther, tmArg(nil, 1, fid), "")
		if err != nil {
			continue
		}
		for _, f := range otherFields {
			if robbed >= maxRob {
				break
			}
			// ElixirEnterOtherHomeResp.lands is field 4!
			if f.n != 4 || len(f.b) == 0 {
				continue
			}
			var land proto.ElixirLandInfo
			if pb.Unmarshal(f.b, &land) == nil && land.GetLandId() > 0 && land.GetCanRob() {
				req := tmArg(tmArg(tmArg(nil, 1, fid), 2, int64(land.GetLandId())), 3, 0)
				if _, rerr := p.tmRequest(ecCmdElixirRobLand, req, ""); rerr == nil {
					robbed++
				}
				time.Sleep(180 * time.Millisecond)
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
	return robbed, nil
}

type ecAccountInfo struct {
	ID       string
	Name     string
	ServerID int
	PDClone  bool
}

func ecSetFromSlice(ids []int32) map[int32]bool {
	m := make(map[int32]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			m[id] = true
		}
	}
	return m
}

func (t *TeleBot) ecFleetMap(owner int64) ([]ecAccountInfo, map[string]*EventPlayer, map[string]ecAccountInfo, error) {
	fleet, err := t.tmFleet(owner, "")
	if err != nil {
		return nil, nil, nil, err
	}
	cloneMap := map[string]bool{}
	pdNameMap := map[string]string{}
	if t.ydb != nil && t.ydb.GetDB() != nil {
		var dbUsers []model.User
		if t.ydb.GetDB().Select("id", "pd_clone", "pd_name").Where("leader_id = ?", fmt.Sprint(owner)).Find(&dbUsers).Error == nil {
			for _, du := range dbUsers {
				cloneMap[du.ID] = du.PDClone
				pdNameMap[du.ID] = du.PDName
			}
		}
	}
	players := map[string]*EventPlayer{}
	users := map[string]ecAccountInfo{}
	var ordered []ecAccountInfo
	for _, f := range fleet {
		ev := f.Ev
		if _, dup := users[ev.ID]; dup {
			continue
		}
		name := strings.TrimSpace(ev.IngameName)
		if name == "" {
			name = strings.TrimSpace(pdNameMap[ev.ID])
		}
		if name == "" {
			name = "TK " + ev.ID
		}
		info := ecAccountInfo{
			ID:       ev.ID,
			Name:     name,
			ServerID: ev.ServerID,
			PDClone:  cloneMap[ev.ID],
		}
		users[ev.ID] = info
		ordered = append(ordered, info)
		if id, err := strconv.ParseInt(ev.ID, 10, 64); err == nil {
			if x, ok := t.session.Load(id); ok {
				players[ev.ID] = tmPlayer(x)
			}
		}
	}
	return ordered, players, users, nil
}

func ecRoleLabel(isClone bool) string {
	if isClone {
		return "clone"
	}
	return "tv"
}

// ecIsUnplayableByGuild returns true if a >=35pt task cannot be done by ANY enabled account in the guild.
//   - 501 (Nâng cấp Linh Thực) is always skipped -> unplayable.
//   - Plant/herb tasks are only marked unplayable AFTER guildSynced == true (1 full cycle synced)
//     so we never accidentally delete a task before all guildmates report their unlocked plants.
func ecIsUnplayableByGuild(t ecTaskInfo, guildCanPlant, guildCanMake map[int32]bool, guildSynced bool) bool {
	if t.CompleteType == 501 || t.CompleteType == 506 || t.CompleteType == 514 {
		return true
	}
	if !guildSynced {
		return false
	}
	if t.IsPlant && t.PlantID > 0 {
		return !guildCanPlant[t.PlantID]
	}
	if t.IsHerb && t.PlantID > 0 {
		return !guildCanMake[t.PlantID]
	}
	return false
}

// ecShouldDeleteDead20to35 returns true for 20đ / 28đ / 35đ tasks that clones & members always skip:
//   - 506 (5/10/15 đơn Dược Tiên), 514 (Thu hoạch Đan Hữu), 501 (Nâng cấp Linh Thực)
//   - Any 20/28/35pt plant/herb task that nobody in the guild can grow/make (after guildSynced).
// Leader / Deputy can sweep-delete these IMMEDIATELY without waiting for clones to exhaust rolls.
func ecShouldDeleteDead20to35(t ecTaskInfo, guildCanPlant, guildCanMake map[int32]bool, guildSynced bool) bool {
	if t.TaskID <= 0 || t.State != "available" || t.Score <= 0 || t.Score >= ecScoreMemberMin {
		return false
	}
	return ecIsUnplayableByGuild(t, guildCanPlant, guildCanMake, guildSynced)
}

// ecShouldDeleteSlot returns true if an available board slot should be deleted via 235807:
//   - Any task with score < 35 (20đ / 28đ) when NOT in DoAllDoable mode
//   - Any task (including <35đ in DoAllDoable mode, 35đ, and optionally 50đ) that nobody in the guild can do (501/506/514 or unplanted after full guild sync).
func ecShouldDeleteSlot(t ecTaskInfo, guildCanPlant, guildCanMake map[int32]bool, guildSynced, deleteDead50 bool, doAllDoableOpt ...bool) bool {
	doAll := len(doAllDoableOpt) > 0 && doAllDoableOpt[0]
	if t.TaskID <= 0 || t.State != "available" || t.Score <= 0 {
		return false
	}
	if t.Score < ecScoreCloneMin && !doAll {
		return true
	}
	if t.Score >= ecScoreMemberMin && !deleteDead50 {
		return false
	}
	return ecIsUnplayableByGuild(t, guildCanPlant, guildCanMake, guildSynced)
}

// ecSweepLowTasks deletes unclaimed slots via 235807 (Bang Chủ / Bang Phó):
//   - When allClonesOutOfRolls==false: deletes ONLY dead 20/28/35pt tasks (501/506/514 + unplantable plants).
//   - When allClonesOutOfRolls==true: also deletes remaining <35pt (unless doAllDoable) and dead 50pt (if deleteDead50).
func ecSweepLowTasks(h *ecHub, ep *EventPlayer, unionID int64, uid string, gc *ecGuildCache, board []ecTaskInfo, guildCanPlant, guildCanMake map[int32]bool, guildSynced, deleteDead50, doAllDoable, allClonesOutOfRolls bool) (int, []ecTaskInfo, bool) {
	deleted := 0
	latest := board
	for i := range board {
		t := board[i]
		shouldDel := false
		if allClonesOutOfRolls {
			shouldDel = ecShouldDeleteSlot(t, guildCanPlant, guildCanMake, guildSynced, deleteDead50, doAllDoable)
		} else {
			shouldDel = ecShouldDeleteDead20to35(t, guildCanPlant, guildCanMake, guildSynced)
		}
		if !shouldDel {
			continue
		}
		h.mu.Lock()
		if exp, ok := gc.Reserved[t.TaskID]; ok && time.Now().Before(exp) {
			h.mu.Unlock()
			continue
		}
		gc.Reserved[t.TaskID] = time.Now().Add(8 * time.Second)
		h.mu.Unlock()

		newBoard, _, err := ecDeleteTask(ep, unionID, t.TaskID)
		if err != nil {
			// Only mark noDeletePerm on exact Game_Error-35816 ("Chỉ Bang Chủ/Bang Phó được từ bỏ...").
			// Transient race errors (35804 expired, 35805 already taken, 35819 already deleted) must NOT lock out leader/deputy!
			if strings.Contains(err.Error(), "35816") {
				h.mu.Lock()
				h.noDeletePerm[uid] = true
				h.mu.Unlock()
				return deleted, latest, false
			}
			continue
		}
		deleted++
		if len(newBoard) > 0 {
			latest = newBoard
		}
		time.Sleep(180 * time.Millisecond)
	}
	return deleted, latest, true
}

// ecSyncAccount pulls Enter (235802) + TaskList (235804) and optionally executes coordinated actions.
func (t *TeleBot) ecSyncAccount(h *ecHub, u ecAccountInfo, ep *EventPlayer, doAct bool) string {
	role := ecRoleLabel(u.PDClone)
	name := u.Name
	if ep == nil || !ep.Running {
		return "Ngoại tuyến"
	}
	clanName, cidStr := ep.pdClan()
	unionID, _ := strconv.ParseInt(cidStr, 10, 64)
	if unionID <= 0 {
		return "Chưa có bang hội"
	}
	if clanName == "" {
		clanName = fmt.Sprintf("Bang %d", unionID)
	}

	h.mu.Lock()
	if until, ok := h.backoffUntil[u.ID]; ok && time.Now().Before(until) {
		h.mu.Unlock()
		return "Chưa đủ điều kiện Thi Đấu Bang (tạm nghỉ)"
	}
	h.mu.Unlock()

	gMu := h.guildLock(unionID)
	gMu.Lock()
	defer gMu.Unlock()

	ecIsIneligibleErr := func(err error) bool {
		if err == nil {
			return false
		}
		s := err.Error()
		return strings.Contains(s, "Mã 30") || strings.Contains(s, "Mã 35820") ||
			strings.Contains(s, "Mã 35801") || strings.Contains(s, "Mã 35802") || strings.Contains(s, "Mã 1")
	}

	enterInfo, err := ecEnter(ep, unionID)
	if err != nil {
		msg := "Vào Thi Đấu Bang lỗi: " + err.Error()
		if ecIsIneligibleErr(err) {
			h.mu.Lock()
			h.backoffUntil[u.ID] = time.Now().Add(10 * time.Minute)
			h.mu.Unlock()
			msg = "Chưa mở Thi Đấu Bang / chưa đủ điều kiện (tạm nghỉ 10 phút)"
		}
		h.addLog(name, role, clanName, msg, true)
		return msg
	}
	tl, err := ecFetchTaskList(ep, unionID)
	if err != nil {
		msg := "Lấy bảng nhiệm vụ lỗi: " + err.Error()
		if ecIsIneligibleErr(err) {
			h.mu.Lock()
			h.backoffUntil[u.ID] = time.Now().Add(10 * time.Minute)
			h.mu.Unlock()
			msg = "Chưa mở Thi Đấu Bang / chưa đủ điều kiện (tạm nghỉ 10 phút)"
		}
		h.addLog(name, role, clanName, msg, true)
		return msg
	}

	h.mu.Lock()
	policy := h.policy
	canDelete := !h.noDeletePerm[u.ID]
	h.mu.Unlock()

	// Rule 0: Auto-buy max task slots with Tiên Ngọc when enabled.
	boughtSlots := 0
	if doAct && policy.AutoBuyMax && enterInfo.BattleLv > 0 {
		boughtSlots = ecBuyMaxTaskSlots(ep, unionID, enterInfo.BattleLv, &tl.PlayerInfo)
		if boughtSlots > 0 {
			h.addLog(name, role, clanName, fmt.Sprintf("Đã mở thêm +%d lượt NV bằng ngọc (tối đa %d)", boughtSlots, tl.PlayerInfo.MaxTaskNum), false)
		}
	}

	curTask := tl.CurTask
	if curTask == nil && enterInfo.CurTask != nil {
		curTask = enterInfo.CurTask
	}
	if curTask != nil && curTask.IsPlant && curTask.PlantID > 0 {
		ecSetActivePlantTask(ep.UID, curTask.PlantID)
	} else {
		ecSetActivePlantTask(ep.UID, 0)
	}

	nowMs := time.Now().UnixMilli()
	h.mu.Lock()
	gc := h.guildBoards[unionID]
	if gc == nil {
		gc = &ecGuildCache{UnionID: unionID, Reserved: map[int32]time.Time{}}
		h.guildBoards[unionID] = gc
	}
	gc.UnionName = clanName
	gc.UpdatedAt = nowMs
	gc.Tasks = tl.Tasks

	reserved := map[int32]bool{}
	for tid, exp := range gc.Reserved {
		if time.Now().Before(exp) {
			reserved[tid] = true
		} else {
			delete(gc.Reserved, tid)
		}
	}

	// Build plant rarity frequency map among idle enabled accounts of the same role,
	// plus full guild-wide unlocked plant/herb sets across ALL enabled accounts in this guild.
	// tvCanPlant excludes self (so for a Thành viên it represents OTHER Thành viên's plants!).
	// cloneCanPlant holds all enabled Clones' plants in this guild.
	plantFreq := map[int32]int{}
	guildCanPlant := map[int32]bool{}
	guildCanMake := map[int32]bool{}
	tvCanPlant := map[int32]bool{}
	cloneCanPlant := map[int32]bool{}
	for mid, m := range h.memberStates {
		if !h.enabled[mid] || m.ClanID != unionID {
			continue
		}
		for _, pid := range m.CanPlant {
			if pid > 0 {
				guildCanPlant[pid] = true
				if !m.IsClone && mid != u.ID {
					tvCanPlant[pid] = true
				}
				if m.IsClone {
					cloneCanPlant[pid] = true
				}
			}
		}
		for _, hid := range m.CanMake {
			if hid > 0 {
				guildCanMake[hid] = true
			}
		}
		if m.IsClone == u.PDClone && m.CurTask == nil {
			for _, pid := range m.CanPlant {
				plantFreq[pid]++
			}
		}
	}
	for _, pid := range tl.CanPlant {
		if pid > 0 {
			guildCanPlant[pid] = true
		}
	}
	for _, hid := range tl.CanMake {
		if hid > 0 {
			guildCanMake[hid] = true
		}
	}
	guildSynced := gc.GuildSynced

	ms := h.memberStates[u.ID]
	if ms == nil {
		ms = &ecMemberState{ID: u.ID}
		h.memberStates[u.ID] = ms
	}
	ms.Name = name
	ms.Server = u.ServerID
	ms.ClanID = unionID
	ms.ClanName = clanName
	ms.IsClone = u.PDClone
	ms.Role = role
	ms.Enabled = h.enabled[u.ID]
	ms.Online = true
	ms.State = enterInfo.State
	ms.BattleLv = enterInfo.BattleLv
	ms.RewardCount = enterInfo.RewardCount
	ms.RefreshTimes = tl.PlayerInfo.RefreshTimes
	ms.AcceptTaskNum = tl.PlayerInfo.AcceptTaskNum
	ms.MaxTaskNum = tl.PlayerInfo.MaxTaskNum
	ms.CurTask = curTask
	ms.CanPlant = tl.CanPlant
	ms.CanMake = tl.CanMake
	ms.LastAt = nowMs
	allClonesOutOfRolls := ecAllClonesOutOfRollsLocked(h, unionID, guildSynced, policy, time.Now())
	h.mu.Unlock()

	if !doAct {
		msg := fmt.Sprintf("Đồng bộ %d cây · %d ô bảng · NV %d/%d", len(tl.CanPlant), len(tl.Tasks), tl.PlayerInfo.AcceptTaskNum, tl.PlayerInfo.MaxTaskNum)
		h.mu.Lock()
		ms.LastAction = msg
		h.mu.Unlock()
		return msg
	}

	// Rule 2: Leader/Deputy ALWAYS sweeps dead 20/28/35pt slots (501/506/514 + unplantable plants) immediately.
	// Once all clones finish rolling (allClonesOutOfRolls), also sweeps remaining <35pt and dead 50pt slots.
	swept := 0
	if canDelete {
		var okPerm bool
		swept, tl.Tasks, okPerm = ecSweepLowTasks(h, ep, unionID, u.ID, gc, tl.Tasks, guildCanPlant, guildCanMake, guildSynced, policy.DeleteDead50, policy.DoAllClone || policy.DoAllTV, allClonesOutOfRolls)
		canDelete = okPerm
		if swept > 0 {
			h.mu.Lock()
			gc.Tasks = tl.Tasks
			gc.UpdatedAt = time.Now().UnixMilli()
			h.mu.Unlock()
			h.addLog(name, role, clanName, fmt.Sprintf("Bang Chủ/Phó xóa %d ô NV rác (20/28/35đ: Dược Tiên/Đan Hữu/Linh Thực/cây không trồng được)", swept), false)
		}
	}
	// Restrict decision-level "delete" fallback to full sweep after clones finish rolling.
	canDelete = canDelete && allClonesOutOfRolls

	canPlant := ecSetFromSlice(tl.CanPlant)
	canMake := ecSetFromSlice(tl.CanMake)
	sprint := ecIsWeekendSprint(time.Now())
	boardForDecide := tl.Tasks
	skip512 := u.PDClone && ecIsShop163Blocked(ep.UID)
	if skip512 {
		filtered := make([]ecTaskInfo, 0, len(tl.Tasks))
		for _, tk := range tl.Tasks {
			if skip512 && tk.CompleteType == 512 {
				continue
			}
			filtered = append(filtered, tk)
		}
		boardForDecide = filtered
	}
	var tvPlantsArg, clonePlantsArg map[int32]bool
	if guildSynced {
		tvPlantsArg = tvCanPlant
		clonePlantsArg = cloneCanPlant
	}
	effRewardCount := enterInfo.RewardCount
	if ecIsGetBoxBlocked(ep.UID) {
		effRewardCount = 0
	}
	dec := ecDecideAction(u.PDClone, curTask, tl.PlayerInfo, effRewardCount, boardForDecide, canPlant, canMake, reserved, plantFreq, policy, sprint, canDelete, nowMs, tvPlantsArg, clonePlantsArg)

	var actionMsg string
	var actionErr error
	shouldLog := false
	// Helper: when a Clone cannot finish a 512 (Chợ Tiên Tài) task (e.g. out of Xu Đan Giới
	// or daily limit Mã 304), immediately release it back to the guild board via 235808 so
	// another Clone with Xu/quota can take and complete it.
	tryRelease512 := func(taskID int32, score int, merr error) (string, bool) {
		if !u.PDClone || taskID <= 0 {
			return "", false
		}
		if !ecCanGiveUpNow(tl.PlayerInfo, time.Now().UnixMilli()) {
			return " · chờ hết CD 5p để nhả NV Chợ cho clone khác", false
		}
		time.Sleep(150 * time.Millisecond)
		gb, gpi, gerr := ecGiveUpTask(ep, unionID, taskID)
		if gerr != nil {
			log.Printf("[%s] [EC-Shop163] nhả NV 512 (%dđ) thất bại: %v", ep.Username, score, gerr)
			return fmt.Sprintf(" · chưa nhả được NV Chợ (%v)", gerr), false
		}
		h.mu.Lock()
		ms.CurTask = nil
		if len(gb) > 0 && gc != nil {
			gc.Tasks = gb
			gc.UpdatedAt = time.Now().UnixMilli()
		}
		if gpi != nil {
			tl.PlayerInfo = *gpi
			ms.AcceptTaskNum = gpi.AcceptTaskNum
			ms.MaxTaskNum = gpi.MaxTaskNum
			ms.RefreshTimes = gpi.RefreshTimes
		} else {
			tl.PlayerInfo.LastGiveUpTime = time.Now().UnixMilli()
		}
		h.mu.Unlock()
		reason := "không đủ Xu/hết lượt mua"
		if merr != nil {
			reason = merr.Error()
		}
		log.Printf("[%s] [EC-Shop163] đã nhả NV Chợ Tiên Tài %dđ (%s) cho acc clone khác làm", ep.Username, score, reason)
		return fmt.Sprintf(" · không hoàn thành được Chợ (%s) → đã nhả NV %dđ cho clone khác", reason, score), true
	}

	// Helper: after buying `rem` items for task 512, immediately claim reward instead of waiting a full cycle.
	tryComplete512 := func(taskID int32, score int) string {
		if taskID <= 0 {
			return ""
		}
		time.Sleep(180 * time.Millisecond)
		if cpi, cerr := ecCompleteTask(ep, unionID, taskID); cerr == nil {
			h.mu.Lock()
			ms.CurTask = nil
			if cpi != nil {
				ms.AcceptTaskNum = cpi.AcceptTaskNum
				ms.MaxTaskNum = cpi.MaxTaskNum
				ms.RefreshTimes = cpi.RefreshTimes
			}
			h.mu.Unlock()
			return fmt.Sprintf(" · hoàn thành NV %dđ, đã trả thưởng", score)
		}
		return ""
	}

	// Helper: chain consecutive rolls for a held task until hitting a doable task,
	// a 50pt task owned by a Thành viên (immediately yielded + wake TV), or out of rolls.
	runRollChain := func(held *ecTaskInfo, firstRefType int32) {
		if held == nil {
			return
		}
		nextRef := firstRefType
		cur := *held
		rolls := 0
		for rolls < ecMaxRefreshLimit {
			newBoard, pi2, rerr := ecRefreshTask(ep, unionID, cur.TaskID, nextRef)
			if rerr != nil {
				if rolls == 0 {
					actionErr = rerr
				}
				if strings.Contains(rerr.Error(), "Mã 30") || (nextRef == ecRefreshType35Up && strings.Contains(rerr.Error(), "Mã 21")) {
					h.mu.Lock()
					h.backoffUntil[u.ID] = time.Now().Add(5 * time.Minute)
					h.mu.Unlock()
				}
				break
			}
			rolls++
			foundNew := false
			var nt ecTaskInfo
			h.mu.Lock()
			if len(newBoard) > 0 {
				gc.Tasks = newBoard
				gc.UpdatedAt = time.Now().UnixMilli()
				for i := range newBoard {
					if newBoard[i].SlotID == cur.SlotID {
						nt = newBoard[i]
						ms.CurTask = &nt
						foundNew = true
						break
					}
				}
			}
			if pi2 != nil {
				tl.PlayerInfo = *pi2
				ms.RefreshTimes = pi2.RefreshTimes
				ms.AcceptTaskNum = pi2.AcceptTaskNum
				ms.MaxTaskNum = pi2.MaxTaskNum
			} else {
				tl.PlayerInfo.RefreshTimes++
				ms.RefreshTimes = tl.PlayerInfo.RefreshTimes
			}
			h.mu.Unlock()
			if !foundNew {
				break
			}
			cur = nt
			nd := ecDecideAction(u.PDClone, &cur, tl.PlayerInfo, 0, nil, canPlant, canMake, nil, nil, policy, sprint, false, time.Now().UnixMilli(), tvPlantsArg, clonePlantsArg)
			if nd.Action == "refresh" {
				nextRef = nd.RefreshType
				time.Sleep(180 * time.Millisecond)
				continue
			}
			if rolls > 1 {
				actionMsg += fmt.Sprintf(" (roll %d lần)", rolls)
			}
			actionMsg += fmt.Sprintf(" → ra NV %dđ (%s)", cur.Score, cur.Desc)
			if nd.Action == "giveup" {
				time.Sleep(150 * time.Millisecond)
				if gb, gpi, gerr := ecGiveUpTask(ep, unionID, cur.TaskID); gerr == nil {
					h.mu.Lock()
					ms.CurTask = nil
					if nd.CallTV {
						gc.NeedTVWake = true
					}
					if len(gb) > 0 {
						gc.Tasks = gb
						gc.UpdatedAt = time.Now().UnixMilli()
					}
					if gpi != nil {
						ms.AcceptTaskNum = gpi.AcceptTaskNum
						ms.MaxTaskNum = gpi.MaxTaskNum
						ms.RefreshTimes = gpi.RefreshTimes
					}
					h.mu.Unlock()
					if nd.CallTV {
						actionMsg += " · đã nhả & gọi Thành viên ngay"
					} else {
						actionMsg += " · đã nhả lên bảng cho acc khác"
					}
				}
			} else if nd.Action == "work" {
				if policy.AutoPlant && cur.IsPlant && cur.PlantID > 0 && canPlant[cur.PlantID] {
					ecSetActivePlantTask(ep.UID, cur.PlantID)
					if harv, pl, perr := ecWorkPlantTask(ep, cur.PlantID); perr == nil && (harv > 0 || pl > 0) {
						actionMsg += fmt.Sprintf(" · hái %d, trồng %d ô %s", harv, pl, ecHerbName(cur.PlantID))
					}
				} else if policy.AutoWork35 && cur.CompleteType == 512 {
					need := cur.Target - int(cur.CurProgress)
					if need <= 0 {
						need = 5
					}
					n, merr := ecWorkMarketTask(ep, need)
					if n > 0 {
						actionMsg += fmt.Sprintf(" · đã mua %d lần chợ", n)
					}
					if n >= need {
						actionMsg += tryComplete512(cur.TaskID, cur.Score)
					} else if merr != nil || ecIsShop163Blocked(ep.UID) {
						relMsg, _ := tryRelease512(cur.TaskID, cur.Score, merr)
						actionMsg += relMsg
					}
				}
			}
			return
		}
		if rolls > 0 {
			if rolls > 1 {
				actionMsg += fmt.Sprintf(" (roll %d lần)", rolls)
			}
			actionMsg += fmt.Sprintf(" → ra NV %dđ (%s)", cur.Score, cur.Desc)
		}
	}

	switch dec.Action {
	case "complete":
		if pi, err := ecCompleteTask(ep, unionID, dec.TaskID); err != nil {
			actionErr = err
		} else {
			if curTask != nil && curTask.CompleteType == 506 {
				h.incOrder506Count(u.ID, time.Now())
				t.ecSaveState(h)
			}
			ecSetActivePlantTask(ep.UID, 0)
			actionMsg = dec.Reason + " · đã trả thưởng"
			shouldLog = true
			h.mu.Lock()
			ms.CurTask = nil
			if pi != nil {
				ms.AcceptTaskNum = pi.AcceptTaskNum
				ms.MaxTaskNum = pi.MaxTaskNum
				ms.RefreshTimes = pi.RefreshTimes
			}
			h.mu.Unlock()
		}
	case "getbox":
		if _, cnt, err := ecGetBox(ep, unionID); err != nil {
			if strings.Contains(err.Error(), "Mã 35818") {
				ecGetBoxCooldown.Store(ep.UID, time.Now().Add(30*time.Minute))
				actionMsg = "Rương báo Mã 35818 (không có quà) → bỏ qua getbox 30p để nhận NV/roll"
				shouldLog = true
			} else {
				actionErr = err
			}
		} else {
			ecGetBoxCooldown.Delete(ep.UID)
			actionMsg = fmt.Sprintf("Đã nhận rương Thi Đấu Bang (còn %d)", cnt)
			shouldLog = true
			h.mu.Lock()
			ms.RewardCount = cnt
			h.mu.Unlock()
		}
	case "giveup":
		if newBoard, pi, err := ecGiveUpTask(ep, unionID, dec.TaskID); err != nil {
			actionErr = err
		} else {
			actionMsg = dec.Reason
			shouldLog = true
			h.mu.Lock()
			ms.CurTask = nil
			if dec.CallTV && gc != nil {
				gc.NeedTVWake = true
			}
			if len(newBoard) > 0 {
				gc.Tasks = newBoard
				gc.UpdatedAt = time.Now().UnixMilli()
			}
			if pi != nil {
				ms.AcceptTaskNum = pi.AcceptTaskNum
				ms.MaxTaskNum = pi.MaxTaskNum
				ms.RefreshTimes = pi.RefreshTimes
			}
			h.mu.Unlock()
		}
	case "refresh":
		actionMsg = dec.Reason
		shouldLog = true
		runRollChain(curTask, dec.RefreshType)
	case "delete":
		delCnt, updated, _ := ecSweepLowTasks(h, ep, unionID, u.ID, gc, tl.Tasks, guildCanPlant, guildCanMake, guildSynced, policy.DeleteDead50, policy.DoAllClone || policy.DoAllTV, allClonesOutOfRolls)
		if delCnt > 0 {
			actionMsg = fmt.Sprintf("Quét xóa %d ô (<35đ / 35-50đ không ai làm được)", delCnt)
			shouldLog = true
			h.mu.Lock()
			gc.Tasks = updated
			gc.UpdatedAt = time.Now().UnixMilli()
			h.mu.Unlock()
		}
	case "accept_roll":
		h.mu.Lock()
		gc.Reserved[dec.TaskID] = time.Now().Add(8 * time.Second)
		h.mu.Unlock()
		accepted, pi, err := ecAcceptTask(ep, unionID, dec.TaskID)
		if err != nil {
			actionErr = err
		} else {
			actionMsg = dec.Reason
			shouldLog = true
			if pi != nil {
				tl.PlayerInfo = *pi
			}
			if accepted != nil {
				h.mu.Lock()
				ms.CurTask = accepted
				h.mu.Unlock()
				// Immediately chain-roll this task via 235809 (free 0, then gem Bậc Tiên 3 >=35pt).
				time.Sleep(150 * time.Millisecond)
				runRollChain(accepted, dec.RefreshType)
			}
		}
	case "accept":
		h.mu.Lock()
		gc.Reserved[dec.TaskID] = time.Now().Add(8 * time.Second)
		h.mu.Unlock()
		if accepted, pi, err := ecAcceptTask(ep, unionID, dec.TaskID); err != nil {
			actionErr = err
		} else {
			actionMsg = dec.Reason
			shouldLog = true
			h.mu.Lock()
			if accepted != nil {
				ms.CurTask = accepted
				for i := range gc.Tasks {
					if gc.Tasks[i].TaskID == accepted.TaskID {
						gc.Tasks[i] = *accepted
						break
					}
				}
			}
			if pi != nil {
				ms.AcceptTaskNum = pi.AcceptTaskNum
				ms.MaxTaskNum = pi.MaxTaskNum
				ms.RefreshTimes = pi.RefreshTimes
			}
			h.mu.Unlock()
			if policy.AutoPlant && dec.PlantID > 0 && canPlant[dec.PlantID] {
				ecSetActivePlantTask(ep.UID, dec.PlantID)
				if harv, pl, perr := ecWorkPlantTask(ep, dec.PlantID); perr == nil && (harv > 0 || pl > 0) {
					actionMsg += fmt.Sprintf(" · hái %d, trồng %d ô %s", harv, pl, ecHerbName(dec.PlantID))
				}
			} else if policy.AutoWork35 {
				switch dec.CompleteTyp {
				case 506:
					if n, _ := ecWorkOrderTask(ep, 5); n > 0 {
						actionMsg += fmt.Sprintf(" · đã giao %d đơn", n)
					}
				case 512:
					need := 5
					if accepted != nil && accepted.Target > int(accepted.CurProgress) {
						need = accepted.Target - int(accepted.CurProgress)
					}
					n, merr := ecWorkMarketTask(ep, need)
					if n > 0 {
						actionMsg += fmt.Sprintf(" · đã mua %d lần chợ", n)
					}
					if accepted != nil && n >= need {
						actionMsg += tryComplete512(accepted.TaskID, accepted.Score)
					} else if accepted != nil && (merr != nil || ecIsShop163Blocked(ep.UID)) {
						relMsg, _ := tryRelease512(accepted.TaskID, accepted.Score, merr)
						actionMsg += relMsg
					}
				case 514:
					if n, _ := ecWorkFriendHarvestTask(ep, 5); n > 0 {
						actionMsg += fmt.Sprintf(" · đã hái %d ô Đan Hữu", n)
					}
				}
			}
		}
	case "work":
		rem := 5
		if curTask != nil && curTask.Target > int(curTask.CurProgress) {
			rem = curTask.Target - int(curTask.CurProgress)
		}
		switch dec.CompleteTyp {
		case 506:
			if n, err := ecWorkOrderTask(ep, rem); err != nil {
				actionErr = err
			} else if n > 0 {
				actionMsg = fmt.Sprintf("Đã giao %d đơn Dược Tiên cho NV %dđ", n, dec.Score)
				shouldLog = true
			} else {
				actionMsg = fmt.Sprintf("Đang làm NV đơn %dđ (%d/%d) · chưa đủ cây giao đơn", dec.Score, curTask.CurProgress, curTask.Target)
			}
		case 512:
			n, merr := ecWorkMarketTask(ep, rem)
			if n >= rem {
				actionMsg = fmt.Sprintf("Đã mua %d lần Chợ Tiên Tài cho NV %dđ", n, dec.Score)
				if curTask != nil {
					actionMsg += tryComplete512(curTask.TaskID, dec.Score)
				}
				shouldLog = true
			} else if curTask != nil && u.PDClone && (merr != nil || ecIsShop163Blocked(ep.UID)) {
				relMsg, released := tryRelease512(curTask.TaskID, dec.Score, merr)
				if n > 0 {
					actionMsg = fmt.Sprintf("Đã mua %d/%d lần Chợ Tiên Tài%s", n, rem, relMsg)
				} else {
					actionMsg = fmt.Sprintf("NV Chợ %dđ (%d/%d)%s", dec.Score, curTask.CurProgress, curTask.Target, relMsg)
				}
				if released || n > 0 {
					shouldLog = true
				}
			} else if n > 0 {
				actionMsg = fmt.Sprintf("Đã mua %d lần Chợ Tiên Tài cho NV %dđ", n, dec.Score)
				shouldLog = true
			} else {
				actionMsg = fmt.Sprintf("Đang làm NV Chợ %dđ (%d/%d) · chưa đủ Xu Đan Giới hoặc hết lượt mua", dec.Score, curTask.CurProgress, curTask.Target)
			}
		case 514:
			if n, err := ecWorkFriendHarvestTask(ep, rem); err != nil {
				actionErr = err
			} else if n > 0 {
				actionMsg = fmt.Sprintf("Đã thu hái %d Linh Thực Đan Hữu cho NV %dđ", n, dec.Score)
				shouldLog = true
			} else {
				actionMsg = fmt.Sprintf("Đang làm NV hái Đan Hữu %dđ (%d/%d) · chưa có bạn chín", dec.Score, curTask.CurProgress, curTask.Target)
			}
		default:
			if harv, pl, err := ecWorkPlantTask(ep, dec.PlantID); err != nil {
				actionErr = err
			} else if harv > 0 || pl > 0 {
				actionMsg = fmt.Sprintf("Hái %d ô chín · trồng %d ô %s (NV %dđ)", harv, pl, ecHerbName(dec.PlantID), dec.Score)
				shouldLog = true
			} else {
				actionMsg = fmt.Sprintf("Đang trồng NV %dđ (%d/%d) · vườn đã kín", dec.Score, curTask.CurProgress, curTask.Target)
			}
		}
	default:
		if dec.Reason != "" {
			actionMsg = dec.Reason
		} else if swept > 0 {
			actionMsg = fmt.Sprintf("Đã quét xóa %d ô <35đ", swept)
		} else if curTask != nil {
			actionMsg = fmt.Sprintf("Đang giữ NV %dđ (%d/%d)", curTask.Score, curTask.CurProgress, curTask.Target)
		} else if tl.PlayerInfo.MaxTaskNum > 0 && tl.PlayerInfo.AcceptTaskNum >= tl.PlayerInfo.MaxTaskNum {
			actionMsg = fmt.Sprintf("Đã hết lượt nhận NV (%d/%d)", tl.PlayerInfo.AcceptTaskNum, tl.PlayerInfo.MaxTaskNum)
		} else if u.PDClone {
			actionMsg = "Chờ NV 35đ hoặc ô <35đ để roll (nhường 50đ cho TV)"
		} else {
			actionMsg = "Chờ NV 50đ (đã nhả NV 35đ cho Clone)"
		}
	}

	if actionErr != nil {
		// Only back off 10 minutes on genuine ineligibility (Mã 35820), NOT transient Mã 30 rate-limits on work!
		if strings.Contains(actionErr.Error(), "Mã 35820") {
			h.mu.Lock()
			h.backoffUntil[u.ID] = time.Now().Add(10 * time.Minute)
			h.mu.Unlock()
		}
		msg := dec.Reason + " · lỗi: " + actionErr.Error()
		h.mu.Lock()
		ms.LastAction = msg
		ms.LastAt = time.Now().UnixMilli()
		h.mu.Unlock()
		h.addLog(name, role, clanName, msg, true)
		return msg
	}
	h.mu.Lock()
	ms.LastAction = actionMsg
	ms.LastAt = time.Now().UnixMilli()
	h.mu.Unlock()
	if shouldLog && actionMsg != "" {
		h.addLog(name, role, clanName, actionMsg, false)
	}
	return actionMsg
}

func (t *TeleBot) ecRunCycle(owner int64, doAct bool) {
	h := t.ecHub(owner)
	_, players, users, err := t.ecFleetMap(owner)
	if err != nil {
		return
	}
	h.mu.Lock()
	var ids []string
	plantCount := map[string]int{}
	for id, ok := range h.enabled {
		if ok {
			ids = append(ids, id)
			if ms := h.memberStates[id]; ms != nil {
				plantCount[id] = len(ms.CanPlant)
			}
		}
	}
	h.lastCycleAt = time.Now().UnixMilli()
	h.mu.Unlock()
	sort.Strings(ids)

	// Rule 3 (Scarcity-aware ordering):
	// 1) Thành viên go first (snap up 50pt before Clones), ordered by FEWEST unlocked plants first!
	// 2) Clones go next, also ordered by FEWEST unlocked plants first!
	sort.SliceStable(ids, func(i, j int) bool {
		ci, cj := users[ids[i]].PDClone, users[ids[j]].PDClone
		if ci != cj {
			return !ci && cj
		}
		pi, pj := plantCount[ids[i]], plantCount[ids[j]]
		if pi != pj {
			return pi < pj
		}
		return ids[i] < ids[j]
	})

	// Group enabled online accounts by guild and run each guild concurrently (still strictly serialized per guild via guildLock!).
	byGuild := map[string][]string{}
	for _, id := range ids {
		if _, ok := users[id]; !ok {
			continue
		}
		ep := players[id]
		if ep == nil || !ep.Running {
			continue
		}
		_, cid := ep.pdClan()
		if cid == "" {
			continue
		}
		byGuild[cid] = append(byGuild[cid], id)
	}
	// Refresh online clone peer list per guild for NV 512 clone-to-clone trading.
	peersByGuild := map[int64][]*EventPlayer{}
	for cidStr, gIDs := range byGuild {
		cid, _ := strconv.ParseInt(cidStr, 10, 64)
		if cid <= 0 {
			continue
		}
		for _, id := range gIDs {
			if u, ok := users[id]; ok && u.PDClone {
				if ep := players[id]; ep != nil && ep.Running {
					peersByGuild[cid] = append(peersByGuild[cid], ep)
				}
			}
		}
	}
	h.mu.Lock()
	h.guildPeers = peersByGuild
	h.mu.Unlock()

	var wg sync.WaitGroup
	for cidStr, gIDs := range byGuild {
		cid, _ := strconv.ParseInt(cidStr, 10, 64)
		wg.Add(1)
		go func(unionID int64, list []string) {
			defer wg.Done()
			// Fetch guild leaderboard (235803) once per guild (every 25s, or immediately on manual sync)
			if unionID > 0 {
				needRank := !doAct
				h.mu.Lock()
				gc := h.guildBoards[unionID]
				if gc == nil || len(gc.UnionRanks) == 0 || time.Now().UnixMilli()-gc.RankUpdatedAt >= 25_000 {
					needRank = true
				}
				h.mu.Unlock()
				if needRank {
					for _, id := range list {
						if ep := players[id]; ep != nil && ep.Running {
							if ranks, rerr := ecFetchUnionRank(ep, unionID); rerr == nil && len(ranks) > 0 {
								h.mu.Lock()
								if h.guildBoards[unionID] == nil {
									h.guildBoards[unionID] = &ecGuildCache{UnionID: unionID, Reserved: map[int32]time.Time{}}
								}
								h.guildBoards[unionID].UnionRanks = ranks
								h.guildBoards[unionID].RankUpdatedAt = time.Now().UnixMilli()
								h.mu.Unlock()
							}
							break
						}
					}
				}
			}
			for _, id := range list {
				u := users[id]
				ep := players[id]
				if ep == nil || !ep.Running {
					continue
				}
				t.ecSyncAccount(h, u, ep, doAct)
				time.Sleep(50 * time.Millisecond)

				// If a Clone just yielded a 50pt task that a Thành viên can do, immediately wake idle online Thành viên!
				if doAct && unionID > 0 {
					wake := false
					h.mu.Lock()
					if gc := h.guildBoards[unionID]; gc != nil && gc.NeedTVWake {
						gc.NeedTVWake = false
						wake = true
					}
					h.mu.Unlock()
					if wake {
						for _, tvID := range list {
							if tvID == id {
								continue
							}
							tvU, ok := users[tvID]
							if !ok || tvU.PDClone {
								continue
							}
							tvEP := players[tvID]
							if tvEP == nil || !tvEP.Running {
								continue
							}
							h.mu.Lock()
							tvBusy := h.memberStates[tvID] != nil && h.memberStates[tvID].CurTask != nil && h.memberStates[tvID].CurTask.TaskID > 0
							h.mu.Unlock()
							if tvBusy {
								continue
							}
							t.ecSyncAccount(h, tvU, tvEP, true)
							time.Sleep(120 * time.Millisecond)
						}
					}
				}
			}
			// Mark guild synced after a full pass across all online enabled accounts in this guild.
			if unionID > 0 {
				h.mu.Lock()
				if gc := h.guildBoards[unionID]; gc != nil {
					gc.GuildSynced = true
				}
				h.mu.Unlock()
			}
		}(cid, gIDs)
	}
	wg.Wait()
}

func (t *TeleBot) ecStartLoop(owner int64) {
	h := t.ecHub(owner)
	h.mu.Lock()
	h.autoRun = true
	if h.running {
		h.mu.Unlock()
		t.ecSaveState(h)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.running = true
	h.cancel = cancel
	sec := h.intervalSec
	if sec < 5 {
		sec = 10
	}
	h.mu.Unlock()
	t.ecSaveState(h)
	h.addLog("Hệ thống", "tv", "Thi Đấu Bang", fmt.Sprintf("Bật chạy ngầm tự động mỗi %ds (tự bật lại khi mở bot)", sec), false)

	go func() {
		defer func() {
			h.mu.Lock()
			h.running = false
			h.cancel = nil
			h.mu.Unlock()
		}()
		t.ecRunCycle(owner, true)
		for {
			h.mu.Lock()
			d := h.intervalSec
			h.mu.Unlock()
			if d < 5 {
				d = 10
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(d) * time.Second):
				t.ecRunCycle(owner, true)
			}
		}
	}()
}

func (t *TeleBot) ecStopLoop(owner int64) {
	h := t.ecHub(owner)
	h.mu.Lock()
	cancel := h.cancel
	h.autoRun = false
	h.running = false
	h.cancel = nil
	h.mu.Unlock()
	t.ecSaveState(h)
	if cancel != nil {
		cancel()
		h.addLog("Hệ thống", "tv", "Thi Đấu Bang", "Đã tắt chạy ngầm Thi Đấu Bang", false)
	}
}

// ecBuildGuildBoards builds the shared guild boards + aggregated shared plant table per guild.
func ecBuildGuildBoards(members []*ecMemberState, caches map[int64]*ecGuildCache) []ecGuildBoard {
	byGuild := map[int64]*ecGuildBoard{}
	plantAccs := map[int64]map[int32]*ecSharedPlant{}

	for _, m := range members {
		if !m.Enabled || m.ClanID <= 0 {
			continue
		}
		gb := byGuild[m.ClanID]
		if gb == nil {
			cname := m.ClanName
			if cname == "" {
				cname = fmt.Sprintf("Bang %d", m.ClanID)
			}
			gb = &ecGuildBoard{UnionID: m.ClanID, UnionName: cname}
			if c := caches[m.ClanID]; c != nil {
				if c.UnionName != "" {
					gb.UnionName = c.UnionName
				}
				gb.UpdatedAt = c.UpdatedAt
				gb.RankUpdatedAt = c.RankUpdatedAt
				gb.UnionRanks = append([]ecUnionRankRow(nil), c.UnionRanks...)
				gb.Tasks = append([]ecTaskInfo(nil), c.Tasks...)
			}
			byGuild[m.ClanID] = gb
			plantAccs[m.ClanID] = map[int32]*ecSharedPlant{}
		}
		gb.Members = append(gb.Members, m)
		if m.IsClone {
			gb.CloneCount++
		} else {
			gb.MemberCount++
		}
		for _, pid := range m.CanPlant {
			if pid <= 0 {
				continue
			}
			sp := plantAccs[m.ClanID][pid]
			if sp == nil {
				sp = &ecSharedPlant{PlantID: pid, PlantName: ecHerbName(pid)}
				plantAccs[m.ClanID][pid] = sp
			}
			sp.TotalCount++
			if m.IsClone {
				sp.CloneCount++
			} else {
				sp.MemberCount++
			}
			sp.AccountNames = append(sp.AccountNames, m.Name)
		}
	}

	var out []ecGuildBoard
	for cid, gb := range byGuild {
		sort.Slice(gb.Members, func(i, j int) bool {
			if gb.Members[i].IsClone != gb.Members[j].IsClone {
				return !gb.Members[i].IsClone
			}
			return gb.Members[i].Name < gb.Members[j].Name
		})
		for _, sp := range plantAccs[cid] {
			sort.Strings(sp.AccountNames)
			gb.Plants = append(gb.Plants, *sp)
		}
		sort.Slice(gb.Plants, func(i, j int) bool {
			if gb.Plants[i].TotalCount != gb.Plants[j].TotalCount {
				return gb.Plants[i].TotalCount > gb.Plants[j].TotalCount
			}
			return gb.Plants[i].PlantName < gb.Plants[j].PlantName
		})
		out = append(out, *gb)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UnionName < out[j].UnionName })
	return out
}

func (t *TeleBot) ecPage(w http.ResponseWriter, r *http.Request, owner int64, _ *model.User) {
	if r.URL.Path == "/thi-dau-bang" && r.Method == "GET" && r.Header.Get("X-EC") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(elixirCompHTML))
		return
	}
	h := t.ecHub(owner)
	fleet, players, users, err := t.ecFleetMap(owner)
	if err != nil {
		http.Error(w, "Không đọc được danh sách tài khoản", 500)
		return
	}

	if r.Method == "GET" {
		h.mu.Lock()
		var accounts []*ecMemberState
		seen := map[string]bool{}
		for _, u := range fleet {
			if seen[u.ID] {
				continue
			}
			seen[u.ID] = true
			ep := players[u.ID]
			clanName, cidStr := ep.pdClan()
			cid, _ := strconv.ParseInt(cidStr, 10, 64)
			base := &ecMemberState{
				ID:       u.ID,
				Name:     u.Name,
				Server:   u.ServerID,
				ClanID:   cid,
				ClanName: clanName,
				IsClone:  u.PDClone,
				Role:     ecRoleLabel(u.PDClone),
				Enabled:  h.enabled[u.ID],
				Online:   ep != nil && ep.Running,
			}
			if prev := h.memberStates[u.ID]; prev != nil {
				cp := *prev
				cp.Name = base.Name
				cp.Server = base.Server
				cp.IsClone = base.IsClone
				cp.Role = base.Role
				cp.Enabled = base.Enabled
				cp.Online = base.Online
				if base.ClanID > 0 {
					cp.ClanID = base.ClanID
					if base.ClanName != "" {
						cp.ClanName = base.ClanName
					}
				}
				base = &cp
			}
			accounts = append(accounts, base)
		}
		boards := ecBuildGuildBoards(accounts, h.guildBoards)
		logs := append([]ecLogEntry(nil), h.logs...)
		running := h.running
		intervalSec := h.intervalSec
		policy := h.policy
		lastCycleAt := h.lastCycleAt
		h.mu.Unlock()

		tmWriteBatch(w, r, obj{
			"running":       running,
			"intervalSec":   intervalSec,
			"autoBuyMax":    policy.AutoBuyMax,
			"useGemRefresh": policy.UseGemRefresh,
			"autoPlant":     policy.AutoPlant,
			"autoWork35":    policy.AutoWork35,
			"weekendSprint": policy.WeekendSprint,
			"tvAllow35":     policy.TVAllow35,
			"deleteDead50":  policy.DeleteDead50,
			"doAllClone":    policy.DoAllClone,
			"doAllTV":       policy.DoAllTV,
			"lastCycleAt":   lastCycleAt,
			"accounts":      accounts,
			"guilds":        boards,
			"logs":          logs,
			"now":           time.Now().UnixMilli(),
		}, true)
		return
	}

	var req struct {
		Action        string   `json:"action"`
		IDs           []string `json:"ids"`
		Enabled       bool     `json:"enabled"`
		IntervalSec   int      `json:"intervalSec"`
		AutoBuyMax    *bool    `json:"autoBuyMax"`
		UseGemRefresh *bool    `json:"useGemRefresh"`
		AutoPlant     *bool    `json:"autoPlant"`
		AutoWork35    *bool    `json:"autoWork35"`
		WeekendSprint *bool    `json:"weekendSprint"`
		TVAllow35     *bool    `json:"tvAllow35"`
		DeleteDead50  *bool    `json:"deleteDead50"`
		DoAllClone    *bool    `json:"doAllClone"`
		DoAllTV       *bool    `json:"doAllTV"`
		Role          string   `json:"role"` // clone | tv
	}
	if r.Method != "POST" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 262144)).Decode(&req) != nil {
		http.Error(w, "Yêu cầu không hợp lệ", 400)
		return
	}

	switch req.Action {
	case "set_enabled":
		h.mu.Lock()
		count := 0
		for _, id := range req.IDs {
			if _, ok := users[id]; !ok {
				continue
			}
			if req.Enabled {
				h.enabled[id] = true
			} else {
				delete(h.enabled, id)
			}
			count++
		}
		h.mu.Unlock()
		t.ecSaveState(h)
		if req.Enabled && count > 0 {
			go t.ecRunCycle(owner, false)
		}
		tmWriteBatch(w, r, obj{"ok": true, "count": count}, true)
	case "set_role":
		isClone := req.Role == "clone"
		updated := 0
		for _, id := range req.IDs {
			if _, ok := users[id]; !ok {
				continue
			}
			if err := t.ydb.GetDB().Model(&model.User{}).Where("id = ?", id).Update("pd_clone", isClone).Error; err == nil {
				updated++
			}
		}
		tmWriteBatch(w, r, obj{"ok": true, "updated": updated}, true)
	case "config":
		h.mu.Lock()
		if req.IntervalSec >= 5 && req.IntervalSec <= 300 {
			h.intervalSec = req.IntervalSec
		}
		if req.AutoBuyMax != nil {
			h.policy.AutoBuyMax = *req.AutoBuyMax
		}
		if req.UseGemRefresh != nil {
			h.policy.UseGemRefresh = *req.UseGemRefresh
		}
		if req.AutoPlant != nil {
			h.policy.AutoPlant = *req.AutoPlant
		}
		if req.AutoWork35 != nil {
			h.policy.AutoWork35 = *req.AutoWork35
		}
		if req.WeekendSprint != nil {
			h.policy.WeekendSprint = *req.WeekendSprint
		}
		if req.TVAllow35 != nil {
			h.policy.TVAllow35 = *req.TVAllow35
		}
		var doAllLogs []string
		if req.DeleteDead50 != nil {
			h.policy.DeleteDead50 = *req.DeleteDead50
		}
		if req.DoAllClone != nil && h.policy.DoAllClone != *req.DoAllClone {
			h.policy.DoAllClone = *req.DoAllClone
			if h.policy.DoAllClone {
				doAllLogs = append(doAllLogs, "ĐÃ BẬT chế độ Clone làm tất cả NV có thể (mở khóa lượt cuối + làm cả <35đ trồng được & Chợ Tiên Tài)")
			} else {
				doAllLogs = append(doAllLogs, "Đã TẮT chế độ Clone làm tất cả NV có thể (Clone quay lại quy trình chuẩn)")
			}
		}
		if req.DoAllTV != nil && h.policy.DoAllTV != *req.DoAllTV {
			h.policy.DoAllTV = *req.DoAllTV
			if h.policy.DoAllTV {
				doAllLogs = append(doAllLogs, "ĐÃ BẬT chế độ Thành viên làm tất cả NV có thể (mở khóa lượt cuối + làm cả <35đ trồng được & Chợ Tiên Tài)")
			} else {
				doAllLogs = append(doAllLogs, "Đã TẮT chế độ Thành viên làm tất cả NV có thể (Thành viên quay lại quy trình chuẩn)")
			}
		}
		h.mu.Unlock()
		for _, msg := range doAllLogs {
			h.addLog("Hệ thống", "tv", "Thi Đấu Bang", msg, false)
		}
		t.ecSaveState(h)
		tmWriteBatch(w, r, obj{"ok": true}, true)
	case "sync":
		go t.ecRunCycle(owner, false)
		tmWriteBatch(w, r, obj{"ok": true, "message": "Đang đồng bộ danh sách cây và bảng nhiệm vụ"}, true)
	case "step":
		go t.ecRunCycle(owner, true)
		tmWriteBatch(w, r, obj{"ok": true, "message": "Đang chạy 1 lượt điều phối Thi Đấu Bang"}, true)
	case "start":
		t.ecStartLoop(owner)
		tmWriteBatch(w, r, obj{"ok": true, "running": true}, true)
	case "stop":
		t.ecStopLoop(owner)
		tmWriteBatch(w, r, obj{"ok": true, "running": false}, true)
	default:
		http.Error(w, "Thao tác không hợp lệ", 400)
	}
}
