package tytd_go

import (
	"context"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"tytd_go/internal/proto"
)

type hubBenefit struct{ list, get int }

var hubBlessings = map[int32]hubBenefit{186: {218636, 218637}, 131: {213119, 213120}, 321: {232135, 232134}, 345: {234529, 234528}}

func hubBlessed(typ int32, f []tmField) []int64 {
	idField := 1
	if typ == 186 {
		idField = 2
	}
	seen := map[int64]bool{}
	var out []int64
	for _, x := range f {
		if x.n != 2 {
			continue
		}
		r := tmFields(x.b)
		id := hubNumber(r, idField)
		if id > 0 && !seen[id] && hubNumber(r, 3) == 0 {
			out = append(out, id)
			seen[id] = true
		}
	}
	return out
}
func (p *EventPlayer) hubBenefits(ctx context.Context, k hubKey) (string, error) {
	codes, ok := hubBlessings[k.Type]
	if !ok {
		return "", nil
	}
	f, e := p.hubSend(ctx, k, codes.list, hubBody(k.ID))
	if e != nil {
		return "Phúc duyên", e
	}
	ids := hubBlessed(k.Type, f)
	done := 0
	for _, id := range ids {
		if !hubWait(ctx) {
			return "", ctx.Err()
		}
		if _, e = p.hubSend(ctx, k, codes.get, hubBody(k.ID, id)); e == nil {
			done++
		}
	}
	if done < len(ids) {
		return fmt.Sprintf("Phúc duyên %d/%d", done, len(ids)), fmt.Errorf("Còn quà chưa nhận")
	}
	return fmt.Sprintf("Phúc duyên %d", done), nil
}
func (p *EventPlayer) hubHelp(ctx context.Context, k hubKey) (string, error) {
	switch k.Type {
	case 108:
		return p.hubDragonHelp(ctx, k)
	case 131, 321:
		return p.hubRescue(ctx, k)
	case 186:
		f, err := p.hubSend(ctx, k, 218608, hubBody(k.ID))
		if err != nil {
			return "Hỗ trợ", err
		}
		var list proto.WeYoundAssistLogResp
		if err = hubDecodeFields(f, &list); err != nil {
			return "", fmt.Errorf("Thiếu danh sách cầu cứu")
		}
		ids := []int64{}
		for _, m := range list.GetTrapInfo() {
			if id := m.GetAppearance().GetPlayerId(); id > 0 && id != int64(p.UID) {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			return "Chưa có người cần hỗ trợ", nil
		}
		b, e := pb.Marshal(&proto.WeYoundAssistReq{ActivityId: pb.Int32(k.ID), PlayerId: ids})
		if e != nil {
			return "", e
		}
		if _, err = p.hubSend(ctx, k, 218607, b); err != nil {
			return "Hỗ trợ", err
		}
		return fmt.Sprintf("Đã hỗ trợ %d đồng đội", len(ids)), nil
	case 345:
		f, err := p.hubSend(ctx, k, 234533, hubBody(k.ID))
		if err != nil {
			return "Cầu cứu", err
		}
		done, fail := 0, 0
		for _, x := range f {
			if x.n != 3 {
				continue
			}
			r := tmFields(x.b)
			id := hubNumber(r, 1)
			master, _ := tylooParsePlayerShow(hubBytes(r, 3))
			if id <= 0 || id == int64(p.UID) || master <= 0 {
				continue
			}
			if !hubWait(ctx) {
				return "", ctx.Err()
			}
			if _, err = p.hubSend(ctx, k, 234534, tylooReqAssistant(k.ID, id, master)); err == nil {
				done++
			} else {
				fail++
			}
		}
		msg := fmt.Sprintf("Đã hỗ trợ %d đồng đội", done)
		if fail > 0 {
			return msg, fmt.Errorf("Chưa cứu được %d người", fail)
		}
		return msg, nil
	}
	return "", nil
}
