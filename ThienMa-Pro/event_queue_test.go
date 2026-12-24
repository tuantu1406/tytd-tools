package tytd_go

import (
	"context"
	"encoding/binary"
	"fmt"
	pb "google.golang.org/protobuf/proto"
	"testing"
	"time"
	"tytd_go/internal/proto"
)

func TestHubQueueIsolationAndStop(t *testing.T) {
	q := &hubQueue{}
	allowed := map[string]int64{}
	d := hubRequest{Event: hubKey{ID: 1, Type: 25}, Action: "inspect", Periods: map[string]hubKey{}}
	for i := 1; i <= 126; i++ {
		id := fmt.Sprint(i)
		allowed[id] = int64(i)
		d.IDs = append(d.IDs, id)
		d.Periods[id] = hubKey{ID: int32(i), Type: 25, Group: int32(i % 3)}
	}
	b := d
	b.Action = "claim"
	b.Confirm = true
	copyWithUnusedFields := d
	copyWithUnusedFields.Index = 7
	copyWithUnusedFields.Target = "99"
	if q.add([]hubRequest{d, d, copyWithUnusedFields, b}, allowed) != nil || len(q.jobs) != 2 {
		t.Fatal("dedup")
	}
	if q.control("start", 0) == nil || q.control("start", q.revision) != nil || q.control("start", q.revision) == nil {
		t.Fatal("race")
	}
	j := q.advance()
	if j.Request.period("126").ID != 126 {
		t.Fatal("period")
	}
	q.log("1", d.Event, "inspect", "Mã 6802", false)
	s, _, seq := q.snapshot(0)
	if seq != 1 || s["Logs"].([]hubLog)[0].Message == "Mã 6802" || j.Failed != 1 {
		t.Fatal("progress")
	}
	q.control("stop", 0)
	if q.current != j || q.advance() != nil || len(q.jobs) != 1 || q.running {
		t.Fatal("stop after current")
	}
	q.control("clear", q.revision)
	if len(q.jobs) > 0 {
		t.Fatal("clear")
	}
	delete(allowed, "126")
	if q.add([]hubRequest{d}, allowed) == nil {
		t.Fatal("outside fleet")
	}
	d.Event.Type = 343
	if hubValid(d) {
		t.Fatal("excluded")
	}
}
func TestHubVN(t *testing.T) {
	start := time.Date(2026, 12, 15, 23, 58, 0, 0, ictZone)
	k := hubKey{ID: 1, Type: 99, Start: start.UnixMilli()}
	cfg := &proto.ActivityCommonConfig{ConditionConfig: []*proto.ActivityConditionConfig{{ConditionId: pb.Int32(22), Param: []string{"2"}}}}
	a := &proto.ActivityCommonData{ActivityId: pb.Int32(1), DetailConfig: &proto.ActivityDetailConfig{CommonConfig: cfg}}
	if id, _, _ := hubSignPlan(k, a, start.Add(3*time.Minute).UTC()); id != 22 {
		t.Fatal("VN midnight")
	}
	if nextResourceDay(start.UTC()).Sub(start) != 7*time.Minute || nextResourceDay(start.Add(7*time.Minute)).Sub(start) != 24*time.Hour+7*time.Minute {
		t.Fatal("daily")
	}
}
func hubFixture(t *testing.T, typ int32) (*EventPlayer, hubKey, *proto.ActivityCommonConfig, *proto.ActivityCommonData) {
	p := tmTestPlayer()
	entry := p.ActList.entries[123]
	entry.Type = typ
	p.ActList.entries[123] = entry
	cfg := &proto.ActivityCommonConfig{MainConfig: &proto.ActivityMainConfig{ActivityId: pb.Int32(123), Type: pb.Int32(typ)}}
	a := &proto.ActivityCommonData{ActivityId: pb.Int32(123), DetailConfig: &proto.ActivityDetailConfig{CommonConfig: cfg}}
	return p, hubID(entry), cfg, a
}
func feedHub(t *testing.T, p *EventPlayer, a *proto.ActivityCommonData, codes ...int) {
	b, err := pb.Marshal(&proto.RspGetActivityDetail{Activity: a, Ret: 0})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		select {
		case <-p.writeChan:
			p.hubDetail(b)
		case <-time.After(3 * time.Second):
			return
		}
		for i, cmd := range codes {
			select {
			case frame := <-p.writeChan:
				if int(binary.BigEndian.Uint32(frame[6:10])) != cmd {
					t.Errorf("cmd %s", frame[6:10])
					return
				}
				p.tmInbox(fmt.Sprintf("%04x", cmd-20000), []byte{8, byte(1 - i)})
			case <-time.After(3 * time.Second):
				return
			}
		}
	}()
}
func TestHubRejectedDraw(t *testing.T) {
	p, k, cfg, a := hubFixture(t, 25)
	cfg.ParamConfig = []*proto.ActivityParamConfig{{Param: pb.String("LUCKYDRAW_ITEM_ID"), Value: pb.String("1122")}}
	p.tmStock.eventItems = map[int]int64{1122: 10}
	feedHub(t, p, a, 21013)
	if _, err := p.hubDraw(context.Background(), k, 1); err == nil || p.tmStock.eventItems[1122] != 10 {
		t.Fatal("rollback", err)
	}
}
func TestHubMultiRewards(t *testing.T) {
	p, k, cfg, a := hubFixture(t, 45)
	for i, typ := range []int32{70, 55, 400} {
		id := int32(i + 1)
		params := []string(nil)
		if typ == 70 {
			params = []string{"90", "2", "1"}
		}
		cfg.ConditionConfig = append(cfg.ConditionConfig, &proto.ActivityConditionConfig{ConditionId: pb.Int32(id), Type: pb.Int32(typ), Param: params, Rewards: pb.String("x")})
		a.ConditionDataList = append(a.ConditionDataList, &proto.ActivityConditionData{ConditionId: pb.Int32(id), Value: pb.String("2")})
	}
	if len(hubChoices(a).Goals) != 3 {
		t.Fatal("thresholds")
	}
	a.ConditionDataList[2].IsGetReward = pb.Bool(true)
	feedHub(t, p, a, 21004, 21004)
	m, err := p.hubRun(context.Background(), hubRequest{Action: "claim", Event: k})
	if err == nil || m != "Đã nhận 1/2 mốc ·" {
		t.Fatal(m, err)
	}
}

