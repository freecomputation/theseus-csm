package integration

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"testing"

	ccm "github.com/freecomputation/theseus-ccm"
)

func TestCheckpoint(t *testing.T) {
	code := []byte{1, 0, 0, 42, 6, 0, 0, 0, 7, 0, 0, 0}
	program, err := ccm.Decode(code)
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, PageSize)
	var p Page
	copy(p[:], "TCSM0001")
	h := sha256.Sum256(payload)
	copy(p[56:], h[:])
	seed := program.Start([16]byte{12}).Snapshot()
	copy(p[88:], seed[:])
	q, err := p.Next(program, p[:], payload, p.Digest(), 1, 100)
	if err != nil {
		t.Fatal(err)
	}
	state, err := q.Restore(program, q[:], payload, q.Digest())
	if err != nil || state.Steps() != 2 || state.Halted() || state.Registers()[0] != 42 || q.Slot() != PageSize {
		t.Fatal(state, err)
	}
	for _, epoch := range []uint64{0, 1} {
		if _, e := q.Next(program, q[:], payload, q.Digest(), epoch, 1); !errors.Is(e, ErrStale) {
			t.Fatal(e)
		}
	}
	if _, e := q.Next(program, q[:], payload, p.Digest(), 2, 1); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
	if _, e := q.Next(program, p[:], payload, q.Digest(), 2, 1); !errors.Is(e, ErrMismatch) {
		t.Fatal(e)
	}
	payload[0]++
	if _, e := q.Next(program, q[:], payload, q.Digest(), 2, 1); !errors.Is(e, ErrMismatch) {
		t.Fatal(e)
	}
	payload[0]--
	corrupt := q
	corrupt[90] ^= 1
	if _, e := corrupt.Restore(program, corrupt[:], payload, corrupt.Digest()); e == nil {
		t.Fatal("corrupt checkpoint")
	}
	other, _ := ccm.Decode([]byte{7, 0, 0, 0})
	if _, e := q.Restore(other, q[:], payload, q.Digest()); e == nil {
		t.Fatal("wrong program")
	}
	final, e := q.Next(program, q[:], payload, q.Digest(), 3, 1)
	if e != nil || final.Slot() != 0 {
		t.Fatal(e)
	}
	if _, e := final.Next(program, final[:], payload, final.Digest(), 4, 1); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
}

func TestColdReaderCannotSelectOldSlot(t *testing.T) {
	for i := uint64(1); i <= 4; i++ {
		region := make([]byte, Payload)
		for _, g := range []uint64{i - 1, i} {
			slot := int(g%2) * PageSize
			binary.BigEndian.PutUint64(region[slot+8:], g)
			binary.BigEndian.PutUint64(region[slot+16:], g+1)
		}
		if _, err := Current(region, i-1, i+8); !errors.Is(err, ErrStale) {
			t.Fatal("rollback", i, err)
		}
		if _, err := Current(region, i, i+1); !errors.Is(err, ErrStale) {
			t.Fatal("old epoch", i, err)
		}
		if _, err := Current(region, i, i+2); err != nil {
			t.Fatal(i, err)
		}
	}
}
