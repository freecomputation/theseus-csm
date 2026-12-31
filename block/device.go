package block

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"sync"
	"time"
)

var ErrOffline = errors.New("block driver offline")
var ErrInvalid = errors.New("invalid block request")

type process struct {
	cmd     *exec.Cmd
	version string
	enc     *gob.Encoder
	dec     *gob.Decoder
}

func (p *process) stop() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

func (p *process) call(c command) (State, error) {
	timer := time.AfterFunc(5*time.Second, func() { _ = p.cmd.Process.Kill() })
	var reply response
	err := p.enc.Encode(c)
	if err == nil {
		err = p.dec.Decode(&reply)
	}
	if !timer.Stop() {
		return State{}, errors.New("driver timeout")
	}
	if err != nil {
		return State{}, err
	}
	if reply.Err != "" {
		return State{}, errors.New(reply.Err)
	}
	if reply.Version != p.version || !reply.Snapshot.valid() {
		return State{}, errors.New("invalid driver response")
	}
	return reply.Snapshot, nil
}

func spawn(path, version string, disk *os.File, s State) (*process, error) {
	cmd := exec.Command(path)
	cmd.ExtraFiles = []*os.File{disk}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd, version, gob.NewEncoder(in), gob.NewDecoder(out)}
	for _, c := range []command{{Action: "import", Snapshot: s}, {Action: "export"}} {
		got, err := p.call(c)
		if err != nil || !reflect.DeepEqual(got, s) {
			p.stop()
			if err == nil {
				err = errors.New("snapshot mismatch")
			}
			return nil, fmt.Errorf("candidate %s: %w", c.Action, err)
		}
	}
	return p, nil
}

// Device keeps one transfer active at a time. Concurrent callers queue
// behind serial. Swap only needs mu, so it can run inside a transfer.
type Device struct {
	serial, mu sync.Mutex
	disk       *os.File
	active     *process
	state      State
}

type Status struct {
	PID     int
	Version string
	State
}

// Open starts v1. The caller retains the backing file until after Close.
func Open(disk *os.File, size uint64, v1 string) (*Device, error) {
	s := State{Schema: 1, Capacity: size}
	if !s.valid() || size > 1<<63-1 || disk == nil {
		return nil, ErrInvalid
	}
	p, err := spawn(v1, "v1", disk, s)
	if err != nil {
		return nil, err
	}
	return &Device{active: p, state: s, disk: disk}, nil
}

func (d *Device) closeLocked() {
	if d.active != nil {
		d.active.stop()
		d.active = nil
	}
}
func (d *Device) Close() { d.mu.Lock(); defer d.mu.Unlock(); d.closeLocked() }

func (d *Device) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := Status{State: d.state}
	if d.active != nil {
		s.PID = d.active.cmd.Process.Pid
		s.Version = d.active.version
	}
	if s.Pending != nil {
		r := *s.Pending
		r.Data = bytes.Clone(r.Data)
		s.Pending = &r
	}
	return s
}

// Swap admits only a trusted cooperative binary. It receives the same
// descriptor but is never sent a step until the old process has been reaped.
func (d *Device) Swap(path, version string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == nil {
		return ErrOffline
	}
	if version != "v1" && version != "v2" {
		return ErrInvalid
	}
	s, err := d.active.call(command{Action: "export"})
	if err != nil || !reflect.DeepEqual(d.state, s) {
		d.closeLocked()
		return fmt.Errorf("%w: active export failed", ErrOffline)
	}
	next, err := spawn(path, version, d.disk, s)
	if err != nil {
		return err
	}
	d.active.stop()
	d.active = next
	return nil
}

// verify checks the progress cursor, payload, identity and device counters.
func verify(prev, got State) bool {
	if prev.Pending == nil || got.Pending == nil {
		return false
	}
	r := *prev.Pending
	if r.Op == Flush {
		prev.Flushes++
	} else {
		if got.Done <= prev.Done || got.Done > r.Length {
			return false
		}
		n := uint64(got.Done - prev.Done)
		if r.Op == Read {
			if !bytes.HasPrefix(got.Pending.Data, r.Data) {
				return false
			}
			r.Data = got.Pending.Data
			prev.ReadBytes += n
		} else {
			prev.WrittenBytes += n
		}
		prev.Done = got.Done
	}
	if prev.Done == r.Length {
		prev.Completed++
	}
	prev.Pending = &r
	return reflect.DeepEqual(prev, got)
}

func (d *Device) advance(c command) (State, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == nil {
		return State{}, ErrOffline
	}
	prev := d.state
	if c.Action == "begin" && !c.Request.valid(prev.Capacity, 0) {
		return State{}, ErrInvalid
	}
	got, err := d.active.call(c)
	if err == nil {
		if c.Action == "begin" {
			prev.Pending = &c.Request
			if !reflect.DeepEqual(got, prev) {
				err = errors.New("begin mismatch")
			}
		} else if !verify(prev, got) {
			err = errors.New("transfer mismatch")
		}
	}
	if err != nil {
		d.closeLocked()
		return State{}, fmt.Errorf("%w: %v", ErrOffline, err)
	}
	d.state = got
	if c.Action == "step" && got.Done == got.Pending.Length {
		d.state.Pending = nil
		d.state.Done = 0
	}
	return got, nil
}

// Do returns one completion. Between is optional and runs after every
// non-final chunk without holding mu. It may inspect, swap or close the
// driver, but must not recursively call Do.
func (d *Device) Do(r Request, between func()) ([]byte, error) {
	d.serial.Lock()
	defer d.serial.Unlock()
	if _, err := d.advance(command{Action: "begin", Request: r}); err != nil {
		return nil, err
	}
	for {
		s, err := d.advance(command{Action: "step"})
		if err != nil {
			return nil, err
		}
		if s.Done == r.Length {
			if r.Op == Read {
				return s.Pending.Data, nil
			}
			return nil, nil
		}
		if between != nil {
			between()
		}
	}
}
