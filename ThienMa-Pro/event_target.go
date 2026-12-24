package tytd_go

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

type hubTarget struct{ ID, Name string }

func hasTargets(t int32) bool {
	switch t {
	case 60, 131, 150, 186, 321, 372:
		return true
	}
	return false
}
func hubTargetRows(typ int32, f []tmField, own string) []hubTarget {
	out := []hubTarget{}
	seen := map[string]bool{}
	add := func(id int64, name string) {
		key := strconv.FormatInt(id, 10)
		if id <= 0 || seen[key] || key == own && typ != 372 && typ != 186 {
			return
		}
		if name == "" {
			name = "Bang " + key
		}
		seen[key] = true
		out = append(out, hubTarget{key, name})
	}
	if typ == 372 {
		id := hubNumber(f, 2)
		if hubNumber(f, 5) == 1 && hubNumber(f, 6) == 0 {
			add(id, fmt.Sprintf("Boss bang %d", id))
		}
		return out
	}
	for _, field := range f {
		if field.n != 2 || field.b == nil {
			continue
		}
		c := tmFields(field.b)
		switch typ {
		case 131:
			add(hubNumber(c, 1), string(hubBytes(c, 2)))
		case 150, 321:
			if hubNumber(c, 5) != 0 {
				continue
			}
			b := tmFields(hubBytes(c, 1))
			add(hubNumber(b, 1), string(hubBytes(b, 3)))
		case 60:
			if parseBlood(string(hubBytes(c, 4))) <= 0 {
				continue
			}
			b := tmFields(hubBytes(c, 1))
			add(hubNumber(b, 1), string(hubBytes(b, 4)))
		}
	}
	return out
}
func (p *EventPlayer) hubChallenge(ctx context.Context, d hubRequest) (string, error) {
	k := d.Event
	send := func(code int, args ...int64) ([]tmField, error) {
		return p.hubSend(ctx, k, code, hubBody(k.ID, args...))
	}
	var fields []tmField
	var err error
	var list []hubTarget
	_, own := p.pdClan()
	switch k.Type {
	case 372:
		if d.Action == "challenge" && strings.HasPrefix(d.Target, "arena/") {
			return p.hubArena(ctx, k, d.Target)
		}
		fields, err = send(237218)
	case 131:
		fields, err = send(213108)
	case 150:
		fields, err = send(215006)
	case 321:
		fields, err = send(232118)
	case 60:
		base, e := send(206001)
		if e != nil {
			return "", e
		}
		if hubNumber(base, 2) != int64(k.ID) || hubNumber(base, 12) <= 0 {
			return "", fmt.Errorf("Chưa xác định được bang trong kỳ")
		}
		own = fmt.Sprint(hubNumber(base, 12))
		fields, err = send(206006, hubNumber(base, 5), hubNumber(base, 6))
	case 186:
		board, e := p.hubBoard(ctx, k)
		if e != nil {
			return "", e
		}
		if d.Action == "challenge" {
			return p.hubAttackBoss(ctx, k, board, d.Target)
		}
		list = board.bosses(p.UID)
	default:
		return "", fmt.Errorf("Không có danh sách mục tiêu")
	}
	if err != nil && !(k.Type == 372 && d.Action == "targets") {
		return "", err
	}
	if k.Type != 186 {
		list = hubTargetRows(k.Type, fields, own)
		if k.Type == 372 && d.Action == "targets" {
			arena, e := send(237220)
			if e == nil {
				list = append(list, hubArenaTargets(arena, int64(p.UID))...)
				if len(list) == 0 && err != nil {
					return "Chưa đọc được Boss bang", err
				}
			} else if len(list) == 0 {
				return "Chưa đọc được Đạo Đài", e
			}
		}
	}
	if d.Action == "targets" {
		p.hub.mu.Lock()
		if p.hub.targets == nil {
			p.hub.targets = map[hubKey][]hubTarget{}
		}
		p.hub.targets[k] = list
		p.hub.mu.Unlock()
		return fmt.Sprintf("%d mục tiêu từ máy chủ", len(list)), nil
	}
	var selected hubTarget
	for _, v := range list {
		if v.ID == d.Target {
			selected = v
			break
		}
	}
	if selected.ID == "" {
		return "", fmt.Errorf("Mục tiêu đã thay đổi hoặc không thuộc trận này")
	}
	id, _ := strconv.ParseInt(selected.ID, 10, 64)
	switch k.Type {
	case 372:
		team, e := p.hubPetRoster(ctx, k)
		if e != nil {
			return "", e
		}
		body := hubBody(k.ID, id)
		for _, a := range team[:min(3, len(team))] {
			body = tmArg(body, 3, int64(a.UID))
		}
		r, e := p.hubSend(ctx, k, 237211, body)
		if e != nil {
			return "", e
		}
		if hubNumber(r, 2) != id {
			return "", fmt.Errorf("Chưa xác nhận đúng Boss")
		}
		if hubNumber(r, 6) == 1 {
			_, err = send(237212, id)
			if err != nil {
				return "Đã hạ Boss, chưa nhận quà", err
			}
		}
	case 150, 321:
		code, field := 215007, 3
		if k.Type == 321 {
			code, field = 232119, 4
		}
		if hubNumber(fields, field) <= 0 {
			return "", fmt.Errorf("Hết lượt khiêu chiến miễn phí")
		}
		_, err = send(code, id)
	case 131:
		if _, err = send(213117, id); err == nil {
			_, err = send(213110, id)
		}
	case 60:
		defenders, e := send(206004, id)
		if e != nil {
			return "", e
		}
		var defender int64
		for _, v := range defenders {
			if v.n == 2 {
				r := tmFields(v.b)
				if parseBlood(string(hubBytes(r, 4))) > 0 {
					defender = hubNumber(tmFields(hubBytes(r, 1)), 1)
					if defender > 0 {
						break
					}
				}
			}
		}
		if defender <= 0 {
			return "", fmt.Errorf("Không còn người thủ thành phù hợp")
		}
		_, err = send(206009, id, defender)
	}
	if err != nil {
		return "", err
	}
	return "Đã khiêu chiến " + selected.Name, nil
}
func (p *EventPlayer) hubPetRoster(ctx context.Context, k hubKey) ([]PetsFightPet, error) {
	a, err := p.hubPull(ctx, k)
	if err != nil {
		return nil, err
	}
	q := map[int32]int32{}
	for _, x := range tmFields(a.GetDetailConfig().GetUniqueConfig()) {
		if x.n == 7 {
			row := tmFields(x.b)
			q[int32(hubNumber(row, 2))] = int32(hubNumber(row, 7))
		}
	}
	f, err := p.hubSend(ctx, k, 237204, hubBody(k.ID))
	if err != nil {
		return nil, err
	}
	pets := []PetsFightPet{}
	seen := map[int32]bool{}
	for _, x := range f {
		if x.n == 3 && len(x.b) > 0 {
			return nil, fmt.Errorf("Cần hoàn tất lựa chọn linh thú trước")
		}
		if x.n != 2 {
			continue
		}
		pet := pfParsePet(x.b)
		pet.Quality = q[pet.ConfigID]
		if pet.UID <= 0 || pet.Quality < 1 || seen[pet.UID] {
			return nil, fmt.Errorf("Thiếu thông tin phẩm chất linh thú")
		}
		seen[pet.UID] = true
		pets = append(pets, pet)
	}
	if len(pets) == 0 {
		return nil, fmt.Errorf("Chưa có đội linh thú")
	}
	pfSortPetsBest(pets)
	return pets, nil
}

