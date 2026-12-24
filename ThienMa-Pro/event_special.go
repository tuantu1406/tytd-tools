package tytd_go

import (
	"context"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"strconv"
	"strings"
	"time"
)

var hubInfo = map[int32]int{50: 25001, 154: 2015401, 170: 217001, 183: 218301, 329: 232901, 372: 237200}

func hubNumber(fields []tmField, n int) int64 {
	for _, f := range fields {
		if f.n == n && f.b == nil {
			return f.i
		}
	}
	return 0
}
func hubBytes(fields []tmField, n int) []byte {
	for _, f := range fields {
		if f.n == n && f.b != nil {
			return f.b
		}
	}
	return nil
}
func hubInfoText(t int32, fields []tmField) (string, error) {
	data := tmFields(hubBytes(fields, 2))
	yes := func(n int) string {
		if hubNumber(fields, n) == 1 {
			return "có"
		}
		return "không"
	}
	switch t {
	case 50:
		if len(data) == 0 {
			return "", fmt.Errorf("Thiếu thông tin Man Hoang")
		}
		return fmt.Sprintf("Khu %d · thể lực %d · điểm %d · hạng %d · sự kiện chờ %d", hubNumber(data, 5), hubNumber(data, 7), hubNumber(data, 8), hubNumber(data, 9), hubNumber(tmFields(hubBytes(data, 25)), 1)), nil
	case 154:
		return hubMagicTurns(fields, time.Now())
	case 170:
		return hubYueBaoStatus(data, time.Now()), nil
	case 183:
		subs := hubVarints(fields, 2)
		prefix := ""
		if len(subs) > 0 {
			parts := make([]string, len(subs))
			for i, v := range subs {
				parts[i] = strconv.FormatInt(v, 10)
			}
			prefix = "Hoạt động con " + strings.Join(parts, ", ") + " · "
		}
		return fmt.Sprintf("%sĐiểm %d · hạng %d · có thể nhận thưởng hạng: %s", prefix, hubNumber(fields, 3), hubNumber(fields, 4), yes(5)), nil
	case 329:
		return fmt.Sprintf("Mùa %d · đủ điều kiện thi đấu: %s · vòng loại trực tiếp: %s", hubNumber(fields, 11), yes(9), yes(10)), nil
	case 372:
		if len(data) == 0 {
			return "", fmt.Errorf("Thiếu thông tin linh thú")
		}
		return fmt.Sprintf("Nguồn Cội cấp %d · kinh nghiệm %d · ải %d · vé rút %d · vé Đạo Đài %d · đã đánh Boss %d lượt · có thể bái kiến %s", hubNumber(data, 5), hubNumber(data, 2), hubNumber(data, 4), hubNumber(data, 3), hubNumber(data, 10), hubNumber(data, 8), yes(4)), nil
	}
	return "", fmt.Errorf("Chưa hỗ trợ")
}

func hubPetTeam(config []byte, list []tmField, stage int64) ([]PetsFightPet, error) {
	slots := 0
	quality := map[int32]int32{}
	for _, c := range tmFields(config) {
		if c.n != 6 && c.n != 7 {
			continue
		}
		fields := tmFields(c.b)
		id := hubNumber(fields, 2)
		if c.n == 6 && id == stage {
			monsters := string(hubBytes(fields, 5))
			slots = len(strings.FieldsFunc(monsters, func(r rune) bool { return r == '|' || r == ';' || r == ',' }))
		}
		if c.n == 7 {
			quality[int32(id)] = int32(hubNumber(fields, 7))
		}
	}
	if slots < 1 || slots > 3 {
		return nil, fmt.Errorf("Không xác định được đội hình ải %d", stage)
	}
	pets := []PetsFightPet{}
	used := map[int32]bool{}
	for _, f := range list {
		if f.n != 2 || f.b == nil {
			continue
		}
		pet := pfParsePet(f.b)
		if pet.UID <= 0 || used[pet.UID] || pet.ConfigID <= 0 {
			continue
		}
		pet.Quality = quality[pet.ConfigID]
		used[pet.UID] = true
		pets = append(pets, pet)
	}
	if len(pets) < slots {
		return nil, fmt.Errorf("Cần %d linh thú, hiện có %d", slots, len(pets))
	}
	pfSortPetsBest(pets)
	return pets[:slots], nil
}

