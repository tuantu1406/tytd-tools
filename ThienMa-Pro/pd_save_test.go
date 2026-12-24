package tytd_go

import (
	"fmt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"testing"
	"tytd_go/internal/model"
)

func TestPDBatchDiff(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	users := []model.User{}
	old := map[string]model.User{}
	for i := 1; i <= 64; i++ {
		k := fmt.Sprint(i)
		u := model.User{ID: k, LeaderID: "11", Username: k, PDPeach: true, PDDisabled: int64(i), PDLimit: i * 500}
		users = append(users, u)
		old[k] = u
	}
	if err = db.CreateInBatches(&users, 5).Error; err != nil {
		t.Fatal(err)
	}
	for i := range users {
		users[i].PDPeach = false
		users[i].AutoMouse = true
	}
	groups, err := pdDiff("11", old, users, true)
	if err != nil || len(groups) != 1 {
		t.Fatal(err, len(groups))
	}
	for _, g := range groups {
		if len(g.ids) != 64 || len(g.cols) != 2 {
			t.Fatal("unexpected fields")
		}
	}
	if err = pdSaveDiff(db, "11", old, users, true); err != nil {
		t.Fatal(err)
	}
	var rows []model.User
	if err = db.Find(&rows).Error; err != nil || len(rows) != 64 {
		t.Fatal(err)
	}
	for _, u := range rows {
		if u.PDPeach || !u.AutoMouse || u.PDDisabled != old[u.Username].PDDisabled || u.PDLimit != old[u.Username].PDLimit {
			t.Fatal("wrong account diff")
		}
	}
	for i := range users {
		users[i].PDPause = true
	}
	if err = pdSaveDiff(db, "11", old, users, false); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&model.User{}).Where("pd_pause = ?", true).Count(&count)
	if count != 64 {
		t.Fatal(count)
	}
	if err = pdSaveDiff(db, "12", old, users, true); err == nil {
		t.Fatal("wrong owner")
	}
}

func TestPDMultiServerSameUsername(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if err = db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	u1 := model.User{ID: "9000000001", LeaderID: "11", Username: "beeclone1", ServerID: 710089, PDPeach: true}
	u2 := model.User{ID: "9000000002", LeaderID: "11", Username: "beeclone1", ServerID: 710067, PDPeach: true}
	if err = db.Create(&u1).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Create(&u2).Error; err != nil {
		t.Fatal(err)
	}
	old := map[string]model.User{
		pdAccountKey(u1.Username, u1.ServerID): u1,
		pdAccountKey(u2.Username, u2.ServerID): u2,
	}
	if pdAccountKey(u1.Username, u1.ServerID) == pdAccountKey(u2.Username, u2.ServerID) {
		t.Fatalf("expected distinct keys for same username on different servers")
	}
	u2.PDPeach = false
	if err = pdSaveDiff(db, "11", old, []model.User{u1, u2}, true); err != nil {
		t.Fatalf("pdSaveDiff failed for same username on 2 servers: %v", err)
	}
	var r1, r2 model.User
	db.First(&r1, "id = ?", u1.ID)
	db.First(&r2, "id = ?", u2.ID)
	if !r1.PDPeach || r2.PDPeach {
		t.Fatalf("expected independent updates: r1.PDPeach=%v r2.PDPeach=%v", r1.PDPeach, r2.PDPeach)
	}
}
