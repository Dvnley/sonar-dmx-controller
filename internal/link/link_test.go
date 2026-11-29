package link

import (
	"math"
	"testing"
)

func TestParseRoundTrip(t *testing.T) {
	on := true
	p, err := Parse(Packet([8]byte{1, 2, 3}, 124, &on))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(p.BPM-124) > 0.01 || p.Playing == nil || !*p.Playing || p.ID[2] != 3 {
		t.Fatalf("%+v", p)
	}
	if _, err := Parse([]byte("hello")); err == nil {
		t.Fatal("junk should fail")
	}
	bye := Packet([8]byte{9}, 120, nil)
	bye[len(magic)] = msgByeBye
	if p, _ := Parse(bye); !p.Gone {
		t.Fatal("bye bye")
	}
}
