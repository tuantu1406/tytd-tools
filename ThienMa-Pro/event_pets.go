package tytd_go

import (
	"context"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"math"
	"sort"
)

// Read arenaPetUids, including packed and unpacked protobuf encodings. A
// malformed or stale formation must never be mistaken for an empty one.
func hubDeployed(fields []tmField) ([]int32, error) {
	player := tmFields(hubBytes(fields, 2))
	if len(player) == 0 {
		return nil, fmt.Errorf("Thiếu thông tin đội đang ra trận")
	}
	seen := map[int32]bool{}
	out := []int32{}
	add := func(v int64) bool {
		if v <= 0 || v > math.MaxInt32 {
			return false
		}
		id := int32(v)
		if !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
		return true
	}
	for _, f := range player {
		if f.n != 14 {
			continue
		}
		if f.b == nil {
			if !add(f.i) {
				return nil, fmt.Errorf("Mã thú không hợp lệ")
			}
			continue
		}
		for b := f.b; len(b) > 0; {
			v, n := protowire.ConsumeVarint(b)
			if n <= 0 || !add(int64(v)) {
				return nil, fmt.Errorf("Thiếu thông tin thú ra trận")
			}
			b = b[n:]
		}
	}
	return out, nil
}

func hubBreedTeam(pets []PetsFightPet, deployed []int32) (int32, int32, error) {
	protect := map[int32]bool{}
	byID := map[int32]PetsFightPet{}
	for i, pet := range pets {
		if _, exists := byID[pet.UID]; exists || pet.UID <= 0 {
			return 0, 0, fmt.Errorf("Đội hình không nhất quán")
		}
		byID[pet.UID] = pet
		if i < 3 {
			protect[pet.UID] = true
		}
	}
	var team []PetsFightPet
	for _, id := range deployed {
		pet, ok := byID[id]
		if !ok {
			return 0, 0, fmt.Errorf("Đội Đạo Đài vừa đổi, chưa ghép")
		}
		protect[id] = true
		team = append(team, pet)
	}
	if len(team) == 0 {
		team = append(team, pets[:min(3, len(pets))]...)
	}
	sort.SliceStable(team, func(i, j int) bool { return team[i].Generation < team[j].Generation })
	for _, a := range team {
		for i := len(pets) - 1; i >= 0; i-- {
			b := pets[i]
			if !protect[b.UID] && !b.OneKeyLocked && b.Quality > 0 && b.Quality <= a.Quality {
				return a.UID, b.UID, nil
			}
		}
	}
	return 0, 0, nil
}
func hubBreedPair(pets []PetsFightPet) (int32, int32) {
	a, b, _ := hubBreedTeam(pets, nil)
	return a, b
}
func (p *EventPlayer) hubPetDraw(ctx context.Context, k hubKey, times int64) (string, error) {
	if k.Type != 372 || (times != 1 && times != 10) {
		return "", fmt.Errorf("Số lượt rút không hợp lệ")
	}
	state, e := p.hubSend(ctx, k, 237200, hubBody(k.ID))
	if e != nil {
		return "", e
	}
	player := tmFields(hubBytes(state, 2))
	if len(player) == 0 {
		return "", fmt.Errorf("Chưa đọc được vé Linh Khế")
	}
	if n := hubNumber(player, 3); n < times {
		return fmt.Sprintf("Bỏ qua · còn %d/%d vé Linh Khế", n, times), nil
	}
	reply, e := p.hubSend(ctx, k, 237201, hubBody(k.ID, times))
	if e != nil {
		return "Chưa xác nhận lượt rút, kiểm tra lại vé", e
	}
	update := tmFields(hubBytes(reply, 2))
	if id := hubNumber(update, 1); id != 0 && id != int64(k.ID) {
		return "", fmt.Errorf("Phản hồi rút khác kỳ, cần đồng bộ lại")
	}
	n := 0
	for _, r := range reply {
		if r.n == 3 && hubNumber(tmFields(r.b), 1) > 0 {
			n++
		}
	}
	if n > 0 {
		return fmt.Sprintf("Đã rút %d vé · nhận %d linh thú", times, n), nil
	}
	return fmt.Sprintf("Máy chủ xác nhận rút %d vé", times), nil
}
