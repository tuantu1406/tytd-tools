package tytd_go

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	pb "google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tytd_go/internal/db"
	"tytd_go/internal/model"
	"tytd_go/internal/proto"
)

func TestHubFreeOnly(t *testing.T) {
	_, _, cfg, a := hubFixture(t, 25)
	for i, p := range []string{"0", "100000=0", "100000=5", "0", "0", "0", "0", "0", "0"} {
		m := &proto.ActivityMallTempMsg{Id: pb.Int32(int32(i + 1)), Price: pb.String(p), Reward: pb.String("123=1"), BuyLimit: pb.Int32(1)}
		switch i {
		case 3:
			m.Param = pb.String("3|1")
		case 4:
			m.Param = pb.String("1|1")
		case 5:
			m.RechargeId = pb.String("123")
		case 6:
			m.PriceAdd = pb.Int32(1)
		case 7:
			m.FundParam = pb.String("1")
		case 8:
			m.VipLimit = pb.Int32(1)
		}
		cfg.MallConfig = append(cfg.MallConfig, &proto.ActivityMallConfig{MallTempMsg: m})
	}
	if r := hubChoices(a); len(r.Free) != 2 || r.Free[0] != 1 || r.Free[1] != 2 {
		t.Fatal(r)
	}
	for _, typ := range []int32{150, 172, 186, 199, 321, 333, 345, 349} {
		any := false
		for _, g := range hubGifts[typ] {
			if g.all {
				b := hubGiftBody(123, g)
				if len(b) != 4 || b[2] != 16 || b[3] != 0 {
					t.Fatal(typ)
				}
				any = true
			}
		}
		if !any {
			t.Fatal(typ)
		}
	}
}
func TestHubSelections(t *testing.T) {
	pets := []PetsFightPet{{UID: 1, Quality: 4, Generation: 5}, {UID: 2, Quality: 3, Generation: 1}, {UID: 3, Quality: 3, Generation: 3}, {UID: 4, Quality: 2}, {UID: 5, Quality: 1, OneKeyLocked: true}}
	if a, b := hubBreedPair(pets); a != 2 || b != 4 {
		t.Fatal(a, b)
	}
	pets[3].OneKeyLocked = true
	if a, _ := hubBreedPair(pets); a != 0 {
		t.Fatal("locked")
	}
	for _, typ := range []int32{60, 131, 150, 321} {
		base := tmArg(nil, 1, 987)
		row := protowire.AppendBytes(protowire.AppendTag(nil, 1, 2), base)
		if typ == 131 {
			row = base
		}
		if typ == 60 {
			row = protowire.AppendBytes(protowire.AppendTag(row, 4, 2), []byte("12"))
		}
		f := []tmField{{n: 2, b: row}, {n: 2, b: row}}
		if rows := hubTargetRows(typ, f, "42"); len(rows) != 1 || rows[0].ID != "987" || len(hubTargetRows(typ, f, "987")) > 0 {
			t.Fatal(typ, rows)
		}
	}
	if len(hubTargetRows(372, []tmField{{n: 2, i: 123}, {n: 5, i: 1}, {n: 6, i: 1}}, "")) > 0 {
		t.Fatal("dead boss")
	}
}
func TestHubIslandRewardFloor(t *testing.T) {
	b := hubScene{scene: &proto.WeYoundSceneMsg{MapId: pb.Int32(1), Floor: pb.Int32(2)}, grid: wyBuildGrid([][]int32{{9, 9}}, nil), opened: map[[2]int32]bool{{0, 0}: true}}
	if len(b.boxes()) != 0 {
		t.Fatal("normal")
	}
	b.scene.MapId = pb.Int32(0)
	if x := b.boxes(); len(x) != 1 || x[0][0] != 1 {
		t.Fatal(x)
	}
	b.scene.MapId = nil
	if len(b.boxes()) != 0 {
		t.Fatal("missing")
	}
}
func TestHubTradeAndGuards(t *testing.T) {
	g := &proto.SkyTradeGoods{GoodsId: pb.Int32(7), Num: pb.Int64(2), Price: pb.Int64(15)}
	m := &proto.SkyTradePortGoodsInfo{PortId: pb.Int32(1), RareGoodsId: pb.Int32(7), Goods: []*proto.SkyTradeGoods{g}}
	if p := skyTradeDecide(1, 50, []*proto.SkyTradeGoods{g}, []*proto.SkyTradePortGoodsInfo{m}, 0); p.action != stSellAt || p.profit != 15 {
		t.Fatal(p)
	}
	p, k, _, _ := hubFixture(t, 175)
	if _, e := p.hubWar(context.Background(), k, 217537); e == nil || len(p.writeChan) > 0 {
		t.Fatal("group")
	}
	for _, typ := range []int32{60, 131, 150, 175, 186, 311, 321, 345, 372} {
		p, k, _, _ := hubFixture(t, typ)
		k.Group++
		if _, e := p.hubSend(context.Background(), k, hubOps[typ][0].Cmd, hubBody(k.ID)); e == nil || len(p.writeChan) > 0 {
			t.Fatal("stale", typ)
		}
	}
}
func TestHubDesktopFixture(t *testing.T) {
	root := t.TempDir()
	bot := &TeleBot{PersonalMode: true, LocalRootID: 1}
	var err error
	bot.ydb, err = db.NewDB(filepath.Join(root, "hub.db"), getDK())
	if err != nil {
		t.Fatal(err)
	}
	sql, e := bot.ydb.GetDB().DB()
	if e != nil {
		t.Fatal(e)
	}
	defer sql.Close()
	users := []model.User{}
	now := time.Now().Truncate(time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var req hubRequest
	req.Action = "inspect"
	req.Periods = map[string]hubKey{}
	for i := int64(100); i < 226; i++ {
		id := fmt.Sprint(i)
		users = append(users, model.User{ID: id, LeaderID: "1", Username: "qa" + id, IngameName: "Nhân vật " + id, ServerID: 10 + int(i%3)})
		if i >= 219 {
			continue
		}
		p := tmTestPlayer()
		p.ctx = ctx
		p.ActList.entries = map[int32]activityEntry{}
		for _, typ := range []int32{25, 26, 13, 18, 21, 60, 99, 107, 131, 150, 175, 186, 311, 321, 333, 343, 345, 372} {
			entry := activityEntry{ActivityID: typ*100 + int32(i%3), Type: typ, GroupType: int32(i % 3), BeginTime: now.Add(-time.Hour).UnixMilli(), EndTime: now.Add(time.Hour).UnixMilli()}
			p.ActList.entries[entry.ActivityID] = entry
			if typ == 25 {
				req.IDs = append(req.IDs, id)
				req.Event = hubID(entry)
				req.Periods[id] = hubID(entry)
			}
		}
		bot.session.Store(i, p)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case frame := <-p.writeChan:
					if len(frame) < 18 {
						continue
					}
					cmd := binary.BigEndian.Uint32(frame[6:10])
					if cmd == 21003 {
						aid := int32(hubNumber(tmFields(frame[18:]), 1))
						typ := aid / 100
						data := &proto.ActivityCommonData{ActivityId: &aid, DetailConfig: &proto.ActivityDetailConfig{CommonConfig: &proto.ActivityCommonConfig{MainConfig: &proto.ActivityMainConfig{ActivityId: &aid, Type: &typ}}}}
						if typ == 26 {
							data.DetailConfig.CommonConfig.MallConfig = hubGiftFixture()
						}
						ans, _ := pb.Marshal(&proto.RspGetActivityDetail{Activity: data})
						time.Sleep(40 * time.Millisecond)
						p.hubDetail(ans)
					} else if cmd == 21014 {
						p.tmInbox("03f6", []byte{8, 0})
					} else if cmd == 237220 {
						p.tmInbox(fmt.Sprintf("%04x", cmd%100000), []byte{8, 0})
					} else if cmd == 237218 {
						p.tmInbox("9162", []byte{8, 0, 16, 5, 40, 1})
					} else {
						p.tmInbox(fmt.Sprintf("%04x", cmd%100000), []byte{8, 1})
					}
				}
			}
		}()
	}
	if err = bot.ydb.GetDB().CreateInBatches(users, 10).Error; err != nil {
		t.Fatal(err)
	}
	bridge := &pdBridge{t: bot, logs: map[string][]string{}}
	first, e := bridge.liveSnapshot()
	if e != nil || len(first) == 0 {
		t.Fatal("live snapshot", e)
	}
	second, e := bridge.liveSnapshot()
	if e != nil || len(second) != len(first) || &first[0] != &second[0] {
		t.Fatal("per-tab query", e)
	}
	allowed, e := bot.tmAllowedIDs(1)
	if e != nil || len(allowed) != 126 {
		t.Fatal(e, len(allowed))
	}
	q := &hubQueue{}
	if err = q.add([]hubRequest{req}, allowed); err != nil {
		t.Fatal(err)
	}
	if err = q.control("start", q.revision); err != nil {
		t.Fatal(err)
	}
	q.run(bot, 1)
	if len(q.logs) != 119 {
		t.Fatal(len(q.logs))
	}
	for _, l := range q.logs {
		if !l.OK {
			t.Fatal(l.Message)
		}
	}
	if marker := os.Getenv("TM_HUB_UI_TEST"); marker != "" {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("queue") == "login" {
				http.Error(w, "QA • không kết nối trò chơi", 403)
				return
			}
			bot.hubPage(w, r, 1, nil)
		}))
		defer srv.Close()
		data, _ := json.Marshal(srv.URL)
		if err = os.WriteFile(marker, data, 0600); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(15 * time.Minute)
		for time.Now().Before(deadline) {
			if _, e := os.Stat(marker + ".done"); e == nil {
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatal("UI test timeout")
	}
}

