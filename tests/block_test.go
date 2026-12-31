package tests

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"

	"github.com/freecomputation/theseus-csm/block"
)

const capacity = 8 << 20
const base = 64 << 10

func driver(v string) string {
	b := os.Getenv("CSM_BIN")
	if b == "" {
		b = "../bin"
	}
	return filepath.Join(b, "driver-"+v)
}

func device(t *testing.T, raw bool) (*block.Device, *os.File) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "disk")
	flags := os.O_RDWR | os.O_CREATE | os.O_EXCL
	if raw {
		path = os.Getenv("CSM_TEST_DISK")
		if path != "/dev/nvme0n1" && path != "/dev/rld0d" {
			t.Fatal("expected disposable guest disk")
		}
		flags = os.O_RDWR
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if raw {
		b := make([]byte, 512)
		if _, err = f.ReadAt(b, 0); err != nil || !bytes.Equal(b[:len("theseus-csm disposable m2\n")], []byte("theseus-csm disposable m2\n")) {
			t.Fatal("missing scratch disk marker", err)
		}
	} else if err = f.Truncate(capacity); err != nil {
		t.Fatal(err)
	}
	d, err := block.Open(f, capacity, driver("v1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d, f
}

func pattern(n int, seed byte) []byte {
	buf := make([]byte, n)
	for i := range buf {
		buf[i] = byte(i*31+i/257) + seed
	}
	return buf
}

func swap(d *block.Device) error {
	a := d.Status()
	v := "v2"
	if a.Version == v {
		v = "v1"
	}
	if err := d.Swap(driver(v), v); err != nil {
		return err
	}
	b := d.Status()
	if b.Version != v || b.PID == a.PID || !reflect.DeepEqual(a.State, b.State) || syscall.Kill(a.PID, 0) != syscall.ESRCH {
		return fmt.Errorf("handoff mismatch %d -> %d", a.PID, b.PID)
	}
	return nil
}

func TestBlockTransfer(t *testing.T) {
	d, f := device(t, os.Getenv("CSM_TEST_DISK") != "")
	data := pattern(8192, 37)
	zero := make([]byte, len(data))
	if _, err := f.WriteAt(zero, base); err != nil {
		t.Fatal(err)
	}
	swaps := 0
	for _, op := range []uint32{block.Write, block.Read} {
		r := block.Request{Op: op, Handle: 99 + uint64(op), Offset: base, Length: uint32(len(data))}
		if op == block.Write {
			r.Data = data
		}
		got, err := d.Do(r, func() {
			a := d.Status()
			p := a.Pending
			if p == nil || p.Handle != r.Handle || a.Done == 0 || a.Done >= r.Length {
				t.Fatal("wrong pending state")
			}
			if op == block.Write {
				onDisk := make([]byte, len(data))
				if _, e := f.ReadAt(onDisk, base); e != nil || !bytes.Equal(onDisk[:a.Done], data[:a.Done]) || !bytes.Equal(onDisk[a.Done:], zero[a.Done:]) {
					t.Fatal("partial write mismatch", a.Done, e)
				}
			} else if !bytes.Equal(p.Data, data[:a.Done]) {
				t.Fatal("partial read mismatch")
			}
			if err := swap(d); err != nil {
				t.Fatal(err)
			}
			swaps++
		})
		if err != nil || (op == block.Read && !bytes.Equal(got, data)) {
			t.Fatal("completion", err)
		}
	}
	if _, err := d.Do(block.Request{Op: block.Flush}, nil); err != nil {
		t.Fatal(err)
	}
	s := d.Status()
	if swaps < 10 || s.Completed != 3 || s.WrittenBytes != 8192 || s.ReadBytes != 8192 || s.Pending != nil || s.Flushes != 1 {
		t.Fatal(swaps, s)
	}
	t.Logf("backing=%s swaps=%d written=%d read=%d flushes=%d", f.Name(), swaps, s.WrittenBytes, s.ReadBytes, s.Flushes)
}

func TestBlockRollback(t *testing.T) {
	d, _ := device(t, false)
	data := pattern(4096, 9)
	tried := false
	_, err := d.Do(block.Request{Op: block.Write, Length: 4096, Data: data}, func() {
		if tried {
			return
		}
		tried = true
		s := d.Status()
		for _, bad := range []string{driver("missing"), driver("v1")} {
			if d.Swap(bad, "v2") == nil || !reflect.DeepEqual(s, d.Status()) {
				t.Fatal("failed rollback")
			}
		}
	})
	if err != nil || !tried {
		t.Fatal(err)
	}
	got, err := d.Do(block.Request{Op: block.Read, Length: 4096}, nil)
	if err != nil || !bytes.Equal(data, got) {
		t.Fatal(err)
	}
}

func TestBlockLoss(t *testing.T) {
	d, f := device(t, false)
	data := pattern(4096, 3)
	_, err := d.Do(block.Request{Op: block.Write, Length: 4096, Data: data}, func() {
		if e := syscall.Kill(d.Status().PID, syscall.SIGKILL); e != nil {
			t.Fatal(e)
		}
	})
	if !errors.Is(err, block.ErrOffline) || !errors.Is(d.Swap(driver("v2"), "v2"), block.ErrOffline) {
		t.Fatal(err)
	}
	got := make([]byte, len(data))
	if _, e := f.ReadAt(got, 0); e != nil || !bytes.Equal(got[:512], data[:512]) || !bytes.Equal(got[512:], make([]byte, 3584)) || d.Status().Completed != 0 {
		t.Fatal("uncertain write replayed")
	}
}

type stream struct {
	io.Reader
	io.Writer
}

func TestBlockQueue(t *testing.T) {
	d, _ := device(t, false)
	var in, out bytes.Buffer
	order := binary.BigEndian
	frame := func(op uint32, h, off uint64, n uint32) {
		for _, v := range []any{uint32(block.RequestMagic), op, h, off, n} {
			if err := binary.Write(&in, order, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 32; i++ {
		off := uint64(4096 * i)
		frame(block.Write, uint64(2*i), off, 4096)
		in.Write(pattern(4096, byte(i)))
		frame(block.Read, uint64(2*i+1), off, 4096)
	}
	frame(block.Read, 64, capacity, 512)
	frame(block.Flush, 65, 0, 0)
	frame(block.Disconnect, 66, 0, 0)
	swaps := 0
	if err := d.Serve(stream{&in, &out}, func() {
		s := d.Status()
		if s.Pending.Handle%8 == 0 && s.Done <= 1024 && swaps == int(s.Pending.Handle/8) {
			if err := swap(d); err != nil {
				t.Fatal(err)
			}
			swaps++
		}
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 66; i++ {
		h := out.Next(16)
		var code uint32
		if i == 64 {
			code = 5
		}
		if len(h) != 16 || order.Uint32(h) != block.ReplyMagic || order.Uint32(h[4:]) != code || order.Uint64(h[8:]) != uint64(i) {
			t.Fatal("reply", i)
		}
		if i < 64 && i%2 == 1 && !bytes.Equal(out.Next(4096), pattern(4096, byte(i/2))) {
			t.Fatal("data", i)
		}
	}
	if out.Len() != 0 || swaps != 8 || d.Status().Completed != 65 {
		t.Fatal("unexpected completions")
	}
	t.Logf("66 ordered replies including one range error, %d swaps", swaps)
}

func TestBlockExternalSwap(t *testing.T) {
	d, _ := device(t, false)
	const count = 8
	const length = 4096
	paused, resume := make(chan struct{}), make(chan struct{})
	results := make(chan error, count)
	write := func(i int, hook func()) {
		_, e := d.Do(block.Request{Op: block.Write, Handle: uint64(i), Offset: uint64(i * length), Length: length, Data: pattern(length, byte(i))}, hook)
		results <- e
	}
	once := false
	go write(0, func() {
		if !once {
			once = true
			close(paused)
			<-resume
		}
	})
	select {
	case <-paused:
	case e := <-results:
		t.Fatalf("write finished before handoff: %v", e)
	}
	for i := 1; i < count; i++ {
		go write(i, nil)
	}
	snapshot := d.Status()
	snapshot.Pending.Data[0] ^= 255
	if snapshot.Done != 512 || d.Status().Pending.Data[0] != 0 {
		close(resume)
		t.Fatal("cursor or payload alias")
	}
	err := swap(d)
	close(resume)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < count; i++ {
		data, err := d.Do(block.Request{Op: block.Read, Offset: uint64(i * length), Length: length}, nil)
		if err != nil || !bytes.Equal(data, pattern(length, byte(i))) {
			t.Fatal(i, err)
		}
	}
	s := d.Status()
	if s.Completed != 2*count || s.WrittenBytes != count*length || s.ReadBytes != s.WrittenBytes {
		t.Fatal(s)
	}
}

func TestBlockBounds(t *testing.T) {
	d, _ := device(t, false)
	before := d.Status()
	for _, r := range []block.Request{
		{Op: block.Read, Length: 511}, {Op: block.Read, Length: 512, Offset: 1},
		{Op: block.Read, Length: 512, Offset: ^uint64(511)},
		{Op: block.Read, Length: block.MaxRequest + 512},
		{Op: block.Write, Length: 512, Data: make([]byte, 511)},
		{Op: block.Flush, Offset: 1}, {Op: 77, Length: 512},
	} {
		if _, e := d.Do(r, nil); !errors.Is(e, block.ErrInvalid) {
			t.Fatal(r, e)
		}
	}
	if !reflect.DeepEqual(before, d.Status()) {
		t.Fatal("bad request changed state")
	}
	var h [28]byte
	binary.BigEndian.PutUint32(h[:], block.RequestMagic)
	binary.BigEndian.PutUint32(h[4:], block.Write)
	binary.BigEndian.PutUint32(h[24:], 512)
	if e := d.Serve(stream{bytes.NewReader(append(h[:], 1)), io.Discard}, nil); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, d.Status()) {
		t.Fatal("truncated frame changed state")
	}
	if _, err := d.Do(block.Request{Op: block.Read, Length: 512, Offset: capacity - 512}, nil); err != nil {
		t.Fatal(err)
	}
}
