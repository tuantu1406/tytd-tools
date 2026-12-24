package tytd_go

import (
	"context"
	"fmt"
	"time"
)

// The two board games share some concepts but their player-data layouts
// differ. Do not advance over an unresolved event or spend a special die.
func hubBoardCheck(k hubKey, board []tmField, now time.Time) (int64, string, error) {
	data := tmFields(hubBytes(board, 2))
	if len(data) == 0 {
		return 0, "", fmt.Errorf("Chưa nhận trạng thái bàn cờ")
	}
	power, trap := 0, 0
	switch k.Type {
	case 131:
		power, trap = 6, 9
		if len(hubBytes(board, 4)) != 0 || hubNumber(data, 14) != 0 {
			return 0, "Còn ô sự kiện hoặc lượt di chuyển cần xử lý", nil
		}
	case 321:
		if id := hubNumber(board, 11); id != 0 && id != int64(k.ID) {
			return 0, "", fmt.Errorf("Bản đồ thuộc kỳ khác")
		}
		power, trap = 4, 13
		if hubNumber(board, 12) != 0 || len(hubBytes(board, 13)) > 0 {
			return 0, "Cần xử lý ô sự kiện hoặc quái trước", nil
		}
		if hubNumber(data, 20) != 0 {
			return 0, "Đang bật chế độ nhân đôi, hãy kiểm tra trước khi dùng lượt", nil
		}
	default:
		return 0, "", fmt.Errorf("Không phải bàn cờ hỗ trợ")
	}
	stop := hubNumber(data, trap)
	if stop > 0 && stop < 100000000000 {
		stop *= 1000
	}
	if stop > now.UnixMilli() {
		return 0, "Đang mắc bẫy, chờ giải cứu", nil
	}
	n := hubNumber(data, power)
	if n <= 0 {
		return 0, "Không còn thể lực sẵn có", nil
	}
	return n, "", nil
}
func (p *EventPlayer) hubRoll(ctx context.Context, k hubKey) (string, error) {
	base := 213100
	if k.Type == 321 {
		base = 232100
	} else if k.Type != 131 {
		return "", fmt.Errorf("Sai loại bàn cờ")
	}
	req := hubBody(k.ID)
	entry, e := p.hubSend(ctx, k, base+1, req)
	if e != nil {
		return "", e
	}
	if id := hubNumber(entry, 12); k.Type == 321 && id != 0 && id != int64(k.ID) {
		return "", fmt.Errorf("Kỳ Ngự Khôi vừa đổi")
	}
	board, e := p.hubSend(ctx, k, base+2, req)
	if e != nil {
		return "", e
	}
	n, msg, e := hubBoardCheck(k, board, time.Now())
	if e != nil || msg != "" {
		return msg, e
	}
	r, e := p.hubSend(ctx, k, base+3, req)
	if e != nil {
		return "", e
	}
	if k.Type == 321 {
		if id := hubNumber(r, 6); id != 0 && id != int64(k.ID) {
			return "", fmt.Errorf("Phản hồi khác kỳ, cần kiểm tra lại")
		}
	}
	return fmt.Sprintf("Đã đổ một lần · trước lượt có %d thể lực", n), nil
}

