package tytd_go

import (
	"log"
	"time"

	"google.golang.org/protobuf/encoding/protowire"
)

// Độ Kiếp (realm breakthrough) for the daily chop routine.
//
// Chopping the peach tree fills the realm EXP bar; once it is full the
// player must press "Độ Kiếp" (S_ATTRIBUTE_REALMS_LEVE_UP 20204 → 00cc) to
// advance the realm — without it chopping keeps adding EXP into a capped bar
// and the daily routine silently stalls. The server is the oracle: it
// answers ret≠0 while the bar is not full / realm is capped, so a blind
// attempt is free. While the daily chop (Peach toggle) is running we try
// every dokiepGap, and right after a chop burst finishes.
const (
	S_REALMS_LEVE_UP      = "00004eec" // 20204 ReqRealmsLeveUpMsg {}
	SERVER_REALMS_LEVE_UP = "00cc"     // RspRealmsLeveUpMsg {ret, isSuccess, ...}

	dokiepGap       = 45 * time.Second
	dokiepRetryFail = 3 // consecutive "not ready" answers before backing off
)

// parseRealmUpResp reads RspRealmsLeveUpMsg: f1 ret, f2 isSuccess.
func parseRealmUpResp(b []byte) (ret int32, success bool) {
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return
		}
		b = b[n:]
		if typ == protowire.VarintType && (num == 1 || num == 2) {
			v, m := protowire.ConsumeVarint(b)
			if m < 0 {
				return
			}
			b = b[m:]
			if num == 1 {
				ret = int32(v)
			} else {
				success = v == 1
			}
			continue
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		if m < 0 {
			return
		}
		b = b[m:]
	}
	return
}

// tryDoKiep sends one Độ Kiếp request. Returns (accepted, success).
func (p *Player) tryDoKiep() (bool, bool) {
	raw, err := p.dailyRoundTrip(S_REALMS_LEVE_UP, SERVER_REALMS_LEVE_UP, []byte{}, 5*time.Second)
	if err != nil {
		return false, false
	}
	ret, ok := parseRealmUpResp(raw)
	if ret != 0 {
		return false, false
	}
	return true, ok
}

// autoDoKiep runs beside autoPeach: whenever the daily chop is active (or a
// union chop task is driving it) it keeps pressing Độ Kiếp so the realm never
// stalls at a full EXP bar. Disabled together with the Peach toggle.
func (p *Player) autoDoKiep() {
	// let the login sync (attribute/dream) land first
	select {
	case <-p.ctx.Done():
		return
	case <-time.After(40 * time.Second):
	}
	notReady := 0
	for {
		if !p.pdWait(1) { return }
		select {
		case <-p.ctx.Done():
			return
		default:
		}
		if !p.Peach && !p.taskDrivenChopOK() {
			notReady = 0
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
			continue
		}
		accepted, success := p.tryDoKiep()
		wait := dokiepGap
		switch {
		case accepted && success:
			log.Printf("[%s] [DoKiep] Độ Kiếp THÀNH CÔNG — lên cảnh giới mới", p.Username)
			p.sendNotify("Độ Kiếp thành công")
			notReady = 0
			wait = 3 * time.Second // maybe another realm is ready right away
		case accepted && !success:
			log.Printf("[%s] [DoKiep] Độ Kiếp thất bại (xác suất) — thử lại sau", p.Username)
			notReady = 0
			wait = 10 * time.Second
		default:
			notReady++
			if notReady >= dokiepRetryFail {
				wait = 3 * dokiepGap // exp bar not full: back off while chopping fills it
			}
		}
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
