package tytd_go

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"

	"google.golang.org/protobuf/encoding/protowire"
)

// In-Game Character Rename (Đổi Tên Nhân Vật)
// Verified against PlayerData.proto, script.js (PlayerDetailsPopupView), GameConfigDB.json & GameShopDB.json:
//   - S_CHANGE_NICK_NAME = 20008 (0x4e28 -> resp "0008")
//     ChangeNickNameReq  { required string nickName = 1; }
//     ChangeNickNameResp { required int32 ret = 1; }
//   - RENAME_COST = 100012=1 (Thẻ Đổi Tên / GaiMingKa)
//   - Shop (shopType=11): goodsId = 110000012 -> 100 Tiên Ngọc (100000=100), unlimited buys via 20601
//   - CHARACTER_LENGTH_LIMIT_FOR_PLAYER_NAME = 18 (ASCII=1, Unicode/emoji=2; VN allows spaces)
//   - RENAME_DAILY_TIMES = 2 (tracked via PlayerDataMsg.changeNameTimes = field 11)
//   - PLAYER_NAME_RESET_CD = "7|30|-1" days (tracked via PlayerDataMsg.changeNums = field 16, startTime = field 17)
const (
	CHANGE_NICK_NAME_CMD    = "00004e28" // 20008 -> 0008
	SERVER_CHANGE_NICK_NAME = "0008"

	renameItemCardID   int32 = 100012    // Thẻ Đổi Tên
	renameItemJadeID   int32 = 100000    // Tiên Ngọc
	renameShopGoodsID  int32 = 110000012 // Chợ (shopType=11): 100 Tiên Ngọc = 1 Thẻ Đổi Tên
	renameShopJadeCost int64 = 100
	renameDailyLimit   int32 = 2
	renameMaxVisualLen int   = 18
)

type playerRenameState struct {
	mu              sync.Mutex
	cards           int
	jade            int64
	bagLoaded       bool
	changeNameTimes int32
	changeNums      int32
	startTimeMs     int64
	lastResult      string
}

var playerRenameStore = struct {
	mu sync.Mutex
	by map[*Player]*playerRenameState
}{
	by: map[*Player]*playerRenameState{},
}

func (p *Player) renameState() *playerRenameState {
	playerRenameStore.mu.Lock()
	defer playerRenameStore.mu.Unlock()
	st := playerRenameStore.by[p]
	if st == nil {
		st = &playerRenameState{}
		playerRenameStore.by[p] = st
	}
	return st
}

// renameMergeBagSync captures Thẻ Đổi Tên (100012) and Tiên Ngọc (100000) from 012d bag sync frames.
func (p *Player) renameMergeBagSync(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	var gotCard, gotJade bool
	var cardVal int
	var jadeVal int64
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
			switch propID {
			case renameItemCardID:
				if v, err := strconv.Atoi(strings.TrimSpace(numStr)); err == nil && v >= 0 {
					gotCard = true
					cardVal = v
				}
			case renameItemJadeID:
				if v, err := strconv.ParseInt(strings.TrimSpace(numStr), 10, 64); err == nil && v >= 0 {
					gotJade = true
					jadeVal = v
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
	if !gotCard && !gotJade {
		return
	}
	st := p.renameState()
	st.mu.Lock()
	st.bagLoaded = true
	if gotCard {
		st.cards = cardVal
	}
	if gotJade {
		st.jade = jadeVal
	}
	st.mu.Unlock()
}

// parsePlayerDataRenameMeta extracts rename counters from PlayerDataMsg (0065):
// f11=changeNameTimes, f16=changeNums, f17=startTime (ms).
func parsePlayerDataRenameMeta(data []byte) (changeNameTimes, changeNums int32, startTimeMs int64) {
	b := data
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			switch num {
			case 11:
				changeNameTimes = int32(v)
			case 16:
				changeNums = int32(v)
			case 17:
				startTimeMs = int64(v)
			}
			b = b[m:]
		} else {
			m := protowire.ConsumeFieldValue(num, typ, b)
			if m < 0 {
				break
			}
			b = b[m:]
		}
	}
	return changeNameTimes, changeNums, startTimeMs
}

