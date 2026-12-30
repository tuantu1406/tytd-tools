package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
	"tytd_go/internal/request"

	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
)

// Standalone Multi-Account Lv 1 -> NV #100081 (Mở Toàn Bộ Sự Kiện) Engine.
// Reuses only SDK login + WebSocket framing; zero event loops or event DB state.

const (
	lvCmdCreateRole        = "00004e26" // 20006 -> 0006
	lvCmdRandomNick        = "00004e27" // 20007 -> 0007
	lvCmdExchangeCode      = "00004e29" // 20009 -> 0009
	lvCmdDealEquip         = "00004eea" // 20202 -> 00ca
	lvCmdDreamChop         = "00004eeb" // 20203 -> 00cb
	lvCmdRealmUp           = "00004eec" // 20204 -> 00cc
	lvCmdDreamLvUp         = "00004eed" // 20205 -> 00cd
	lvCmdDreamSpeedUp      = "00004eee" // 20206 -> 00ce
	lvCmdGetUnDealEquip    = "00004ef1" // 20209 -> 00d1
	lvCmdStageChallenge    = "00004fb2" // 20402 -> 0192
	lvCmdRankBattleList    = "00004fba" // 20410 -> 019a
	lvCmdRankBattleFight   = "00004fbc" // 20412 -> 019c
	lvCmdTaskGetReward     = "00005017" // 20503 -> 01f7
	lvCmdMailGetAll        = "0000504b" // 20555 -> 022b
	lvCmdDestinyGift       = "000050ac" // 20652 -> 028c
	lvCmdDestinyTravel     = "000050ad" // 20653 -> 028d
	lvCmdCloudLvUp         = "000050e9" // 20713 -> 02c9
	lvCmdCloudStageUp      = "000050ea" // 20714 -> 02ca
	lvCmdWildBossChallenge = "000050fc" // 20732 -> 02dc
	lvCmdWildBossRepeat    = "000050fd" // 20733 -> 02dd
	lvCmdPetCatch          = "00005105" // 20741 -> 02e5
	lvCmdPetLevelUp        = "00005109" // 20745 -> 02e9
	lvCmdPetEquip          = "0000510b" // 20747 -> 02eb
	lvCmdSpiritDraw        = "00005156" // 20822 -> 0336 (S_SPIRIT_DRAW)
	lvCmdSpiritUnlock      = "00005157" // 20823 -> 0337 (S_SPIRIT_UNLOCK)
	lvCmdSpiritLvUp        = "00005158" // 20824 -> 0338 (S_SPIRIT_LV_UP)
	lvCmdSpiritBattle      = "0000515a" // 20826 -> 033a (S_SPIRIT_BATTLE)
	lvCmdHomelandEnter     = "0000523c" // 21052 -> 041c
	lvCmdHomelandManage    = "0000523d" // 21053 -> 041d
	lvCmdHomelandBuyWorker = "00005240" // 21056 -> 0420
	lvCmdHomelandExplore   = "00005242" // 21058 -> 0422
	lvCmdHomelandRefresh   = "00005243" // 21059 -> 0423
	lvCmdHomelandDispatch  = "00005244" // 21060 -> 0424
	lvCmdHomelandReward    = "00005249" // 21065 -> 0429
	lvCmdInvadeChallenge   = "00005399" // 21401 -> 0579
	lvCmdUnionList         = "00005657" // 22103 -> 0837
	lvCmdUnionJoin         = "00005658" // 22104 -> 0838

	lvTargetTaskID      = 100100 // Mức 2: Mở Tinh Quái (#100098..#100100) + Toàn Bộ Sự Kiện + Full Bang Cơ Bản
	lvTargetLevelTier2  = 60     // Lv 60 mở Treo Thưởng Bang (136) + Tầm Bảo Bang (162) + Luân Hồi Điện (45)
)

// LevelerConfig holds global or per-account leveling options.
type LevelerConfig struct {
	TargetTaskID  int    `json:"targetTaskId"`
	TargetLevel   int    `json:"targetLevel"`   // 0 = chỉ dừng theo NV; 60 = Mức 2 (Full Bang Cơ Bản)
	DefaultRoleID int32  `json:"defaultRoleId"` // 0=Ngẫu nhiên, 1=Tiểu Trư, 2=Ưng, 3=Ngư
	AutoChop      bool   `json:"autoChop"`
	AutoTree      bool   `json:"autoTree"`
	AutoStage     bool   `json:"autoStage"`
	AutoSideTasks bool   `json:"autoSideTasks"` // Đấu Pháp, Vật Cưỡi, Phúc Địa, Yêu Vương, Tiên Hữu, Dị Thú, Linh Thú
	AutoMailGift     bool   `json:"autoMailGift"`
	AutoRecvGems     bool   `json:"autoRecvGems"`     // Tự động nhận Ngọc (Lì xì / Phúc lợi / Bú ngọc)
	AutoWildBossGems bool   `json:"autoWildBossGems"` // Dùng Ngọc quét thêm Yêu Vương lấy Đào (mặc định tắt = chỉ quét 1 lượt miễn phí)
	AutoJoinUnion    bool   `json:"autoJoinUnion"`
	TargetUnionID    int64  `json:"targetUnionId"`
	GiftCodes        string `json:"giftCodes"`     // newline-separated giftcodes
	ProxyList        string `json:"proxyList"`     // newline-separated proxies (1 proxy per acc)
	LoginDelaySec    int    `json:"loginDelaySec"` // stagger login seconds per shared IP
	MaxWorkers       int    `json:"maxWorkers"`
}

func DefaultLevelerConfig() LevelerConfig {
	return LevelerConfig{
		TargetTaskID:  lvTargetTaskID,
		TargetLevel:   lvTargetLevelTier2,
		DefaultRoleID: 0, // Chọn đại (ngẫu nhiên)
		AutoChop:      true,
		AutoTree:      true,
		AutoStage:     true,
		AutoSideTasks: true,
		AutoMailGift:  true,
		AutoRecvGems:  true,
		AutoJoinUnion: true,
		LoginDelaySec: 2,
		MaxWorkers:    10,
	}
}

// LevelerAccount is one managed account row in the leveler table.
type LevelerAccount struct {
	ID         string         `json:"id"` // username@serverId
	Group      string         `json:"group"`
	Username   string         `json:"username"`
	Password   string         `json:"password"`
	ServerID   int            `json:"serverId"`
	Proxy      string         `json:"proxy"`
	UID        uint64         `json:"uid"`
	NickName   string         `json:"nickName"`
	NewNick    string         `json:"newNick"`
	Level      int            `json:"level"`
	DreamLv    int            `json:"dreamLv"`
	Stage      int            `json:"stage"`
	RealmsID   int            `json:"realmsId"`
	FightValue string         `json:"fightValue"`
	CurTaskID  int            `json:"curTaskId"`
	CurTaskTxt string         `json:"curTaskTxt"`
	UnionID    int64          `json:"unionId"`
	UnionName  string         `json:"unionName"`
	Gems       int64          `json:"gems"`
	Peaches    int64          `json:"peaches"`
	Status     string         `json:"status"` // offline, online, running, done, error
	LastErr    string         `json:"lastErr"`
	Checked    bool           `json:"checked"`
	CustomCfg  *LevelerConfig `json:"customCfg,omitempty"`
}