func (p *EventPlayer) hubBreed(ctx context.Context, k hubKey) (string, error) {
	pets, err := p.hubPetRoster(ctx, k)
	if err != nil {
		return "", err
	}
	state, err := p.hubSend(ctx, k, 237200, hubBody(k.ID))
	if err != nil {
		return "", err
	}
	deployed, err := hubDeployed(state)
	if err != nil {
		return "", err
	}
	a, b, err := hubBreedTeam(pets, deployed)
	if err != nil {
		return "", err
	}
	if a == 0 {
		return "Không có thú dự bị phù hợp ngoài đội", nil
	}
	f, err := p.hubSend(ctx, k, 237203, hubBody(k.ID, int64(a), int64(b)))
	if err != nil {
		return "", err
	}
	if len(hubBytes(f, 5)) > 0 {
		return "Đã ghép, vào game chọn kết quả trước khi ghép tiếp", nil
	}
	return "Đã ghép cho linh thú ưu tiên thế hệ thấp trong đội", nil
}
func (p *EventPlayer) hubWar(ctx context.Context, k hubKey, cmd int) (string, error) {
	gid := p.hubWarGroup(k)
	if gid <= 0 {
		return "", fmt.Errorf("Chưa xác định được nhóm chiến trường")
	}
	req := tmArg(nil, 1, gid)
	entry, err := p.hubWarStep(ctx, k, gid, 217501, req)
	if err != nil {
		return "", err
	}
	if cmd == 217534 {
		if hubNumber(entry, 2) <= 0 {
			return "Chưa có bang trong kỳ", nil
		}
		return p.hubWarChests(ctx, k, gid)
	}
	if cmd == 217538 {
		f, err := p.hubWarStep(ctx, k, gid, 217503, req)
		if err != nil {
			return "", err
		}
		lv := hubNumber(f, 14) + 1
		req = wsReqChallenge(gid, int32(lv), false, false, 0)
	}
	r, err := p.hubWarStep(ctx, k, gid, cmd, req)
	if err != nil {
		return "", err
	}
	if cmd == 217538 && hubNumber(r, 4) == 0 {
		return "Đã đấu, chưa vượt ải", nil
	}
	return "Máy chủ đã xác nhận", nil
}
func (p *EventPlayer) hubXi(ctx context.Context, k hubKey) (string, error) {
	f, err := p.hubSend(ctx, k, 231116, hubBody(k.ID))
	if err != nil {
		return "", err
	}
	if len(hubBytes(f, 2)) == 0 {
		return "", fmt.Errorf("Thiếu dữ liệu Tây Du")
	}
	if _, err = p.hubSend(ctx, k, 231101, hubBody(k.ID, 1)); err != nil {
		return "", err
	}
	return "Đã đánh một lượt", nil
}

