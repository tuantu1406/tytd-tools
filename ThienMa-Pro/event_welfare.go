package tytd_go

import (
	"context"
	"fmt"
	"strings"
	"time"
	"tytd_go/internal/proto"
)

// Only actions with an activity ID and, for receive-all, an explicit zero.
// Donation, item, ad, recharge and premium purchase commands never enter this list.
type hubGift struct {
	code  int
	label string
	all   bool
}

var hubGifts = map[int32][]hubGift{
	145: {{214502, "Quà phe", false}, {214531, "Bái kiến", false}},
	146: {{214603, "Thu linh khí", false}},
	192: {{219213, "Bái kiến", false}, {219218, "Xu dự đoán", false}},
	195: {{219503, "Thưởng điều kiện", false}, {219505, "Thưởng tiến độ", false}},
	304: {{230428, "Thưởng thí luyện", false}},
	305: {{230539, "Bái kiến", false}},
	349: {{234926, "Bái kiến", false}, {234916, "Nhận nhanh", true}, {234915, "Quà bang", false}},
	59:  {{205931, "Bái kiến", false}},
	61:  {{206113, "Bái kiến", false}, {206110, "Xu dự đoán", false}},
	110: {{211022, "Bái kiến", false}, {211002, "Quà yến tiệc", false}, {211008, "Quà lớn", false}},
	119: {{2011905, "Nhận thưởng luyện khí", false}},
	155: {{215506, "Kinh nghiệm treo máy", false}},
	159: {{215902, "Bái kiến", false}, {215939, "Quà dự đoán", false}},
	172: {{217203, "Bái kiến", false}, {217222, "Nhận nhanh", true}, {217221, "Thu quả", false}, {217228, "Quà dự đoán", false}},
	199: {{219912, "Nhận nhanh", true}, {219911, "Thu quả", false}, {219907, "Bái kiến", false}, {219922, "Tinh thể", false}},
	329: {{232958, "Bái kiến", false}, {232910, "Xu dự đoán", false}},
	390: {{239012, "Bái kiến", false}},
	60:  {{206016, "Bái kiến", false}, {206026, "Quà dự đoán", false}},
	68:  {{206809, "Bái kiến", false}, {206839, "Nhận nhanh", true}, {206838, "Thu quả", false}, {206841, "Tinh thể", false}},
	131: {{213142, "Tế lễ", false}, {213114, "Quà Thủ Vệ", false}, {213148, "Quà dự đoán", false}},
	150: {{215014, "Nhận Linh Dịch", true}, {215013, "Huyền Tinh", false}, {215023, "Quà dự đoán", false}},
	186: {{218612, "Bái kiến", false}, {218622, "Nhận nhanh", true}, {218621, "Thu quả", false}},
	321: {{232109, "Bái kiến", false}, {232130, "Nhận nhanh", true}, {232129, "Quà bang", false}},
	333: {{233309, "Quà tích lũy", false}, {206839, "Nhận nhanh", true}, {206838, "Thu quả", false}, {206841, "Tinh thể", false}},
	345: {{234503, "Bái kiến", false}, {234506, "Nhận nhanh", true}, {234510, "Quà bang", false}},
	372: {{237224, "Bái kiến", false}, {237225, "Quà Đạo Đài", false}},
}

