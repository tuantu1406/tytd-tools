package tytd_go

import (
	"context"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"strconv"
	"time"
	"tytd_go/internal/proto"
)

// RegressionActivity requests have no activityId. Refuse to use them if
// another period could refer to the same server-side task list.
func (p *EventPlayer) hubSinglePeriod(k hubKey) bool {
	now := time.Now()
	count := 0
	p.ActList.mu.Lock()
	defer p.ActList.mu.Unlock()
	for _, a := range p.ActList.entries {
		if a.Type == k.Type && (a.status(now) == "active" || a.status(now) == "reward") {
			if hubID(a) != k {
				return false
			}
			count++
		}
	}
	return count == 1
}

type hubRecallTask struct {
	open string
	id   int64
}

func hubRecallPlan(a *proto.ActivityCommonData, list []tmField) []hubRecallTask {
	levels := map[int64]int64{}
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
		if c.GetConditionId() <= 0 || len(c.GetParam()) == 0 {
			continue
		}
		n, err := strconv.ParseInt(c.GetParam()[0], 10, 64)
		if err == nil && n > 0 {
			levels[int64(c.GetConditionId())] = n
		}
	}
	seen := map[hubRecallTask]bool{}
	var tasks []hubRecallTask
	for _, m := range list {
		if m.n != 2 {
			continue
		}
		u := tmFields(m.b)
		open := string(hubBytes(u, 4))
		if open == "" {
			continue
		}
		for _, r := range u {
			if r.n != 3 {
				continue
			}
			t := tmFields(r.b)
			key := hubRecallTask{open, hubNumber(t, 1)}
			if !seen[key] && levels[key.id] > 0 && hubNumber(t, 2) >= levels[key.id] && hubNumber(t, 3) == 0 {
				tasks = append(tasks, key)
				seen[key] = true
			}
		}
	}
	return tasks
}
func (p *EventPlayer) hubRecall(ctx context.Context, k hubKey) (string, error) {
	if k.Type != 100 || !p.hubSinglePeriod(k) {
		return "Hồi Quy", fmt.Errorf("Không xác định được kỳ duy nhất")
	}
	a, err := p.hubPull(ctx, k)
	if err != nil {
		return "Hồi Quy", err
	}
	if !p.hubSinglePeriod(k) {
		return "Hồi Quy", fmt.Errorf("Kỳ liên kết vừa đổi")
	}
	list, err := p.hubSend(ctx, k, 210003, nil)
	if err != nil {
		return "Hồi Quy", err
	}
	tasks := hubRecallPlan(a, list)
	done := 0
	for _, t := range tasks {
		if !hubWait(ctx) || !p.hubSinglePeriod(k) {
			return "Hồi Quy", fmt.Errorf("Kỳ liên kết vừa đổi")
		}
		b := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), t.open)
		if _, e := p.hubSend(ctx, k, 210004, tmArg(b, 2, t.id)); e == nil {
			done++
		}
	}
	s := fmt.Sprintf("Nhiệm vụ liên kết %d/%d", done, len(tasks))
	if done < len(tasks) {
		return s, fmt.Errorf("Còn thưởng chưa nhận")
	}
	return s, nil
}