// hubXiLoop runs up to maxFights free attempts, re-reading 231116 after each
// fight and stopping immediately if progress did not advance or attempts ran out.
func (p *EventPlayer) hubXiLoop(ctx context.Context, k hubKey, maxFights int) (string, error) {
	if k.Type != 311 || maxFights < 1 {
		return "", fmt.Errorf("Sai lệnh Tây Du")
	}
	done := 0
	for step := 0; step < maxFights; step++ {
		if step > 0 && !hubWait(ctx) {
			return fmt.Sprintf("Đã đánh %d lượt", done), ctx.Err()
		}
		f, err := p.hubSend(ctx, k, 231116, hubBody(k.ID))
		if err != nil {
			if done > 0 {
				return fmt.Sprintf("Đã đánh %d lượt ·", done), err
			}
			return "", err
		}
		before := string(hubBytes(f, 2))
		if before == "" {
			if done > 0 {
				return fmt.Sprintf("Đã đánh %d lượt · dừng vì thiếu dữ liệu", done), nil
			}
			return "", fmt.Errorf("Thiếu dữ liệu Tây Du")
		}
		if _, err = p.hubSend(ctx, k, 231101, hubBody(k.ID, 1)); err != nil {
			if done > 0 {
				return fmt.Sprintf("Đã đánh %d lượt · dừng (%s)", done, err.Error()), nil
			}
			return "", err
		}
		done++
		if step+1 < maxFights {
			if !hubWait(ctx) {
				return fmt.Sprintf("Đã đánh %d lượt", done), ctx.Err()
			}
			afterFields, err := p.hubSend(ctx, k, 231116, hubBody(k.ID))
			if err != nil {
				return fmt.Sprintf("Đã đánh %d lượt · dừng đồng bộ", done), nil
			}
			if after := string(hubBytes(afterFields, 2)); after == "" || after == before {
				return fmt.Sprintf("Đã đánh %d lượt · dừng vì tiến độ không đổi", done), nil
			}
		}
	}
	return fmt.Sprintf("Đã đánh %d/%d lượt miễn phí", done, maxFights), nil
}