func hasTasks(t int32) bool {
	return len(hubGifts[t]) > 0 || t == 175 || t == 311 || t == 25 || t == 50 || t == 100
}
func (p *EventPlayer) hubSend(ctx context.Context, k hubKey, cmd int, b []byte) ([]tmField, error) {
	if ctx.Err() != nil || !hubActive(p, k, "play") {
		return nil, fmt.Errorf("Kỳ hoặc phiên đã đổi")
	}
	return p.tmRequest(cmd, b, "")
}
func hubBody(id int32, args ...int64) []byte {
	b := tmArg(nil, 1, int64(id))
	for i, a := range args {
		b = tmArg(b, i+2, a)
	}
	return b
}
func hubWait(ctx context.Context) bool {
	select {
	case <-time.After(160 * time.Millisecond):
		return true
	case <-ctx.Done():
		return false
	}
}
func hubGiftBody(id int32, g hubGift) []byte {
	if g.all {
		return hubBody(id, 0)
	}
	return hubBody(id)
}
func (p *EventPlayer) hubWelfare(ctx context.Context, d hubRequest) (string, error) {
	k := d.Event
	var results, failed []string
	record := func(label string, err error) {
		if err != nil {
			failed = append(failed, label+" · "+hubText(err.Error()))
		} else {
			results = append(results, label)
		}
	}
	if k.Type == 175 {
		record(p.hubWarRewards(ctx, k))
	}
	if k.Type == 100 {
		record(p.hubRecall(ctx, k))
	}
	if k.Type == 372 {
		if label, err := p.hubPetGifts(ctx, k); label != "" || err != nil {
			record(label, err)
		}
	}
	if label, err := p.hubBenefits(ctx, k); label != "" || err != nil {
		record(label, err)
	}
	if label, err := p.hubHelp(ctx, k); label != "" || err != nil {
		record(label, err)
	}
	for _, g := range hubGifts[k.Type] {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		_, err := p.hubSend(ctx, k, g.code, hubGiftBody(k.ID, g))
		record(g.label, err)
	}
	if d.Action == "mission" {
		switch k.Type {
		case 50:
			msg, err := p.hubSpecial(ctx, k, 25013)
			record("Khám phá "+msg, err)
		case 150:
			record(p.hubPortReport(ctx, k))
		case 131, 321:
			msg, err := p.hubRoll(ctx, k)
			record(msg, err)
		case 372:
			if !hubWait(ctx) {
				return "", ctx.Err()
			}
			msg, err := p.hubSpecial(ctx, k, 237210)
			record("Leo ải "+msg, err)
		case 311:
			msg, err := p.hubXi(ctx, k)
			record("Tây Du "+msg, err)

		}
	}
	// Both plans use one fresh post-mission configuration. Never share it with
	// another account, period or cycle. A failed purchase is not retried.
	data, pullErr := p.hubPull(ctx, k)
	if pullErr != nil {
		record("Đọc mốc và gói", pullErr)
	} else {
		for _, action := range []string{"claim", "free"} {
			if !hubWait(ctx) || !hubActive(p, k, action) {
				return strings.Join(results, " · "), fmt.Errorf("Kỳ hoặc phiên đã đổi")
			}
			sub := d
			sub.Action = action
			sub.sweep = true
			msg, err := p.hubApplyCommon(ctx, sub, data)
			record(msg, err)
		}
	}
	if k.Type == 25 && pullErr == nil {
		_, n, known := p.hubTickets(data)
		if known {
			results = append(results, fmt.Sprintf("Túi hiện ghi nhận %d vé", n))
		} else {
			results = append(results, "Chưa đồng bộ vé trong túi")
		}
	}
	msg := strings.Join(results, " · ")
	if len(failed) > 0 {
		return msg, fmt.Errorf("Chưa nhận được %s", strings.Join(failed, "; "))
	}
	return msg, nil
}

type hubSweepRow struct {
	cmd int
	id  int32
}

func hubTaskClaims(a *proto.ActivityCommonData) []hubSweepRow {
	var out []hubSweepRow
	seen := map[int32]bool{}
	for _, c := range a.GetDetailConfig().GetCommonConfig().GetConditionConfig() {
		id, t := c.GetConditionId(), c.GetType()
		if id <= 0 || t <= 0 || c.GetRewards() == "" {
			continue
		}
		if t == 84 || id >= 20000 {
			if seen[-id] {
				continue
			}
			seen[-id] = true
			out = append(out, hubSweepRow{21045, id})
			continue
		}
		if !seen[t] {
			out = append(out, hubSweepRow{21033, t})
			seen[t] = true
		}
	}
	return out
}

func (p *EventPlayer) hubSweep(ctx context.Context, k hubKey, data *proto.ActivityCommonData) string {
	skip := map[int32]bool{}
	for _, id := range hubChoices(data).Goals {
		skip[id] = true
	}
	for _, c := range data.GetConditionDataList() {
		if c.GetIsGetReward() {
			skip[c.GetConditionId()] = true
		}
	}
	ok, fail := 0, 0
	for _, r := range hubTaskClaims(data) {
		if r.cmd == 21045 && skip[r.id] {
			continue
		}
		if !hubWait(ctx) || !hubActive(p, k, "claim") {
			break
		}
		_, err := p.hubSend(ctx, k, r.cmd, hubBody(k.ID, int64(r.id)))
		if err != nil {
			fail++
			continue
		}
		ok++
	}
	if ok+fail == 0 {
		return ""
	}
	return fmt.Sprintf(" · Kiểm tra thêm %d nhóm, máy chủ xác nhận %d", ok+fail, ok)
}