// Use only the current floor's size. Do not discard loot, process unresolved
// encounters or spend an exploration item to reveal the next square.
func hubTylooPlan(config, player []byte) (int32, int32, string) {
	st := &tylooState{}
	st.parsePlayerData(player)
	floor := st.curFloor
	if floor <= 0 || st.soulPower <= 0 || st.strength <= 0 {
		return floor, 0, "Thiếu thông tin tầng, hồn lực hoặc thể lực"
	}
	if st.curCeilEvent != 0 || len(st.tmpBag) > 0 {
		return floor, 0, "Cần xử lý ô sự kiện hoặc túi tạm trong game"
	}
	opened := map[int32]bool{}
	for _, id := range st.openCeilIDs {
		opened[id] = true
	}
	for _, row := range tmFields(config) {
		if row.n != 6 {
			continue
		}
		f := tmFields(row.b)
		if hubNumber(f, 2) != int64(floor) {
			continue
		}
		size := hubNumber(f, 11)
		if limit := hubNumber(f, 5); limit > 0 && int64(st.progress) >= limit {
			return floor, 0, "Đủ tiến độ, hãy chọn lên tầng tiếp theo"
		}
		if size <= 0 || size > 10000 {
			break
		}
		for i := int32(1); int64(i) <= size; i++ {
			if !opened[i] {
				return floor, i, ""
			}
		}
		return floor, 0, "Đã mở hết ô tầng này"
	}
	return floor, 0, "Chưa có cấu hình tầng tương ứng"
}
func (p *EventPlayer) hubTyloo(ctx context.Context, k hubKey) (string, error) {
	a, err := p.hubPull(ctx, k)
	if err != nil {
		return "", err
	}
	if _, err = p.hubSend(ctx, k, 234501, hubBody(k.ID)); err != nil {
		return "", err
	}
	board, err := p.hubSend(ctx, k, 234502, hubBody(k.ID))
	if err != nil {
		return "", err
	}
	floor, cell, msg := hubTylooPlan(a.GetDetailConfig().GetUniqueConfig(), hubBytes(board, 2))
	if cell == 0 {
		return msg, nil
	}
	res, err := p.hubSend(ctx, k, 234513, tylooReqExploreCeil(k.ID, cell, floor))
	if err != nil {
		return "", err
	}
	if id := hubNumber(res, 7); id != 0 && id != int64(k.ID) {
		return "", fmt.Errorf("Phản hồi khác kỳ")
	}
	if id := hubNumber(res, 6); id != 0 && id != int64(floor) {
		return "", fmt.Errorf("Phản hồi khác tầng")
	}
	return fmt.Sprintf("Đã mở ô %d tầng %d", cell, floor), nil
}

// hubTylooLoop opens up to maxCells cells using stamina only, re-reading
// 234502 before each cell and stopping on pending events, temp bag, or floor goal.
func (p *EventPlayer) hubTylooLoop(ctx context.Context, k hubKey, maxCells int) (string, error) {
	if k.Type != 345 || maxCells < 1 {
		return "", fmt.Errorf("Sai lệnh Thần Khư")
	}
	a, err := p.hubPull(ctx, k)
	if err != nil {
		return "", err
	}
	if _, err = p.hubSend(ctx, k, 234501, hubBody(k.ID)); err != nil {
		return "", err
	}
	done := 0
	var lastFloor int32
	for step := 0; step < maxCells; step++ {
		if step > 0 && !hubWait(ctx) {
			return fmt.Sprintf("Đã mở %d ô tầng %d", done, lastFloor), ctx.Err()
		}
		board, err := p.hubSend(ctx, k, 234502, hubBody(k.ID))
		if err != nil {
			if done > 0 {
				return fmt.Sprintf("Đã mở %d ô ·", done), err
			}
			return "", err
		}
		floor, cell, msg := hubTylooPlan(a.GetDetailConfig().GetUniqueConfig(), hubBytes(board, 2))
		lastFloor = floor
		if cell == 0 {
			if done > 0 {
				return fmt.Sprintf("Đã mở %d ô tầng %d · dừng (%s)", done, floor, msg), nil
			}
			return msg, nil
		}
		res, err := p.hubSend(ctx, k, 234513, tylooReqExploreCeil(k.ID, cell, floor))
		if err != nil {
			if done > 0 {
				return fmt.Sprintf("Đã mở %d ô tầng %d ·", done, floor), err
			}
			return "", err
		}
		if id := hubNumber(res, 7); id != 0 && id != int64(k.ID) {
			return fmt.Sprintf("Đã mở %d ô ·", done), fmt.Errorf("Phản hồi khác kỳ")
		}
		if id := hubNumber(res, 6); id != 0 && id != int64(floor) {
			return fmt.Sprintf("Đã mở %d ô ·", done), fmt.Errorf("Phản hồi khác tầng")
		}
		done++
	}
	return fmt.Sprintf("Đã mở %d/%d ô tầng %d", done, maxCells, lastFloor), nil
}

