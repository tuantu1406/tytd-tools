package tytd_go

import (
	"context"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"math"
	"sort"
	"tytd_go/internal/proto"
)

// A report publishes the current port's scarce good. It is not a read-only
// price lookup and must not be sent by preview or scheduled welfare.
func (p *EventPlayer) hubMarket(ctx context.Context, k hubKey) (*proto.SkyTradeEnterResp, error) {
	if k.Type != 150 {
		return nil, fmt.Errorf("Sai kỳ Thương Đồ")
	}
	req := hubBody(k.ID)
	if _, err := p.hubSend(ctx, k, 215000, req); err != nil {
		return nil, err
	}
	fields, err := p.hubSend(ctx, k, 215001, req)
	if err != nil {
		return nil, err
	}
	var board proto.SkyTradeEnterResp
	if hubDecodeFields(fields, &board) != nil || board.GetPlayerData().GetAirshipInfo().GetSourcePort() <= 0 {
		return nil, fmt.Errorf("Thiếu thông tin cảng hiện tại")
	}
	return &board, nil
}
func (p *EventPlayer) hubPortReport(ctx context.Context, k hubKey) (string, error) {
	board, e := p.hubMarket(ctx, k)
	if e != nil {
		return "Đọc cảng", e
	}
	ship := board.GetPlayerData().GetAirshipInfo()
	if ship.GetTargetPort() > 0 {
		return "Đang di chuyển, chưa thể báo hàng", nil
	}
	f, e := p.hubSend(ctx, k, 215024, hubBody(k.ID))
	if e != nil {
		return "Báo hàng khan hiếm", e
	}
	if port := hubNumber(f, 3); port != 0 && port != int64(ship.GetSourcePort()) {
		return "", fmt.Errorf("Cảng báo hàng đã đổi")
	}
	return fmt.Sprintf("Đã báo hàng khan hiếm tại cảng %d", ship.GetSourcePort()-stWirePortBase), nil
}
func hubTradeAnchor(k hubKey, data *proto.ActivityCommonData, port int32) (int32, error) {
	var cfg proto.SkyTradeConfigSync
	if k.Type != 150 || !hubDetailMatches(k, data) || pb.Unmarshal(data.GetDetailConfig().GetUniqueConfig(), &cfg) != nil {
		return 0, fmt.Errorf("Thiếu cấu hình Thương Đồ")
	}
	if cfg.GetActivityId() > 0 && cfg.GetActivityId() != k.ID {
		return 0, fmt.Errorf("Cấu hình cảng khác kỳ")
	}
	var id int32
	for _, c := range cfg.GetPortConfig() {
		if c.GetPortId() != port || c.GetSpecialGoodId() <= 0 {
			continue
		}
		if id != 0 && id != c.GetSpecialGoodId() {
			return 0, fmt.Errorf("Đặc sản của cảng chưa thống nhất")
		}
		id = c.GetSpecialGoodId()
	}
	if id <= 0 {
		return 0, fmt.Errorf("Chưa xác định được đặc sản cảng")
	}
	return id, nil
}

// Reserve the cost of one local specialty before allocating the rest of
// the wallet. Otherwise a high-margin secondary good can exhaust all funds.
func hubTradePlan(port int32, funds int64, cargo []*proto.SkyTradeGoods, markets []*proto.SkyTradePortGoodsInfo, special int32) stPlan {
	for _, g := range cargo {
		if g.GetNum() > 0 {
			return skyTradeDecide(port, funds, cargo, markets, special)
		}
	}
	if special <= 0 || funds <= 0 {
		return stPlan{}
	}
	src := stMarket(markets, port)
	buy, stock, listed := stListing(src, special)
	if !listed || buy <= 0 || stock <= 0 || funds < buy {
		return stPlan{}
	}
	var best stPlan
	for _, dst := range markets {
		if dst.GetPortId() <= 0 || dst.GetPortId() == port || dst.GetRareGoodsId() != special {
			continue
		}
		sell, _, ok := stListing(dst, special)
		if !ok || sell <= buy {
			continue
		}
		candidate := stPlan{action: stBuyMove, destPort: dst.GetPortId(), profit: sell - buy, buys: []stBuyItem{{special, 1}}}
		type offer struct {
			id                       int32
			price, margin, available int64
		}
		offers := []offer{}
		seen := map[int32]bool{}
		for _, g := range src.GetGoods() {
			id, price, available := g.GetGoodsId(), g.GetPrice(), g.GetNum()
			unit, _, ok := stListing(dst, id)
			if id <= 0 || !ok || unit <= price || price <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			available = min(available, int64(math.MaxInt32))
			if id == special {
				available--
			}
			if available > 0 {
				offers = append(offers, offer{id, price, unit - price, available})
			}
		}
		sort.Slice(offers, func(i, j int) bool {
			a, b := offers[i], offers[j]
			ra, rb := float64(a.margin)/float64(a.price), float64(b.margin)/float64(b.price)
			if ra == rb {
				return a.id < b.id
			}
			return ra > rb
		})
		left := funds - buy
		for _, line := range offers {
			qty := min(line.available, left/line.price)
			if qty <= 0 {
				continue
			}
			if qty > (math.MaxInt64-candidate.profit)/line.margin {
				candidate.profit = 0
				break
			}
			left -= qty * line.price
			candidate.profit += qty * line.margin
			if line.id == special {
				candidate.buys[0].qty += qty
			} else {
				candidate.buys = append(candidate.buys, stBuyItem{line.id, qty})
			}
		}
		if candidate.profit > best.profit {
			best = candidate
		}
	}
	return best
}
func (p *EventPlayer) hubRoute(ctx context.Context, k hubKey, board *proto.SkyTradeEnterResp) (stPlan, error) {
	pd := board.GetPlayerData()
	port := pd.GetAirshipInfo().GetSourcePort()
	for _, g := range pd.GetGoods() {
		if g.GetNum() > 0 {
			return hubTradePlan(port, pd.GetAvailableFunds(), pd.GetGoods(), board.GetPortGoods(), 0), nil
		}
	}
	data, e := p.hubPull(ctx, k)
	if e != nil {
		return stPlan{}, e
	}
	special, e := hubTradeAnchor(k, data, port)
	if e != nil {
		return stPlan{}, e
	}
	return hubTradePlan(port, pd.GetAvailableFunds(), pd.GetGoods(), board.GetPortGoods(), special), nil
}
func (p *EventPlayer) hubTradePreview(ctx context.Context, k hubKey) (string, error) {
	board, e := p.hubMarket(ctx, k)
	if e != nil {
		return "", e
	}
	pd := board.GetPlayerData()
	ship := pd.GetAirshipInfo()
	if dest := ship.GetTargetPort(); dest != 0 {
		return fmt.Sprintf("Đang tới cảng %d", dest-stWirePortBase), nil
	}
	plan, e := p.hubRoute(ctx, k, board)
	if e != nil {
		return "", e
	}
	base := fmt.Sprintf("Cảng %d · vốn %d", ship.GetSourcePort()-stWirePortBase, pd.GetAvailableFunds())
	switch plan.action {
	case stSellAt:
		return fmt.Sprintf("%s · bán tại chỗ, lãi dự kiến %d", base, plan.profit), nil
	case stMoveSell, stBuyMove:
		return fmt.Sprintf("%s → cảng %d · lãi dự kiến %d", base, plan.destPort-stWirePortBase, plan.profit), nil
	}
	return base + " · chưa có tuyến sinh lời", nil
}
