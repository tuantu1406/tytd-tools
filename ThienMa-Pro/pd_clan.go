package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"strconv"
	"strings"
	"tytd_go/internal/proto"
)

func (p *EventPlayer) pdClanUpdate(code string, b []byte) {
	var info *proto.ClanInfo
	switch code {
	case "0065":
		for _, f := range tmFields(b) {
			if f.n == 8 && f.b == nil && f.i >= 0 {
				s := &p.tmStock
				s.mu.Lock()
				if s.clanID != uint64(f.i) {
					s.clanName = ""
				}
				s.clanID = uint64(f.i)
				s.clanKnown = true
				s.mu.Unlock()
				return
			}
		}
		return
	case SERVER_CLAN_INFO:
		var m proto.MClanInfo
		if pb.Unmarshal(b, &m) != nil {
			return
		}
		info = m.Info
	case SERVER_CLAN_INFO_2:
		var m proto.ClanInfoResponse
		if pb.Unmarshal(b, &m) != nil || m.Status != 0 || m.ClanData == nil {
			return
		}
		info = m.ClanData.Info
	}
	if info == nil {
		return
	}
	s := &p.tmStock
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clanID = info.Id
	s.clanName = strings.TrimSpace(info.Name)
	s.clanKnown = true
}
func (p *EventPlayer) pdClan() (string, string) {
	if p == nil {
		return "", ""
	}
	s := &p.tmStock
	s.mu.Lock()
	id, name, known := s.clanID, s.clanName, s.clanKnown
	s.mu.Unlock()
	if known && id == 0 {
		return "Chưa vào bang", ""
	}
	if name == "" {
		p.GodIslandMu.Lock()
		if e := p.GiEvents[GIEventPeak]; e != nil && e.Union > 0 && (!known || id == uint64(e.Union)) {
			id = uint64(e.Union)
			for _, r := range e.Roster {
				if r.Union == e.Union && r.UName != "" {
					name = r.UName
					break
				}
			}
		}
		p.GodIslandMu.Unlock()
	}
	if id == 0 {
		return "", ""
	}
	return name, strconv.FormatUint(id, 10)
}