func hubArenaTargets(list []tmField, self int64) []hubTarget {
	var out []hubTarget
	seen := map[string]bool{}
	for _, row := range list {
		if row.n != 3 {
			continue
		}
		f := tmFields(row.b)
		id, rank := hubNumber(f, 1), hubNumber(f, 2)
		key := fmt.Sprintf("arena/%d/%d", id, rank)
		if id <= 0 || id == self || rank <= 0 || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, hubTarget{key, fmt.Sprintf("Đạo Đài · hạng %d · %d", rank, id)})
	}
	return out
}
func (p *EventPlayer) hubArena(ctx context.Context, k hubKey, key string) (string, error) {
	state, e := p.hubSend(ctx, k, 237200, hubBody(k.ID))
	if e != nil {
		return "", e
	}
	if hubNumber(tmFields(hubBytes(state, 2)), 10) <= 0 {
		return "", fmt.Errorf("Đã hết vé Đạo Đài")
	}
	data, e := p.hubSend(ctx, k, 237220, hubBody(k.ID))
	if e != nil {
		return "", e
	}
	for _, target := range hubArenaTargets(data, int64(p.UID)) {
		if target.ID != key {
			continue
		}
		var id, rank int64
		if _, e = fmt.Sscanf(key, "arena/%d/%d", &id, &rank); e != nil {
			return "", fmt.Errorf("Sai đối thủ")
		}
		r, e := p.hubSend(ctx, k, 237222, hubBody(k.ID, id, rank))
		if e != nil {
			return "", e
		}
		if hubNumber(r, 2) != id || hubNumber(r, 3) != rank {
			return "", fmt.Errorf("Máy chủ chưa xác nhận đúng đối thủ")
		}
		if hubNumber(r, 4) == 1 {
			return fmt.Sprintf("Thắng Đạo Đài · hạng %d", hubNumber(r, 6)), nil
		}
		return "Đã đấu Đạo Đài, chưa thắng", nil
	}
	return "", fmt.Errorf("Đối thủ hoặc thứ hạng đã thay đổi")
}
func (p *EventPlayer) hubPetGifts(ctx context.Context, k hubKey) (string, error) {
	state, e := p.hubSend(ctx, k, 237200, hubBody(k.ID))
	if e != nil {
		return "Thông tin Boss bang", e
	}
	b, e := p.hubSend(ctx, k, 237218, hubBody(k.ID))
	if e != nil {
		return "Thông tin Boss bang", e
	}
	id := hubNumber(b, 2)
	if id <= 0 || hubNumber(b, 6) != 1 {
		return "", nil
	}
	for _, v := range state {
		if v.n != 11 {
			continue
		}
		if v.i == id {
			return "", nil
		}
		for buf := v.b; len(buf) > 0; {
			n, l := protowire.ConsumeVarint(buf)
			if l < 0 {
				return "", fmt.Errorf("Thiếu dữ liệu nhận thưởng Boss")
			}
			if int64(n) == id {
				return "", nil
			}
			buf = buf[l:]
		}
	}
	_, e = p.hubSend(ctx, k, 237212, hubBody(k.ID, id))
	return "Quà Boss bang đã hạ", e
}

type hubCapability struct{ tasks, free bool }

