package tytd_go

import (
	"context"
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

	"google.golang.org/protobuf/encoding/protowire"
)

// Daily Suite Module (/ev/daily):
//   1. Cửa Hàng Bang (shopType=23, S_MALL_BUY_GOODS=20601 -> 0259): CHỈ mua Đào Tiên (100004), 0 Tiên Ngọc:
//      - 230000011: 10 Đào Tiên (0đ miễn phí)
//      - 230000001: 50 Đào Tiên (1000 Cống Hiến Bang)
//      - 230000002: 100 Đào Tiên (1800 Cống Hiến Bang)
//      - 230000017: 100 Đào Tiên (1800 Cống Hiến Bang)
//   2. Dị Thú Xâm Lược (S_INVADE_CHALLENGE=21401 -> 0579, sync 21402 -> 057a): Auto đánh đủ 5 lượt/ngày.
//   3. Thư (S_MAIL_GET_ALL_REWARD=20555 -> 022b): Nhận nhanh tất cả phần thưởng đính kèm.
//   4. Khiêu Chiến Yêu Vương (S_WILDBOSS_REPEAT=20733 -> 02dd, challenge 20732 -> 02dc, sync 20731 -> 02db):
//      Quét lượt miễn phí + lượt Tiên Ngọc để lấy Đào Tiên (100004).
const (
	MAIL_GET_ALL_CMD    = "0000504b" // 20555 -> 022b
	SERVER_MAIL_GET_ALL = "022b"     // 555

	SERVER_INVADE_DATA_SYNC = "057a" // 21402 - 20000 = 1402

	SERVER_WILDBOSS_SYNC      = "02db" // 20731 - 20000 = 731
	WILDBOSS_CHALLENGE_CMD    = "000050fc" // 20732 -> 02dc
	SERVER_WILDBOSS_CHALLENGE = "02dc"     // 732
	WILDBOSS_REPEAT_CMD       = "000050fd" // 20733 -> 02dd (SERVER_DAILY_WILDBOSS_SWEEP)

	dailySuiteConfigFile = "daily_suite_config.json"

	pdBitUnionShopPeach int64 = 134217728  // 1 << 27
	pdBitInvade5        int64 = 268435456  // 1 << 28
	pdBitMailClaimAll   int64 = 536870912  // 1 << 29
	pdBitWildBossPeach  int64 = 1073741824 // 1 << 30
)

type unionShopPeachItem struct {
	GoodsID int32
	Peach   int
	Cost    int // Cống Hiến Bang (100032); 0 = free
	Label   string
}

var unionShopPeachGoods = []unionShopPeachItem{
	{GoodsID: 230000011, Peach: 10, Cost: 0, Label: "10 Đào (0đ)"},
	{GoodsID: 230000001, Peach: 50, Cost: 1000, Label: "50 Đào (1000 CH)"},
	{GoodsID: 230000002, Peach: 100, Cost: 1800, Label: "100 Đào (1800 CH)"},
	{GoodsID: 230000017, Peach: 100, Cost: 1800, Label: "100 Đào (1800 CH · Mốc 9k)"},
}

// DailySuiteOpts controls which of the 4 daily tasks run.
type DailySuiteOpts struct {
	UnionShopPeach  bool `json:"union_shop_peach"`
	Invade5         bool `json:"invade_5"`
	MailClaimAll    bool `json:"mail_claim_all"`
	WildBossEnabled bool `json:"wildboss_enabled"`
	WildBossUseJade bool `json:"wildboss_use_jade"`
	AutoEnabled     bool `json:"auto_enabled"`
}

func defaultDailySuiteOpts() DailySuiteOpts {
	return DailySuiteOpts{
		UnionShopPeach:  true,
		Invade5:         true,
		MailClaimAll:    true,
		WildBossEnabled: true,
		WildBossUseJade: true,
		AutoEnabled:     false,
	}
}

var dailySuiteCfgStore = struct {
	mu     sync.Mutex
	loaded bool
	cfg    DailySuiteOpts
}{}

