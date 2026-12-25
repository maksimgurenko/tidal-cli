package music

import "testing"

func TestBPM(t *testing.T) {
	for _, b := range []BPM{"", ".", "1.2.3", "2/1", "-1", "0x1"} {
		if b.Value() != nil {
			t.Errorf("unexpected valid BPM %q", b)
		}
	}
	if BPM("0").Value().Sign() != 0 || BPM("129.99").Value().RatString() != "12999/100" {
		t.Fatal("decimal value lost")
	}
}
