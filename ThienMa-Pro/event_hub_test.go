package tytd_go

import (
	"testing"
	"time"
)

func TestHubPeriod(t *testing.T) {
	p := tmTestPlayer()
	k := hubID(p.ActList.entries[123])
	rows := map[hubKey]*hubEvent{}
	hubAdd(rows, p, "a", time.Now())
	hubAdd(rows, p, "b", time.Now())
	if len(rows) != 1 || !hubActive(p, k, "inspect") {
		t.Fatal("missing period")
	}
	k.Start++
	if hubActive(p, k, "play") {
		t.Fatal("stale")
	}
	p.Running = false
	k.Start--
	if hubActive(p, k, "claim") {
		t.Fatal("offline")
	}
}
func TestHubPermission(t *testing.T) {
	d := hubRequest{IDs: []string{"a"}, Event: hubKey{ID: 123, Type: 333}}
	for _, a := range []string{"free", "play", "claim", "auto"} {
		d.Action = a
		if hubValid(d) {
			t.Fatal(a)
		}
	}
	d.Confirm = true
	d.Action = "play"
	d.Index = len(hubOps[333])
	if hubValid(d) {
		t.Fatal("invalid operation")
	}
	d.Action = "inspect"
	if !hubValid(d) {
		t.Fatal("inspect")
	}
}

func TestHubPeriods(t *testing.T) {
	a := hubKey{ID: 1, Type: 13}
	b := hubKey{ID: 2, Type: 13}
	d := hubRequest{Event: a, IDs: []string{"1", "2"}, Periods: map[string]hubKey{"1": a, "2": b}, Action: "inspect"}
	if !hubValid(d) {
		t.Fatal("separate periods")
	}
	b.Type = 333
	d.Periods["2"] = b
	if hubValid(d) {
		t.Fatal("mixed types")
	}
	delete(d.Periods, "2")
	if hubValid(d) {
		t.Fatal("missing period")
	}
}