func TestHubScheduledWake(t *testing.T) {
	p, k, _, a := hubFixture(t, 25)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	p.hub.busy = true
	p.hub.finished = make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		_, ok := p.hubStart(ctx, hubRequest{Event: k, Action: "inspect", scheduled: true})
		result <- ok
	}()
	select {
	case <-p.writeChan:
		t.Fatal("request while account busy")
	case <-time.After(25 * time.Millisecond):
	}
	feedHub(t, p, a)
	p.hub.mu.Lock()
	p.hub.busy = false
	close(p.hub.finished)
	p.hub.finished = nil
	p.hub.mu.Unlock()
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("no wake")
		}
	case <-ctx.Done():
		t.Fatal("deadlock")
	}
	if p.hub.finished != nil || p.hub.busy {
		t.Fatal("account not released")
	}
}
func TestHubHotPath(t *testing.T) {
	p, k, _, _ := hubFixture(t, 25)
	for i := int32(1000); i < 1400; i++ {
		p.ActList.entries[i] = activityEntry{ActivityID: i, Type: 45}
	}
	if n := testing.AllocsPerRun(100, func() {
		if !hubActive(p, k, "claim") {
			t.Fatal("missing period")
		}
	}); n != 0 {
		t.Fatalf("period check allocated %v", n)
	}
	if _, ok := hubPageIndex()[343]; ok {
		t.Fatal("excluded")
	}
	if hubPageIndex()[346].Slug != "cuuu" || hubPageIndex()[345].Slug != "tyloo" {
		t.Fatal("page index")
	}
}
func TestHubBulkScheduleToggle(t *testing.T) {
	p, k, _, _ := hubFixture(t, 25)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.ctx = ctx
	if _, ok := p.hubStart(ctx, hubRequest{Event: k, Action: "auto", Confirm: true}); !ok {
		t.Fatal("register")
	}
	if _, ok := p.hubStart(ctx, hubRequest{Event: k, Action: "auto", Confirm: true}); !ok {
		t.Fatal("idempotence")
	}
	select {
	case <-p.writeChan:
	case <-time.After(3 * time.Second):
		t.Fatal("no cycle")
	}
	if _, ok := p.hubStart(ctx, hubRequest{Event: k, Action: "stop"}); !ok {
		t.Fatal("stop")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.hub.mu.Lock()
		busy := p.hub.busy
		stop := p.hub.loops[k]
		msg := p.hub.logs[k]
		p.hub.mu.Unlock()
		if !busy {
			if stop != nil || msg != "Đã tắt lịch" || len(p.writeChan) > 0 {
				t.Fatal("schedule still active", msg)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still busy")
		}
		time.Sleep(time.Millisecond)
	}
}