func (p *EventPlayer) rememberHubConfig(k hubKey, a *proto.ActivityCommonData) {
	opts := hubChoices(a)
	caps := hubCapability{tasks: len(hubTaskClaims(a)) > 0, free: len(opts.Free) > 0 || len(opts.Pools) > 0}
	p.hub.mu.Lock()
	defer p.hub.mu.Unlock()
	if p.hub.capabilities == nil {
		p.hub.capabilities = map[hubKey]hubCapability{}
	}
	p.hub.capabilities[k] = caps
}
func hubRankKinds(a *proto.ActivityCommonData) []int32 {
	seen := map[int32]bool{}
	var out []int32
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetRankConfig() {
		t := c.GetType()
		if t > 0 && !seen[t] && c.GetRewards() != "" {
			out = append(out, t)
			seen[t] = true
		}
	}
	return out
}
func (p *EventPlayer) hubRanks(ctx context.Context, k hubKey, a *proto.ActivityCommonData) (string, error) {
	ranks := hubRankKinds(a)
	if len(ranks) == 0 {
		return "", nil
	}
	if k.Type == 183 {
		info, err := p.tmRequest(218301, hubBody(k.ID), "")
		if err != nil {
			return " · Chưa kiểm tra được quyền nhận hạng", err
		}
		if hubNumber(info, 5) != 1 || hubNumber(info, 4) <= 0 {
			return " · Chưa đủ điều kiện nhận thưởng hạng", nil
		}
	}
	done := 0
	for _, t := range ranks {
		if !hubWait(ctx) || !hubActive(p, k, "claim") || k.End <= 0 || time.Now().UnixMilli() < k.End {
			return "", fmt.Errorf("Ngoài kỳ trả thưởng")
		}
		if _, err := p.tmRequest(21006, hubBody(k.ID, int64(t)), ""); err == nil {
			done++
		}
	}
	s := fmt.Sprintf(" · Thưởng xếp hạng %d/%d", done, len(ranks))
	if done < len(ranks) {
		return s, fmt.Errorf("Có bảng chưa được trả thưởng hoặc đã nhận")
	}
	return s, nil
}

func hubUnixMillis(value int64) int64 {
	if value > 0 && value < 100000000000 {
		return value * 1000
	}
	return value
}
func hubPersonalEnd(k hubKey, data *proto.ActivityCommonData) (int64, error) {
	if k.Type != 104 {
		return 0, nil
	}
	if len(data.GetPlayerData()) == 0 {
		return 0, nil
	}
	f := tmFields(data.GetPlayerData())
	id, end := hubNumber(f, 1), hubUnixMillis(hubNumber(f, 2))
	if id != int64(k.ID) || end <= 0 {
		return 0, fmt.Errorf("Chưa xác nhận được hạn quà cá nhân của kỳ này")
	}
	return end, nil
}

// ActivityMagicShopLoopGetPoolDataResp.turnData is repeated. The client
// may send multiple pools at once, including the next rotation.
func hubMagicTurns(fields []tmField, now time.Time) (string, error) {
	var active, next string
	var opening int64
	for _, f := range fields {
		if f.n != 2 {
			continue
		}
		row := tmFields(f.b)
		turn, kind := hubNumber(row, 1), hubNumber(row, 2)
		start, end := hubUnixMillis(hubNumber(row, 3)), hubUnixMillis(hubNumber(row, 4))
		if turn < 0 || kind < 0 || start <= 0 || end <= start || now.UnixMilli() >= end {
			continue
		}
		if now.UnixMilli() >= start {
			if active != "" {
				active += " · "
			}
			active += fmt.Sprintf("Vòng %d · nhóm %d · đến %s", turn, kind, time.UnixMilli(end).In(ictZone).Format("15:04 02/01"))
		} else if opening == 0 || start < opening {
			opening = start
			next = fmt.Sprintf("Vòng kế %d mở %s", turn, time.UnixMilli(start).In(ictZone).Format("15:04 02/01"))
		}
	}
	if active != "" && next != "" {
		return active + " · " + next, nil
	}
	if active != "" || next != "" {
		return active + next, nil
	}
	return "Chưa có vòng Bảo Hoa Đường khả dụng", nil
}
