package tytd_go

import (
	"fmt"
	"tytd_go/internal/model"
)

// The regular player owns the websocket and cancellation. The island
// handler only borrows its outbound channel and receives decoded messages.
func (p *Player) tmAttach() {
	ep := &EventPlayer{UID: p.UID, Username: p.Username, ServerID: p.ServerID, Running: true, ctx: p.ctx, writeChan: p.writeChan}
	ep.tmStrength = func() string { p.dreamMu.Lock(); defer p.dreamMu.Unlock(); return p.fightValue }
	p.tmRegular.Store(ep)
	go ep.godIslandStay()
}
func (p *EventPlayer) tmReceive(msgType string, realData []byte) {
	if p.tmInbox(msgType, realData) {
		return
	}
	switch msgType {
	case SERVER_ACTIVITY_LIST, SERVER_ACTIVITY_LIST_UPDATE:
		p.ActList.applyList(p.Username, realData, msgType == SERVER_ACTIVITY_LIST)
		p.giHandleActivityList(realData)
	case "1ab0", "1aaf":
		label := "Hành quân"
		if msgType == "1aaf" {
			label = "Tự đánh"
		}
		p.giRoute(msgType, realData, func(p *EventPlayer, e *giEvent, b []byte) {
			if code, ok := tmOrderResult(b); ok {
				p.tmAck(e, label, code)
			}
		})
	case SERVER_GOD_ISLAND_MINIMAP:
		p.giDeliverMiniMap(realData) // web map seat (player_event_mapstream.go)
	// People-on-map feeds (player_event_gipeople.go): 1aa6 marches and
	// 1abe/1ace city pushes carry no activityId → giClaim policy;
	// 1aa7 answers the mapview seat, claimed via the giSend FIFO.
	case SERVER_GOD_ISLAND_ROUTE_SYNC:
		p.giHandleRouteSync(realData)
	case SERVER_GOD_ISLAND_CITY_INFO:
		p.giRoute(SERVER_GOD_ISLAND_CITY_INFO, realData, (*EventPlayer).giHandleCityInfo)
	case SERVER_GOD_ISLAND_CITY_CHANGE:
		p.giHandleCityChange(realData)
	case SERVER_GOD_ISLAND_CITY_BATTLE:
		p.giHandleCityBattle(realData)
	// Named pushes (1ac0 battle lines, 1abf win banners): folded
	// into the persistent giNames cache so standing people resolve
	// to real names, not ids.
	case SERVER_GOD_ISLAND_LINE_SYNC:
		p.giHandleLineSync(realData)
	case SERVER_GOD_ISLAND_PLAYER_WIN:
		p.giHandlePlayerWin(realData)
	case SERVER_GOD_ISLAND_BASE_INFO:
		p.giHandleBaseInfo(realData) // self-attributes via its activityId
	case SERVER_GOD_ISLAND_INFO_LOAD:
		p.giRoute(SERVER_GOD_ISLAND_INFO_LOAD, realData, (*EventPlayer).giHandleGameInfo)
	case SERVER_GOD_ISLAND_BALL_INFO:
		p.giRoute(SERVER_GOD_ISLAND_BALL_INFO, realData, (*EventPlayer).giHandleBallInfo)
	case SERVER_GOD_ISLAND_USE_FRUIT:
		p.giRoute(SERVER_GOD_ISLAND_USE_FRUIT, realData, (*EventPlayer).giHandleUseFruitResp)
	case SERVER_GOD_ISLAND_USE_BALL:
		p.giRoute(SERVER_GOD_ISLAND_USE_BALL, realData, (*EventPlayer).giHandleUseBallResp)
	case SERVER_ACTIVITY_DETAIL:
		p.GodIslandMu.Lock()
		pending := len(p.giPending[msgType]) > 0
		p.GodIslandMu.Unlock()
		if pending {
			p.giRoute(msgType, realData, (*EventPlayer).giHandleActivityDetail)
		}
	case SERVER_ACTIVITY_BUY_GOODS:
		p.giDeliverBuyGoods(realData)
	case SERVER_GOD_ISLAND_PLANT_INFO:
		p.giRoute(msgType, realData, (*EventPlayer).giHandlePlantInfo)
	case SERVER_GOD_ISLAND_PLANT_WATER:
		p.giRoute(msgType, realData, (*EventPlayer).giHandlePlantWater)
	case SERVER_GOD_ISLAND_RECEIVE_FRUITS:
		p.giRoute(msgType, realData, (*EventPlayer).giHandleReceiveFruits)
	case SERVER_GOD_ISLAND_ACCELERATE:
		p.giRoute(SERVER_GOD_ISLAND_ACCELERATE, realData, (*EventPlayer).giHandleAccelerateResp)

	}
}

func tmPlayer(x any) *EventPlayer {
	var ep *EventPlayer
	switch p := x.(type) {
	case *EventPlayer:
		ep = p
	case *Player:
		if p != nil && p.Running {
			ep = p.tmRegular.Load()
		}
	}
	if ep == nil || !ep.Running || ep.ctx == nil || ep.ctx.Err() != nil {
		return nil
	}
	return ep
}
func (t *TeleBot) tmFleet(id int64, account string) ([]eventFleetRow, error) {
	owner := fmt.Sprint(id)
	rows, err := t.eventFleetOf(owner)
	if err != nil || !t.PersonalMode || id != t.localRootID() {
		return rows, err
	}
	var users []model.User
	db := t.ydb.GetDB().Select("id", "username", "ingame_name", "server_id").Where("leader_id = ?", owner)
	if account != "" {
		db = db.Where("id = ?", account)
	}
	if err = db.Find(&users).Error; err != nil {
		return nil, err
	}
	existing := map[string]bool{}
	for _, r := range rows {
		existing[r.Ev.ID] = true
	}
	for _, u := range users {
		if !existing[u.ID] {
			rows = append(rows, eventFleetRow{Ev: model.EventUser{ID: u.ID, Username: u.Username, IngameName: u.IngameName, ServerID: u.ServerID}})
		}
	}
	return rows, nil
}
