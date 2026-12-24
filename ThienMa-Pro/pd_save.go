package tytd_go

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"reflect"
	"tytd_go/internal/model"
)

var pdFields = []string{"PDLimit", "PDTaskChop", "PDUnlimited", "PDDisabled", "PDMouseHours", "PDChopHours", "PDPriority", "PDNoBottle", "PDNoPeach", "PDNoCrystal", "PDJade", "PDEventDays", "PDDonate", "PDResolve", "PDWeek", "ChuotStartSchedule", "ChuotStopSchedule", "LoginSchedule", "LogoutSchedule", "PDPeach", "PDTower", "MinPeachLevel", "MinBottleLevel", "AutoMouse", "AutoLogin", "AutoEquipPower", "AutoGather", "AutoRebornTrial", "AutoUnionAreaWar", "AutoPuppetWarfare", "AutoTienCanh", "AutoTyloo", "AutoMonopoly", "AutoSkyTrade", "AutoWarSeason", "AutoSeaWar", "AutoHeavenBattle"}

type pdChange struct {
	cols map[string]any
	ids  []string
}

func pdDiff(owner string, old map[string]model.User, users []model.User, cfg bool) (map[string]*pdChange, error) {
	columns := pdFields
	if !cfg {
		columns = []string{"PDPause"}
	}
	grouped := map[string]*pdChange{}
	for _, u := range users {
		before, ok := old[pdAccountKey(u.Username, u.ServerID)]
		if !ok {
			before, ok = old[u.Username]
		}
		if !ok || before.ID != u.ID || before.LeaderID != owner || u.LeaderID != owner || owner == "" || u.ID == "" {
			return nil, fmt.Errorf("Sai nhóm tài khoản")
		}
		a, b := reflect.ValueOf(&before).Elem(), reflect.ValueOf(&u).Elem()
		delta := map[string]any{}
		for _, name := range columns {
			av, bv := a.FieldByName(name), b.FieldByName(name)
			if !av.IsValid() || !bv.IsValid() {
				return nil, fmt.Errorf("Không tìm thấy trường %s", name)
			}
			if av.Interface() != bv.Interface() {
				delta[name] = bv.Interface()
			}
		}
		if len(delta) == 0 {
			continue
		}
		key, err := json.Marshal(delta)
		if err != nil {
			return nil, err
		}
		g := grouped[string(key)]
		if g == nil {
			g = &pdChange{cols: delta}
			grouped[string(key)] = g
		}
		g.ids = append(g.ids, u.ID)
	}
	return grouped, nil
}
func pdSaveDiff(db *gorm.DB, owner string, old map[string]model.User, users []model.User, cfg bool) error {
	groups, err := pdDiff(owner, old, users, cfg)
	if err != nil || len(groups) == 0 {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, g := range groups {
			for start := 0; start < len(g.ids); start += 500 {
				ids := g.ids[start:min(len(g.ids), start+500)]
				res := tx.Model(&model.User{}).Where("leader_id = ? AND id IN ?", owner, ids).Updates(g.cols)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != int64(len(ids)) {
					return fmt.Errorf("Danh sách vừa thay đổi")
				}
			}
		}
		return nil
	})
}