// hubRollLoop rolls up to maxRolls times, re-reading the board before every
// roll and stopping immediately on traps, unresolved events, or zero stamina.
func (p *EventPlayer) hubRollLoop(ctx context.Context, k hubKey, maxRolls int) (string, error) {
	if maxRolls < 1 {
		return "", fmt.Errorf("Số lượt đổ không hợp lệ")
	}
	base := 213100
	if k.Type == 321 {
		base = 232100
	} else if k.Type != 131 {
		return "", fmt.Errorf("Sai loại bàn cờ")
	}
	req := hubBody(k.ID)
	entry, e := p.hubSend(ctx, k, base+1, req)
	if e != nil {
		return "", e
	}
	if id := hubNumber(entry, 12); k.Type == 321 && id != 0 && id != int64(k.ID) {
		return "", fmt.Errorf("Kỳ Ngự Khôi vừa đổi")
	}
	done := 0
	for step := 0; step < maxRolls; step++ {
		if step > 0 && !hubWait(ctx) {
			return fmt.Sprintf("Đã đổ %d lượt", done), ctx.Err()
		}
		board, e := p.hubSend(ctx, k, base+2, req)
		if e != nil {
			if done > 0 {
				return fmt.Sprintf("Đã đổ %d lượt ·", done), e
			}
			return "", e
		}
		_, msg, e := hubBoardCheck(k, board, time.Now())
		if e != nil {
			if done > 0 {
				return fmt.Sprintf("Đã đổ %d lượt ·", done), e
			}
			return "", e
		}
		if msg != "" {
			if done > 0 {
				return fmt.Sprintf("Đã đổ %d lượt · dừng (%s)", done, msg), nil
			}
			return msg, nil
		}
		r, e := p.hubSend(ctx, k, base+3, req)
		if e != nil {
			if done > 0 {
				return fmt.Sprintf("Đã đổ %d lượt ·", done), e
			}
			return "", e
		}
		if k.Type == 321 {
			if id := hubNumber(r, 6); id != 0 && id != int64(k.ID) {
				return fmt.Sprintf("Đã đổ %d lượt ·", done), fmt.Errorf("Phản hồi khác kỳ, cần kiểm tra lại")
			}
		}
		done++
	}
	return fmt.Sprintf("Đã đổ %d/%d lượt", done, maxRolls), nil
}

