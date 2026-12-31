package tytd_go

import (
	"fmt"
	"testing"
	"time"
)

func TestLoginPaceForbiddenEndTimeAndEscalation(t *testing.T) {
	// 1. parseForbiddenEndTimeMs
	endMs := time.Now().Add(8 * time.Minute).UnixMilli()
	raw := fmt.Sprintf(`acc bị KHÓA TẠM (ret=505) — {"ret":505,"forbiddenEndTime":%d}`, endMs)
	if got := parseForbiddenEndTimeMs(raw); got != endMs {
		t.Fatalf("parseForbiddenEndTimeMs got %d, want %d", got, endMs)
	}

	// 2. ret=505 sleeps past forbiddenEndTime + 2 min
	key505 := "test505@710129"
	recordLoginOutcome(key505, fmt.Errorf("%s", raw))
	playerRet34BackoffMu.Lock()
	until := playerRet34Until[key505]
	delete(playerRet34Until, key505)
	playerRet34BackoffMu.Unlock()
	if d := time.Until(until); d < 9*time.Minute {
		t.Fatalf("expected >=9m backoff for 8m ban + 2m margin, got %v", d)
	}

	// 3. 5 consecutive ret=34 triggers 3-min global cooldown
	playerLoginMu.Lock()
	playerConsecRet34 = 0
	playerLoginNext = time.Time{}
	playerLoginMu.Unlock()
	for i := 0; i < 5; i++ {
		k := fmt.Sprintf("t34_%d@710089", i)
		recordLoginOutcome(k, fmt.Errorf("bước 4 player/login: ret=34"))
		playerRet34BackoffMu.Lock()
		delete(playerRet34Until, k)
		playerRet34BackoffMu.Unlock()
	}
	playerLoginMu.Lock()
	nextSlot := playerLoginNext
	playerLoginNext = time.Time{}
	playerConsecRet34 = 0
	playerLoginMu.Unlock()
	if d := time.Until(nextSlot); d < 2*time.Minute+50*time.Second {
		t.Fatalf("expected ~3m global cooldown after 5 consecutive ret=34, got %v", d)
	}
}