func TestHubLoginRouteSelection(t *testing.T) {
	fleet := []eventFleetRow{
		{Ev: model.EventUser{ID: "2"}},
		{Ev: model.EventUser{ID: "3"}, Deputy: true, Usr: &model.User{ID: "3"}},
		{Ev: model.EventUser{ID: "4"}},
	}
	regular, ev, e := hubLoginPlan([]string{"3", "1", "2"}, fleet)
	if e != nil || len(regular) != 1 || regular[0] != "1" || len(ev) != 2 || !ev[0].Deputy || ev[1].Ev.ID != "2" {
		t.Fatal(regular, ev, e)
	}
	fleet[1].Usr = nil
	if _, _, e = hubLoginPlan([]string{"3"}, fleet); e == nil {
		t.Fatal("missing delegation")
	}
}
func TestHubSharedPostMissionDetails(t *testing.T) {
	p, k, c, a := hubFixture(t, 45)
	c.MallConfig = []*proto.ActivityMallConfig{{MallTempMsg: &proto.ActivityMallTempMsg{Id: pb.Int32(78), Price: pb.String("100000=0"), BuyLimit: pb.Int32(4), Reward: pb.String("21=1")}}}
	a.MallBuyCountList = []*proto.ActivityMallBuyCountData{{MallId: pb.Int32(78), Count: pb.Int64(1)}}
	data, _ := pb.Marshal(&proto.RspGetActivityDetail{Activity: a})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		for i, cmd := range []int{21003, 21005} {
			select {
			case fr := <-p.writeChan:
				if len(fr) < 18 || int(binary.BigEndian.Uint32(fr[6:10])) != cmd {
					done <- false
					return
				}
				if i == 0 {
					p.hubDetail(data)
				} else {
					body := tmFields(fr[18:])
					if hubNumber(body, 1) != int64(k.ID) || hubNumber(body, 2) != 78 || hubNumber(body, 3) != 3 || len(body) != 3 {
						done <- false
						return
					}
					p.tmInbox("03ed", []byte{8, 0})
				}
			case <-ctx.Done():
				done <- false
				return
			}
		}
		done <- true
	}()
	msg, e := p.hubWelfare(ctx, hubRequest{Event: k, Action: "welfare"})
	if !<-done || e != nil || !strings.Contains(msg, "1/1 gói 0đ") || len(p.writeChan) > 0 {
		t.Fatal(msg, e)
	}
	c.MainConfig.GroupType = pb.Int32(k.Group + 1)
	if _, e = p.hubApplyCommon(ctx, hubRequest{Event: k, Action: "free"}, a); e == nil || len(p.writeChan) > 0 {
		t.Fatal("wrong group")
	}
}
func TestHubSameIDStalePeriod(t *testing.T) {
	_, k, c, a := hubFixture(t, 25)
	for _, field := range []string{"type", "group", "child", "begin", "end", "id"} {
		m := &proto.ActivityMainConfig{Type: pb.Int32(k.Type), ActivityId: pb.Int32(k.ID), GroupType: pb.Int32(k.Group), ChildType: pb.Int32(k.Child), BeginTime: pb.Int64(k.Start), EndTime: pb.Int64(k.End)}
		c.MainConfig = m
		if !hubDetailMatches(k, a) {
			t.Fatal("matching", field)
		}
		switch field {
		case "type":
			m.Type = pb.Int32(k.Type + 1)
		case "group":
			m.GroupType = pb.Int32(k.Group + 1)
		case "child":
			m.ChildType = pb.Int32(k.Child + 1)
		case "begin":
			m.BeginTime = pb.Int64(k.Start + 100)
		case "end":
			m.EndTime = pb.Int64(k.End + 100)
		case "id":
			m.ActivityId = pb.Int32(k.ID + 1)
		}
		if hubDetailMatches(k, a) {
			t.Fatal(field)
		}
	}
}
