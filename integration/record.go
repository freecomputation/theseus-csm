// Package integration binds a portable ccm checkpoint to one device generation.
package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	ccm "github.com/freecomputation/theseus-ccm"
)

const PageSize = 4096
const DiskBase = 65536
const Payload = 2 * PageSize

type Page [PageSize]byte

func (p *Page) Digest() string     { return fmt.Sprintf("%x", sha256.Sum256(p[:])) }
func (p *Page) Generation() uint64 { return binary.BigEndian.Uint64(p[8:16]) }
func (p *Page) Epoch() uint64      { return binary.BigEndian.Uint64(p[16:24]) }
func (p *Page) Slot() int          { return int(p.Generation()%2) * PageSize }

var ErrMismatch = errors.New("record mismatch")
var ErrStale = errors.New("stale ownership or parent")

// Restore requires the supervisor's exact parent, a matching disk mirror
// and the separate application page that only exists in shared memory.
func (p *Page) Restore(program ccm.Program, disk, payload []byte, parent string) (ccm.State, error) {
	if p.Digest() != parent {
		return ccm.State{}, ErrStale
	}
	sum := sha256.Sum256(payload)
	if string(p[:8]) != "TCSM0001" || !bytes.Equal(p[:], disk) || len(payload) != PageSize || !bytes.Equal(sum[:], p[56:88]) {
		return ccm.State{}, ErrMismatch
	}
	return program.Restore(p[88 : 88+ccm.StateSize])
}

func (p *Page) Next(program ccm.Program, disk, payload []byte, parent string, epoch, budget uint64) (Page, error) {
	s, err := p.Restore(program, disk, payload, parent)
	if err != nil {
		return Page{}, err
	}
	if s.Halted() || p.Generation() == ^uint64(0) || epoch <= p.Epoch() || budget == 0 || budget > 10000000 {
		return Page{}, ErrStale
	}
	after, err := program.Advance(s, budget)
	if err != nil {
		return Page{}, err
	}
	q := *p
	binary.BigEndian.PutUint64(q[8:], p.Generation()+1)
	binary.BigEndian.PutUint64(q[16:], epoch)
	digest := sha256.Sum256(p[:])
	copy(q[24:56], digest[:])
	checkpoint := after.Snapshot()
	copy(q[88:], checkpoint[:])
	return q, nil
}

// Current refuses to roll back to an older slot after the guest's volatile
// epoch has reset. A newer page blocks an older grant even if its disk
// mirror is damaged. The controller must resolve that ambiguity.
func Current(region []byte, generation, epoch uint64) (Page, error) {
	if len(region) < Payload {
		return Page{}, ErrMismatch
	}
	slot := int(generation%2) * PageSize
	var p, other Page
	copy(p[:], region[slot:slot+PageSize])
	off := PageSize - slot
	copy(other[:], region[off:off+PageSize])
	if p.Generation() != generation || epoch <= p.Epoch() || other.Generation() > generation {
		return Page{}, ErrStale
	}
	return p, nil
}