type LevelerLogEntry struct {
	Time   string `json:"time"`
	AccID  string `json:"accId"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

type levelerPersistState struct {
	Groups   []string          `json:"groups"`
	Global   LevelerConfig     `json:"global"`
	Accounts []*LevelerAccount `json:"accounts"`
}

type LevelerUnionInfo struct {
	UnionID    int64  `json:"unionId"`
	Name       string `json:"name"`
	LeaderName string `json:"leaderName"`
	Members    int32  `json:"members"`
	MaxMembers int32  `json:"maxMembers"`
	IsFreedom  bool   `json:"isFreedom"`
	ServerID   int    `json:"serverId"`
}

// LevelerManager orchestrates multi-account Lv 1 -> #100081 runs.
type LevelerManager struct {
	mu             sync.Mutex
	savePath       string
	groups         []string
	global         LevelerConfig
	accounts       map[string]*LevelerAccount
	order          []string
	unionsByServer map[int][]LevelerUnionInfo

	sessions     map[string]*lvSession
	peachRetries map[string]int
	logs         []LevelerLogEntry
	sem         chan struct{}
	queueMu     sync.Mutex
	queue       []*lvSession
	queueCond   *sync.Cond
	loginGateMu sync.Mutex
	lastLoginBy map[string]time.Time // proxyKey ("direct" or proxy host) -> last login timestamp
}

func NewLevelerManager(savePath string) *LevelerManager {
	m := &LevelerManager{
		savePath:       savePath,
		groups:         []string{"Nhóm 1"},
		global:         DefaultLevelerConfig(),
		accounts:       map[string]*LevelerAccount{},
		unionsByServer: map[int][]LevelerUnionInfo{},
		sessions:       map[string]*lvSession{},
		sem:            make(chan struct{}, 10),
		lastLoginBy:    map[string]time.Time{},
	}
	m.queueCond = sync.NewCond(&m.queueMu)
	m.load()
	go m.queueDispatcher()
	return m
}

// queueDispatcher pops queued accounts in strict FIFO order and launches each
// one only when a worker slot (maxWorkers, default 10) becomes free.
func (m *LevelerManager) queueDispatcher() {
	for {
		m.queueMu.Lock()
		for len(m.queue) == 0 {
			m.queueCond.Wait()
		}
		sess := m.queue[0]
		m.queue = m.queue[1:]
		m.queueMu.Unlock()

		if sess == nil || !sess.running {
			continue
		}
		// Wait for a free slot in the current worker pool (strict FIFO!)
		m.mu.Lock()
		sem := m.sem
		m.mu.Unlock()
		select {
		case sem <- struct{}{}:
			go func(s *lvSession, slot chan struct{}) {
				defer func() { <-slot }()
				s.Run()
			}(sess, sem)
		case <-sess.ctx.Done():
			continue
		}
	}
}

// waitLoginTurn staggers logins on the same IP/proxy by delaySec (default 2s)
// and enforces a light 350ms global pace so 65 concurrent accounts never
// burst /player/login in the same millisecond.
func (m *LevelerManager) waitLoginTurn(ctx context.Context, proxyRaw string, delaySec int) bool {
	if delaySec <= 0 {
		delaySec = 2
	}
	key := strings.TrimSpace(proxyRaw)
	if key == "" {
		key = "direct"
	}
	m.loginGateMu.Lock()
	now := time.Now()
	var wait time.Duration
	if last, ok := m.lastLoginBy[key]; ok {
		need := time.Duration(delaySec) * time.Second
		if elapsed := now.Sub(last); elapsed < need {
			wait = need - elapsed
		}
	}
	if lastAll, ok := m.lastLoginBy["__all__"]; ok {
		if elapsed := now.Sub(lastAll); elapsed < 350*time.Millisecond {
			if w2 := 350*time.Millisecond - elapsed; w2 > wait {
				wait = w2
			}
		}
	}
	scheduled := now.Add(wait)
	m.lastLoginBy[key] = scheduled
	m.lastLoginBy["__all__"] = scheduled
	m.loginGateMu.Unlock()

	if wait <= 0 {
		return true
	}
	select {
	case <-time.After(wait):
		return true
	case <-ctx.Done():
		return false
	}
}

// AssignProxies assigns 1 proxy per account (1-to-1, wrapping round-robin if fewer proxies than accounts).
func (m *LevelerManager) AssignProxies(group string, proxies []string) int {
	var clean []string
	for _, p := range proxies {
		if s := strings.TrimSpace(p); s != "" {
			clean = append(clean, s)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := 0
	assigned := 0
	for _, id := range m.order {
		a := m.accounts[id]
		if a == nil {
			continue
		}
		if group != "" && a.Group != group {
			continue
		}
		if len(clean) == 0 {
			a.Proxy = ""
		} else {
			a.Proxy = clean[idx%len(clean)]
			idx++
		}
		assigned++
	}
	m.saveLocked()
	return assigned
}

func (m *LevelerManager) load() {
	if m.savePath == "" {
		return
	}
	raw, err := os.ReadFile(m.savePath)
	if err != nil {
		return
	}
	var st levelerPersistState
	if err := json.Unmarshal(raw, &st); err != nil {
		return
	}
	if len(st.Groups) > 0 {
		m.groups = st.Groups
	}
	if st.Global.TargetTaskID > 0 {
		m.global = st.Global
		// Auto-upgrade legacy #100073 default to Mức 2 (#100100 + Lv 60).
		if m.global.TargetTaskID == 100073 {
			m.global.TargetTaskID = lvTargetTaskID
			if m.global.TargetLevel == 0 {
				m.global.TargetLevel = lvTargetLevelTier2
			}
		}
	}
	if m.global.MaxWorkers <= 0 {
		m.global.MaxWorkers = 10
	}
	m.sem = make(chan struct{}, m.global.MaxWorkers)
	for _, a := range st.Accounts {
		if a == nil || a.ID == "" {
			continue
		}
		if a.Status == "running" || a.Status == "online" || a.Status == "queued" {
			a.Status = "offline"
		}
		m.accounts[a.ID] = a
		m.order = append(m.order, a.ID)
		m.ensureGroupLocked(a.Group)
	}
}

func (m *LevelerManager) saveLocked() {
	if m.savePath == "" {
		return
	}
	st := levelerPersistState{
		Groups:   append([]string(nil), m.groups...),
		Global:   m.global,
		Accounts: make([]*LevelerAccount, 0, len(m.order)),
	}
	for _, id := range m.order {
		if a := m.accounts[id]; a != nil {
			cp := *a
			st.Accounts = append(st.Accounts, &cp)
		}
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err == nil {
		_ = os.WriteFile(m.savePath, b, 0644)
	}
}

func (m *LevelerManager) ensureGroupLocked(g string) string {
	g = strings.TrimSpace(g)
	if g == "" {
		if len(m.groups) > 0 {
			return m.groups[0]
		}
		g = "Nhóm 1"
	}
	for _, x := range m.groups {
		if x == g {
			return g
		}
	}
	m.groups = append(m.groups, g)
	return g
}

func (m *LevelerManager) addLog(accID, name, detail string) {
	m.mu.Lock()
	m.logs = append(m.logs, LevelerLogEntry{
		Time:   time.Now().In(ictZone).Format("15:04:05"),
		AccID:  accID,
		Name:   name,
		Detail: detail,
	})
	if len(m.logs) > 600 {
		m.logs = m.logs[len(m.logs)-600:]
	}
	m.mu.Unlock()
}

// ImportRows upserts imported rows from Excel/CSV/Google Sheet.
func (m *LevelerManager) ImportRows(rows []LevelerImportRow) (added, updated int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		if r.Username == "" || r.Password == "" || r.ServerID <= 0 {
			continue
		}
		grp := m.ensureGroupLocked(r.Group)
		id := fmt.Sprintf("%s@%d", r.Username, r.ServerID)
		if ex, ok := m.accounts[id]; ok {
			ex.Password = r.Password
			ex.Group = grp
			if r.NickName != "" {
				ex.NewNick = r.NickName
			}
			if r.UnionID > 0 {
				ex.UnionID = r.UnionID
			}
			if r.Proxy != "" {
				ex.Proxy = r.Proxy
			}
			updated++
		} else {
			a := &LevelerAccount{
				ID:       id,
				Group:    grp,
				Username: r.Username,
				Password: r.Password,
				ServerID: r.ServerID,
				Proxy:    r.Proxy,
				NewNick:  r.NickName,
				UnionID:  r.UnionID,
				Status:   "offline",
				Checked:  true,
			}
			m.accounts[id] = a
			m.order = append(m.order, id)
			added++
		}
	}
	m.saveLocked()
	return added, updated
}

func (m *LevelerManager) AddGroup(name string) {
	m.mu.Lock()
	m.ensureGroupLocked(name)
	m.saveLocked()
	m.mu.Unlock()
}

func (m *LevelerManager) DeleteGroup(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.groups) <= 1 {
		return
	}
	var keep []string
	for _, g := range m.groups {
		if g != name {
			keep = append(keep, g)
		}
	}
	if len(keep) == 0 {
		keep = []string{"Nhóm 1"}
	}
	m.groups = keep
	// Stop & remove accounts in deleted group
	var newOrder []string
	for _, id := range m.order {
		a := m.accounts[id]
		if a != nil && a.Group == name {
			if s := m.sessions[id]; s != nil {
				s.Close()
				delete(m.sessions, id)
			}
			delete(m.accounts, id)
			continue
		}
		newOrder = append(newOrder, id)
	}
	m.order = newOrder
	m.saveLocked()
}

func (m *LevelerManager) DeleteAccount(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		s.Close()
		delete(m.sessions, id)
	}
	delete(m.accounts, id)
	var newOrder []string
	for _, oid := range m.order {
		if oid != id {
			newOrder = append(newOrder, oid)
		}
	}
	m.order = newOrder
	m.saveLocked()
}

func (m *LevelerManager) SetChecked(ids []string, checked bool) {
	m.mu.Lock()
	for _, id := range ids {
		if a := m.accounts[id]; a != nil {
			a.Checked = checked
		}
	}
	m.saveLocked()
	m.mu.Unlock()
}

func (m *LevelerManager) UpdateConfig(scope, accID string, cfg LevelerConfig) {
	if cfg.TargetTaskID <= 0 {
		cfg.TargetTaskID = lvTargetTaskID
	}
	if cfg.TargetLevel < 0 {
		cfg.TargetLevel = 0
	}
	if cfg.TargetLevel > 200 {
		cfg.TargetLevel = 200
	}
	if cfg.DefaultRoleID < 0 || cfg.DefaultRoleID > 3 {
		cfg.DefaultRoleID = 0
	}
	if cfg.MaxWorkers <= 0 {
		cfg.MaxWorkers = 65
	}
	if cfg.MaxWorkers > 65 {
		cfg.MaxWorkers = 65
	}
	m.mu.Lock()
	if scope == "single" && accID != "" {
		if a := m.accounts[accID]; a != nil {
			cp := cfg
			a.CustomCfg = &cp
		}
	} else {
		m.global = cfg
		if cap(m.sem) != cfg.MaxWorkers {
			m.sem = make(chan struct{}, cfg.MaxWorkers)
		}
	}
	m.saveLocked()
	m.mu.Unlock()
}

func (m *LevelerManager) effectiveCfgLocked(a *LevelerAccount) LevelerConfig {
	cfg := m.global
	if a != nil && a.CustomCfg != nil {
		cfg = *a.CustomCfg
	}
	if a != nil && a.UnionID > 0 && cfg.TargetUnionID == 0 {
		cfg.TargetUnionID = a.UnionID
	}
	return cfg
}

func (m *LevelerManager) schedulePeachRetry(accID string, delay time.Duration, maxRetries int) (int, bool) {
	if maxRetries <= 0 {
		maxRetries = 6
	}
	m.mu.Lock()
	if m.peachRetries == nil {
		m.peachRetries = map[string]int{}
	}
	if m.peachRetries[accID] >= maxRetries {
		n := m.peachRetries[accID]
		m.mu.Unlock()
		return n, false
	}
	m.peachRetries[accID]++
	attempt := m.peachRetries[accID]
	m.mu.Unlock()
	time.AfterFunc(delay, func() {
		m.mu.Lock()
		a := m.accounts[accID]
		if a == nil || a.Status == "done" || a.Status == "running" {
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
		m.StartAccounts([]string{accID})
	})
	return attempt, true
}

func (m *LevelerManager) clearPeachRetry(accID string) {
	m.mu.Lock()
	delete(m.peachRetries, accID)
	m.mu.Unlock()
}

// StartAccounts enqueues leveling workers in strict table order (FIFO).
// At most MaxWorkers (default 10) accounts run simultaneously; when one
// finishes or errors out, the next queued account starts automatically.
func (m *LevelerManager) StartAccounts(ids []string) int {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var toQueue []*lvSession
	m.mu.Lock()
	for _, id := range m.order {
		if !want[id] {
			continue
		}
		a := m.accounts[id]
		if a == nil {
			continue
		}
		if s := m.sessions[id]; s != nil && s.running {
			continue
		}
		a.Status = "queued"
		a.LastErr = ""
		cfg := m.effectiveCfgLocked(a)
		sess := newLvSession(m, a, cfg)
		m.sessions[id] = sess
		toQueue = append(toQueue, sess)
	}
	m.mu.Unlock()

	if len(toQueue) > 0 {
		m.queueMu.Lock()
		m.queue = append(m.queue, toQueue...)
		m.queueCond.Broadcast()
		m.queueMu.Unlock()
	}
	return len(toQueue)
}

// StopAccounts pauses/stops leveling loops (keeps or closes socket cleanly).
func (m *LevelerManager) StopAccounts(ids []string, logout bool) int {
	stopped := 0
	m.mu.Lock()
	for _, id := range ids {
		if s := m.sessions[id]; s != nil {
			s.Close()
			delete(m.sessions, id)
			stopped++
		}
		if a := m.accounts[id]; a != nil {
			if logout || a.Status == "queued" {
				a.Status = "offline"
			} else if a.Status == "running" {
				a.Status = "online"
			}
		}
	}
	m.saveLocked()
	m.mu.Unlock()
	return stopped
}

func (m *LevelerManager) Snapshot() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := make([]*LevelerAccount, 0, len(m.order))
	for _, id := range m.order {
		if a := m.accounts[id]; a != nil {
			cp := *a
			accs = append(accs, &cp)
		}
	}
	logs := append([]LevelerLogEntry(nil), m.logs...)
	unions := map[int][]LevelerUnionInfo{}
	for sv, list := range m.unionsByServer {
		unions[sv] = append([]LevelerUnionInfo(nil), list...)
	}
	return map[string]any{
		"groups":         append([]string(nil), m.groups...),
		"global":         m.global,
		"accounts":       accs,
		"logs":           logs,
		"unionsByServer": unions,
	}
}

func (m *LevelerManager) setUnionList(serverID int, list []LevelerUnionInfo) {
	if serverID <= 0 || len(list) == 0 {
		return
	}
	m.mu.Lock()
	m.unionsByServer[serverID] = append([]LevelerUnionInfo(nil), list...)
	m.mu.Unlock()
}

// FetchUnionList queries live unions from an online session (preferring accID,
// then any online session on serverID, then any online session).
func (m *LevelerManager) FetchUnionList(accID string, serverID int) ([]LevelerUnionInfo, int, error) {
	m.mu.Lock()
	var sess *lvSession
	if accID != "" {
		if s := m.sessions[accID]; s != nil && s.conn != nil {
			sess = s
		}
	}
	if sess == nil && serverID > 0 {
		for _, s := range m.sessions {
			if s != nil && s.conn != nil && s.acc != nil && s.acc.ServerID == serverID {
				sess = s
				break
			}
		}
	}
	if sess == nil {
		for _, s := range m.sessions {
			if s != nil && s.conn != nil {
				sess = s
				break
			}
		}
	}
	m.mu.Unlock()
	if sess == nil {
		return nil, serverID, fmt.Errorf("chưa có tài khoản nào đang online để tải danh sách Bang")
	}
	resp, err := sess.call(lvCmdUnionList, "0837", nil, 5*time.Second)
	if err != nil {
		return nil, sess.acc.ServerID, err
	}
	list := parseUnionList(resp, sess.acc.ServerID)
	m.setUnionList(sess.acc.ServerID, list)
	return list, sess.acc.ServerID, nil
}

func (m *LevelerManager) AllAccountsSnapshot() []*LevelerAccount {
	m.mu.Lock()
	defer m.mu.Unlock()
	accs := make([]*LevelerAccount, 0, len(m.order))
	for _, id := range m.order {
		if a := m.accounts[id]; a != nil {
			cp := *a
			accs = append(accs, &cp)
		}
	}
	return accs
}

// ─── Main Quest #100000..#100073 Spec Table ──────────────────────────────────

type lvTaskSpec struct {
	CType  int
	Param1 int
	Param2 int
	Label  string
}

var lvMainQuestTable = map[int]lvTaskSpec{
	100000: {2, 1, 0, "Chặt cây 1 lần"},
	100001: {44, 5, 0, "Mặc 5 trang bị"},
	100002: {71, 3, 0, "Tách 3 trang bị"},
	100003: {45, 100, 0, "Tách đồ nhận 100 Linh Thạch"},
	100004: {70, 2, 2, "Mặc 2 đồ phẩm Lục+"},
	100005: {2, 5, 0, "Chặt cây 5 lần"},
	100006: {70, 2, 3, "Mặc 3 đồ phẩm Lục+"},
	100007: {51, 1, 0, "Khiêu chiến ải 1 lần"},
	100008: {3, 1, 0, "Vượt ải 1"},
	100009: {2, 5, 0, "Chặt cây 5 lần"},
	100010: {71, 5, 0, "Tách 5 trang bị"},
	100011: {21, 4, 0, "Đạt cấp 4"},
	100012: {3, 2, 0, "Vượt ải 2"},
	100013: {46, 2, 0, "Tiên Thụ đạt cấp 2"},
	100014: {3, 3, 0, "Vượt ải 3"},
	100015: {21, 5, 0, "Đạt cấp 5"},
	100016: {3, 4, 0, "Vượt ải 4"},
	100017: {2, 10, 0, "Chặt cây 10 lần"},
	100018: {46, 3, 0, "Tiên Thụ đạt cấp 3"},
	100019: {52, 2, 0, "Độ kiếp đến cảnh giới 2"},
	100020: {3, 5, 0, "Vượt ải 5"},
	100021: {45, 100, 0, "Tách đồ nhận 100 Linh Thạch"},
	100022: {21, 7, 0, "Đạt cấp 7"},
	100023: {3, 6, 0, "Vượt ải 6"},
	100024: {70, 3, 2, "Mặc 2 đồ phẩm Lam+"},
	100025: {21, 8, 0, "Đạt cấp 8"},
	100026: {3, 8, 0, "Vượt ải 8"},
	100027: {2, 10, 0, "Chặt cây 10 lần"},
	100028: {21, 9, 0, "Đạt cấp 9"},
	100029: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100030: {30, 10, 0, "Tăng cấp Vật Cưỡi 10 lần"},
	100031: {46, 4, 0, "Tiên Thụ đạt cấp 4"},
	100032: {3, 10, 0, "Vượt ải 10"},
	100033: {2, 10, 0, "Chặt cây 10 lần"},
	100034: {21, 10, 0, "Đạt cấp 10"},
	100035: {52, 3, 0, "Độ kiếp đến cảnh giới 3"},
	100036: {2, 10, 0, "Chặt cây 10 lần"},
	100037: {45, 200, 0, "Tách đồ nhận 200 Linh Thạch"},
	100038: {21, 11, 0, "Đạt cấp 11"},
	100039: {3, 11, 0, "Vượt ải 11"},
	100040: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100041: {21, 12, 0, "Đạt cấp 12"},
	100042: {3, 12, 0, "Vượt ải 12"},
	100043: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100044: {21, 13, 0, "Đạt cấp 13"},
	100045: {3, 13, 0, "Vượt ải 13"},
	100046: {71, 5, 0, "Tách 5 trang bị"},
	100047: {3, 14, 0, "Vượt ải 14"},
	100048: {67, 1, 0, "Thu thập Phúc Địa 1 lần"},
	100049: {24, 2, 0, "Mua Tiểu Yêu Phúc Địa thứ 2"},
	100050: {63, 1, 0, "Thu thập Phúc Địa nhà khác 1 lần"},
	100051: {2, 10, 0, "Chặt cây 10 lần"},
	100052: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100053: {21, 15, 0, "Đạt cấp 15"},
	100054: {52, 4, 0, "Độ kiếp đến cảnh giới 4"},
	100055: {2, 10, 0, "Chặt cây 10 lần"},
	100056: {71, 5, 0, "Tách 5 trang bị"},
	100057: {70, 4, 2, "Mặc 2 đồ phẩm Tím+"},
	100058: {21, 18, 0, "Đạt cấp 18"},
	100059: {3, 15, 0, "Vượt ải 15"},
	100060: {27, 1, 0, "Khiêu chiến Yêu Vương (đánh tới hết)"},
	100061: {21, 20, 0, "Đạt cấp 20"},
	100062: {2, 10, 0, "Chặt cây 10 lần"},
	100063: {3, 16, 0, "Vượt ải 16"},
	100064: {41, 10, 0, "Tặng quà Tiên Hữu 10 lần"},
	100065: {76, 10, 0, "Tiên Hữu du ngoạn 10 lần"},
	100066: {21, 22, 0, "Đạt cấp 22"},
	100067: {52, 5, 0, "Độ kiếp đến cảnh giới 5"},
	100068: {39, 1, 0, "Khiêu chiến Dị Thú Xâm Lược 1 lần"},
	100069: {53, 1, 0, "Ra trận Linh Thú 1 lần"},
	100070: {36, 1, 0, "Triệu hồi Linh Thú 1 lần"},
	100071: {54, 1, 0, "Tăng cấp Linh Thú 1 lần"},
	100072: {3, 18, 0, "Vượt ải 18"},
	100073: {68, 1, 0, "Tạo hoặc xin vào Bang"},
	100074: {21, 25, 0, "Đạt cấp 25"},
	100075: {2, 10, 0, "Chặt cây 10 lần"},
	100076: {3, 19, 0, "Vượt ải 19"},
	100077: {70, 5, 2, "Mặc 2 đồ phẩm Vàng+"},
	100078: {21, 28, 0, "Đạt cấp 28"},
	100079: {3, 20, 0, "Vượt ải 20"},
	100080: {52, 6, 0, "Độ kiếp đến cảnh giới 6"},
	100081: {2, 10, 0, "Chặt cây 10 lần (Mở Sự Kiện)"},
	100082: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100083: {71, 5, 0, "Tách 5 trang bị"},
	100084: {3, 21, 0, "Vượt ải 21"},
	100085: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100086: {3, 22, 0, "Vượt ải 22"},
	100087: {2, 10, 0, "Chặt cây 10 lần"},
	100088: {71, 5, 0, "Tách 5 trang bị"},
	100089: {21, 32, 0, "Đạt cấp 32"},
	100090: {2, 10, 0, "Chặt cây 10 lần"},
	100091: {71, 5, 0, "Tách 5 trang bị"},
	100092: {21, 33, 0, "Đạt cấp 33"},
	100093: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100094: {30, 3, 0, "Tăng cấp Vật Cưỡi 3 lần"},
	100095: {2, 5, 0, "Chặt cây 5 lần"},
	100096: {21, 35, 0, "Đạt cấp 35"},
	100097: {52, 7, 0, "Độ kiếp đến cảnh giới 7"},
	100098: {34, 1, 0, "Thu hút Tinh Quái 1 lần"},
	100099: {69, 1, 0, "Ghép Tinh Quái 1 lần"},
	100100: {57, 1, 0, "Tăng cấp Tinh Quái 1 lần"},
	100101: {2, 10, 0, "Chặt cây 10 lần"},
	100102: {21, 39, 0, "Đạt cấp 39"},
	100103: {3, 27, 0, "Vượt ải 27"},
	100104: {71, 10, 0, "Tách 10 trang bị"},
	100105: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100106: {2, 10, 0, "Chặt cây 10 lần"},
	100107: {71, 5, 0, "Tách 5 trang bị"},
	100108: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100109: {3, 28, 0, "Vượt ải 28"},
	100110: {71, 10, 0, "Tách 10 trang bị"},
	100111: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100112: {2, 10, 0, "Chặt cây 10 lần"},
	100113: {71, 5, 0, "Tách 5 trang bị"},
	100114: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100115: {3, 29, 0, "Vượt ải 29"},
	100116: {71, 10, 0, "Tách 10 trang bị"},
	100117: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100118: {2, 10, 0, "Chặt cây 10 lần"},
	100119: {71, 5, 0, "Tách 5 trang bị"},
	100120: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100121: {2, 10, 0, "Chặt cây 10 lần"},
	100122: {52, 8, 0, "Độ kiếp đến cảnh giới 8"},
	100123: {3, 32, 0, "Vượt ải 32"},
	100124: {71, 10, 0, "Tách 10 trang bị"},
	100125: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100126: {2, 10, 0, "Chặt cây 10 lần"},
	100127: {71, 5, 0, "Tách 5 trang bị"},
	100128: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100129: {3, 33, 0, "Vượt ải 33"},
	100130: {71, 10, 0, "Tách 10 trang bị"},
	100131: {2, 10, 0, "Chặt cây 10 lần"},
	100132: {21, 47, 0, "Đạt cấp 47"},
	100133: {3, 35, 0, "Vượt ải 35"},
	100134: {71, 10, 0, "Tách 10 trang bị"},
	100135: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100136: {2, 10, 0, "Chặt cây 10 lần"},
	100137: {71, 5, 0, "Tách 5 trang bị"},
	100138: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100139: {3, 36, 0, "Vượt ải 36"},
	100140: {71, 10, 0, "Tách 10 trang bị"},
	100141: {2, 10, 0, "Chặt cây 10 lần"},
	100142: {52, 9, 0, "Độ kiếp đến cảnh giới 9"},
	100143: {3, 38, 0, "Vượt ải 38"},
	100144: {71, 10, 0, "Tách 10 trang bị"},
	100145: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100146: {2, 10, 0, "Chặt cây 10 lần"},
	100147: {71, 5, 0, "Tách 5 trang bị"},
	100148: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100149: {3, 39, 0, "Vượt ải 39"},
	100150: {71, 10, 0, "Tách 10 trang bị"},
	100151: {2, 10, 0, "Chặt cây 10 lần"},
	100152: {21, 53, 0, "Đạt cấp 53"},
	100153: {3, 42, 0, "Vượt ải 42"},
	100154: {71, 10, 0, "Tách 10 trang bị"},
	100155: {28, 1, 0, "Khiêu chiến Đấu Pháp 1 lần"},
	100156: {2, 10, 0, "Chặt cây 10 lần"},
	100157: {71, 5, 0, "Tách 5 trang bị"},
	100158: {45, 300, 0, "Tách đồ nhận 300 Linh Thạch"},
	100159: {3, 43, 0, "Vượt ải 43"},
	100160: {71, 10, 0, "Tách 10 trang bị"},
	100161: {2, 10, 0, "Chặt cây 10 lần"},
	100162: {52, 10, 0, "Độ kiếp đến cảnh giới 10"},
}

func lvTaskLabel(id int) string {
	if sp, ok := lvMainQuestTable[id]; ok {
		return fmt.Sprintf("#%d · %s", id, sp.Label)
	}
	if id > 0 {
		return fmt.Sprintf("#%d", id)
	}
	return "—"
}

// ─── Lightweight Isolated WebSocket Session ──────────────────────────────────

type lvTaskState struct {
	ID    int32
	Value string
	State int32 // 0=unclaimed (in-progress or ready), 1=claimed
}

type lvSession struct {
	mgr     *LevelerManager
	acc     *LevelerAccount
	cfg     LevelerConfig
	ctx     context.Context
	cancel  context.CancelFunc
	conn    *websocket.Conn
	writeMu sync.Mutex
	running bool

	mu         sync.Mutex
	uid        uint64
	roleID     int32
	nickName   string
	realmsID    int32
	realmExp    string
	lastChopAt  time.Time
	lastSideClm time.Time
	realmFails  int
	level      int32
	dreamLv    int32
	dreamEnd   int64
	passStage  int32
	fightVal   string
	unionID    int64
	bag        map[int32]int64
	tasks      map[int32]*lvTaskState
	undealEqs          []lvUnDealEq
	petIDs             []int32
	relativeID         int32
	wildBossRepeatUsed int32
	spirits            map[int32]int32 // spiritId -> lv (unlocked spirits)
	spiritBattleIDs    []int32
	spiritFreeAdUsed   int32
	actionCooldown     map[string]time.Time
	lastClaimTry       map[int32]time.Time
	lastFarmPulse      time.Time

	waitMu  sync.Mutex
	waiters map[string][]chan []byte
}

type lvUnDealEq struct {
	ID         int64
	Quality    int32
	FightValue float64
}

func newLvSession(mgr *LevelerManager, acc *LevelerAccount, cfg LevelerConfig) *lvSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &lvSession{
		mgr:            mgr,
		acc:            acc,
		cfg:            cfg,
		ctx:            ctx,
		cancel:         cancel,
		running:        true,
		bag:            map[int32]int64{},
		tasks:          map[int32]*lvTaskState{},
		spirits:        map[int32]int32{},
		actionCooldown: map[string]time.Time{},
		lastClaimTry:   map[int32]time.Time{},
		lastFarmPulse:  time.Now(),
		waiters:        map[string][]chan []byte{},
	}
}

func (s *lvSession) canAct(key string) bool {
	s.mu.Lock()
	until := s.actionCooldown[key]
	s.mu.Unlock()
	return until.IsZero() || time.Now().After(until)
}

func (s *lvSession) setCooldown(key string, d time.Duration) {
	s.mu.Lock()
	if s.actionCooldown == nil {
		s.actionCooldown = map[string]time.Time{}
	}
	s.actionCooldown[key] = time.Now().Add(d)
	s.mu.Unlock()
}

func (s *lvSession) clearCooldown(key string) {
	s.mu.Lock()
	delete(s.actionCooldown, key)
	s.mu.Unlock()
}

// isGoalReachedLocked returns true when both TargetTaskID and TargetLevel
// (if configured > 0) are satisfied. Caller must hold s.mu.
func (s *lvSession) isGoalReachedLocked(tid int) bool {
	targetTask := s.cfg.TargetTaskID
	if targetTask <= 0 {
		targetTask = lvTargetTaskID
	}
	targetLv := s.cfg.TargetLevel
	if targetLv > 0 && int(s.level) < targetLv {
		return false
	}
	if tid > targetTask {
		return true
	}
	if tid == 0 && s.unionID > 0 {
		if targetLv > 0 {
			return int(s.level) >= targetLv
		}
		if targetTask <= 100073 {
			return s.level >= 22
		}
		if targetTask <= 100081 {
			return s.level >= 28 && s.realmsID >= 6
		}
		return s.level >= 35 && s.realmsID >= 7
	}
	return false
}

// realmCapLevel returns the level cap where player MUST break through (Độ Kiếp)
// before they can level up further. Verified from GameTaskDB 150001..150028.
func realmCapLevel(realmsID int32) int32 {
	switch realmsID {
	case 1:
		return 5
	case 2:
		return 10
	case 3:
		return 15
	case 4:
		return 22
	case 5:
		return 29
	case 6:
		return 35
	case 7:
		return 42
	case 8:
		return 49
	case 9:
		return 55
	case 10:
		return 69
	default:
		if realmsID > 0 && realmsID%5 == 0 {
			return realmsID
		}
		return 0
	}
}

func (s *lvSession) Close() {
	s.running = false
	s.cancel()
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

func (s *lvSession) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	nm := s.acc.Username
	if s.nickName != "" {
		nm = s.nickName
	}
	s.mgr.addLog(s.acc.ID, nm, msg)
}

func (s *lvSession) syncToAccount(status, lastErr string) {
	s.mu.Lock()
	uid := s.uid
	nick := s.nickName
	lv := int(s.level)
	dlv := int(s.dreamLv)
	stg := int(s.passStage)
	rlm := int(s.realmsID)
	fv := s.fightVal
	gems := s.bag[100000]
	peaches := s.bag[100004]
	unID := s.unionID
	curTid := s.activeMainTaskLocked()
	s.mu.Unlock()

	s.mgr.mu.Lock()
	if a := s.mgr.accounts[s.acc.ID]; a != nil {
		if uid > 0 {
			a.UID = uid
		}
		if nick != "" {
			a.NickName = nick
		}
		if lv > 0 {
			a.Level = lv
		}
		if dlv > 0 {
			a.DreamLv = dlv
		}
		if stg > 0 {
			a.Stage = stg
		}
		if rlm > 0 {
			a.RealmsID = rlm
		}
		if fv != "" {
			a.FightValue = fv
		}
		a.Gems = gems
		a.Peaches = peaches
		if unID > 0 {
			a.UnionID = unID
			if a.UnionName == "" {
				a.UnionName = fmt.Sprintf("Bang #%d", unID)
			}
		}
		if curTid > 0 {
			a.CurTaskID = curTid
			a.CurTaskTxt = lvTaskLabel(curTid)
		}
		if status != "" {
			a.Status = status
		}
		if lastErr != "" {
			a.LastErr = lastErr
		}
	}
	s.mgr.mu.Unlock()
}

func (s *lvSession) activeMainTaskLocked() int {
	best := 0
	for id, t := range s.tasks {
		if id >= 100000 && id <= 101500 && t.State == 0 {
			if best == 0 || int(id) < best {
				best = int(id)
			}
		}
	}
	return best
}

func (s *lvSession) sendRaw(cmdHex string, payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.conn == nil {
		return fmt.Errorf("not connected")
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return s.conn.WriteMessage(websocket.BinaryMessage, pack.Pack(cmdHex, payload, s.uid))
}

func (s *lvSession) call(cmdHex, respHex string, payload []byte, timeout time.Duration) ([]byte, error) {
	ch := make(chan []byte, 1)
	s.waitMu.Lock()
	s.waiters[respHex] = append(s.waiters[respHex], ch)
	s.waitMu.Unlock()

	if err := s.sendRaw(cmdHex, payload); err != nil {
		return nil, err
	}
	select {
	case data := <-ch:
		return data, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("timeout %s", cmdHex)
	case <-s.ctx.Done():
		return nil, context.Canceled
	}
}

func (s *lvSession) Run() {
	if !s.running {
		return
	}
	s.syncToAccount("running", "")
	proxyRaw := strings.TrimSpace(s.acc.Proxy)
	if !s.mgr.waitLoginTurn(s.ctx, proxyRaw, s.cfg.LoginDelaySec) {
		return
	}
	if proxyRaw != "" {
		s.logf("Đang đăng nhập SV %d qua Proxy %s...", s.acc.ServerID, proxyShortLabel(proxyRaw))
	} else {
		s.logf("Đang đăng nhập SV %d (IP trực tiếp)...", s.acc.ServerID)
	}
	token, wsURL, pid, err := request.LoginWithProxy(s.acc.Username, s.acc.Password, s.acc.ServerID, proxyRaw)
	if err != nil {
		s.logf("Đăng nhập thất bại: %v", err)
		s.syncToAccount("error", err.Error())
		return
	}
	s.uid = pid

	dialer, err := request.NewWSDialer(proxyRaw, 15*time.Second)
	if err != nil {
		s.logf("Lỗi cấu hình Proxy WS: %v", err)
		s.syncToAccount("error", err.Error())
		return
	}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		s.logf("Lỗi kết nối WebSocket: %v", err)
		s.syncToAccount("error", err.Error())
		return
	}
	s.conn = conn
	defer s.Close()

	go s.readLoop()
	go s.pingLoop()
	if s.cfg.AutoRecvGems {
		go s.sendGiftLoop()
	}

	authMsg, _ := pb.Marshal(&proto.Auth{
		Token:  token,
		Locale: "vi_vn",
		Status: pb.Bool(false),
	})
	if err := s.sendRaw(AUTH_CMD, authMsg); err != nil {
		s.logf("Lỗi gửi Auth: %v", err)
		s.syncToAccount("error", err.Error())
		return
	}

	// Wait briefly for login sync pushes (PlayerData, Attribute, Bag, Task)
	select {
	case <-time.After(1500 * time.Millisecond):
	case <-s.ctx.Done():
		s.logf("Ngắt kết nối ngay sau khi gửi Auth (server đóng WS)")
		s.syncToAccount("error", "Server đóng WS sau Auth")
		return
	}

	s.mu.Lock()
	needRole := s.roleID == 0 && s.nickName == ""
	s.mu.Unlock()
	if needRole {
		s.doCreateRole()
	}

	s.syncToAccount("running", "")
	if s.cfg.TargetLevel > 0 {
		s.logf("Online (UID %d) — bắt đầu cày tới Lv %d & NV #%d", s.uid, s.cfg.TargetLevel, s.cfg.TargetTaskID)
	} else {
		s.logf("Online (UID %d) — bắt đầu cày tới NV #%d", s.uid, s.cfg.TargetTaskID)
	}

	// Step 1: Mail + GiftCodes + collect any pending Homeland rewards (one-time on start)
	if s.cfg.AutoMailGift {
		s.doMailAndGiftCodes()
	}
	if s.cfg.AutoSideTasks {
		_, _ = s.call(lvCmdHomelandReward, "0429", nil, 3*time.Second)
	}

	// Main Quest State-Machine Loop
	stalls := 0
	zeroPeachStalls := 0
	lastProgressKey := ""
	lastProgressAt := time.Now()
	handleDisconnect := func() {
		if s.running {
			s.logf("⚠ Mất kết nối WebSocket — nhường slot cho acc tiếp theo")
			s.syncToAccount("error", "Mất kết nối WebSocket")
		}
	}
	for s.running {
		select {
		case <-s.ctx.Done():
			handleDisconnect()
			return
		default:
		}

		// Always claim any ready tasks first (batch 20503)
		claimed := s.claimReadyTasks()
		if claimed > 0 {
			stalls = 0
			s.syncToAccount("running", "")
		}

		// Resolve any pending chopped equipment first
		if s.cfg.AutoChop {
			s.dealPendingEquipment()
		}

		s.mu.Lock()
		tid := s.activeMainTaskLocked()
		curKey := fmt.Sprintf("%d:%d:%d:%d:%d:%s", tid, s.level, s.dreamLv, s.passStage, s.realmsID, s.realmExp)
		curPeaches := s.bag[100004]
		curLv := s.level
		s.mu.Unlock()
		if curKey != lastProgressKey {
			lastProgressKey = curKey
			lastProgressAt = time.Now()
			zeroPeachStalls = 0
		} else if time.Since(lastProgressAt) >= 3*time.Minute {
			msg := fmt.Sprintf("Kẹt >3p tại NV #%d (Lv %d, Đào=%d)", tid, curLv, curPeaches)
			s.logf("⛔ %s — tạm dừng nhường slot cho acc tiếp theo!", msg)
			s.syncToAccount("error", msg)
			return
		}

		s.mu.Lock()
		goalReached := s.isGoalReachedLocked(tid)
		needFarmPulse := s.cfg.AutoSideTasks && tid >= 100048 && time.Since(s.lastFarmPulse) >= 10*time.Minute
		if needFarmPulse {
			s.lastFarmPulse = time.Now()
		}
		s.mu.Unlock()
		if goalReached {
			if s.cfg.AutoJoinUnion && s.unionID == 0 {
				s.doJoinUnion()
			}
			s.mgr.clearPeachRetry(s.acc.ID)
			s.syncToAccount("done", "")
			if s.cfg.TargetLevel > 0 {
				s.logf("✅ Đã xong mục tiêu Lv %d & NV #%d (hiện Lv %d) — nhường lượt cho acc tiếp theo!", s.cfg.TargetLevel, s.cfg.TargetTaskID, curLv)
			} else {
				s.logf("✅ Đã xong NV #%d (mở khóa mục tiêu) — nhường lượt cho acc tiếp theo!", s.cfg.TargetTaskID)
			}
			return
		}
		// Auto-apply to TargetUnionID for ANY account >= Lv 30 (or past #100073) that still has unionID == 0,
		// so accounts never miss applying even if they paused/reconnected before TargetLevel (e.g. Lv 60).
		s.mu.Lock()
		noUnionYet := s.unionID == 0
		s.mu.Unlock()
		if s.cfg.AutoJoinUnion && noUnionYet && (curLv >= 30 || tid > 100073) && s.canAct("joinUnion") {
			if s.doJoinUnion() {
				s.syncToAccount("running", "")
			}
		}
		if needFarmPulse {
			if s.cfg.AutoMailGift {
				_, _ = s.call(lvCmdMailGetAll, "022b", nil, 3*time.Second)
			}
			_, _ = s.call(lvCmdHomelandReward, "0429", nil, 3*time.Second)
			_ = s.doHomelandTask(67)
		}

		maxPeachRetries := 6
		retryDelay := 6 * time.Minute
		if s.cfg.TargetLevel >= 50 {
			maxPeachRetries = 24
			retryDelay = 8 * time.Minute
		}

		// Proactive Peach/LinhThach protection at Lv 15 (#100054):
		// Upgrading Tiên Thụ Lv 4->5 (#150009) requires 12,000 Linh Thạch.
		// Never burn peaches down to 0 if remaining peaches cannot reach 12,000 Linh Thạch;
		// instead harvest/dispatch Homeland workers early and auto-requeue in 6 minutes!
		if tid == 100054 {
			s.mu.Lock()
			dlv := s.dreamLv
			lthach := s.bag[100003]
			peaches := s.bag[100004]
			s.mu.Unlock()
			if dlv == 4 && lthach < 12000 && peaches <= 10 && lthach+peaches*40 < 12000 {
				if s.cfg.AutoSideTasks {
					_, _ = s.call(lvCmdHomelandReward, "0429", nil, 3*time.Second)
					_ = s.doHomelandTask(67)
					_ = s.doHomelandTask(63)
				}
				s.mu.Lock()
				lthach = s.bag[100003]
				peaches = s.bag[100004]
				s.mu.Unlock()
				if lthach < 12000 && peaches <= 10 && lthach+peaches*40 < 12000 {
					if attempt, ok := s.mgr.schedulePeachRetry(s.acc.ID, retryDelay, maxPeachRetries); ok {
						msg := fmt.Sprintf("Giữ %d Đào chờ Phúc Địa (LinhThạch %d/12000 · lần %d/%d)", peaches, lthach, attempt, maxPeachRetries)
						s.logf("🛡️ %s — nhường slot, tự chạy lại sau %v!", msg, retryDelay)
						s.syncToAccount("queued", msg)
						return
					}
				}
			}
		}

		progressed := s.stepForTask(tid)
		s.syncToAccount("running", "")
		if progressed {
			stalls = 0
			select {
			case <-time.After(650 * time.Millisecond):
			case <-s.ctx.Done():
				handleDisconnect()
				return
			}
			continue
		}

		stalls++
		if stalls >= 12 {
			stalls = 0
			s.mu.Lock()
			curPeaches = s.bag[100004]
			curLv := s.level
			s.mu.Unlock()

			// If out of peaches, try free peach recovery (Mail + Homeland + WildBoss) before releasing slot
			if curPeaches == 0 {
				if s.cfg.AutoMailGift {
					_, _ = s.call(lvCmdMailGetAll, "022b", nil, 3*time.Second)
				}
				if tid >= 100048 && s.cfg.AutoSideTasks {
					_, _ = s.call(lvCmdHomelandReward, "0429", nil, 3*time.Second)
					_ = s.doHomelandTask(67)
				}
				if (tid >= 100053 || curLv >= 15) && s.cfg.AutoSideTasks {
					_ = s.doWildBoss()
				}
				s.mu.Lock()
				curPeaches = s.bag[100004]
				s.mu.Unlock()
				if curPeaches == 0 {
					zeroPeachStalls++
					if zeroPeachStalls >= 2 {
						if tid >= 100048 && s.cfg.AutoSideTasks {
							_ = s.doHomelandTask(67)
							_ = s.doHomelandTask(63)
						}
						s.mu.Lock()
						lthach := s.bag[100003]
						s.mu.Unlock()
						if attempt, ok := s.mgr.schedulePeachRetry(s.acc.ID, retryDelay, maxPeachRetries); ok {
							msg := fmt.Sprintf("Chờ Phúc Địa (lần %d/%d · LinhThạch=%d)", attempt, maxPeachRetries, lthach)
							s.logf("⏳ Hết Tiên Đào tại NV #%d (Lv %d, LinhThạch=%d) — đã phái Tiểu Yêu Phúc Địa, tự chạy lại sau %v (lần %d/%d)!", tid, curLv, lthach, retryDelay, attempt, maxPeachRetries)
							s.syncToAccount("queued", msg)
							return
						}
						msg := fmt.Sprintf("Hết Tiên Đào (0) tại NV #%d (Lv %d)", tid, curLv)
						s.logf("⛔ %s — tạm dừng nhường slot cho acc tiếp theo!", msg)
						s.syncToAccount("error", msg)
						return
					}
				} else {
					zeroPeachStalls = 0
				}
			}

			// General stall watchdog: never hold a worker slot >3 minutes with zero progress
			if time.Since(lastProgressAt) >= 3*time.Minute {
				msg := fmt.Sprintf("Kẹt >3p tại NV #%d (Lv %d, Đào=%d)", tid, curLv, curPeaches)
				s.logf("⛔ %s — tạm dừng nhường slot cho acc tiếp theo!", msg)
				s.syncToAccount("error", msg)
				return
			}

			s.logf("Tạm nghỉ 15s (đang chờ tài nguyên/CD tại NV #%d, Tiên Đào=%d)", tid, curPeaches)
			select {
			case <-time.After(15 * time.Second):
			case <-s.ctx.Done():
				handleDisconnect()
				return
			}
		} else {
			select {
			case <-time.After(700 * time.Millisecond):
			case <-s.ctx.Done():
				handleDisconnect()
				return
			}
		}
	}
}

func proxyShortLabel(raw string) string {
	u, err := request.ParseProxyURL(raw)
	if err != nil || u == nil {
		return raw
	}
	return u.Host
}

func (s *lvSession) sendGiftLoop() {
	// Wait a few seconds after login before first send-gift pulse
	select {
	case <-time.After(2500 * time.Millisecond):
	case <-s.ctx.Done():
		return
	}
	for {
		var ldStruct proto.PhatNgoc
		ldStruct.Msg = "SendGift_Slogan_1"
		if ldMSG, err := pb.Marshal(&ldStruct); err == nil {
			_ = s.sendRaw(S_SEND_GIFT, ldMSG)
		}
		select {
		case <-time.After(5 * time.Minute):
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *lvSession) handleRecvGift(cmdHex string, body []byte) {
	if !s.cfg.AutoRecvGems {
		return
	}
	var giftList proto.GiftList
	if err := pb.Unmarshal(body, &giftList); err != nil || len(giftList.Entries) == 0 {
		return
	}
	s.logf("💎 Phát hiện %d lì xì / quà Ngọc — đang nhận...", len(giftList.Entries))
	go func() {
		for _, gift := range giftList.Entries {
			if gift == nil {
				continue
			}
			select {
			case <-time.After(2 * time.Second):
			case <-s.ctx.Done():
				return
			}
			if cmdHex == SERVER_GIFT_CMD {
				var cs proto.GiftCode
				cs.Code = gift.GiftCode
				cs.Status = true
				cs.Type = gift.GiftType
				if msg, err := pb.Marshal(&cs); err == nil {
					_ = s.sendRaw(RECV_GIFT_CMD, msg)
				}
			} else {
				var pn proto.PhatNgoc
				pn.Msg = gift.GiftCode
				if msg, err := pb.Marshal(&pn); err == nil {
					_ = s.sendRaw(RECV_GIFT_CLAN_CMD, msg)
				}
			}
		}
	}()
}

func (s *lvSession) pingLoop() {
	tk := time.NewTicker(5 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-tk.C:
			_ = s.sendRaw(PING_CMD, nil)
		}
	}
}

func (s *lvSession) readLoop() {
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		_, raw, err := s.conn.ReadMessage()
		if err != nil {
			s.cancel()
			return
		}
		ok, cmdHex, body := pack.Unpack(raw)
		if !ok {
			continue
		}
		s.handlePush(cmdHex, body)

		s.waitMu.Lock()
		if q := s.waiters[cmdHex]; len(q) > 0 {
			ch := q[0]
			s.waiters[cmdHex] = q[1:]
			s.waitMu.Unlock()
			select {
			case ch <- body:
			default:
			}
		} else {
			s.waitMu.Unlock()
		}
	}
}

func (s *lvSession) handlePush(cmdHex string, body []byte) {
	switch cmdHex {
	case "0065": // S_PLAYER_DATA_SYNC_MSG (20101)
		s.parsePlayerData(body)
	case "00c9": // PlayerAttributeDataMsg (top-level)
		s.parseAttributeSync(body)
	case "00ca", "00cc": // RspDealEquipmentMsg / RspRealmsLevelUpMsg -> f1=ret, f3=PlayerAttributeDataMsg
		s.parseWrappedAttributeResp(body)
	case "00cf": // S_DREAM_DATA_SYNC (20207)
		s.parseDreamSync(body)
	case "00cd", "00ce": // DreamLvUpResp (20205) / DreamLvUpSpeedUpResp (20206) -> f2=DreamDataMsg
		s.parseDreamWrappedResp(body)
	case "00d1": // GetUnDealEquipmentMsgResp (20209) -> f2=repeated UnDealEquipmentDataMsg
		s.parseUnDealListResp(body)
	case "00cb": // DreamChopResp
		s.parseDreamChopResp(body)
		s.parseWrappedAttributeResp(body)
	case "0193": // StageDataSync (20403)
		s.parseStageSync(body)
	case "01f5", "01f6": // TaskDataSend (20501) / TaskDataSync (20502)
		s.parseTaskList(body)
	case "01fd": // S_TASK_DATA_REMOVE (20509)
		s.parseTaskRemove(body)
	case "012d": // S_BAG_DATA_SYNC_MSG (20301)
		s.parseBagSync(body)
	case "02db": // WildBossDataSync (20731)
		s.parseWildBossSync(body)
	case "02e4": // PetDataSync (20740)
		s.parsePetSync(body)
	case "028b": // DestinyDataSync (20651)
		s.parseDestinySync(body)
	case "0335": // S_SPIRIT_SYNC_DATA (20821)
		s.parseSpiritSync(body)
	case "0336": // SpiritDrawResp (20822) -> f3=SpiritPlayerDataMsg
		s.parseSpiritDrawResp(body)
	case "0337", "0338": // SpiritUnlockResp (20823) / SpiritLvUpResp (20824) -> f2=SpiritDataMsg
		s.parseSpiritSingleResp(body)
	case "033a": // SpiritBattleResp (20826) -> f2=SpiritBattleTeamMsg
		s.parseSpiritBattleResp(body)
	case SERVER_GIFT_CMD, SERVER_GIFT_CLAN_CMD: // Lì xì / Quà Tiên Ngọc
		s.handleRecvGift(cmdHex, body)
	}
}

// ─── Minimal Protowire Parsers ───────────────────────────────────────────────

func (s *lvSession) parsePlayerData(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if len(v) > 0 && len(v) < 64 {
				s.nickName = v
			}
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if v > 0 && v < 100 {
				s.roleID = int32(v)
			}
		case num == 8 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			s.unionID = int64(v)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func (s *lvSession) parseWrappedAttributeResp(b []byte) {
	// RspDealEquipmentMsg (00ca) / RspRealmsLevelUpMsg (00cc): f1=ret, f3=PlayerAttributeDataMsg
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			s.parseAttributeSync(raw)
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseAttributeSync(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if v > 0 && v < 10000 {
				s.realmsID = int32(v)
				// Approximate display level from realmsId if level unknown
				if int32(v) > s.level {
					s.level = int32(v)
				}
			}
		case num == 2 && typ == protowire.BytesType:
			v, m := protowire.ConsumeString(b)
			if m < 0 {
				return
			}
			b = b[m:]
			s.realmExp = v
		case num == 3 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			// In RspDealEquipmentMsg / RspRealmsLeveUpMsg field 3 is nested PlayerAttributeDataMsg
			// In PlayerAttributeDataMsg field 3 is string fightValue
			str := string(raw)
			if _, err := strconv.ParseFloat(str, 64); err == nil {
				s.fightVal = str
			} else {
				s.mu.Unlock()
				s.parseAttributeSync(raw)
				s.mu.Lock()
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func (s *lvSession) parseDreamSync(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if v > 0 && v < 100 {
				s.dreamLv = int32(v)
			}
		case num == 2 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if eq, ok := parseUnDealEq(raw); ok {
				s.undealEqs = append(s.undealEqs, eq)
			}
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			s.dreamEnd = int64(v)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func (s *lvSession) parseDreamWrappedResp(b []byte) {
	// DreamLvUpResp / DreamLvUpSpeedUpResp: f1=ret, f2=DreamDataMsg
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			s.parseDreamSync(sub)
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseUnDealListResp(b []byte) {
	// GetUnDealEquipmentMsgResp: f1=ret, f2=repeated UnDealEquipmentDataMsg
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if eq, ok := parseUnDealEq(raw); ok {
				s.undealEqs = append(s.undealEqs, eq)
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseTaskRemove(b []byte) {
	// TaskDataRemoveMsg: f1=repeated int32 taskId (packed or unpacked)
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			delete(s.tasks, int32(v))
			b = b[m:]
			continue
		}
		if num == 1 && typ == protowire.BytesType {
			packed, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(packed) > 0 {
				v, pm := protowire.ConsumeVarint(packed)
				if pm < 0 {
					break
				}
				delete(s.tasks, int32(v))
				packed = packed[pm:]
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseDreamChopResp(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType { // repeated DropReward
			dr, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(dr) > 0 {
				dn, dt, k := protowire.ConsumeTag(dr)
				if k < 0 {
					break
				}
				dr = dr[k:]
				if dn == 2 && dt == protowire.BytesType {
					eqRaw, em := protowire.ConsumeBytes(dr)
					if em < 0 {
						break
					}
					dr = dr[em:]
					if eq, ok := parseUnDealEq(eqRaw); ok {
						s.undealEqs = append(s.undealEqs, eq)
					}
					continue
				}
				em := protowire.ConsumeFieldValue(dn, dt, dr)
				if em < 0 {
					break
				}
				dr = dr[em:]
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func parseUnDealEq(b []byte) (lvUnDealEq, bool) {
	var out lvUnDealEq
	hasEq := false
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return out, false
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType: // EquipmentDataMsg
			eqb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return out, false
			}
			b = b[m:]
			hasEq = true
			for len(eqb) > 0 {
				en, et, k := protowire.ConsumeTag(eqb)
				if k < 0 {
					break
				}
				eqb = eqb[k:]
				switch {
				case en == 1 && et == protowire.VarintType:
					v, em := protowire.ConsumeVarint(eqb)
					if em < 0 {
						break
					}
					out.ID = int64(v)
					eqb = eqb[em:]
				case en == 4 && et == protowire.VarintType: // Common.proto: f3=level, f4=quality
					v, em := protowire.ConsumeVarint(eqb)
					if em < 0 {
						break
					}
					out.Quality = int32(v)
					eqb = eqb[em:]
				default:
					em := protowire.ConsumeFieldValue(en, et, eqb)
					if em < 0 {
						break
					}
					eqb = eqb[em:]
				}
			}
		case num == 3 && typ == protowire.BytesType:
			fv, m := protowire.ConsumeString(b)
			if m < 0 {
				return out, false
			}
			b = b[m:]
			out.FightValue, _ = strconv.ParseFloat(fv, 64)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return out, false
			}
			b = b[m:]
		}
	}
	return out, hasEq
}

func (s *lvSession) parseStageSync(b []byte) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			s.mu.Lock()
			s.passStage = int32(v)
			s.mu.Unlock()
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseTaskList(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			tb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			var ts lvTaskState
			for len(tb) > 0 {
				tn, tt, k := protowire.ConsumeTag(tb)
				if k < 0 {
					break
				}
				tb = tb[k:]
				switch {
				case tn == 1 && tt == protowire.VarintType:
					v, tm := protowire.ConsumeVarint(tb)
					if tm < 0 {
						break
					}
					ts.ID = int32(v)
					tb = tb[tm:]
				case tn == 2 && tt == protowire.BytesType:
					v, tm := protowire.ConsumeString(tb)
					if tm < 0 {
						break
					}
					ts.Value = v
					tb = tb[tm:]
				case tn == 3 && tt == protowire.VarintType:
					v, tm := protowire.ConsumeVarint(tb)
					if tm < 0 {
						break
					}
					ts.State = int32(v)
					tb = tb[tm:]
				default:
					tm := protowire.ConsumeFieldValue(tn, tt, tb)
					if tm < 0 {
						break
					}
					tb = tb[tm:]
				}
			}
			if ts.ID > 0 {
				if prev := s.tasks[ts.ID]; prev == nil || prev.Value != ts.Value || prev.State != ts.State {
					delete(s.lastClaimTry, ts.ID)
				}
				s.tasks[ts.ID] = &ts
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseBagSync(b []byte) {
	// SyncBagMsg { f1: repeated BagDataMsg { f1: int32 propId, f2: string num } }
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			ib, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			var id int32
			var cnt int64
			for len(ib) > 0 {
				in, it, k := protowire.ConsumeTag(ib)
				if k < 0 {
					break
				}
				ib = ib[k:]
				if in == 1 && it == protowire.VarintType {
					v, im := protowire.ConsumeVarint(ib)
					if im < 0 {
						break
					}
					id = int32(v)
					ib = ib[im:]
				} else if in == 2 && it == protowire.BytesType {
					str, im := protowire.ConsumeString(ib)
					if im < 0 {
						break
					}
					cnt, _ = strconv.ParseInt(strings.TrimSpace(str), 10, 64)
					ib = ib[im:]
				} else if in == 2 && it == protowire.VarintType {
					v, im := protowire.ConsumeVarint(ib)
					if im < 0 {
						break
					}
					cnt = int64(v)
					ib = ib[im:]
				} else {
					im := protowire.ConsumeFieldValue(in, it, ib)
					if im < 0 {
						break
					}
					ib = ib[im:]
				}
			}
			if id > 0 {
				s.bag[id] = cnt
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parsePetSync(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// PlayerPetDataSync { f1: PlayerPetDataMsg { f3: repeated PetDataMsg { f1: id } } }
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			pd, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			s.petIDs = nil
			for len(pd) > 0 {
				pn, pt, k := protowire.ConsumeTag(pd)
				if k < 0 {
					break
				}
				pd = pd[k:]
				if pn == 3 && pt == protowire.BytesType {
					petb, pm := protowire.ConsumeBytes(pd)
					if pm < 0 {
						break
					}
					pd = pd[pm:]
					for len(petb) > 0 {
						fn, ft, fk := protowire.ConsumeTag(petb)
						if fk < 0 {
							break
						}
						petb = petb[fk:]
						if fn == 1 && ft == protowire.VarintType {
							v, fm := protowire.ConsumeVarint(petb)
							if fm < 0 {
								break
							}
							s.petIDs = append(s.petIDs, int32(v))
							petb = petb[fm:]
						} else {
							fm := protowire.ConsumeFieldValue(fn, ft, petb)
							if fm < 0 {
								break
							}
							petb = petb[fm:]
						}
					}
					continue
				}
				pm := protowire.ConsumeFieldValue(pn, pt, pd)
				if pm < 0 {
					break
				}
				pd = pd[pm:]
			}
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseDestinySync(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType { // RelativeData { f1: id }
			rb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(rb) > 0 {
				rn, rt, k := protowire.ConsumeTag(rb)
				if k < 0 {
					break
				}
				rb = rb[k:]
				if rn == 1 && rt == protowire.VarintType {
					v, rm := protowire.ConsumeVarint(rb)
					if rm < 0 {
						break
					}
					if s.relativeID == 0 {
						s.relativeID = int32(v)
					}
					rb = rb[rm:]
				} else {
					rm := protowire.ConsumeFieldValue(rn, rt, rb)
					if rm < 0 {
						break
					}
					rb = rb[rm:]
				}
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

// ─── Actions for Lv 1 -> NV #100073 ──────────────────────────────────────────

func (s *lvSession) doCreateRole() {
	nick := strings.TrimSpace(s.acc.NewNick)
	if nick == "" {
		if resp, err := s.call(lvCmdRandomNick, "0007", nil, 5*time.Second); err == nil {
			b := resp
			for len(b) > 0 {
				num, typ, n := protowire.ConsumeTag(b)
				if n < 0 {
					break
				}
				b = b[n:]
				if num == 2 && typ == protowire.BytesType {
					v, m := protowire.ConsumeString(b)
					if m > 0 {
						nick = v
					}
					break
				}
				m := protowire.ConsumeFieldValue(num, typ, b)
				if m < 0 {
					break
				}
				b = b[m:]
			}
		}
	}
	if nick == "" {
		nick = fmt.Sprintf("TY%d%03d", s.acc.ServerID%100, rand.Intn(999))
	}
	roleID := s.cfg.DefaultRoleID
	if roleID <= 0 || roleID > 3 {
		roleID = 1
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(roleID))
	req = protowire.AppendTag(req, 2, protowire.BytesType)
	req = protowire.AppendString(req, nick)
	if _, err := s.call(lvCmdCreateRole, "0006", req, 6*time.Second); err == nil {
		s.mu.Lock()
		s.roleID = roleID
		s.nickName = nick
		s.mu.Unlock()
		s.logf("Tạo nhân vật thành công: %s (tộc %d)", nick, roleID)
	}
}

func (s *lvSession) doMailAndGiftCodes() {
	_, _ = s.call(lvCmdMailGetAll, "022b", nil, 4*time.Second)
	codes := strings.Split(s.cfg.GiftCodes, "\n")
	used := 0
	for _, raw := range codes {
		code := strings.TrimSpace(raw)
		if code == "" {
			continue
		}
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.BytesType)
		req = protowire.AppendString(req, code)
		if _, err := s.call(lvCmdExchangeCode, "0009", req, 4*time.Second); err == nil {
			used++
		}
		time.Sleep(200 * time.Millisecond)
	}
	if used > 0 {
		s.logf("Đã nhận thư & thử nhập %d Giftcode", used)
	}
}

func (s *lvSession) claimReadyTasks() int {
	// TaskDataTempMsg.state: 0 = unclaimed, 1 = claimed.
	// IMPORTANT: For stage/level/tree/realm quests (e.g. #100012 "Vượt ải 2"),
	// server sets t.Value="1" (boolean done) rather than "2", so NEVER gate
	// locally by val < sp.Param1! Let the server arbitrate 20503 directly
	// (1 taskId per call; if not yet done, server safely returns ret != 0).
	s.mu.Lock()
	var ids []int32
	curMain := int32(s.activeMainTaskLocked())
	checkSide := time.Since(s.lastSideClm) >= 12*time.Second
	if sp, ok := lvMainQuestTable[int(curMain)]; ok && sp.CType == 52 {
		checkSide = true
	}
	if checkSide {
		s.lastSideClm = time.Now()
	}
	for id, t := range s.tasks {
		if t.State != 0 {
			continue
		}
		if lastTry := s.lastClaimTry[id]; !lastTry.IsZero() && time.Since(lastTry) < 3*time.Second {
			continue
		}
		if id == curMain {
			ids = append(ids, id)
			continue
		}
		if !checkSide {
			continue
		}
		// Periodically (and whenever at a Độ Kiếp quest) claim completed realm tasks (150xxx)
		// and stage milestone rewards (110xxx) without slowing down every chop tick.
		if (id >= 150000 && id <= 150300) || (id >= 110000 && id <= 110050) {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if len(ids) == 0 {
		return 0
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	claimed := 0
	for _, id := range ids {
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(id))
		resp, err := s.call(lvCmdTaskGetReward, "01f7", req, 4*time.Second)
		if err == nil && parseSimpleRet(resp) == 0 {
			s.mu.Lock()
			if t := s.tasks[id]; t != nil {
				t.State = 1
			}
			delete(s.lastClaimTry, id)
			s.mu.Unlock()
			claimed++
			s.logf("✅ Nhận thưởng NV %s", lvTaskLabel(int(id)))
		} else {
			s.mu.Lock()
			if s.lastClaimTry == nil {
				s.lastClaimTry = map[int32]time.Time{}
			}
			s.lastClaimTry[id] = time.Now()
			s.mu.Unlock()
		}
		time.Sleep(150 * time.Millisecond)
	}
	return claimed
}

func (s *lvSession) dealPendingEquipment() {
	s.mu.Lock()
	if len(s.undealEqs) == 0 {
		s.mu.Unlock()
		return
	}
	eqs := append([]lvUnDealEq(nil), s.undealEqs...)
	s.undealEqs = nil
	curFV, _ := strconv.ParseFloat(s.fightVal, 64)
	curTid := s.activeMainTaskLocked()
	s.mu.Unlock()

	minQual := int32(0)
	if sp, ok := lvMainQuestTable[curTid]; ok && sp.CType == 70 {
		minQual = int32(sp.Param1)
	}

	sendDeal := func(action uint64, eqID int64) int32 {
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, action)
		req = protowire.AppendTag(req, 2, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(eqID))
		resp, err := s.call(lvCmdDealEquip, "00ca", req, 4*time.Second)
		if err != nil {
			return -1
		}
		return parseSimpleRet(resp)
	}

	seen := map[int64]bool{}
	for _, eq := range eqs {
		if seen[eq.ID] {
			continue
		}
		seen[eq.ID] = true
		wantEquip := eq.FightValue > curFV || (minQual > 0 && eq.Quality >= minQual) || curTid == 100001
		if wantEquip {
			// Try EquipAndResolveOld (2) first; if slot is empty on Lv 1, fallback to Equip (0),
			// and if both fail (except 510 = already handled), fallback to Resolve (1).
			r2 := sendDeal(2, eq.ID)
			if r2 != 0 && r2 != 510 {
				r0 := sendDeal(0, eq.ID)
				if r0 != 0 && r0 != 510 {
					r1 := sendDeal(1, eq.ID)
					if r1 != 0 && r1 != 510 {
						s.logf("⚠ Xử lý đồ #%d lỗi (equip2=%d equip0=%d resolve=%d)", eq.ID, r2, r0, r1)
					}
				}
			}
			if eq.FightValue > curFV {
				curFV = eq.FightValue
			}
		} else {
			if r1 := sendDeal(1, eq.ID); r1 != 0 && r1 != 510 {
				s.logf("⚠ Tách đồ #%d lỗi (ret=%d)", eq.ID, r1)
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
}

func (s *lvSession) doChopOnce() bool {
	if !s.cfg.AutoChop {
		return false
	}
	sendChop := func(autoFlag uint64) ([]byte, error) {
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, autoFlag)
		req = protowire.AppendTag(req, 3, protowire.VarintType)
		req = protowire.AppendVarint(req, 1)
		s.mu.Lock()
		wait := 1500*time.Millisecond - time.Since(s.lastChopAt)
		s.mu.Unlock()
		if wait > 0 {
			time.Sleep(wait)
		}
		s.mu.Lock()
		s.lastChopAt = time.Now()
		s.mu.Unlock()
		return s.call(lvCmdDreamChop, "00cb", req, 4*time.Second)
	}

	resp, err := sendChop(0)
	if err != nil {
		s.logf("⚠ Chặt cây lỗi mạng/timeout: %v", err)
		return false
	}
	ret := parseSimpleRet(resp)
	if ret == 532 {
		// Retry once with auto=1 (matching ThienMa-Pro proto.ChatCay{Zz:1, Oke:1})
		if r2, e2 := sendChop(1); e2 == nil {
			resp = r2
			ret = parseSimpleRet(r2)
		}
	}
	if ret != 0 {
		// Often caused by an unresolved equipment blocking new chops -> fetch & clear it!
		if _, err2 := s.call(lvCmdGetUnDealEquip, "00d1", nil, 4*time.Second); err2 == nil {
			s.mu.Lock()
			pending := len(s.undealEqs)
			s.mu.Unlock()
			if pending > 0 {
				s.dealPendingEquipment()
				return true
			}
		}
		s.logf("⚠ Chặt cây bị từ chối (ret=%d, Tiên Đào=%d, dreamLv=%d, realms=%d)", ret, s.bag[100004], s.dreamLv, s.realmsID)
		if ret == 532 {
			time.Sleep(2 * time.Second)
		}
		return false
	}
	s.dealPendingEquipment()
	return true
}

func (s *lvSession) isDreamUpgradingLocked() bool {
	if s.dreamEnd <= 0 {
		return false
	}
	if s.dreamEnd > 1_000_000_000_000 { // milliseconds
		return s.dreamEnd > time.Now().UnixMilli()
	}
	return s.dreamEnd > time.Now().Unix() // seconds
}

func (s *lvSession) doTreeUpgrade() bool {
	if !s.cfg.AutoTree || !s.canAct("treeUpgrade") {
		return false
	}
	// Always try starting tree upgrade FIRST (00cd):
	// s.dreamEnd (field 3) can be free-ad cooldown (speedTimeCdEndTime), not upgrade end time,
	// so relying on s.dreamEnd previously blocked 00cd for 30 minutes after a free ad speedup!
	resp, err := s.call(lvCmdDreamLvUp, "00cd", nil, 4*time.Second)
	if err == nil && parseSimpleRet(resp) == 0 {
		s.logf("🌳 Bắt đầu nâng Tiên Thụ (cấp %d → %d)", s.dreamLv, s.dreamLv+1)
		return true
	}
	// If already upgrading, speed up using Tịnh Bình Thủy (spType=2) first, then Free Ad (spType=1).
	// Verify real state change (dreamLv / dreamEnd / Tịnh Bình) so a no-op ret=0 never loops forever!
	for _, spType := range []uint64{2, 1} {
		s.mu.Lock()
		oldLv, oldEnd, oldTB := s.dreamLv, s.dreamEnd, s.bag[100025]
		s.mu.Unlock()
		var sp []byte
		sp = protowire.AppendTag(sp, 1, protowire.VarintType)
		sp = protowire.AppendVarint(sp, spType)
		sp = protowire.AppendTag(sp, 2, protowire.VarintType)
		sp = protowire.AppendVarint(sp, 1)
		r2, err2 := s.call(lvCmdDreamSpeedUp, "00ce", sp, 4*time.Second)
		if err2 == nil && parseSimpleRet(r2) == 0 {
			s.mu.Lock()
			changed := s.dreamLv != oldLv || s.dreamEnd != oldEnd || s.bag[100025] != oldTB
			s.mu.Unlock()
			if changed {
				return true
			}
		}
	}
	// Anti-spam: wait 25s before retrying tree upgrade / speedup if nothing changed
	s.setCooldown("treeUpgrade", 25*time.Second)
	return false
}

func (s *lvSession) doStageChallenge() bool {
	if !s.cfg.AutoStage || !s.canAct("stage") {
		return false
	}
	resp, err := s.call(lvCmdStageChallenge, "0192", nil, 5*time.Second)
	if err != nil {
		s.setCooldown("stage", 15*time.Second)
		return false
	}
	// Check challengeSuccess (field 3)
	b := resp
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 3 && typ == protowire.VarintType {
			v, _ := protowire.ConsumeVarint(b)
			if v == 1 {
				return true
			}
			break
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	// Lost stage -> chop & upgrade gear for 20s before challenging again
	s.setCooldown("stage", 20*time.Second)
	return false
}

func (s *lvSession) doRealmUp() bool {
	if !s.canAct("realmUp") {
		return false
	}
	resp, err := s.call(lvCmdRealmUp, "00cc", nil, 5*time.Second)
	if err != nil {
		s.setCooldown("realmUp", 12*time.Second)
		return false
	}
	ret := parseSimpleRet(resp)
	if ret != 0 {
		s.setCooldown("realmUp", 12*time.Second)
		s.mu.Lock()
		s.realmFails++
		n, exp, rid := s.realmFails, s.realmExp, s.realmsID
		dlv, dend, lthach, tbinh := s.dreamLv, s.dreamEnd, s.bag[100003], s.bag[100025]
		var pending150 []string
		for id, st := range s.tasks {
			if id >= 150000 && id <= 150300 && st != nil && st.State == 0 {
				pending150 = append(pending150, fmt.Sprintf("#%d=%s", id, st.Value))
			}
		}
		s.mu.Unlock()
		sort.Strings(pending150)
		if n%5 == 1 {
			if len(pending150) > 0 {
				s.logf("Độ Kiếp chưa được: ret=%d (cảnh giới %d, EXP=%s, TiênThụ=%d end=%d LinhThạch=%d TịnhBình=%d, NV phụ: %s)", ret, rid, exp, dlv, dend, lthach, tbinh, strings.Join(pending150, ", "))
			} else {
				s.logf("Độ Kiếp chưa được: ret=%d (cảnh giới %d, EXP=%s)", ret, rid, exp)
			}
		}
		return false
	}
	s.clearCooldown("realmUp")
	s.logf("⚡ Độ Kiếp thành công! (Cảnh giới → %d)", s.realmsID)
	return true
}

func (s *lvSession) doRankBattle() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("rankBattle") {
		return false
	}
	_, _ = s.call(lvCmdRankBattleList, "019a", nil, 4*time.Second)
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, 0) // index 0 (weakest / top slot)
	resp, err := s.call(lvCmdRankBattleFight, "019c", req, 5*time.Second)
	if err == nil && parseSimpleRet(resp) == 0 {
		s.setCooldown("rankBattle", 3*time.Second)
		return true
	}
	s.setCooldown("rankBattle", 30*time.Second)
	return false
}

func (s *lvSession) doCloudUpgrade() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("cloud") {
		return false
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, 1) // quick=true
	r1, e1 := s.call(lvCmdCloudLvUp, "02c9", req, 4*time.Second)
	r2, e2 := s.call(lvCmdCloudStageUp, "02ca", nil, 4*time.Second)
	if (e1 == nil && parseSimpleRet(r1) == 0) || (e2 == nil && parseSimpleRet(r2) == 0) {
		return true
	}
	s.setCooldown("cloud", 20*time.Second)
	return false
}

func (s *lvSession) doHomelandTask(cType int) bool {
	if !s.cfg.AutoSideTasks {
		return false
	}
	switch cType {
	case 24: // Buy 2nd worker (#100049) — immediately dispatch idle workers to farm Linh Thạch/Đào early!
		_, err := s.call(lvCmdHomelandBuyWorker, "0420", nil, 4*time.Second)
		if err == nil {
			_ = s.doHomelandTask(67)
			return true
		}
		return false
	case 67: // Own homeland gather (#100048) — dispatch all idle workers (up to 2), 0-based offset 0..5
		var enterReq []byte
		enterReq = protowire.AppendTag(enterReq, 1, protowire.VarintType)
		enterReq = protowire.AppendVarint(enterReq, s.uid)
		_, _ = s.call(lvCmdHomelandEnter, "041c", enterReq, 4*time.Second)
		_, _ = s.call(lvCmdHomelandReward, "0429", nil, 4*time.Second)
		dispatched := 0
		for pos := uint64(0); pos <= 5 && dispatched < 2; pos++ {
			var req []byte
			req = protowire.AppendTag(req, 1, protowire.VarintType)
			req = protowire.AppendVarint(req, s.uid)
			req = protowire.AppendTag(req, 2, protowire.VarintType)
			req = protowire.AppendVarint(req, pos)
			req = protowire.AppendTag(req, 3, protowire.VarintType)
			req = protowire.AppendVarint(req, 1)
			resp, err := s.call(lvCmdHomelandDispatch, "0424", req, 4*time.Second)
			if err == nil && parseSimpleRet(resp) == 0 {
				dispatched++
			}
		}
		return dispatched > 0
	case 63: // Explore & gather another player's homeland (#100050), 0-based offset 0..5
		if !s.canAct("homeland63") {
			return false
		}
		manageResp, _ := s.call(lvCmdHomelandManage, "041d", nil, 3*time.Second)
		var ownInit []byte
		ownInit = protowire.AppendTag(ownInit, 1, protowire.VarintType)
		ownInit = protowire.AppendVarint(ownInit, s.uid)
		_, _ = s.call(lvCmdHomelandEnter, "041c", ownInit, 3*time.Second)
		_, _ = s.call(lvCmdHomelandReward, "0429", nil, 4*time.Second)
		var lastRet int32 = -1
		var lastTargets []int64
		tryTargets := func(exploreResp []byte) bool {
			targets := parseAllExplorePlayerIDs(exploreResp)
			if len(targets) > len(lastTargets) {
				lastTargets = targets
			}
			for _, targetUID := range targets {
				if targetUID == 0 || uint64(targetUID) == s.uid {
					continue
				}
				var enterReq []byte
				enterReq = protowire.AppendTag(enterReq, 1, protowire.VarintType)
				enterReq = protowire.AppendVarint(enterReq, uint64(targetUID))
				_, _ = s.call(lvCmdHomelandEnter, "041c", enterReq, 4*time.Second)
				for pos := uint64(0); pos <= 5; pos++ {
					var req []byte
					req = protowire.AppendTag(req, 1, protowire.VarintType)
					req = protowire.AppendVarint(req, uint64(targetUID))
					req = protowire.AppendTag(req, 2, protowire.VarintType)
					req = protowire.AppendVarint(req, pos)
					req = protowire.AppendTag(req, 3, protowire.VarintType)
					req = protowire.AppendVarint(req, 1)
					r2, err := s.call(lvCmdHomelandDispatch, "0424", req, 4*time.Second)
					if err == nil {
						rt := parseSimpleRet(r2)
						if rt == 0 {
							return true
						}
						lastRet = rt
					}
				}
			}
			return false
		}
		resp, err := s.call(lvCmdHomelandExplore, "0422", nil, 4*time.Second)
		expRet := int32(-1)
		expLen := len(resp)
		if err == nil {
			expRet = parseSimpleRet(resp)
			if tryTargets(resp) {
				return true
			}
		}
		// Refresh neighbor list once and retry
		refRet := int32(-1)
		refLen := 0
		if refResp, err := s.call(lvCmdHomelandRefresh, "0423", nil, 4*time.Second); err == nil {
			refRet = parseSimpleRet(refResp)
			refLen = len(refResp)
			if tryTargets(refResp) {
				return true
			}
			if resp2, err2 := s.call(lvCmdHomelandExplore, "0422", nil, 4*time.Second); err2 == nil && tryTargets(resp2) {
				return true
			}
		}
		// If still failed, recall any busy worker listed in HomelandManage (041d) — even on other players' homelands!
		recalled := false
		busyCount := 0
		var dsChuot proto.DanhSachChuotDangkeo
		if len(manageResp) > 0 && pb.Unmarshal(manageResp, &dsChuot) == nil && len(dsChuot.Entries) > 0 {
			busyCount = len(dsChuot.Entries)
			for _, chuot := range dsChuot.Entries {
				if chuot == nil {
					continue
				}
				recMsg, _ := pb.Marshal(&proto.ChayChuot{
					Id:     chuot.Id,
					Offset: pb.Int32(chuot.Offset),
					Oke:    pb.Bool(false),
				})
				r3, err3 := s.call(lvCmdHomelandDispatch, "0424", recMsg, 4*time.Second)
				if err3 == nil && parseSimpleRet(r3) == 0 {
					recalled = true
					break
				}
			}
		}
		if recalled {
			if resp3, err3 := s.call(lvCmdHomelandExplore, "0422", nil, 4*time.Second); err3 == nil && tryTargets(resp3) {
				return true
			}
		}
		s.setCooldown("homeland63", 60*time.Second)
		s.logf("Phúc Địa #100050 chưa phái được: targets=%v lastRet=%d busy=%d recalled=%v (0422 ret=%d len=%d, 0423 ret=%d len=%d)", lastTargets, lastRet, busyCount, recalled, expRet, expLen, refRet, refLen)
		return false
	}
	return false
}

func scanExploreUIDs(b []byte, seen map[int64]bool, out *[]int64) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			// Player UIDs are 11-digit server-prefixed IDs (e.g. 710073xxxxx)
			if v >= 70000000000 && v <= 999999999999 {
				uid := int64(v)
				if !seen[uid] {
					seen[uid] = true
					*out = append(*out, uid)
				}
			}
		case protowire.BytesType:
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			scanExploreUIDs(sub, seen, out)
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func parseAllExplorePlayerIDs(b []byte) []int64 {
	var out []int64
	seen := map[int64]bool{}
	var pdAll proto.AllPhucDia
	if err := pb.Unmarshal(b, &pdAll); err == nil && pdAll.Info != nil {
		for _, list := range [][]*proto.PhucDiaKhacInfo{pdAll.Info.Phucdiabencanh, pdAll.Info.Phucdiadoidich} {
			for _, pd := range list {
				if pd == nil || pd.Cinfo == nil || pd.Cinfo.Id == 0 {
					continue
				}
				uid := int64(pd.Cinfo.Id)
				if !seen[uid] {
					seen[uid] = true
					out = append(out, uid)
				}
			}
		}
	}
	if len(out) == 0 {
		scanExploreUIDs(b, seen, &out)
	}
	return out
}

func parseFirstExplorePlayerID(b []byte) int64 {
	if ids := parseAllExplorePlayerIDs(b); len(ids) > 0 {
		return ids[0]
	}
	return 0
}

func (s *lvSession) doWildBoss() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("wildBoss") {
		return false
	}
	s.setCooldown("wildBoss", 90*time.Second)
	wins := 0
	var lastChallengeRet int32
	for i := 0; i < 25; i++ {
		resp, err := s.call(lvCmdWildBossChallenge, "02dc", nil, 5*time.Second)
		if err != nil {
			break
		}
		ret, ok := parseWildBossResp(resp)
		if ret != 0 || !ok {
			lastChallengeRet = ret
			break
		}
		wins++
		time.Sleep(300 * time.Millisecond)
	}
	// Quét nhanh Yêu Vương: lượt đầu miễn phí (useRepeatTimes==0); các lượt sau tốn Ngọc để lấy Đào
	maxSweeps := 0
	s.mu.Lock()
	used := s.wildBossRepeatUsed
	s.mu.Unlock()
	if s.cfg.AutoWildBossGems {
		maxSweeps = 5
	} else if used == 0 {
		maxSweeps = 1 // Chỉ quét đúng 1 lượt miễn phí, không tiêu Ngọc
	}
	sweeps := 0
	var lastSweepRet int32
	for i := 0; i < maxSweeps; i++ {
		resp, err := s.call(lvCmdWildBossRepeat, "02dd", nil, 5*time.Second)
		if err != nil {
			break
		}
		if r := parseSimpleRet(resp); r != 0 {
			lastSweepRet = r
			break
		}
		sweeps++
		s.mu.Lock()
		s.wildBossRepeatUsed++
		s.mu.Unlock()
		time.Sleep(250 * time.Millisecond)
	}
	if wins > 0 || sweeps > 0 {
		s.logf("Yêu Vương: đánh thắng %d tầng, quét nhanh %d lượt", wins, sweeps)
		return true
	}
	s.logf("Yêu Vương chưa đánh/quét được (challenge ret=%d, repeat ret=%d, used=%d)", lastChallengeRet, lastSweepRet, used)
	return false
}

func (s *lvSession) parseWildBossSync(b []byte) {
	// WildBossDataSync { f1: WildBossDataTemp { f1: passId, f2: useRepeatTimes } }
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			tb, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			for len(tb) > 0 {
				tn, tt, k := protowire.ConsumeTag(tb)
				if k < 0 {
					return
				}
				tb = tb[k:]
				if tn == 2 && tt == protowire.VarintType {
					v, tm := protowire.ConsumeVarint(tb)
					if tm < 0 {
						return
					}
					s.mu.Lock()
					s.wildBossRepeatUsed = int32(v)
					s.mu.Unlock()
					return
				}
				tm := protowire.ConsumeFieldValue(tn, tt, tb)
				if tm < 0 {
					return
				}
				tb = tb[tm:]
			}
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func parseWildBossResp(b []byte) (ret int32, success bool) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			ret = int32(v)
			b = b[m:]
		case num == 3 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			success = v == 1
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return
}

func parseSimpleRet(b []byte) int32 {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return -1
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return -1
			}
			return int32(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return -1
		}
		b = b[m:]
	}
	return 0
}

func (s *lvSession) doDestinyGift() bool {
	if !s.cfg.AutoSideTasks {
		return false
	}
	relID := s.relativeID
	if relID <= 0 {
		relID = 1001
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(relID))
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	req = protowire.AppendVarint(req, 100016) // Hoa/Quà Tiên Hữu
	req = protowire.AppendTag(req, 3, protowire.VarintType)
	req = protowire.AppendVarint(req, 1)
	resp, err := s.call(lvCmdDestinyGift, "028c", req, 4*time.Second)
	return err == nil && parseSimpleRet(resp) == 0
}

func (s *lvSession) doDestinyTravel() bool {
	if !s.cfg.AutoSideTasks {
		return false
	}
	// isOneKey=true requires higher level/VIP; always use single travel (isOneKey=false) first!
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, 0) // isOneKey=false
	resp, err := s.call(lvCmdDestinyTravel, "028d", req, 4*time.Second)
	if err == nil && parseSimpleRet(resp) == 0 {
		return true
	}
	// Fallback to isOneKey=true if single failed
	var req2 []byte
	req2 = protowire.AppendTag(req2, 1, protowire.VarintType)
	req2 = protowire.AppendVarint(req2, 1)
	resp2, err2 := s.call(lvCmdDestinyTravel, "028d", req2, 4*time.Second)
	if err2 == nil && parseSimpleRet(resp2) == 0 {
		return true
	}
	return false
}

func (s *lvSession) doInvade() bool {
	if !s.cfg.AutoSideTasks {
		return false
	}
	resp, err := s.call(lvCmdInvadeChallenge, "0579", nil, 5*time.Second)
	return err == nil && parseSimpleRet(resp) == 0
}

func (s *lvSession) doPetTask(cType int) bool {
	if !s.cfg.AutoSideTasks {
		return false
	}
	switch cType {
	case 36: // Catch pet (#100070)
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, 0) // poolIndex=0
		resp, err := s.call(lvCmdPetCatch, "02e5", req, 4*time.Second)
		return err == nil && parseSimpleRet(resp) == 0
	case 53: // Equip pet (#100069)
		s.mu.Lock()
		petID := int32(1)
		if len(s.petIDs) > 0 {
			petID = s.petIDs[0]
		}
		s.mu.Unlock()
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(petID))
		resp, err := s.call(lvCmdPetEquip, "02eb", req, 4*time.Second)
		return err == nil && parseSimpleRet(resp) == 0
	case 54: // Level up pet (#100071)
		s.mu.Lock()
		petID := int32(1)
		if len(s.petIDs) > 0 {
			petID = s.petIDs[0]
		}
		s.mu.Unlock()
		var req []byte
		req = protowire.AppendTag(req, 1, protowire.VarintType)
		req = protowire.AppendVarint(req, uint64(petID))
		resp, err := s.call(lvCmdPetLevelUp, "02e9", req, 4*time.Second)
		return err == nil && parseSimpleRet(resp) == 0
	}
	return false
}

func (s *lvSession) doJoinUnion() bool {
	if !s.cfg.AutoJoinUnion || !s.canAct("joinUnion") {
		return false
	}
	targetID := s.cfg.TargetUnionID
	if targetID <= 0 {
		// Fetch open union list, cache for UI dropdown & pick best open union
		resp, err := s.call(lvCmdUnionList, "0837", nil, 5*time.Second)
		if err == nil {
			list := parseUnionList(resp, s.acc.ServerID)
			s.mgr.setUnionList(s.acc.ServerID, list)
			for _, u := range list {
				if u.IsFreedom && (u.MaxMembers == 0 || u.Members < u.MaxMembers) {
					targetID = u.UnionID
					break
				}
			}
			if targetID <= 0 && len(list) > 0 {
				targetID = list[0].UnionID
			}
		}
	}
	if targetID <= 0 {
		return false
	}
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(targetID))
	resp, err := s.call(lvCmdUnionJoin, "0838", req, 5*time.Second)
	if err == nil {
		ret := parseSimpleRet(resp)
		if ret != 0 {
			s.setCooldown("joinUnion", 60*time.Second)
			s.logf("Xin vào Bang #%d thất bại: ret=%d", targetID, ret)
			return false
		}
		s.mu.Lock()
		s.unionID = targetID
		s.mu.Unlock()
		s.logf("Đã gửi đơn xin vào Bang #%d", targetID)
		return true
	}
	return false
}

func parseUnionList(b []byte, fallbackServerID int) []LevelerUnionInfo {
	// RspUnionList { f2: repeated OtherUnionData { f1: UnionBaseData { f1: unionId, f4: name, f5: isFreedom, f7: serverId, f8: memberNum }, f2: leaderName, f3: amount } }
	var out []LevelerUnionInfo
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			od, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var info LevelerUnionInfo
			info.ServerID = fallbackServerID
			for len(od) > 0 {
				on, ot, k := protowire.ConsumeTag(od)
				if k < 0 {
					break
				}
				od = od[k:]
				switch {
				case on == 1 && ot == protowire.BytesType:
					bd, bm := protowire.ConsumeBytes(od)
					if bm < 0 {
						break
					}
					od = od[bm:]
					for len(bd) > 0 {
						bn, bt, bk := protowire.ConsumeTag(bd)
						if bk < 0 {
							break
						}
						bd = bd[bk:]
						switch {
						case bn == 1 && bt == protowire.VarintType:
							v, bm2 := protowire.ConsumeVarint(bd)
							if bm2 < 0 {
								break
							}
							info.UnionID = int64(v)
							bd = bd[bm2:]
						case bn == 4 && bt == protowire.BytesType:
							v, bm2 := protowire.ConsumeString(bd)
							if bm2 < 0 {
								break
							}
							info.Name = v
							bd = bd[bm2:]
						case bn == 5 && bt == protowire.VarintType:
							v, bm2 := protowire.ConsumeVarint(bd)
							if bm2 < 0 {
								break
							}
							info.IsFreedom = v != 0
							bd = bd[bm2:]
						case bn == 7 && bt == protowire.VarintType:
							v, bm2 := protowire.ConsumeVarint(bd)
							if bm2 < 0 {
								break
							}
							if v > 0 {
								info.ServerID = int(v)
							}
							bd = bd[bm2:]
						case bn == 8 && bt == protowire.VarintType:
							v, bm2 := protowire.ConsumeVarint(bd)
							if bm2 < 0 {
								break
							}
							info.MaxMembers = int32(v)
							bd = bd[bm2:]
						default:
							bm2 := protowire.ConsumeFieldValue(bn, bt, bd)
							if bm2 < 0 {
								bd = nil
								break
							}
							bd = bd[bm2:]
						}
					}
				case on == 2 && ot == protowire.BytesType:
					v, om2 := protowire.ConsumeString(od)
					if om2 < 0 {
						break
					}
					info.LeaderName = v
					od = od[om2:]
				case on == 3 && ot == protowire.VarintType:
					v, om2 := protowire.ConsumeVarint(od)
					if om2 < 0 {
						break
					}
					info.Members = int32(v)
					od = od[om2:]
				default:
					om2 := protowire.ConsumeFieldValue(on, ot, od)
					if om2 < 0 {
						od = nil
						break
					}
					od = od[om2:]
				}
			}
			if info.UnionID > 0 {
				if strings.TrimSpace(info.Name) == "" {
					info.Name = fmt.Sprintf("Bang #%d", info.UnionID)
				}
				out = append(out, info)
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return out
}

func parseFirstUnionID(b []byte) int64 {
	if list := parseUnionList(b, 0); len(list) > 0 {
		return list[0].UnionID
	}
	return 0
}

// ─── Tinh Quái (Spirit) Parsers & Handlers (#100098..#100100) ────────────────

func (s *lvSession) parseSpiritSync(b []byte) {
	// SpiritPlayerDataMsg: f1=repeated SpiritDataMsg, f2=repeated SpiritBattleTeamMsg, f8=SpiritFreeAdData{f1=freeTimes}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.spirits == nil {
		s.spirits = map[int32]int32{}
	}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if id, lv := parseSpiritDataMsg(raw); id > 0 {
				s.spirits[id] = lv
			}
		case num == 2 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if teamNo, ids := parseSpiritBattleTeamMsg(raw); teamNo == 1 || len(s.spiritBattleIDs) == 0 {
				s.spiritBattleIDs = ids
			}
		case num == 8 && typ == protowire.BytesType:
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(raw) > 0 {
				fn, ft, k := protowire.ConsumeTag(raw)
				if k < 0 {
					break
				}
				raw = raw[k:]
				if fn == 1 && ft == protowire.VarintType {
					v, fm := protowire.ConsumeVarint(raw)
					if fm < 0 {
						break
					}
					s.spiritFreeAdUsed = int32(v)
					raw = raw[fm:]
				} else {
					fm := protowire.ConsumeFieldValue(fn, ft, raw)
					if fm < 0 {
						break
					}
					raw = raw[fm:]
				}
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
}

func (s *lvSession) parseSpiritDrawResp(b []byte) {
	// SpiritDrawResp: f1=ret, f2=repeated SpiritDrawResult, f3=SpiritPlayerDataMsg
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			s.parseSpiritSync(raw)
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseSpiritSingleResp(b []byte) {
	// SpiritUnlockResp / SpiritLvUpResp: f1=ret, f2=SpiritDataMsg
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			if id, lv := parseSpiritDataMsg(raw); id > 0 {
				s.mu.Lock()
				if s.spirits == nil {
					s.spirits = map[int32]int32{}
				}
				s.spirits[id] = lv
				s.mu.Unlock()
			}
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func (s *lvSession) parseSpiritBattleResp(b []byte) {
	// SpiritBattleResp: f1=ret, f2=SpiritBattleTeamMsg
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if num == 2 && typ == protowire.BytesType {
			raw, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			if _, ids := parseSpiritBattleTeamMsg(raw); len(ids) > 0 {
				s.mu.Lock()
				s.spiritBattleIDs = ids
				s.mu.Unlock()
			}
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
}

func parseSpiritDataMsg(b []byte) (spiritID, lv int32) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			spiritID = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			lv = int32(v)
			b = b[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return
}

func parseSpiritBattleTeamMsg(b []byte) (teamNo int32, ids []int32) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		switch {
		case num == 1 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			teamNo = int32(v)
			b = b[m:]
		case num == 2 && typ == protowire.VarintType:
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			if v > 0 {
				ids = append(ids, int32(v))
			}
			b = b[m:]
		case num == 2 && typ == protowire.BytesType:
			packed, m := protowire.ConsumeBytes(b)
			if m < 0 {
				return
			}
			b = b[m:]
			for len(packed) > 0 {
				v, pm := protowire.ConsumeVarint(packed)
				if pm < 0 {
					break
				}
				if v > 0 {
					ids = append(ids, int32(v))
				}
				packed = packed[pm:]
			}
		default:
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				return
			}
			b = b[m:]
		}
	}
	return
}

func buildSpiritDrawReq(drawTimes int32, isAd bool) []byte {
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(drawTimes))
	req = protowire.AppendTag(req, 2, protowire.VarintType)
	if isAd {
		req = protowire.AppendVarint(req, 1)
	} else {
		req = protowire.AppendVarint(req, 0)
	}
	req = protowire.AppendTag(req, 3, protowire.VarintType)
	req = protowire.AppendVarint(req, 0)
	return req
}

func buildSpiritIDReq(spiritID int32) []byte {
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(spiritID))
	return req
}

func buildSpiritBattleReq(ids []int32) []byte {
	var req []byte
	for _, id := range ids {
		if id > 0 {
			req = protowire.AppendTag(req, 1, protowire.VarintType)
			req = protowire.AppendVarint(req, uint64(id))
		}
	}
	return req
}

// doSpiritDraw handles #100098 (CType=34): Thu hút Tinh Quái 1 lần.
// Enforces a 12s anti-spam cooldown (server enforces 10s CD on free ad draws).
func (s *lvSession) doSpiritDraw() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("spiritDraw") {
		return false
	}
	s.setCooldown("spiritDraw", 12*time.Second)
	// Try free ad draw first (2/day, 10s CD), then normal ticket draw (1x).
	for _, isAd := range []bool{true, false} {
		resp, err := s.call(lvCmdSpiritDraw, "0336", buildSpiritDrawReq(1, isAd), 5*time.Second)
		if err == nil && parseSimpleRet(resp) == 0 {
			s.logf("✨ Thu hút Tinh Quái thành công (isAd=%v)", isAd)
			return true
		}
		time.Sleep(300 * time.Millisecond)
	}
	s.setCooldown("spiritDraw", 30*time.Second)
	return false
}

// findUnlockableSpiritIDLocked scans bag for any Tinh Quái fragment (13xxxx >= 30)
// whose SpiritID (propID - 10000 = 12xxxx) is not yet unlocked.
func (s *lvSession) findUnlockableSpiritIDLocked() int32 {
	var cands []int32
	for propID, cnt := range s.bag {
		if propID >= 131000 && propID <= 139999 && cnt >= 30 {
			spID := propID - 10000
			if _, owned := s.spirits[spID]; !owned {
				cands = append(cands, spID)
			}
		}
	}
	if len(cands) == 0 {
		return 0
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i] < cands[j] })
	return cands[0]
}

// doSpiritUnlock handles #100099 (CType=69): Ghép / Mở khóa Tinh Quái 1 lần.
func (s *lvSession) doSpiritUnlock() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("spiritUnlock") {
		return false
	}
	s.mu.Lock()
	spID := s.findUnlockableSpiritIDLocked()
	s.mu.Unlock()
	if spID == 0 {
		// Need fragments first -> try drawing Tinh Quái once (cooldown-guarded)
		if s.doSpiritDraw() {
			return true
		}
		s.setCooldown("spiritUnlock", 15*time.Second)
		return false
	}
	resp, err := s.call(lvCmdSpiritUnlock, "0337", buildSpiritIDReq(spID), 5*time.Second)
	if err == nil && parseSimpleRet(resp) == 0 {
		s.logf("✨ Ghép mở khóa Tinh Quái #%d thành công!", spID)
		s.doSpiritEquipBest()
		return true
	}
	s.setCooldown("spiritUnlock", 15*time.Second)
	return false
}

// doSpiritLvUp handles #100100 (CType=57): Tăng cấp Tinh Quái 1 lần.
func (s *lvSession) doSpiritLvUp() bool {
	if !s.cfg.AutoSideTasks || !s.canAct("spiritLvUp") {
		return false
	}
	s.mu.Lock()
	type cand struct {
		id  int32
		lv  int32
		has bool
	}
	var list []cand
	for id, lv := range s.spirits {
		list = append(list, cand{id: id, lv: lv, has: s.bag[id+10000] > 0})
	}
	s.mu.Unlock()
	if len(list) == 0 {
		if s.doSpiritUnlock() {
			return true
		}
		s.setCooldown("spiritLvUp", 15*time.Second)
		return false
	}
	// Prefer unlocked spirit with fragments in bag, then lowest level
	sort.Slice(list, func(i, j int) bool {
		if list[i].has != list[j].has {
			return list[i].has
		}
		if list[i].lv != list[j].lv {
			return list[i].lv < list[j].lv
		}
		return list[i].id < list[j].id
	})
	for _, c := range list {
		resp, err := s.call(lvCmdSpiritLvUp, "0338", buildSpiritIDReq(c.id), 5*time.Second)
		if err == nil && parseSimpleRet(resp) == 0 {
			s.logf("✨ Tăng cấp Tinh Quái #%d thành công!", c.id)
			s.doSpiritEquipBest()
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	// If no owned spirit had enough fragments/stones to level up, try drawing once
	if s.doSpiritDraw() {
		return true
	}
	s.setCooldown("spiritLvUp", 20*time.Second)
	return false
}

// doSpiritEquipBest equips up to 3 unlocked spirits (highest quality/id first) to boost CP for Realms 7..10.
func (s *lvSession) doSpiritEquipBest() {
	if !s.canAct("spiritEquip") {
		return
	}
	s.mu.Lock()
	if len(s.spirits) == 0 || len(s.spiritBattleIDs) >= 3 || len(s.spiritBattleIDs) >= len(s.spirits) {
		s.mu.Unlock()
		return
	}
	var all []int32
	for id := range s.spirits {
		all = append(all, id)
	}
	s.mu.Unlock()
	sort.Slice(all, func(i, j int) bool { return all[i] > all[j] })
	if len(all) > 3 {
		all = all[:3]
	}
	s.setCooldown("spiritEquip", 60*time.Second)
	if resp, err := s.call(lvCmdSpiritBattle, "033a", buildSpiritBattleReq(all), 4*time.Second); err == nil && parseSimpleRet(resp) == 0 {
		s.logf("✨ Đã ra trận %d Tinh Quái %v tăng lực chiến!", len(all), all)
	}
}

func (s *lvSession) stepForTask(tid int) bool {
	// Proactively equip any unlocked spirit once to help pass Realms 7..10
	s.doSpiritEquipBest()

	// If main quest has passed #100162 (e.g. #100163 Trấn Yêu Tháp / #100164 Huyết Mạch)
	// while still leveling toward TargetLevel (e.g. Lv 60), DO NOT touch unsupported tasks —
	// cleanly level up by chopping, upgrading tree, breaking through Realms, and clearing stages!
	sp, ok := lvMainQuestTable[tid]
	if !ok {
		if capLv := realmCapLevel(s.realmsID); capLv > 0 && s.level >= capLv {
			if s.doRealmUp() {
				return true
			}
			if s.doTreeUpgrade() {
				return true
			}
			if s.doStageChallenge() {
				return true
			}
		}
		return s.doChopOnce()
	}
	switch sp.CType {
	case 2, 44, 70, 71, 45, 21: // Chặt cây / Mặc đồ / Tách đồ / Lên cấp
		// Khi cần đồ phẩm Vàng+ (#100077), tranh thủ nâng Tiên Thụ nếu đủ Linh Thạch để tăng tỷ lệ rơi đồ Vàng.
		if sp.CType == 70 && sp.Param1 >= 5 && s.dreamLv < 5 {
			_ = s.doTreeUpgrade()
		}
		// Khi chạm ngưỡng cấp của Cảnh Giới hiện tại (5/10/15/22/29/35/42/49/55...), tự Độ Kiếp trước khi chặt!
		if capLv := realmCapLevel(s.realmsID); capLv > 0 && s.level >= capLv {
			if s.doRealmUp() {
				return true
			}
		}
		return s.doChopOnce()
	case 46: // Nâng Tiên Thụ
		if s.doTreeUpgrade() {
			return true
		}
		return s.doChopOnce()
	case 51, 3: // Vượt ải Mạo Hiểm
		if s.doStageChallenge() {
			return true
		}
		// Thua ải -> chặt cây nâng lực chiến rồi thử lại (chờ cooldown 20s của stage)
		return s.doChopOnce()
	case 52: // Độ Kiếp Cảnh Giới (cần claim xong 3 NV cảnh giới 150xxx: Cấp / Ải / Tiên Thụ hoặc Chặt cây)
		if s.doRealmUp() {
			return true
		}
		if s.doTreeUpgrade() {
			return true
		}
		if s.doStageChallenge() {
			return true
		}
		return s.doChopOnce()
	case 28: // Đấu Pháp
		if s.doRankBattle() {
			return true
		}
		return s.doChopOnce()
	case 30: // Vật Cưỡi
		if s.doCloudUpgrade() {
			return true
		}
		return s.doChopOnce()
	case 67, 24, 63: // Phúc Địa
		return s.doHomelandTask(sp.CType)
	case 27: // Khiêu Chiến Yêu Vương
		return s.doWildBoss()
	case 41: // Tặng quà Tiên Hữu
		return s.doDestinyGift()
	case 76: // Tiên Hữu du ngoạn
		return s.doDestinyTravel()
	case 39: // Dị Thú Xâm Lược
		return s.doInvade()
	case 36, 53, 54: // Linh Thú
		return s.doPetTask(sp.CType)
	case 34: // Thu hút Tinh Quái (#100098)
		return s.doSpiritDraw()
	case 69: // Ghép mở khóa Tinh Quái (#100099)
		return s.doSpiritUnlock()
	case 57: // Tăng cấp Tinh Quái (#100100)
		return s.doSpiritLvUp()
	case 68: // Xin vào Bang (#100073)
		return s.doJoinUnion()
	default:
		return s.doChopOnce()
	}
}
