// Package block implements the theseus-csm user-space virtual block driver.
package block

import (
	"encoding/gob"
	"io"
	"os"
)

const (
	Sector            = 512
	MaxRequest        = 128 << 10
	Read       uint32 = 0
	Write      uint32 = 1
	Disconnect uint32 = 2
	Flush      uint32 = 3
)

type Request struct {
	Op             uint32
	Handle, Offset uint64
	Length         uint32
	Data           []byte // full write payload or accumulated read prefix
}

type State struct {
	Schema                                      uint32
	Capacity                                    uint64
	Completed, ReadBytes, WrittenBytes, Flushes uint64
	Pending                                     *Request
	Done                                        uint32
}

type command struct {
	Action   string
	Snapshot State
	Request  Request
}

type response struct {
	Version  string
	Snapshot State
	Err      string
}

func (r Request) valid(size uint64, done uint32) bool {
	if r.Op == Flush {
		return r.Offset == 0 && r.Length == 0 && len(r.Data) == 0 && done == 0
	}
	if r.Length == 0 || r.Length > MaxRequest || r.Length%Sector != 0 || r.Offset%Sector != 0 ||
		r.Offset > size || uint64(r.Length) > size-r.Offset || done > r.Length || done%Sector != 0 {
		return false
	}
	return (r.Op == Read && len(r.Data) == int(done)) || (r.Op == Write && len(r.Data) == int(r.Length))
}

func (s State) valid() bool {
	if s.Schema != 1 || s.Capacity == 0 || s.Capacity%Sector != 0 {
		return false
	}
	if s.Pending == nil {
		return s.Done == 0
	}
	return s.Pending.valid(s.Capacity, s.Done)
}

// A step returns only after the backing syscall completes. Nothing runs
// independently of the command pipe; an imported candidate is passive.
func (s *State) step(disk *os.File, chunk uint32) error {
	r := s.Pending
	if r.Op == Flush {
		if err := disk.Sync(); err != nil {
			return err
		}
		s.Flushes++
	} else {
		n := min(chunk, r.Length-s.Done)
		off := int64(r.Offset) + int64(s.Done)
		if r.Op == Write {
			if _, err := disk.WriteAt(r.Data[s.Done:s.Done+n], off); err != nil {
				return err
			}
			s.WrittenBytes += uint64(n)
		} else {
			b := make([]byte, n)
			if _, err := disk.ReadAt(b, off); err != nil {
				return err
			}
			r.Data = append(r.Data, b...)
			s.ReadBytes += uint64(n)
		}
		s.Done += n
		if s.Done < r.Length {
			return nil
		}
	}
	s.Completed++
	return nil
}

// RunDriver serves the private command channel used by the supervisor.
func RunDriver(version string, disk *os.File, in io.Reader, out io.Writer) {
	chunk := uint32(Sector)
	switch version {
	case "v1":
	case "v2":
		chunk = 2 * Sector
	default:
		return
	}
	dec, enc := gob.NewDecoder(in), gob.NewEncoder(out)
	var s State
	for {
		var c command
		if dec.Decode(&c) != nil {
			return
		}
		if s.Schema == 0 && c.Action != "import" {
			return
		}
		switch c.Action {
		case "import":
			if s.Schema != 0 || !c.Snapshot.valid() {
				return
			}
			s = c.Snapshot
		case "export":
		case "begin":
			if s.Pending != nil || !c.Request.valid(s.Capacity, 0) {
				return
			}
			s.Pending = &c.Request
		case "step":
			if s.Pending == nil {
				return
			}
			if err := s.step(disk, chunk); err != nil {
				_ = enc.Encode(response{Err: err.Error()})
				return
			}
		default:
			return
		}
		if enc.Encode(response{Version: version, Snapshot: s}) != nil {
			return
		}
		if c.Action == "step" && s.Done == s.Pending.Length {
			s.Pending = nil
			s.Done = 0
		}
	}
}