func (p *Player) renameMergePlayerData(data []byte) {
	if p == nil || len(data) == 0 {
		return
	}
	times, nums, startMs := parsePlayerDataRenameMeta(data)
	st := p.renameState()
	st.mu.Lock()
	st.changeNameTimes = times
	st.changeNums = nums
	st.startTimeMs = startMs
	st.mu.Unlock()
}

func encodeChangeNickNameReq(nickName string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.BytesType)
	b = protowire.AppendString(b, nickName)
	return b
}

func parseChangeNickNameResp(raw []byte) int32 {
	b := raw
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			break
		}
		b = b[n:]
		if num == 1 && typ == protowire.VarintType {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				break
			}
			return int32(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			break
		}
		b = b[m:]
	}
	return -1
}

// renameVisualLen mirrors game client CommonUtil.getStrLen:
// ASCII bytes (<= 0x7F) count as 1, non-ASCII / Unicode / emoji runes count as 2.
func renameVisualLen(s string) int {
	n := 0
	for _, r := range s {
		if r <= 0x7F {
			n++
		} else {
			n += 2
		}
	}
	return n
}

// renameTrimToLimit truncates s so renameVisualLen(result) <= maxLen without breaking UTF-8 runes.
func renameTrimToLimit(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	var out []rune
	cur := 0
	for _, r := range s {
		w := 2
		if r <= 0x7F {
			w = 1
		}
		if cur+w > maxLen {
			break
		}
		out = append(out, r)
		cur += w
	}
	return string(out)
}

// renameCDRemaining evaluates PLAYER_NAME_RESET_CD ("7|30|-1" days).
func renameCDRemaining(changeNums int32, startTimeMs, nowMs int64) (blocked bool, permanent bool, remain time.Duration) {
	if changeNums <= 0 {
		return false, false, 0
	}
	cdDays := []int64{7, 30, -1}
	idx := int(changeNums - 1)
	if idx >= len(cdDays) {
		idx = len(cdDays) - 1
	}
	days := cdDays[idx]
	if days < 0 {
		return true, true, 0
	}
	if startTimeMs <= 0 {
		return false, false, 0
	}
	endMs := startTimeMs + days*86400*1000
	if endMs > nowMs {
		return true, false, time.Duration(endMs-nowMs) * time.Millisecond
	}
	return false, false, 0
}

func renameErrText(ret int32) string {
	switch ret {
	case 0:
		return "OK"
	case 2:
		return "Tên mới giống tên cũ (ret=2)"
	case 3:
		return "Độ dài tên không hợp lệ (ret=3)"
	case 4:
		return "Tên đã bị trùng (ret=4)"
	case 5:
		return "Tên chứa từ nhạy cảm (ret=5)"
	case 30:
		return "Thao tác quá nhanh (ret=30)"
	case 38:
		return "Đã hết 2/2 lượt đổi tên hôm nay (ret=38)"
	case 49:
		return "Đang trong thời gian CD khóa đổi tên (ret=49)"
	case 101, 102, 1001:
		return fmt.Sprintf("Thiếu Thẻ Đổi Tên hoặc Ngọc (ret=%d)", ret)
	default:
		return fmt.Sprintf("Lỗi máy chủ (ret=%d)", ret)
	}
}

