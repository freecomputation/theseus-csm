package tests

import (
	"bytes"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/freecomputation/theseus-csm/block"
)

// Linux uapi linux/nbd.h. Run only in the isolated test initramfs.
const (
	setSock      = 0xab00
	setBlockSize = 0xab01
	setSize      = 0xab02
	doIt         = 0xab03
	clearSock    = 0xab04
	disconnect   = 0xab08
	setFlags     = 0xab0a
)

func ioctl(fd, cmd, arg uintptr) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, cmd, arg)
	if e != 0 {
		return e
	}
	return nil
}

// NBD_DO_IT is a long-lived interruptible ioctl. Keep Go's asynchronous
// preemption signal and child exits off this one control thread while
// replacing processes. Restore the original mask before releasing it.
func runNBD(fd uintptr) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mask := uint64(1<<(syscall.SIGURG-1) | 1<<(syscall.SIGCHLD-1))
	var old uint64
	_, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, 0, uintptr(unsafe.Pointer(&mask)), uintptr(unsafe.Pointer(&old)), 8, 0, 0)
	if e != 0 {
		return e
	}
	err := ioctl(fd, doIt, 0)
	_, _, e = syscall.RawSyscall6(syscall.SYS_RT_SIGPROCMASK, 2, uintptr(unsafe.Pointer(&old)), 0, 8, 0, 0)
	if e != 0 {
		return e
	}
	return err
}

func TestKernelNBD(t *testing.T) {
	if os.Getenv("CSM_TEST_DISK") != "/dev/nvme0n1" || os.Getenv("CSM_TEST_INIT") != "isolated" {
		t.Skip("requires disposable linux vm")
	}
	for i := 0; i < 5; i++ {
		if !t.Run(strconv.Itoa(i), kernelTrial) {
			break
		}
	}
}

func kernelTrial(t *testing.T) {
	d, disk := device(t, true)
	const off = 128 << 10
	const size = 16384
	if _, err := disk.WriteAt(make([]byte, size), off); err != nil {
		t.Fatal(err)
	}
	control, err := os.OpenFile("/dev/nbd0", os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	peer := os.NewFile(uintptr(pair[0]), "nbd-server")
	defer peer.Close()
	defer syscall.Close(pair[1])
	fd := control.Fd()
	for _, item := range [][2]uintptr{{setSock, uintptr(pair[1])}, {setBlockSize, 512}, {setSize, capacity}, {setFlags, 5}} {
		if e := ioctl(fd, item[0], item[1]); e != nil {
			t.Fatalf("ioctl %x: %v", item[0], e)
		}
		if item[0] == setSock {
			defer ioctl(fd, clearSock, 0)
		}
	}
	type event struct {
		before, after block.Status
		err           error
	}
	events := make(chan event, 2)
	served := make(chan error, 1)
	go func() {
		defer peer.Close()
		seen := [2]bool{}
		served <- d.Serve(peer, func() {
			a := d.Status()
			p := a.Pending
			if p.Offset != off || p.Op > block.Write || seen[p.Op] {
				return
			}
			seen[p.Op] = true
			err := swap(d)
			events <- event{a, d.Status(), err}
		})
	}()
	stopped := make(chan error, 1)
	go func() { stopped <- runNBD(fd) }()
	defer func() {
		if err := ioctl(fd, disconnect, 0); err != nil {
			t.Error("disconnect", err)
		}
		select {
		case e := <-stopped:
			if e != nil {
				t.Error("do it", e)
			}
		case <-time.After(8 * time.Second):
			t.Error("disconnect stalled")
		}
		select {
		case e := <-served:
			if e != nil {
				t.Error("serve", e)
			}
		case <-time.After(5 * time.Second):
			t.Error("server stalled")
		}
	}()
	// The pid can appear before the kernel has published the capacity.
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, e := os.ReadFile("/sys/block/nbd0/size")
		pid, _ := os.ReadFile("/sys/block/nbd0/pid")
		if len(bytes.TrimSpace(pid)) > 0 && e == nil && string(bytes.TrimSpace(b)) == strconv.Itoa(capacity/512) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("nbd capacity (sectors) %q: %v", b, e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	node, err := os.OpenFile("/dev/nbd0", os.O_RDWR|syscall.O_DIRECT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	storage := make([]byte, size+4096)
	start := int(-uintptr(unsafe.Pointer(&storage[0])) & 4095)
	aligned := storage[start : start+size]
	data := pattern(size, 73)
	copy(aligned, data)
	for _, op := range []uint32{block.Write, block.Read} {
		var n int
		if op == block.Write {
			n, err = node.WriteAt(aligned, off)
		} else {
			clear(aligned)
			n, err = node.ReadAt(aligned, off)
		}
		if err != nil || n != size || !bytes.Equal(aligned, data) {
			t.Fatal("direct io", op, n, err)
		}
		select {
		case ev := <-events:
			a := ev.before
			if ev.err != nil || a.Pending.Op != op || a.Done == 0 || a.Done >= a.Pending.Length {
				t.Fatal("invalid handoff", ev.err)
			}
			t.Logf("/dev/nbd0 op=%d handle=%x cursor=%d/%d pid=%d -> %d", op, a.Pending.Handle, a.Done, a.Pending.Length, a.PID, ev.after.PID)
		default:
			t.Fatalf("no partial handoff for op %d", op)
		}
	}
	if err = node.Sync(); err != nil {
		t.Fatal(err)
	}
	actual := make([]byte, size)
	if _, err = disk.ReadAt(actual, off); err != nil || !bytes.Equal(actual, data) {
		t.Fatal("backing bytes", err)
	}
}
