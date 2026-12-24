//go:build live

package tytd_go

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
	"tytd_go/internal/model"
	"tytd_go/internal/pack"
	"tytd_go/internal/proto"
	"tytd_go/internal/request"

	"github.com/gorilla/websocket"
	pb "google.golang.org/protobuf/proto"
)

func TestConfigDumpLive(t *testing.T) {
	if os.Getenv("TYTD_LIVE") == "" || os.Getenv("TYTD_CFGDUMP") == "" {
		t.Skip("set TYTD_LIVE=1 TYTD_CFGDUMP=1")
	}
	user := os.Getenv("TYTD_LIVE_USER")
	pass := os.Getenv("TYTD_LIVE_PASS")
	server, _ := strconv.Atoi(os.Getenv("TYTD_LIVE_SERVER"))
	if user == "" || pass == "" || server == 0 {
		t.Fatal("missing TYTD_LIVE_USER / TYTD_LIVE_PASS / TYTD_LIVE_SERVER")
	}

	pt, err := request.LoginGPassport(user, pass)
	if err != nil {
		t.Fatalf("LoginGPassport: %v", err)
	}
	sd, uidF, err := request.LoginFuntap(pt)
	if err != nil {
		t.Fatalf("LoginFuntap: %v", err)
	}
	gu, err := request.GetServerURL(uidF, server)
	if err != nil {
		t.Fatalf("GetServerURL: %v", err)
	}
	token, wsURL, uid, err := request.GetWSKey(gu, sd)
	if err != nil {
		t.Fatalf("GetWSKey: %v", err)
	}

	dialer := &websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("ws dial: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	writeChan := make(chan []byte, 128)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case f := <-writeChan:
				if err := conn.WriteMessage(2, f); err != nil {
					return
				}
			}
		}
	}()

	var mu sync.Mutex
	var ingameName string
	var clanName string
	var clanID uint64
	var clanMemberCount int
	var mouseTotal int
	var mouseHP int
	var msgCounts = map[string]int{}
	var actList activityStore
	var actDetails = map[int32]*proto.RspGetActivityDetail{}

	go func() {
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			isMSG, ty, d := pack.Unpack(msg)
			if !isMSG {
				continue
			}
			mu.Lock()
			msgCounts[ty]++
			mu.Unlock()

			switch ty {
			case "0065":
				var info proto.PlayerInfo
				if pb.Unmarshal(d, &info) == nil {
					mu.Lock()
					ingameName = model.SanitizeIngameName(info.UnicodeStr)
					mu.Unlock()
				}
			case SERVER_CLAN_INFO:
				var ci proto.MClanInfo
				if pb.Unmarshal(d, &ci) == nil && ci.Info != nil {
					mu.Lock()
					clanName = ci.Info.Name
					clanID = ci.Info.Id
					clanMemberCount = len(ci.Member)
					mu.Unlock()
				}
			case SERVER_MY_MOUSE_INFO:
				var mi proto.MouseInfo
				if pb.Unmarshal(d, &mi) == nil {
					mu.Lock()
					mouseTotal = int(mi.Total)
					mouseHP = int(mi.Hp)
					mu.Unlock()
				}
			case SERVER_ACTIVITY_LIST, SERVER_ACTIVITY_LIST_UPDATE:
				actList.applyList(user, d, ty == SERVER_ACTIVITY_LIST)
			case SERVER_ACTIVITY_DETAIL:
				var resp proto.RspGetActivityDetail
				if pb.Unmarshal(d, &resp) == nil {
					if aid := resp.GetActivity().GetDetailConfig().GetCommonConfig().GetMainConfig().GetActivityId(); aid != 0 {
						mu.Lock()
						actDetails[aid] = &resp
						mu.Unlock()
					}
				}
			}
		}
	}()

	go func() {
		tk := time.NewTicker(5 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				writeChan <- pack.Pack(PING_CMD, []byte{}, uid)
			}
		}
	}()

	authMSG, _ := pb.Marshal(&proto.Auth{Token: token, Locale: "vi_vn", Status: pb.Bool(false)})
	writeChan <- pack.Pack(AUTH_CMD, authMSG, uid)

	// Wait for initial sync frames to arrive.
	time.Sleep(8 * time.Second)

	// Pull 21003 activity detail (read-only) for currently open activities.
	all := actList.snapshot()
	now := time.Now().UnixMilli()
	var openIDs []int32
	for _, e := range all {
		if e.BeginTime <= now && now < e.EndTime {
			openIDs = append(openIDs, e.ActivityID)
		}
	}
	for _, aid := range openIDs {
		reqBody, _ := activityPollFrame(aid)
		writeChan <- pack.Pack(ACTIVITY_GET_DATA_CMD, reqBody, uid)
		time.Sleep(120 * time.Millisecond)
	}
	if len(openIDs) > 0 {
		time.Sleep(4 * time.Second)
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].Type != all[j].Type {
			return all[i].Type < all[j].Type
		}
		return all[i].ActivityID < all[j].ActivityID
	})

	mu.Lock()
	defer mu.Unlock()

	type actRow struct {
		ActivityID   int32             `json:"activity_id"`
		Type         int32             `json:"type"`
		ChildType    int32             `json:"child_type"`
		Open         bool              `json:"open"`
		Status       string            `json:"status"`
		BeginICT     string            `json:"begin_ict"`
		EndICT       string            `json:"end_ict"`
		Params       map[string]string `json:"params,omitempty"`
		MallCount    int               `json:"mall_count,omitempty"`
		CondCount    int               `json:"cond_count,omitempty"`
		UniqueConfig string            `json:"unique_config,omitempty"`
	}
	var rows []actRow
	for _, e := range all {
		r := actRow{
			ActivityID: e.ActivityID,
			Type:       e.Type,
			ChildType:  e.ChildType,
			Open:       e.BeginTime <= now && now < e.EndTime,
			Status:     e.status(time.Now()),
			BeginICT:   time.UnixMilli(e.BeginTime).In(ictZone).Format("2006-01-02 15:04:05"),
			EndICT:     time.UnixMilli(e.EndTime).In(ictZone).Format("2006-01-02 15:04:05"),
		}
		if det, ok := actDetails[e.ActivityID]; ok {
			dc := det.GetActivity().GetDetailConfig()
			cc := dc.GetCommonConfig()
			if cc != nil {
				if len(cc.GetParamConfig()) > 0 {
					r.Params = map[string]string{}
					for _, pc := range cc.GetParamConfig() {
						r.Params[pc.GetParam()] = pc.GetValue()
					}
				}
				r.MallCount = len(cc.GetMallConfig())
				r.CondCount = len(cc.GetConditionConfig())
			}
			if uc := dc.GetUniqueConfig(); len(uc) > 0 {
				r.UniqueConfig = fmt.Sprintf("<%d bytes>", len(uc))
			}
		}
		rows = append(rows, r)
	}

	out := map[string]any{
		"username":          user,
		"server_id":         server,
		"funtap_uid":        uidF,
		"game_uid":          uid,
		"server_url":        gu,
		"ws_url":            wsURL,
		"ingame_name":       ingameName,
		"clan_id":           clanID,
		"clan_name":         clanName,
		"clan_member_count": clanMemberCount,
		"mouse_total":       mouseTotal,
		"mouse_hp":          mouseHP,
		"received_opcodes":  msgCounts,
		"activities_total":  len(rows),
		"activities_open":   len(openIDs),
		"activities":        rows,
	}

	b, _ := json.MarshalIndent(out, "", "  ")
	if outPath := os.Getenv("TYTD_CFGDUMP_OUT"); outPath != "" {
		_ = os.WriteFile(outPath, b, 0600)
	}
	fmt.Printf("DUMP_SUMMARY user=%s ingame=%q uid=%d clan=%q(%d) mouse=%d/%d acts=%d open=%d details=%d\n",
		user, ingameName, uid, clanName, clanID, mouseHP, mouseTotal, len(rows), len(openIDs), len(actDetails))
}