// RenameCharacter executes S_CHANGE_NICK_NAME (20008) for this online Player.
// By default allowBuyJade=false strictly guarantees 0 Tiên Ngọc spent.
func (p *Player) RenameCharacter(ctx context.Context, newName string, allowBuyJade, autoSuffixOnDup bool) (finalName string, boughtCard bool, err error) {
	if p == nil || !p.Running {
		return "", false, fmt.Errorf("acc đang offline")
	}
	base := strings.TrimSpace(newName)
	if base == "" {
		return "", false, fmt.Errorf("tên mới trống")
	}
	if renameVisualLen(base) > renameMaxVisualLen {
		return "", false, fmt.Errorf("tên quá dài (%d/%d ký tự quy đổi)", renameVisualLen(base), renameMaxVisualLen)
	}
	if base == strings.TrimSpace(p.Name) {
		return "", false, fmt.Errorf("tên mới giống hệt tên hiện tại")
	}

	st := p.renameState()
	st.mu.Lock()
	cards := st.cards
	jade := st.jade
	bagLoaded := st.bagLoaded
	times := st.changeNameTimes
	cNums := st.changeNums
	sTime := st.startTimeMs
	st.mu.Unlock()

	if blocked, perm, rem := renameCDRemaining(cNums, sTime, time.Now().UnixMilli()); blocked {
		if perm {
			return "", false, fmt.Errorf("tài khoản bị khóa đổi tên vĩnh viễn")
		}
		return "", false, fmt.Errorf("đang CD khóa đổi tên (còn %s)", rem.Round(time.Minute))
	}
	if times >= renameDailyLimit {
		return "", false, fmt.Errorf("đã hết lượt đổi tên hôm nay (%d/%d)", times, renameDailyLimit)
	}

	// Ensure we have 1x Thẻ Đổi Tên (100012). Only buy with 100 Tiên Ngọc if user explicitly allowed it.
	if bagLoaded && cards <= 0 {
		if !allowBuyJade {
			return "", false, fmt.Errorf("thiếu Thẻ Đổi Tên (100012) — đang khóa 0 Ngọc")
		}
		if jade < renameShopJadeCost {
			return "", false, fmt.Errorf("không đủ Tiên Ngọc mua Thẻ (%d/%d Ngọc)", jade, renameShopJadeCost)
		}
		rawBuy, bErr := p.phase2RoundTrip(MALL_BUY_GOODS_CMD, SERVER_MALL_BUY_GOODS, wsReqMallBuyGoods(renameShopGoodsID, 1), 3500*time.Millisecond)
		if bErr != nil {
			return "", false, fmt.Errorf("lỗi mua Thẻ Đổi Tên: %v", bErr)
		}
		if retBuy, _ := tylooExtractFieldBytes(rawBuy, 1); retBuy != 0 {
			return "", false, fmt.Errorf("mua Thẻ Đổi Tên bị từ chối (ret=%d)", retBuy)
		}
		boughtCard = true
		st.mu.Lock()
		st.cards++
		if st.jade >= renameShopJadeCost {
			st.jade -= renameShopJadeCost
		}
		st.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", boughtCard, ctx.Err()
		case <-time.After(180 * time.Millisecond):
		}
	}

	candidates := []string{base}
	if autoSuffixOnDup {
		for _, suf := range []string{"1", "2", "3", "4", "5", strconv.Itoa(10 + rand.Intn(89))} {
			trimmed := renameTrimToLimit(base, renameMaxVisualLen-len(suf))
			if trimmed != "" {
				candidates = append(candidates, trimmed+suf)
			}
		}
	}

	var lastRet int32 = -1
	for i, cand := range candidates {
		if ctx.Err() != nil {
			return "", boughtCard, ctx.Err()
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				return "", boughtCard, ctx.Err()
			case <-time.After(280 * time.Millisecond):
			}
		}
		raw, rErr := p.phase2RoundTrip(CHANGE_NICK_NAME_CMD, SERVER_CHANGE_NICK_NAME, encodeChangeNickNameReq(cand), 4*time.Second)
		if rErr != nil {
			return "", boughtCard, fmt.Errorf("timeout đổi tên: %v", rErr)
		}
		ret := parseChangeNickNameResp(raw)
		lastRet = ret
		if ret == 0 {
			p.Name = model.SanitizeIngameName(cand)
			p.storeIngameName()
			st.mu.Lock()
			if st.cards > 0 {
				st.cards--
			}
			st.changeNameTimes++
			st.lastResult = "✅ Đã đổi -> " + p.Name
			st.mu.Unlock()
			log.Printf("[%s] [Rename] Đổi tên thành công -> %q (mua thẻ=%v)", p.Username, p.Name, boughtCard)
			return p.Name, boughtCard, nil
		}
		// Retry next suffix ONLY on duplicate name (ret=4); stop immediately on all other errors.
		if ret != 4 {
			st.mu.Lock()
			st.lastResult = "❌ " + renameErrText(ret)
			st.mu.Unlock()
			return "", boughtCard, fmt.Errorf("%s", renameErrText(ret))
		}
	}
	errMsg := renameErrText(lastRet)
	st.mu.Lock()
	st.lastResult = "❌ " + errMsg
	st.mu.Unlock()
	return "", boughtCard, fmt.Errorf("%s (đã thử %d biến thể)", errMsg, len(candidates))
}