func (p *EventPlayer) hubSpecial(ctx context.Context, k hubKey, cmd int) (string, error) {
	req := tmArg(nil, 1, int64(k.ID))
	send := func(code int, body []byte) ([]tmField, error) {
		if ctx.Err() != nil || !hubActive(p, k, "play") {
			return nil, fmt.Errorf("Phiên hoặc kỳ đã kết thúc")
		}
		return p.tmRequest(code, body, "")
	}
	fields, err := send(hubInfo[k.Type], req)
	if err != nil {
		return "", err
	}
	if k.Type == 50 {
		defer func() {
			if ctx.Err() == nil && hubActive(p, k, "play") {
				_, _ = p.tmRequest(25008, req, "")
			}
		}()
		if cmd == 25013 {
			body, err := hubExploreFrame(k, fields)
			if err != nil {
				return "", err
			}
			reply, err := send(25013, body)
			if err != nil {
				return "", err
			}
			event := hubNumber(tmFields(hubBytes(reply, 2)), 1)
			if event <= 0 {
				return "Máy chủ xác nhận khám phá · chưa có mã sự kiện", nil
			}
			return fmt.Sprintf("Khám phá ×1 · gặp sự kiện #%d", event), nil
		}
	}
	if k.Type == 329 && hubNumber(fields, 2) != 0 && hubNumber(fields, 2) != int64(k.ID) {
		return "", fmt.Errorf("Sai kỳ thi đấu")
	}
	if cmd == 0 && k.Type == 372 && len(tmFields(hubBytes(fields, 2))) == 0 {
		list, err := send(237204, req)
		if err != nil {
			return "Thiếu thông tin nhân vật ·", err
		}
		n := 0
		for _, f := range list {
			if f.n == 2 && hubNumber(tmFields(f.b), 1) > 0 {
				n++
			}
		}
		return fmt.Sprintf("Danh sách có %d linh thú · thiếu trạng thái ải và vé, chưa thể leo ải", n), fmt.Errorf("· dữ liệu một phần")
	}
	if cmd == 0 {
		return hubInfoText(k.Type, fields)
	}
	if k.Type == 170 && cmd == 217003 {
		data := tmFields(hubBytes(fields, 2))
		dep := hubNumber(data, 3)
		end := hubUnixMillis(hubNumber(data, 1))
		if dep <= 0 || end <= 0 {
			return "Chưa có khoản gửi để nhận", nil
		}
		if time.Now().UnixMilli() < end {
			return fmt.Sprintf("Khoản gửi gốc %d chưa đáo hạn (đến %s)", dep, time.UnixMilli(end).In(ictZone).Format("15:04 02/01")), nil
		}
		reply, err := send(217003, req)
		if err != nil {
			return "Chưa nhận được gốc và lãi ·", err
		}
		base := strings.TrimSpace(string(hubBytes(reply, 2)))
		reward := strings.TrimSpace(string(hubBytes(reply, 3)))
		if base != "" || reward != "" {
			return fmt.Sprintf("Đã nhận gốc %s · lãi %s", base, reward), nil
		}
		return "Máy chủ xác nhận đã nhận gốc và lãi", nil
	}
	if k.Type != 372 {
		return "", fmt.Errorf("Sai loại sự kiện")
	}
	player := tmFields(hubBytes(fields, 2))
	if len(player) == 0 {
		return "", fmt.Errorf("Thiếu thông tin linh thú")
	}
	switch cmd {
	case 237202:
		if hubNumber(player, 2) <= 0 {
			return "Chưa có kinh nghiệm Dãy Nguồn Cội", nil
		}
		r, e := send(cmd, req)
		if e != nil {
			return "Chưa nâng Dãy Nguồn Cội", e
		}
		update := tmFields(hubBytes(r, 2))
		if id := hubNumber(update, 1); id != 0 && id != int64(k.ID) {
			return "", fmt.Errorf("Kết quả nâng cấp khác kỳ")
		}
		if level := hubNumber(update, 5); level > hubNumber(player, 5) {
			return fmt.Sprintf("Dãy Nguồn Cội lên cấp %d", level), nil
		}
		return "Máy chủ đã nhận yêu cầu nâng cấp, cần đọc lại cấp hiện tại", nil
	case 237224:
		if hubNumber(fields, 4) != 1 {
			return "Chưa có lượt bái kiến", nil
		}
		_, err = send(cmd, req)
		if err != nil {
			return "", err
		}
		return "Đã bái kiến", nil
	case 237210:
		detail, err := p.hubPull(ctx, k)
		if err != nil {
			return "", err
		}
		list, err := send(237204, req)
		if err != nil {
			return "", err
		}
		stage := hubNumber(player, 4) + 1
		for won := 0; won < 10; won++ {
			team, err := hubPetTeam(detail.GetDetailConfig().GetUniqueConfig(), list, stage)
			if err != nil {
				return fmt.Sprintf("Qua %d ải ·", won), err
			}
			body := tmArg(req, 2, stage)
			for _, pet := range team {
				body = tmArg(body, 3, int64(pet.UID))
			}
			result, err := send(cmd, body)
			if err != nil {
				return fmt.Sprintf("Qua %d ải ·", won), err
			}
			if hubNumber(result, 2) != 1 {
				return fmt.Sprintf("Qua %d ải · dừng ở ải %d, chưa thắng", won, stage), nil
			}
			if hubNumber(result, 3) != stage {
				return fmt.Sprintf("Đã thắng %d trận · dừng để đồng bộ lại ải", won+1), nil
			}
			if won == 9 {
				break
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(1200 * time.Millisecond):
			}
			stage++
		}
		return fmt.Sprintf("Đã qua 10 ải đến ải %d", stage), nil
	}
	return "", fmt.Errorf("Thao tác chưa hỗ trợ")
}