func getDailySuiteConfig() DailySuiteOpts {
	dailySuiteCfgStore.mu.Lock()
	defer dailySuiteCfgStore.mu.Unlock()
	if !dailySuiteCfgStore.loaded {
		dailySuiteCfgStore.cfg = defaultDailySuiteOpts()
		if raw, err := os.ReadFile(dailySuiteConfigFile); err == nil && len(raw) > 0 {
			var c DailySuiteOpts
			if json.Unmarshal(raw, &c) == nil {
				dailySuiteCfgStore.cfg = c
			}
		}
		dailySuiteCfgStore.loaded = true
	}
	return dailySuiteCfgStore.cfg
}

func saveDailySuiteConfig(cfg DailySuiteOpts) {
	dailySuiteCfgStore.mu.Lock()
	dailySuiteCfgStore.cfg = cfg
	dailySuiteCfgStore.loaded = true
	dailySuiteCfgStore.mu.Unlock()
	if raw, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(dailySuiteConfigFile, raw, 0644)
	}
}

type playerDailySuiteState struct {
	mu                 sync.Mutex
	invadeID           int32
	invadeCount        int32
	invadeLoaded       bool
	wildBossPassID     int32
	wildBossRepeatUsed int32
	wildBossLoaded     bool
	lastDayRun         string // YYYY-MM-DD in ICT
	lastShopDay        string
	lastInvadeDay      string
	lastWildBossDay    string
	lastMailAt         time.Time
	lastSummary        string
	lastRunAt          time.Time
	jade               int64
	peach              int64
	bagSeen            bool
	level              int32
	fightValue         string
}