// Ensure unused pack import isn't flagged if future helper uses direct send; keep clean helper.
var _ = pack.Pack

// ─── Batch Rename Planning & Runner ──────────────────────────────────────────

type renameAccRow struct {
	UserID      string
	Username    string
	ServerID    int
	CurrentName string
	Cards       int
	Jade        int64
	BagLoaded   bool
	DailyUsed   int32
	CDText      string
	Blocked     bool
	LastResult  string
}

type renamePlanItem struct {
	UserID  string
	NewName string
}

func formatRenameTemplate(tpl, oldName string, idx int) string {
	s := tpl
	hasPlaceholder := strings.Contains(s, "{01}") || strings.Contains(s, "{001}") ||
		strings.Contains(s, "{1}") || strings.Contains(s, "{n}") || strings.Contains(s, "{old}")
	s = strings.ReplaceAll(s, "{001}", fmt.Sprintf("%03d", idx))
	s = strings.ReplaceAll(s, "{01}", fmt.Sprintf("%02d", idx))
	s = strings.ReplaceAll(s, "{1}", strconv.Itoa(idx))
	s = strings.ReplaceAll(s, "{n}", strconv.Itoa(idx))
	s = strings.ReplaceAll(s, "{old}", oldName)
	if !hasPlaceholder {
		s = fmt.Sprintf("%s%02d", s, idx)
	}
	return strings.TrimSpace(s)
}

func buildRenamePlan(mode, tpl, prefix, suffix, listText string, startIdx int, selected []renameAccRow) []renamePlanItem {
	if startIdx <= 0 {
		startIdx = 1
	}
	var out []renamePlanItem
	switch mode {
	case "affix":
		for _, a := range selected {
			nm := strings.TrimSpace(prefix + a.CurrentName + suffix)
			out = append(out, renamePlanItem{UserID: a.UserID, NewName: nm})
		}
	case "list":
		byUser := map[string]string{}
		var seqNames []string
		for _, rawLn := range strings.Split(listText, "\n") {
			ln := strings.TrimSpace(rawLn)
			if ln == "" {
				continue
			}
			if parts := strings.SplitN(ln, "|", 2); len(parts) == 2 {
				byUser[strings.ToLower(strings.TrimSpace(parts[0]))] = strings.TrimSpace(parts[1])
				continue
			}
			if parts := strings.SplitN(ln, "=", 2); len(parts) == 2 {
				byUser[strings.ToLower(strings.TrimSpace(parts[0]))] = strings.TrimSpace(parts[1])
				continue
			}
			seqNames = append(seqNames, ln)
		}
		seqIdx := 0
		for _, a := range selected {
			if mapped, ok := byUser[strings.ToLower(a.Username)]; ok && mapped != "" {
				out = append(out, renamePlanItem{UserID: a.UserID, NewName: mapped})
			} else if seqIdx < len(seqNames) {
				out = append(out, renamePlanItem{UserID: a.UserID, NewName: seqNames[seqIdx]})
				seqIdx++
			}
		}
	default: // "template"
		for i, a := range selected {
			nm := formatRenameTemplate(tpl, a.CurrentName, startIdx+i)
			if len(selected) == 1 && !strings.Contains(tpl, "{") {
				nm = strings.TrimSpace(tpl)
			}
			out = append(out, renamePlanItem{UserID: a.UserID, NewName: nm})
		}
	}
	return out
}

var renameRunner = struct {
	mu      sync.Mutex
	running bool
	status  string
	cancel  context.CancelFunc
}{}

func renameRunnerState() (bool, string) {
	renameRunner.mu.Lock()
	defer renameRunner.mu.Unlock()
	return renameRunner.running, renameRunner.status
}