func hubExploreFrame(k hubKey, fields []tmField) ([]byte, error) {
	player := tmFields(hubBytes(fields, 2))
	if k.ID <= 0 || k.Type != 50 || hubNumber(player, 5) <= 0 {
		return nil, fmt.Errorf("Chưa vào khu Man Hoang")
	}
	if id := hubNumber(tmFields(hubBytes(player, 25)), 1); id != 0 {
		return nil, fmt.Errorf("Đang chờ xử lý sự kiện #%d", id)
	}
	if hubNumber(player, 7) <= 0 {
		return nil, fmt.Errorf("Không có thể lực khám phá")
	}
	return tmArg(tmArg(nil, 1, int64(k.ID)), 2, 1), nil
}

func hubYueBaoStatus(data []tmField, now time.Time) string {
	dep := hubNumber(data, 3)
	if len(data) == 0 || dep <= 0 {
		return "Chưa có khoản gửi"
	}
	idx := hubNumber(data, 2)
	end := hubUnixMillis(hubNumber(data, 1))
	if end > 0 && now.UnixMilli() >= end {
		return fmt.Sprintf("Gói %d · gốc %d · đã đáo hạn (có thể nhận gốc và lãi)", idx, dep)
	}
	if end > 0 {
		return fmt.Sprintf("Gói %d · gốc %d · đáo hạn %s (chưa thể nhận)", idx, dep, time.UnixMilli(end).In(ictZone).Format("15:04 02/01"))
	}
	return fmt.Sprintf("Gói %d · gốc %d", idx, dep)
}

func hubVarints(fields []tmField, n int) []int64 {
	var out []int64
	for _, f := range fields {
		if f.n != n {
			continue
		}
		if f.b == nil {
			out = append(out, f.i)
			continue
		}
		for b := f.b; len(b) > 0; {
			v, m := protowire.ConsumeVarint(b)
			if m <= 0 {
				break
			}
			out = append(out, int64(v))
			b = b[m:]
		}
	}
	return out
}

func (p *EventPlayer) hubExploreLoop(ctx context.Context, k hubKey, maxSteps int) (string, error) {
	if k.Type != 50 || maxSteps < 1 {
		return "", fmt.Errorf("Sai lệnh khám phá")
	}
	req := tmArg(nil, 1, int64(k.ID))
	send := func(code int, body []byte) ([]tmField, error) {
		if ctx.Err() != nil || !hubActive(p, k, "play") {
			return nil, fmt.Errorf("Phiên hoặc kỳ đã kết thúc")
		}
		return p.tmRequest(code, body, "")
	}
	fields, err := send(25001, req)
	if err != nil {
		return "", err
	}
	defer func() {
		if ctx.Err() == nil && hubActive(p, k, "play") {
			_, _ = p.tmRequest(25008, req, "")
		}
	}()
	done := 0
	for step := 0; step < maxSteps; step++ {
		if step > 0 {
			if !hubWait(ctx) {
				return fmt.Sprintf("Đã khám phá %d lượt", done), ctx.Err()
			}
			fields, err = send(25001, req)
			if err != nil {
				return fmt.Sprintf("Đã khám phá %d lượt ·", done), err
			}
		}
		body, err := hubExploreFrame(k, fields)
		if err != nil {
			if done > 0 {
				return fmt.Sprintf("Đã khám phá %d lượt · dừng (%s)", done, err.Error()), nil
			}
			return "", err
		}
		reply, err := send(25013, body)
		if err != nil {
			return fmt.Sprintf("Đã khám phá %d lượt ·", done), err
		}
		done++
		if ev := hubNumber(tmFields(hubBytes(reply, 2)), 1); ev > 0 {
			return fmt.Sprintf("Đã khám phá %d lượt · dừng khi gặp sự kiện chờ #%d", done, ev), nil
		}
	}
	return fmt.Sprintf("Đã khám phá %d/%d lượt", done, maxSteps), nil
}
