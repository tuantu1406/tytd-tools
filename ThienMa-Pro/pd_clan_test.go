package tytd_go

import (
	pb "google.golang.org/protobuf/proto"
	"testing"
	"tytd_go/internal/proto"
)

func TestPDClan(t *testing.T) {
	p := &EventPlayer{}
	for _, code := range []string{SERVER_CLAN_INFO, SERVER_CLAN_INFO_2} {
		m := &proto.MClanInfo{Info: &proto.ClanInfo{Id: 7100000012, Name: "Bang thử"}}
		var msg pb.Message = m
		if code == SERVER_CLAN_INFO_2 {
			msg = &proto.ClanInfoResponse{ClanData: m}
		}
		b, err := pb.Marshal(msg)
		if err != nil {
			t.Fatal(err)
		}
		p.tmReceive(code, b)
		if n, id := p.pdClan(); n != "Bang thử" || id != "7100000012" {
			t.Fatal(n, id)
		}
		p = &EventPlayer{}
	}
	if n, id := p.pdClan(); n != "" || id != "" {
		t.Fatal("unknown")
	}
	p.tmReceive("0065", tmArg(nil, 8, 123456))
	if n, id := p.pdClan(); n != "" || id != "123456" {
		t.Fatal(n, id)
	}
	p.tmReceive("0065", tmArg(nil, 8, 0))
	if n, id := p.pdClan(); n != "Chưa vào bang" || id != "" {
		t.Fatal(n, id)
	}
}