func (t *TeleBot) startRenameBatch(chatID int64, plan []renamePlanItem, allowBuyJade, autoSuffix bool) string {
	type job struct {
		pl      *Player
		newName string
	}
	var jobs []job
	for _, item := range plan {
		id, err := strconv.ParseInt(item.UserID, 10, 64)
		if err != nil {
			continue
		}
		if v, ok := t.session.Load(id); ok {
			if pl, ok := v.(*Player); ok && pl.Running && strings.TrimSpace(item.NewName) != "" {
				jobs = append(jobs, job{pl: pl, newName: item.NewName})
			}
		}
	}
	if len(jobs) == 0 {
		return "!!Không có tài khoản online hợp lệ để đổi tên"
	}

	renameRunner.mu.Lock()
	if renameRunner.running {
		renameRunner.mu.Unlock()
		return "!!Đang chạy đổi tên hàng loạt, hãy bấm ⏹ Dừng trước"
	}
	ctx, cancel := context.WithCancel(context.Background())
	renameRunner.running = true
	renameRunner.cancel = cancel
	jadeTag := "0 Ngọc"
	if allowBuyJade {
		jadeTag = "cho phép mua Thẻ 100 Ngọc"
	}
	renameRunner.status = fmt.Sprintf("Đang đổi tên %d acc (%s)…", len(jobs), jadeTag)
	renameRunner.mu.Unlock()

	go func() {
		defer func() {
			renameRunner.mu.Lock()
			renameRunner.running = false
			renameRunner.cancel = nil
			renameRunner.mu.Unlock()
		}()

		const maxConc = 4
		sem := make(chan struct{}, maxConc)
		var wg sync.WaitGroup
		var mu sync.Mutex
		okN, failN, boughtN, doneN := 0, 0, 0, 0
		var errSamples []string

		for i, jb := range jobs {
			if ctx.Err() != nil {
				break
			}
			if i > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(300 * time.Millisecond):
				}
			}
			sem <- struct{}{}
			wg.Add(1)
			go func(j job) {
				defer wg.Done()
				defer func() { <-sem }()
				_, bought, err := j.pl.RenameCharacter(ctx, j.newName, allowBuyJade, autoSuffix)
				mu.Lock()
				doneN++
				if bought {
					boughtN++
				}
				if err == nil {
					okN++
				} else {
					failN++
					if len(errSamples) < 5 {
						errSamples = append(errSamples, fmt.Sprintf("%s: %s", j.pl.Username, err.Error()))
					}
				}
				curDone, curOK, curFail, curBuy := doneN, okN, failN, boughtN
				mu.Unlock()
				renameRunner.mu.Lock()
				renameRunner.status = fmt.Sprintf("Đang đổi tên %d/%d acc (✅ %d · ❌ %d · mua thẻ: %d)…", curDone, len(jobs), curOK, curFail, curBuy)
				renameRunner.mu.Unlock()
			}(jb)
		}
		wg.Wait()

		msg := fmt.Sprintf("Xong đổi tên %d acc: ✅ %d thành công · ❌ %d thất bại · mua %d Thẻ (%d Ngọc)",
			len(jobs), okN, failN, boughtN, int64(boughtN)*renameShopJadeCost)
		if len(errSamples) > 0 {
			msg += " [" + strings.Join(errSamples, " | ") + "]"
		}
		renameRunner.mu.Lock()
		renameRunner.status = msg
		renameRunner.mu.Unlock()
		t.pushNotify(chatID, "✏️ Đổi Tên Nhân Vật: "+msg)
	}()

	return fmt.Sprintf("Đang đổi tên %d tài khoản (%s)…", len(jobs), jadeTag)
}

