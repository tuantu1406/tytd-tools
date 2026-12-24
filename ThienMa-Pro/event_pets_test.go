package tytd_go

import (
	"context"
	"encoding/binary"
	"fmt"
	"google.golang.org/protobuf/encoding/protowire"
	"testing"
	"time"
)

func TestHubBreedKeepsDeployedAndStrongest(t *testing.T) {
	pets := []PetsFightPet{{UID: 1, Quality: 6, Generation: 5}, {UID: 2, Quality: 5, Generation: 3}, {UID: 3, Quality: 5, Generation: 2}, {UID: 4, Quality: 4, Generation: 1}, {UID: 5, Quality: 3, Generation: 4}, {UID: 6, Quality: 2, Generation: 1, OneKeyLocked: true}, {UID: 7, Quality: 1}}
	packed := protowire.AppendVarint(protowire.AppendVarint(nil, 4), 5)
	state := []tmField{{n: 2, b: hubSub(tmArg(nil, 14, 1), 14, packed)}}
	ids, e := hubDeployed(state)
	if e != nil || len(ids) != 3 {
		t.Fatal(ids, e)
	}
	a, b, e := hubBreedTeam(pets, ids)
	if a != 4 || b != 7 || e != nil {
		t.Fatal("wrong pair", a, b, e)
	}
	if a, b, e := hubBreedTeam(pets[:6], ids); a != 0 || b != 0 || e != nil {
		t.Fatal("all protected", a, b)
	}
	if _, _, e := hubBreedTeam(pets, []int32{9}); e == nil {
		t.Fatal("stale arena")
	}
	if _, e := hubDeployed([]tmField{{n: 2, b: hubSub(nil, 14, []byte{128})}}); e == nil {
		t.Fatal("truncated packed field")
	}
}
func TestHubPetDrawLimits(t *testing.T) {
	for _, sample := range []struct {
		tickets, desired int64
		willDraw         bool
	}{{0, 1, false}, {1, 1, true}, {9, 10, false}, {10, 10, true}} {
		p, k, _, _ := hubFixture(t, 372)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		done := make(chan error, 1)
		go func() {
			codes := []int{237200}
			if sample.willDraw {
				codes = append(codes, 237201)
			}
			for i, c := range codes {
				select {
				case <-ctx.Done():
					done <- ctx.Err()
					return
				case frame := <-p.writeChan:
					if len(frame) < 18 || int(binary.BigEndian.Uint32(frame[6:10])) != c {
						done <- fmt.Errorf("unexpected command")
						return
					}
					args := tmFields(frame[18:])
					if hubNumber(args, 1) != int64(k.ID) || i == 1 && hubNumber(args, 2) != sample.desired {
						done <- fmt.Errorf("wrong count")
						return
					}
					b := []byte{8, 0}
					if i == 0 {
						b = hubSub(b, 2, tmArg(nil, 3, sample.tickets))
					} else {
						b = hubSub(b, 2, hubBody(k.ID))
					}
					p.tmInbox(fmt.Sprintf("%04x", c%100000), b)
				}
			}
			done <- nil
		}()
		index := 2
		if sample.desired == 10 {
			index = 5
		}
		_, err := p.hubRun(ctx, hubRequest{Event: k, Action: "play", Index: index, Confirm: true})
		e := <-done
		cancel()
		if e != nil || err != nil || len(p.writeChan) > 0 {
			t.Fatal(sample, e, err)
		}
	}
}