func hubTrapped(list []tmField, own int64, now time.Time) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, m := range list {
		if m.n != 2 || m.b == nil {
			continue
		}
		row := tmFields(m.b)
		id, end := hubNumber(row, 1), hubNumber(row, 4)
		if end > 0 && end < 100000000000 {
			end *= 1000
		}
		if id <= 0 || seen[id] || id == own || end <= now.UnixMilli() {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
func (p *EventPlayer) hubRescue(ctx context.Context, k hubKey) (string, error) {
	listCode, cmd := 213104, 213107
	if k.Type == 321 {
		listCode, cmd = 232105, 232106
	} else if k.Type != 131 {
		return "", fmt.Errorf("Sai loại hỗ trợ")
	}
	f, e := p.hubSend(ctx, k, listCode, hubBody(k.ID))
	if e != nil {
		return "Đọc danh sách mắc bẫy", e
	}
	ids := hubTrapped(f, int64(p.UID), time.Now())
	if len(ids) == 0 {
		return "", nil
	}
	done := 0
	for _, id := range ids {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		if _, e = p.hubSend(ctx, k, cmd, hubBody(k.ID, id)); e == nil {
			done++
		}
	}
	msg := fmt.Sprintf("Giải cứu %d/%d đồng đội", done, len(ids))
	if done != len(ids) {
		return msg, fmt.Errorf("Có đồng đội chưa được giải cứu")
	}
	return msg, nil
}

// WarSeason requests have groupId in field 1, not activityId. Pin the
// session's server-issued group for this entire operation.
func (p *EventPlayer) hubWarGroup(k hubKey) int64 {
	if k.Type != 175 || !p.hubSinglePeriod(k) {
		return 0
	}
	p.hub.mu.Lock()
	defer p.hub.mu.Unlock()
	return p.hub.warGroup
}
func (p *EventPlayer) hubWarStep(ctx context.Context, k hubKey, gid int64, cmd int, body []byte) ([]tmField, error) {
	if gid <= 0 || p.hubWarGroup(k) != gid || hubNumber(tmFields(body), 1) != gid {
		return nil, fmt.Errorf("Thiếu nhóm hoặc chiến trường đã đổi")
	}
	return p.hubSend(ctx, k, cmd, body)
}

func hubWarTasks(f []tmField, seen map[int64]bool) []int64 {
	var ids []int64
	for _, m := range f {
		if m.n != 2 {
			continue
		}
		task := tmFields(m.b)
		id := hubNumber(task, 1)
		if id <= 0 || hubNumber(task, 3) != 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
func (p *EventPlayer) hubWarRewards(ctx context.Context, k hubKey) (string, error) {
	gid := p.hubWarGroup(k)
	if gid <= 0 {
		return "Chiến trường", fmt.Errorf("Chưa nhận nhóm hợp lệ từ máy chủ")
	}
	req := tmArg(nil, 1, gid)
	send := func(cmd int, body []byte) ([]tmField, error) { return p.hubWarStep(ctx, k, gid, cmd, body) }
	entry, e := send(217501, req)
	if e != nil {
		return "Vào chiến trường", e
	}
	if hubNumber(entry, 2) <= 0 {
		return "Chưa có bang trong kỳ", nil
	}
	chest, chestErr := p.hubWarChests(ctx, k, gid)
	cmds := []int{217537, 217573, 217508}
	if hubNumber(entry, 7) == 1 {
		cmds = append(cmds, 217541)
	}
	confirmed, claimed, checked, read := 0, 0, 0, 0
	for _, c := range cmds {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		if _, e = send(c, req); e == nil {
			confirmed++
		}
	}
	seen := map[int64]bool{}
	for _, kind := range []int64{1, 2, 3} {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		rows, err := send(217544, tmArg(req, 2, kind))
		if err != nil {
			continue
		}
		read++
		for _, id := range hubWarTasks(rows, seen) {
			if !hubWait(ctx) {
				return "", ctx.Err()
			}
			checked++
			if _, err = send(217551, tmArg(req, 2, id)); err == nil {
				claimed++
			}
		}
	}
	msg := fmt.Sprintf("Chiến trường · máy chủ xác nhận %d/%d lượt phúc lợi · nhận %d/%d mốc bang đã kiểm tra", confirmed, len(cmds), claimed, checked)
	if p.hubWarGroup(k) != gid {
		return msg, fmt.Errorf("Nhóm chiến trường vừa thay đổi")
	}
	msg += " · " + chest
	if chestErr != nil {
		return msg, chestErr
	}
	if read != 3 {
		return msg, fmt.Errorf("Chỉ đọc được %d/3 nhóm nhiệm vụ", read)
	}
	return msg, nil
}

// WarSeasonGiftInfo.id is the player's claim ID. The box type and the
// source gift ID are different fields and cannot be used in idList.
func hubWarChestIDs(rows []tmField) []int32 {
	seen := make(map[int32]bool)
	var ids []int32
	for _, row := range rows {
		if row.n != 2 || row.b == nil {
			continue
		}
		id := hubNumber(tmFields(row.b), 3)
		if id > 0 && id <= 1<<31-1 && !seen[int32(id)] {
			seen[int32(id)] = true
			ids = append(ids, int32(id))
		}
	}
	return ids
}
func (p *EventPlayer) hubWarChests(ctx context.Context, k hubKey, gid int64) (string, error) {
	if !hubWait(ctx) {
		return "Rương bang", ctx.Err()
	}
	rows, err := p.hubWarStep(ctx, k, gid, 217532, tmArg(nil, 1, gid))
	if err != nil {
		return "Đọc rương bang", err
	}
	ids := hubWarChestIDs(rows)
	if len(ids) == 0 {
		return "Chưa có rương bang chờ nhận", nil
	}
	if !hubWait(ctx) {
		return "Rương bang", ctx.Err()
	}
	_, err = p.hubWarStep(ctx, k, gid, 217534, wsReqGetGiftList(gid, ids))
	if err != nil {
		return "Chưa xác nhận nhận rương bang", err
	}
	return fmt.Sprintf("Máy chủ xác nhận lệnh nhận %d rương bang", len(ids)), nil
}
