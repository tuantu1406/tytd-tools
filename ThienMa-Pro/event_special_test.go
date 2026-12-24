package tytd_go

import (
	"context"
	"google.golang.org/protobuf/encoding/protowire"
	"strings"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestHubPetSelection(t *testing.T) {
	field := func(n int, b []byte) []byte {
		return protowire.AppendBytes(protowire.AppendTag(nil, protowire.Number(n), 2), b)
	}
	cfg := field(6, append(tmArg(nil, 2, 4), field(5, []byte("1|2"))...))
	cfg = append(cfg, field(7, tmArg(tmArg(nil, 2, 10), 7, 6))...)
	pet := func(id, c int64) tmField { return tmField{n: 2, b: tmArg(tmArg(nil, 1, id), 2, c)} }
	list := []tmField{pet(9, 2), pet(1, 10), pet(9, 2)}
	team, err := hubPetTeam(cfg, list, 4)
	if err != nil || len(team) != 2 || team[0].UID != 1 {
		t.Fatal(err, team)
	}
	if _, err = hubPetTeam(cfg, list, 5); err == nil {
		t.Fatal("unknown stage")
	}
	if _, err = hubPetTeam(cfg, []tmField{list[0], list[2]}, 4); err == nil {
		t.Fatal("duplicate pet")
	}
}
func TestHubSpecialScope(t *testing.T) {
	d := hubRequest{Event: hubKey{ID: 1, Type: 372}, Action: "detail", IDs: []string{"1"}}
	if !hubValid(d) {
		t.Fatal("detail")
	}
	d.Action = "play"
	if hubValid(d) {
		t.Fatal("no confirmation")
	}
	d.Action = "detail"
	d.Event.Type = 2
	if hubValid(d) {
		t.Fatal("unsupported")
	}
}

func TestHubExplore(t *testing.T) {
	k := hubKey{ID: 333, Type: 50}
	data := tmArg(nil, 5, 3)
	msg := func() []tmField { return []tmField{{n: 2, b: data}} }
	if _, err := hubExploreFrame(k, msg()); err == nil {
		t.Fatal("missing energy")
	}
	data = tmArg(data, 7, 12)
	body, err := hubExploreFrame(k, msg())
	if err != nil || hubNumber(tmFields(body), 2) != 1 || hubNumber(tmFields(body), 1) != 333 {
		t.Fatal(err)
	}
	data = protowire.AppendBytes(protowire.AppendTag(data, 25, 2), tmArg(nil, 1, 1))
	if _, err := hubExploreFrame(k, msg()); err == nil {
		t.Fatal("pending event")
	}
}

func TestHubYueBaoMaturityAndWithdraw(t *testing.T) {
	now := time.Now()
	if s := hubYueBaoStatus(nil, now); s != "Chưa có khoản gửi" {
		t.Fatalf("empty yuebao: %s", s)
	}
	future := tmArg(tmArg(tmArg(nil, 1, now.Add(2*time.Hour).UnixMilli()), 2, 1), 3, 1000)
	if s := hubYueBaoStatus(tmFields(future), now); !strings.Contains(s, "chưa thể nhận") {
		t.Fatalf("future yuebao: %s", s)
	}
	matured := tmArg(tmArg(tmArg(nil, 1, now.Add(-time.Minute).UnixMilli()), 2, 2), 3, 2000)
	if s := hubYueBaoStatus(tmFields(matured), now); !strings.Contains(s, "đã đáo hạn") {
		t.Fatalf("matured yuebao: %s", s)
	}

	// Verify withdraw blocks unmatured deposit and executes only when matured.
	p := tmTestPlayer()
	k := hubKey{ID: 701, Type: 170, Start: now.Add(-time.Hour).UnixMilli(), End: now.Add(time.Hour).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	go func() {
		// Unmatured enter response (217001 -> hex 2999 = 17001)
		<-p.writeChan
		resp := protowire.AppendBytes(protowire.AppendTag(tmArg(nil, 1, 0), 2, 2), future)
		p.tmInbox("4269", resp)
	}()
	msg, err := p.hubSpecial(context.Background(), k, 217003)
	if err != nil || !strings.Contains(msg, "chưa đáo hạn") {
		t.Fatalf("unmatured withdraw: %q %v", msg, err)
	}
	if len(p.writeChan) != 0 {
		t.Fatal("must not send 217003 when unmatured")
	}

	p2 := tmTestPlayer()
	p2.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	go func() {
		// Matured enter response then withdraw response (217003 -> 17003 = 0x426b)
		<-p2.writeChan
		resp := protowire.AppendBytes(protowire.AppendTag(tmArg(nil, 1, 0), 2, 2), matured)
		p2.tmInbox("4269", resp)
		<-p2.writeChan
		w := tmArg(nil, 1, 0)
		w = protowire.AppendString(protowire.AppendTag(w, 2, 2), "2000")
		w = protowire.AppendString(protowire.AppendTag(w, 3, 2), "300")
		p2.tmInbox("426b", w)
	}()
	msg, err = p2.hubSpecial(context.Background(), k, 217003)
	if err != nil || !strings.Contains(msg, "2000") || !strings.Contains(msg, "300") {
		t.Fatalf("matured withdraw: %q %v", msg, err)
	}
}

func TestHubGodPetBornSubActsAndRankGuard(t *testing.T) {
	packed := protowire.AppendVarint(protowire.AppendVarint(nil, 372), 25)
	fields := []tmField{
		{n: 2, b: packed},
		{n: 3, i: 1500},
		{n: 4, i: 3},
		{n: 5, i: 1},
	}
	txt, err := hubInfoText(183, fields)
	if err != nil || !strings.Contains(txt, "372, 25") || !strings.Contains(txt, "hạng 3") {
		t.Fatalf("unexpected 183 text: %q %v", txt, err)
	}

	// Verify hubRanks skips 21006 when 218301 reports canReceiveRankReward=0
	now := time.Now()
	p := tmTestPlayer()
	k := hubKey{ID: 831, Type: 183, Start: now.Add(-2 * time.Hour).UnixMilli(), End: now.Add(-time.Minute).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End, EndShowTime: now.Add(time.Hour).UnixMilli()}}
	rankType := int32(1)
	rewards := "100001=10"
	a := &proto.ActivityCommonData{
		ActivityId: &k.ID,
		DetailConfig: &proto.ActivityDetailConfig{
			CommonConfig: &proto.ActivityCommonConfig{
				RankConfig: []*proto.ActivityRankConfig{{Type: &rankType, Rewards: &rewards}},
			},
		},
	}
	go func() {
		// 218301 -> 18301 = 0x477d
		<-p.writeChan
		resp := tmArg(tmArg(tmArg(nil, 1, 0), 4, 5), 5, 0)
		p.tmInbox("477d", resp)
	}()
	msg, err := p.hubRanks(context.Background(), k, a)
	if err != nil || !strings.Contains(msg, "Chưa đủ điều kiện") {
		t.Fatalf("expected skip rank claim: %q %v", msg, err)
	}
	if len(p.writeChan) != 0 {
		t.Fatal("must not send 21006 when canReceiveRankReward=0")
	}
}

func TestHubDrawTimeoutDirtyBagGuard(t *testing.T) {
	p := tmTestPlayer()
	p.tmStock.eventItems = map[int]int64{105001: 5}
	p.tmStock.eventRevision = map[int]uint64{105001: 1}
	p.tmStock.eventDirty = map[int]bool{105001: true}
	paramName := "LUCKYDRAW_ITEM_ID"
	paramVal := "105001"
	a := &proto.ActivityCommonData{
		DetailConfig: &proto.ActivityDetailConfig{
			CommonConfig: &proto.ActivityCommonConfig{
				ParamConfig: []*proto.ActivityParamConfig{{Param: &paramName, Value: &paramVal}},
			},
		},
	}
	if _, _, known := p.hubTickets(a); known {
		t.Fatal("dirty ticket must report unknown until bag resync")
	}
	// Simulate 012d bag sync clearing eventDirty
	itemBytes := protowire.AppendString(protowire.AppendTag(tmArg(nil, 1, 105001), 2, 2), "4")
	bag := protowire.AppendBytes(protowire.AppendTag(nil, 1, 2), itemBytes)
	p.tmInbox("012d", bag)
	id, n, known := p.hubTickets(a)
	if !known || id != 105001 || n != 4 {
		t.Fatalf("expected clean ticket after 012d: id=%d n=%d known=%v", id, n, known)
	}
}

func TestHubManHuangExploreLoopStopsOnEvent(t *testing.T) {
	now := time.Now()
	p := tmTestPlayer()
	k := hubKey{ID: 501, Type: 50, Start: now.Add(-time.Hour).UnixMilli(), End: now.Add(time.Hour).UnixMilli()}
	p.ActList.entries = map[int32]activityEntry{k.ID: {ActivityID: k.ID, Type: k.Type, BeginTime: k.Start, EndTime: k.End}}
	// 25001 -> 5001 = 0x1389, 25013 -> 5013 = 0x1395, 25008 -> 5008 = 0x1390
	userData := tmArg(tmArg(nil, 5, 2), 7, 10)
	enterResp := protowire.AppendBytes(protowire.AppendTag(tmArg(nil, 1, 0), 2, 2), userData)
	go func() {
		// Step 1: Enter (25001) -> Explore (25013, no pending event)
		<-p.writeChan
		p.tmInbox("1389", enterResp)
		<-p.writeChan
		p.tmInbox("1395", tmArg(nil, 1, 0))
		// Step 2: Enter (25001) -> Explore (25013, returns eventId=109) -> Leave (25008)
		<-p.writeChan
		p.tmInbox("1389", enterResp)
		<-p.writeChan
		evInfo := protowire.AppendBytes(protowire.AppendTag(tmArg(nil, 1, 0), 2, 2), tmArg(nil, 1, 109))
		p.tmInbox("1395", evInfo)
		<-p.writeChan
		p.tmInbox("1390", tmArg(nil, 1, 0))
	}()
	msg, err := p.hubExploreLoop(context.Background(), k, 5)
	if err != nil || !strings.Contains(msg, "2 lượt") || !strings.Contains(msg, "#109") {
		t.Fatalf("unexpected explore loop result: %q %v", msg, err)
	}
}