// dailyStatsMergeBag captures Tiên Ngọc (100000) and Đào Tiên (100004) from 012d bag sync frames.
func (p *Player) dailyStatsMergeBag(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	var gotJade, gotPeach bool
	var jadeVal, peachVal int64
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			var propID int32
			var numStr string
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if sn == 1 && styp == protowire.VarintType {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					propID = int32(v)
					sub = sub[k:]
				} else if sn == 2 && styp == protowire.BytesType {
					s, k := protowire.ConsumeString(sub)
					if k < 0 {
						break
					}
					numStr = s
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
			if propID == 100000 {
				v, _ := strconv.ParseInt(strings.TrimSpace(numStr), 10, 64)
				jadeVal = v
				gotJade = true
			} else if propID == 100004 {
				v, _ := strconv.ParseInt(strings.TrimSpace(numStr), 10, 64)
				peachVal = v
				gotPeach = true
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	st.bagSeen = true
	if gotJade {
		st.jade = jadeVal
	}
	if gotPeach {
		st.peach = peachVal
	}
	st.mu.Unlock()
}

// dailyStatsMergeAttr parses PlayerAttributeDataMsg (00c9): f1=realmsId (level), f3=fightValue.
func (p *Player) dailyStatsMergeAttr(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	var lv int32
	var fv string
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, k := protowire.ConsumeVarint(b)
			if k < 0 {
				break
			}
			if v > 0 && v < 100000 {
				lv = int32(v)
			}
			b = b[k:]
		} else if num == 3 && typ == protowire.BytesType {
			s, k := protowire.ConsumeString(b)
			if k < 0 {
				break
			}
			fv = s
			b = b[k:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	if lv <= 0 && fv == "" {
		return
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	if lv > 0 {
		st.level = lv
	}
	if fv != "" {
		st.fightValue = fv
	}
	st.mu.Unlock()
}

// dailyStatsMergeWrappedAttr extracts f3=PlayerAttributeDataMsg from 00ca / 00cc responses.
func (p *Player) dailyStatsMergeWrappedAttr(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 3 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m >= 0 {
				p.dailyStatsMergeAttr(sub)
			}
			return
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
}

func (p *Player) pdLiveStats() (level int32, jade int64, peach int64, fightValue string, hasBag bool) {
	if p == nil {
		return 0, 0, 0, "", false
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.level, st.jade, st.peach, st.fightValue, st.bagSeen
}

var playerDailySuiteStore = struct {
	mu sync.Mutex
	by map[*Player]*playerDailySuiteState
}{
	by: map[*Player]*playerDailySuiteState{},
}

func (p *Player) dailySuiteState() *playerDailySuiteState {
	playerDailySuiteStore.mu.Lock()
	defer playerDailySuiteStore.mu.Unlock()
	st := playerDailySuiteStore.by[p]
	if st == nil {
		st = &playerDailySuiteState{}
		playerDailySuiteStore.by[p] = st
	}
	return st
}

// dailySuiteMergeInvadeSync parses InvadeDataMsg (057a / 21402): f1=curInvadeId, f3=count.
func (p *Player) dailySuiteMergeInvadeSync(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	var curID, cnt int32
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.VarintType && (num == 1 || num == 3) {
			v, k := protowire.ConsumeVarint(b)
			if k < 0 {
				break
			}
			if num == 1 {
				curID = int32(v)
			} else {
				cnt = int32(v)
			}
			b = b[k:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	st.invadeID = curID
	st.invadeCount = cnt
	st.invadeLoaded = true
	st.mu.Unlock()
}

// dailySuiteMergeWildBossSync parses WildBossDataSync (02db / 20731):
// f1 = WildBossDataTemp{ f1=passId(int32), f2=useRepeatTimes(int32) }.
func (p *Player) dailySuiteMergeWildBossSync(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	var passID, repUsed int32
	var found bool
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.BytesType {
			sub, m := protowire.ConsumeBytes(b)
			if m < 0 {
				break
			}
			b = b[m:]
			found = true
			for len(sub) > 0 {
				sn, styp, snn := protowire.ConsumeTag(sub)
				if snn < 0 {
					break
				}
				sub = sub[snn:]
				if styp == protowire.VarintType && (sn == 1 || sn == 2) {
					v, k := protowire.ConsumeVarint(sub)
					if k < 0 {
						break
					}
					if sn == 1 {
						passID = int32(v)
					} else {
						repUsed = int32(v)
					}
					sub = sub[k:]
				} else {
					k := protowire.ConsumeFieldValue(sn, styp, sub)
					if k < 0 {
						break
					}
					sub = sub[k:]
				}
			}
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	if !found {
		return
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	st.wildBossPassID = passID
	st.wildBossRepeatUsed = repUsed
	st.wildBossLoaded = true
	st.mu.Unlock()
}

func extractFirstString(raw []byte, field protowire.Number) string {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == field && typ == protowire.BytesType {
			s, k := protowire.ConsumeString(b)
			if k < 0 {
				break
			}
			return s
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return ""
}

func extractPeachFromRewardStr(rewardStr string) int {
	if rewardStr == "" {
		return 0
	}
	total := 0
	for _, part := range strings.Split(rewardStr, "|") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && kv[0] == "100004" {
			if n, err := strconv.Atoi(kv[1]); err == nil && n > 0 {
				total += n
			}
		}
	}
	return total
}

// DailyUnionShopPeach buys ONLY Đào Tiên (100004) packages in Union Shop (shopType=23, 0 Tiên Ngọc).
func (p *Player) DailyUnionShopPeach(ctx context.Context) (bought int, peachTotal int, detail string) {
	if p == nil || !p.Running {
		return 0, 0, "offline"
	}
	for i, g := range unionShopPeachGoods {
		if ctx.Err() != nil {
			break
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(450 * time.Millisecond):
			}
		}
		raw, err := p.phase2RoundTrip(MALL_BUY_GOODS_CMD, SERVER_MALL_BUY_GOODS, wsReqMallBuyGoods(g.GoodsID, 1), 3500*time.Millisecond)
		if err != nil {
			continue
		}
		ret, hasRet := extractFirstVarint(raw, 1)
		if !hasRet || ret == 0 {
			bought++
			peachTotal += g.Peach
		}
	}
	if bought == 0 {
		return 0, 0, "ShopBang: đã mua/không đủ CH"
	}
	return bought, peachTotal, fmt.Sprintf("ShopBang: +%d Đào (%d gói)", peachTotal, bought)
}

// DailyInvade5 challenges Dị Thú Xâm Lược (21401 -> 0579) up to 5 turns per day.
func (p *Player) DailyInvade5(ctx context.Context) (done int, detail string) {
	if p == nil || !p.Running {
		return 0, "offline"
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	already := st.invadeCount
	loaded := st.invadeLoaded
	st.mu.Unlock()
	if loaded && already >= 5 {
		return 0, fmt.Sprintf("DịThú: đủ %d/5", already)
	}
	maxTry := 5
	if loaded && already > 0 && already < 5 {
		maxTry = int(5 - already)
	}
	for i := 0; i < maxTry; i++ {
		if ctx.Err() != nil {
			break
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(650 * time.Millisecond):
			}
		}
		raw, err := p.dailyRoundTrip(DAILY_INVADE_CHALLENGE_CMD, SERVER_INVADE_CHALLENGE, []byte{}, 4500*time.Millisecond)
		if err != nil {
			break
		}
		ret, hasRet := extractFirstVarint(raw, 1)
		if hasRet && ret != 0 {
			break
		}
		done++
		// Update invadeCount from f5 (invadeDataSync) if present, else increment.
		updated := false
		b := raw
		for len(b) > 0 {
			num, typ, n := protowire.ConsumeTag(b)
			if n < 0 {
				break
			}
			b = b[n:]
			if num == 5 && typ == protowire.BytesType {
				sub, m := protowire.ConsumeBytes(b)
				if m >= 0 {
					p.dailySuiteMergeInvadeSync(sub)
					updated = true
					b = b[m:]
					continue
				}
			}
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
		if !updated {
			st.mu.Lock()
			st.invadeCount++
			st.mu.Unlock()
		}
	}
	if done == 0 {
		return 0, "DịThú: hết lượt"
	}
	return done, fmt.Sprintf("DịThú: đánh %d lượt", done)
}

// DailyMailClaimAll claims all mail attachments via S_MAIL_GET_ALL_REWARD (20555 -> 022b).
func (p *Player) DailyMailClaimAll(ctx context.Context) (claimed bool, reward string, detail string) {
	if p == nil || !p.Running {
		return false, "", "offline"
	}
	raw, err := p.dailyRoundTrip(MAIL_GET_ALL_CMD, SERVER_MAIL_GET_ALL, []byte{}, 4000*time.Millisecond)
	if err != nil {
		return false, "", "Thư: timeout"
	}
	ret, hasRet := extractFirstVarint(raw, 1)
	if hasRet && ret != 0 {
		return false, "", "Thư: trống"
	}
	rwd := strings.TrimSpace(extractFirstString(raw, 2))
	if rwd == "" {
		return false, "", "Thư: không có quà mới"
	}
	return true, rwd, "Thư: đã nhận sạch"
}

// DailyWildBoss runs Khiêu Chiến Yêu Vương (WildBoss 20733 -> 02dd) to harvest Đào Tiên (100004).
// Always uses free attempts first; if useJade==true, continues sweeping with Tiên Ngọc until daily cap or out of Jade.
func (p *Player) DailyWildBoss(ctx context.Context, useJade bool, maxTurns int) (done int, peach int, detail string) {
	if p == nil || !p.Running {
		return 0, 0, "offline"
	}
	if maxTurns <= 0 {
		maxTurns = 12
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	passID := st.wildBossPassID
	repUsed := st.wildBossRepeatUsed
	loaded := st.wildBossLoaded
	st.mu.Unlock()

	// If Boss 1 hasn't been passed yet, attempt 20732 once so repeat becomes available.
	if loaded && passID == 0 {
		_, _ = p.dailyRoundTrip(WILDBOSS_CHALLENGE_CMD, SERVER_WILDBOSS_CHALLENGE, []byte{}, 4500*time.Millisecond)
		select {
		case <-ctx.Done():
			return 0, 0, "hủy"
		case <-time.After(250 * time.Millisecond):
		}
	}

	limit := maxTurns
	if !useJade {
		if loaded && repUsed > 0 {
			return 0, 0, "YêuVương: hết lượt free"
		}
		limit = 1
	}

	for i := 0; i < limit; i++ {
		if ctx.Err() != nil {
			break
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				break
			case <-time.After(600 * time.Millisecond):
			}
		}
		raw, err := p.dailyRoundTrip(WILDBOSS_REPEAT_CMD, SERVER_DAILY_WILDBOSS_SWEEP, []byte{}, 4000*time.Millisecond)
		if err != nil {
			break
		}
		ret, hasRet := extractFirstVarint(raw, 1)
		if hasRet && ret != 0 {
			break
		}
		done++
		rwd := extractFirstString(raw, 2)
		peach += extractPeachFromRewardStr(rwd)
		st.mu.Lock()
		st.wildBossRepeatUsed++
		st.mu.Unlock()
	}
	if done == 0 {
		return 0, 0, "YêuVương: hết lượt/Ngọc"
	}
	if peach > 0 {
		return done, peach, fmt.Sprintf("YêuVương: %d lượt (+%d Đào)", done, peach)
	}
	return done, 0, fmt.Sprintf("YêuVương: %d lượt", done)
}

// RunDailySuite executes all enabled tasks in opts for this Player.
func (p *Player) RunDailySuite(ctx context.Context, opts DailySuiteOpts) string {
	if p == nil || !p.Running {
		return "acc offline"
	}
	var parts []string
	if opts.MailClaimAll {
		_, _, d := p.DailyMailClaimAll(ctx)
		parts = append(parts, d)
	}
	if opts.UnionShopPeach {
		_, _, d := p.DailyUnionShopPeach(ctx)
		parts = append(parts, d)
	}
	if opts.Invade5 {
		_, d := p.DailyInvade5(ctx)
		parts = append(parts, d)
	}
	if opts.WildBossEnabled {
		_, _, d := p.DailyWildBoss(ctx, opts.WildBossUseJade, 12)
		parts = append(parts, d)
	}
	summary := strings.Join(parts, " · ")
	if summary == "" {
		summary = "chưa chọn tác vụ nào"
	}
	st := p.dailySuiteState()
	st.mu.Lock()
	st.lastDayRun = time.Now().In(ictZone).Format("2006-01-02")
	st.lastSummary = summary
	st.lastRunAt = time.Now()
	st.mu.Unlock()
	log.Printf("[DailySuite] %s: %s", p.Username, summary)
	return summary
}

func (p *Player) pdDailyEnabled(bit int64) bool {
	if p == nil || !p.Running || p.pdPaused.Load() {
		return false
	}
	return p.pdBlocked.Load()&bit == 0
}

// autoDailySuite runs each of the 4 Daily toggles enabled in the "📋 Hàng ngày" tab (pdBits)
// automatically per account, staggered 75-105s after login with gentle inter-step pauses
// so it never collides with login/phase2 traffic and never triggers WS anti-flood disconnects.
func (p *Player) autoDailySuite() {
	jitter := time.Duration(p.UID%30) * time.Second
	select {
	case <-p.ctx.Done():
		return
	case <-time.After(75*time.Second + jitter):
	}
	paceGap := func() bool {
		select {
		case <-p.ctx.Done():
			return false
		case <-time.After(1500 * time.Millisecond):
			return true
		}
	}
	for {
		if p.Running && !p.pdPaused.Load() {
			now := time.Now()
			today := now.In(ictZone).Format("2006-01-02")
			st := p.dailySuiteState()
			st.mu.Lock()
			needShop := p.pdDailyEnabled(pdBitUnionShopPeach) && st.lastShopDay != today
			needInvade := p.pdDailyEnabled(pdBitInvade5) && st.lastInvadeDay != today
			needWB := p.pdDailyEnabled(pdBitWildBossPeach) && st.lastWildBossDay != today
			needMail := p.pdDailyEnabled(pdBitMailClaimAll) && (st.lastMailAt.IsZero() || now.Sub(st.lastMailAt) >= 2*time.Hour)
			st.mu.Unlock()

			if needMail || needShop || needInvade || needWB {
				ctx, cancel := context.WithTimeout(p.ctx, 90*time.Second)
				var parts []string
				if needMail {
					_, _, d := p.DailyMailClaimAll(ctx)
					parts = append(parts, d)
					st.mu.Lock()
					st.lastMailAt = time.Now()
					st.mu.Unlock()
					if !paceGap() {
						cancel()
						return
					}
				}
				if needShop {
					_, _, d := p.DailyUnionShopPeach(ctx)
					parts = append(parts, d)
					st.mu.Lock()
					st.lastShopDay = today
					st.mu.Unlock()
					if !paceGap() {
						cancel()
						return
					}
				}
				if needInvade {
					_, d := p.DailyInvade5(ctx)
					parts = append(parts, d)
					st.mu.Lock()
					st.lastInvadeDay = today
					st.mu.Unlock()
					if !paceGap() {
						cancel()
						return
					}
				}
				if needWB {
					_, _, d := p.DailyWildBoss(ctx, true, 12)
					parts = append(parts, d)
					st.mu.Lock()
					st.lastWildBossDay = today
					st.mu.Unlock()
				}
				cancel()
				if len(parts) > 0 {
					summary := strings.Join(parts, " · ")
					st.mu.Lock()
					st.lastDayRun = today
					st.lastSummary = summary
					st.lastRunAt = time.Now()
					st.mu.Unlock()
					log.Printf("[DailyHangNgay] %s: %s", p.Username, summary)
				}
			}
		}
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
	}
}

var dailySuiteBatchRunner = struct {
	mu      sync.Mutex
	running bool
	status  string
	cancel  context.CancelFunc
}{}

func dailySuiteBatchStatus() (bool, string) {
	dailySuiteBatchRunner.mu.Lock()
	defer dailySuiteBatchRunner.mu.Unlock()
	return dailySuiteBatchRunner.running, dailySuiteBatchRunner.status
}

// webDailySuitePage renders and handles /ev/daily.
func (t *TeleBot) webDailySuitePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	accs := t.allManagedAccounts(leaderID)

	type accRow struct {
		ID           string
		Username     string
		Ingame       string
		Server       int
		Clan         string
		Role         string
		Online       bool
		InvadeCount  int32
		InvadeLoaded bool
		WBPass       int32
		WBUsed       int32
		WBLoaded     bool
		LastSummary  string
		LastRunStr   string
		Player       *Player
	}

	var rows []accRow
	byID := map[string]*accRow{}
	onlineN := 0
	for _, a := range accs {
		var p *Player
		if idNum, err := strconv.ParseInt(a.ID, 10, 64); err == nil {
			if v, ok := t.session.Load(idNum); ok {
				if pl, okP := v.(*Player); okP && pl.Running {
					p = pl
					onlineN++
				}
			}
		}
		ig := strings.TrimSpace(a.IngameName)
		sv := 0
		var invC, wbP, wbU int32
		var invL, wbL bool
		var lastSum, lastRun string
		if p != nil {
			if strings.TrimSpace(p.Name) != "" {
				ig = strings.TrimSpace(p.Name)
			}
			sv = p.ServerID
			st := p.dailySuiteState()
			st.mu.Lock()
			invC, invL = st.invadeCount, st.invadeLoaded
			wbP, wbU, wbL = st.wildBossPassID, st.wildBossRepeatUsed, st.wildBossLoaded
			lastSum = st.lastSummary
			if !st.lastRunAt.IsZero() {
				lastRun = st.lastRunAt.In(ictZone).Format("15:04:05")
			}
			st.mu.Unlock()
		}
		if ig == "" {
			ig = a.Username
		}
		clan := ""
		if p != nil {
			if ep := tmPlayer(p); ep != nil {
				clan, _ = ep.pdClan()
			}
		}
		role := pdRole(a)
		rows = append(rows, accRow{
			ID:           a.ID,
			Username:     a.Username,
			Ingame:       ig,
			Server:       sv,
			Clan:         clan,
			Role:         role,
			Online:       p != nil,
			InvadeCount:  invC,
			InvadeLoaded: invL,
			WBPass:       wbP,
			WBUsed:       wbU,
			WBLoaded:     wbL,
			LastSummary:  lastSum,
			LastRunStr:   lastRun,
			Player:       p,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Online != rows[j].Online {
			return rows[i].Online
		}
		if rows[i].Clan != rows[j].Clan {
			return rows[i].Clan < rows[j].Clan
		}
		return rows[i].Ingame < rows[j].Ingame
	})
	for i := range rows {
		byID[rows[i].ID] = &rows[i]
	}

	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		action := strings.TrimSpace(r.FormValue("action"))
		switch action {
		case "save_cfg":
			cfg := DailySuiteOpts{
				UnionShopPeach:  r.FormValue("union_shop_peach") == "1",
				Invade5:         r.FormValue("invade_5") == "1",
				MailClaimAll:    r.FormValue("mail_claim_all") == "1",
				WildBossEnabled: r.FormValue("wildboss_enabled") == "1",
				WildBossUseJade: r.FormValue("wildboss_use_jade") == "1",
				AutoEnabled:     r.FormValue("auto_enabled") == "1",
			}
			saveDailySuiteConfig(cfg)
			t.webRedirectMsg(w, r, "/ev/daily", "Đã lưu cấu hình Daily Hàng Ngày!")
			return

		case "stop_batch":
			dailySuiteBatchRunner.mu.Lock()
			if dailySuiteBatchRunner.cancel != nil {
				dailySuiteBatchRunner.cancel()
			}
			dailySuiteBatchRunner.mu.Unlock()
			t.webRedirectMsg(w, r, "/ev/daily", "Đã gửi lệnh dừng batch Daily.")
			return

		case "run_batch":
			opts := DailySuiteOpts{
				UnionShopPeach:  r.FormValue("union_shop_peach") == "1",
				Invade5:         r.FormValue("invade_5") == "1",
				MailClaimAll:    r.FormValue("mail_claim_all") == "1",
				WildBossEnabled: r.FormValue("wildboss_enabled") == "1",
				WildBossUseJade: r.FormValue("wildboss_use_jade") == "1",
				AutoEnabled:     getDailySuiteConfig().AutoEnabled,
			}
			saveDailySuiteConfig(opts)

			selectedIDs := r.Form["acc_ids"]
			var targets []*Player
			if len(selectedIDs) > 0 {
				for _, id := range selectedIDs {
					if rw := byID[id]; rw != nil && rw.Online && rw.Player != nil {
						targets = append(targets, rw.Player)
					}
				}
			} else {
				for _, rw := range rows {
					if rw.Online && rw.Player != nil {
						targets = append(targets, rw.Player)
					}
				}
			}
			if len(targets) == 0 {
				t.webRedirectMsg(w, r, "/ev/daily", "!!Chưa có tài khoản online nào được chọn")
				return
			}

			dailySuiteBatchRunner.mu.Lock()
			if dailySuiteBatchRunner.running {
				dailySuiteBatchRunner.mu.Unlock()
				t.webRedirectMsg(w, r, "/ev/daily", "!!Đang có đợt Daily chạy, vui lòng đợi xong hoặc bấm Dừng")
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			dailySuiteBatchRunner.running = true
			dailySuiteBatchRunner.cancel = cancel
			dailySuiteBatchRunner.status = fmt.Sprintf("⚡ Đang chạy Daily: 0/%d acc…", len(targets))
			dailySuiteBatchRunner.mu.Unlock()

			go func(pls []*Player, o DailySuiteOpts) {
				defer func() {
					dailySuiteBatchRunner.mu.Lock()
					dailySuiteBatchRunner.running = false
					dailySuiteBatchRunner.cancel = nil
					dailySuiteBatchRunner.mu.Unlock()
				}()
				start := time.Now()
				sem := make(chan struct{}, 20)
				var wg sync.WaitGroup
				var mu sync.Mutex
				doneN := 0
				for _, pl := range pls {
					if ctx.Err() != nil {
						break
					}
					sem <- struct{}{}
					wg.Add(1)
					go func(p *Player) {
						defer wg.Done()
						defer func() { <-sem }()
						subCtx, subCancel := context.WithTimeout(ctx, 40*time.Second)
						res := p.RunDailySuite(subCtx, o)
						subCancel()
						name := p.Name
						if name == "" {
							name = p.Username
						}
						t.pushNotify(chatID, fmt.Sprintf("[Daily] %s: %s", name, res))
						mu.Lock()
						doneN++
						cur := doneN
						mu.Unlock()
						dailySuiteBatchRunner.mu.Lock()
						dailySuiteBatchRunner.status = fmt.Sprintf("⚡ Đang chạy Daily: %d/%d acc (%s)…", cur, len(pls), time.Since(start).Round(time.Second))
						dailySuiteBatchRunner.mu.Unlock()
					}(pl)
				}
				wg.Wait()
				finalMsg := fmt.Sprintf("✅ Xong Daily cho %d/%d acc trong %s!", doneN, len(pls), time.Since(start).Round(time.Second))
				dailySuiteBatchRunner.mu.Lock()
				dailySuiteBatchRunner.status = finalMsg
				dailySuiteBatchRunner.mu.Unlock()
				t.pushNotify(chatID, finalMsg)
			}(targets, opts)

			t.webRedirectMsg(w, r, "/ev/daily", fmt.Sprintf("⚡ Đang chạy Daily (20 song song) cho %d acc online…", len(targets)))
			return
		}
	}

	cfg := getDailySuiteConfig()
	runNow, runStat := dailySuiteBatchStatus()
	t.webRender(w, r, "ev_daily", chatID, u, webCSRFOf(r), map[string]any{
		"Cfg":        cfg,
		"Rows":       rows,
		"OnlineN":    onlineN,
		"TotalN":     len(rows),
		"BatchRun":   runNow,
		"BatchStat":  runStat,
		"PeachGoods": unionShopPeachGoods,
	})
}
