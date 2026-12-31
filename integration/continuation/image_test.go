package continuation

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

func fixture(g int) ([]byte, []byte) {
	page := make([]byte, Page)
	copy(page[Manifest:], "CSMTASK1")
	frame := make([]byte, Size)
	copy(frame, "CSMAMD01")
	for i, v := range []uint64{uint64(g), 0x401100 + 256*uint64(g), 0x406ff0, 0x405000, 0x406ff8, 1, 2, 3, uint64(g)} {
		binary.LittleEndian.PutUint64(frame[8+8*i:], v)
	}
	bind(page, frame)
	return page, frame
}

func bind(page, frame []byte) {
	sum := sha256.Sum256(frame)
	copy(page[328:360], sum[:])
}

func TestFrames(t *testing.T) {
	for g := 0; g <= 6; g++ {
		page, frame := fixture(g)
		if Check(page, frame, g) != nil {
			t.Fatal("valid frame rejected", g)
		}
		if Check(page, frame, g+1) == nil || Check(page, frame[:Size-1], g) == nil || Check(page[:End], frame, g) == nil {
			t.Fatal("wrong generation or length accepted")
		}
		for _, off := range []int{48, 56, 64, Page, Page + 256, Size - 1} {
			frame[off] ^= 1
			if Check(page, frame, g) == nil {
				t.Fatal("changed state accepted", off)
			}
			frame[off] ^= 1
		}
		for _, off := range []int{0, 8, 16, 24, 32, 40, 72} {
			frame[off] ^= 1
			bind(page, frame)
			if Check(page, frame, g) == nil {
				t.Fatal("malformed control field accepted", off)
			}
			frame[off] ^= 1
		}
	}
}