func (t *TeleBot) webRenamePage(w http.ResponseWriter, r *http.Request, chatID int64, u *model.User, leaderID string) {
	accs := t.allManagedAccounts(leaderID)
	nowMs := time.Now().UnixMilli()

	var rows []renameAccRow
	rowByID := map[string]renameAccRow{}
	totalCards := 0
	var totalJade int64

	for _, a := range accs {
		id, err := strconv.ParseInt(a.ID, 10, 64)
		if err != nil {
			continue
		}
		v, ok := t.session.Load(id)
		if !ok {
			continue
		}
		pl, ok := v.(*Player)
		if !ok || !pl.Running {
			continue
		}
		st := pl.renameState()
		st.mu.Lock()
		cards := st.cards
		jade := st.jade
		bagLoaded := st.bagLoaded
		used := st.changeNameTimes
		cNums := st.changeNums
		sTime := st.startTimeMs
		lastRes := st.lastResult
		st.mu.Unlock()

		blocked, perm, rem := renameCDRemaining(cNums, sTime, nowMs)
		cdTxt := "Sẵn sàng"
		if blocked {
			if perm {
				cdTxt = "Khóa vĩnh viễn"
			} else {
				cdTxt = "CD còn " + rem.Round(time.Minute).String()
			}
		} else if used >= renameDailyLimit {
			cdTxt = fmt.Sprintf("Hết lượt (%d/%d)", used, renameDailyLimit)
			blocked = true
		}

		curName := strings.TrimSpace(pl.Name)
		if curName == "" {
			curName = strings.TrimSpace(a.IngameName)
		}
		row := renameAccRow{
			UserID:      a.ID,
			Username:    a.Username,
			ServerID:    pl.ServerID,
			CurrentName: curName,
			Cards:       cards,
			Jade:        jade,
			BagLoaded:   bagLoaded,
			DailyUsed:   used,
			CDText:      cdTxt,
			Blocked:     blocked,
			LastResult:  lastRes,
		}
		rows = append(rows, row)
		rowByID[a.ID] = row
		totalCards += cards
		totalJade += jade
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].ServerID != rows[j].ServerID {
			return rows[i].ServerID < rows[j].ServerID
		}
		return rows[i].Username < rows[j].Username
	})

	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		action := r.FormValue("action")
		var msg string
		switch action {
		case "stop":
			renameRunner.mu.Lock()
			if renameRunner.cancel != nil {
				renameRunner.cancel()
				msg = "Đã yêu cầu dừng đổi tên hàng loạt"
			} else {
				msg = "Không có tiến trình đổi tên nào đang chạy"
			}
			renameRunner.mu.Unlock()
		case "rename_single":
			uid := strings.TrimSpace(r.FormValue("user_id"))
			newName := strings.TrimSpace(r.FormValue("new_name"))
			allowBuy := r.FormValue("allow_buy_jade") == "1"
			autoSuf := r.FormValue("auto_suffix") == "1"
			if _, ok := rowByID[uid]; !ok {
				msg = "!!Tài khoản đang offline hoặc không hợp lệ"
			} else {
				msg = t.startRenameBatch(chatID, []renamePlanItem{{UserID: uid, NewName: newName}}, allowBuy, autoSuf)
			}
		case "rename_batch":
			selectedIDs := r.Form["acc_ids"]
			var selected []renameAccRow
			for _, id := range selectedIDs {
				if row, ok := rowByID[id]; ok {
					selected = append(selected, row)
				}
			}
			if len(selected) == 0 {
				msg = "!!Vui lòng tick chọn ít nhất 1 tài khoản online"
			} else {
				mode := r.FormValue("mode")
				tpl := r.FormValue("template")
				prefix := r.FormValue("prefix")
				suffix := r.FormValue("suffix")
				listTxt := r.FormValue("name_list")
				startIdx, _ := strconv.Atoi(r.FormValue("start_idx"))
				allowBuy := r.FormValue("allow_buy_jade") == "1"
				autoSuf := r.FormValue("auto_suffix") == "1"
				plan := buildRenamePlan(mode, tpl, prefix, suffix, listTxt, startIdx, selected)
				if len(plan) == 0 {
					msg = "!!Không tạo được danh sách tên mới hợp lệ"
				} else {
					msg = t.startRenameBatch(chatID, plan, allowBuy, autoSuf)
				}
			}
		default:
			msg = "!!Thao tác không hợp lệ"
		}
		t.webRedirectMsg(w, r, "/ev/doiten", msg)
		return
	}

	running, status := renameRunnerState()
	t.webRender(w, r, "ev_doiten", chatID, u, webCSRFOf(r), map[string]any{
		"Rows":       rows,
		"OnlineN":    len(rows),
		"TotalN":     len(accs),
		"TotalCards": totalCards,
		"TotalJade":  totalJade,
		"Running":    running,
		"Status":     status,
		"DailyLimit": renameDailyLimit,
		"MaxLen":     renameMaxVisualLen,
	})
}
