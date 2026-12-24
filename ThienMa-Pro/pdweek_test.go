package tytd_go

import (
	"testing"
	"time"
)

func TestPDWeek(t *testing.T) {
	for d := time.Sunday; d <= time.Saturday; d++ {
		if !pdDay("", d) || pdDay("17", d) != (d == time.Sunday || d == time.Monday) {
			t.Fatal(d)
		}
	}
}
