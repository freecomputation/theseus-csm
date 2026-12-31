// Disposable Linux guest init. No host device paths are accepted.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	ccm "github.com/freecomputation/theseus-ccm"
	"github.com/freecomputation/theseus-csm/block"
	link "github.com/freecomputation/theseus-csm/integration"
)

const pci = "/sys/bus/pci/devices/0000:00:05.0/"
const nvmePCI = "/sys/bus/pci/devices/0000:00:06.0/"
const disk = "/dev/nvme0n1"
const bar = pci + "resource2"

type command struct {
	Receipt, Challenge        string
	Op, Parent, Boot          string
	Epoch, Generation, Budget uint64
}
type agent struct {
	task    *exec.Cmd
	boot    string
	loaded  bool
	program ccm.Program
	epoch   uint64
	granted bool
	grant   command
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func read(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
func wait(fn func() bool) error {
	until := time.Now().Add(15 * time.Second)
	for !fn() {
		if time.Now().After(until) {
			return errors.New("device transition timed out")
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil
}

func absent(paths ...string) bool {
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			return false
		}
	}
	return true
}

func (a *agent) run(c command) (any, error) {
	if c.Boot != a.boot {
		return nil, errors.New("wrong boot")
	}
	switch c.Op {
	case "start", "dump", "restore", "finish":
		return a.native(c)
	case "invalid", "load", "switch":
		return a.kernel(c)
	case "drain":
		// All command-scoped descriptors have closed. Finish NVMe teardown
		// before the monitor removes its PCI function or reuses the slot.
		if a.granted {
			return nil, errors.New("active grant")
		}
		if read("/sys/class/nvme/nvme0/serial") != "csm3" {
			return nil, errors.New("unexpected controller")
		}
		if err := os.WriteFile(nvmePCI+"driver/unbind", []byte("0000:00:06.0"), 0); err != nil {
			return nil, err
		}
		err := wait(func() bool { return absent(disk, "/sys/class/nvme/nvme0", "/sys/block/nvme0n1") })
		return "drained", err
	case "probe":
		err := wait(func() bool {
			if !absent(pci, nvmePCI, "/sys/class/nvme/nvme0") {
				return false
			}
			for _, path := range []string{bar, disk} {
				f, e := os.OpenFile(path, os.O_RDWR, 0)
				if e == nil {
					f.Close()
					return false
				}
				if !os.IsNotExist(e) {
					return false
				}
			}
			return true
		})
		return "both absent", err
	case "release":
		if !a.granted || a.grant.Epoch != c.Epoch {
			return nil, link.ErrStale
		}
		a.granted = false
		return "released", nil
	case "grant", "inspect":
		if a.granted || c.Epoch <= a.epoch || c.Budget == 0 || c.Budget > 10000000 {
			return nil, link.ErrStale
		}
		if err := wait(func() bool {
			return read(pci+"vendor") == "0x1af4" && read(pci+"device") == "0x1110" && read("/sys/class/nvme/nvme0/serial") == "csm3" && read("/sys/class/nvme/nvme0/state") == "live" && read("/sys/block/nvme0n1/size") == "16384"
		}); err != nil {
			return nil, err
		}
		if read(pci+"enable") == "0" {
			if e := os.WriteFile(pci+"enable", []byte("1"), 0); e != nil {
				return nil, e
			}
		}
	case "step", "stage":
		if !a.granted || c.Epoch != a.grant.Epoch || c.Generation != a.grant.Generation || c.Parent != a.grant.Parent || c.Budget != a.grant.Budget {
			return nil, link.ErrStale
		}
		// A grant permits one attempt, including ambiguous outcomes.
		a.granted = false
	default:
		return nil, errors.New("bad command")
	}
	mem, err := os.OpenFile(bar, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer mem.Close()
	region, err := syscall.Mmap(int(mem.Fd()), 0, 3*link.PageSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	defer syscall.Munmap(region)
	// sysfs capacity can precede an openable namespace during hotplug.
	// Retry only before issuing any device I/O, never after a partial write.
	var f *os.File
	var openErr error
	err = wait(func() bool {
		f, openErr = os.OpenFile(disk, os.O_RDWR, 0)
		return openErr == nil || !(errors.Is(openErr, syscall.ENXIO) ||
			errors.Is(openErr, syscall.ENODEV) || os.IsNotExist(openErr))
	})
	if openErr != nil {
		return nil, openErr
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, err := block.Open(f, 8<<20, "/driver-v1")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	p, err := link.Current(region, c.Generation, c.Epoch)
	if err != nil {
		return nil, err
	}
	slot := p.Slot()
	mirror, err := d.Do(block.Request{Op: block.Read, Offset: uint64(link.DiskBase + slot), Length: link.PageSize}, nil)
	if err != nil {
		return nil, err
	}
	payload := region[link.Payload:]
	s, err := p.Restore(a.program, mirror, payload, c.Parent)
	if err != nil {
		return nil, err
	}
	if c.Op == "inspect" {
		return p.Digest(), nil
	}
	if c.Op == "grant" {
		a.epoch = c.Epoch
		a.grant = c
		a.granted = true
		return map[string]any{"steps": s.Steps(), "parent": p.Digest()}, nil
	}
	q, err := p.Next(a.program, mirror, payload, c.Parent, c.Epoch, c.Budget)
	if err != nil {
		return nil, err
	}
	// Exercise the milestone 2 driver handoff inside the journal write.
	var swapErr error
	swapped := false
	_, err = d.Do(block.Request{Op: block.Write, Handle: c.Epoch, Offset: uint64(link.DiskBase + q.Slot()), Length: link.PageSize, Data: q[:]}, func() {
		if !swapped {
			swapped = true
			swapErr = d.Swap("/driver-v2", "v2")
		}
	})
	if err != nil {
		return nil, err
	}
	if swapErr != nil {
		return nil, swapErr
	}
	if !swapped {
		return nil, errors.New("missed driver swap")
	}
	if _, err = d.Do(block.Request{Op: block.Flush}, nil); err != nil {
		return nil, err
	}
	if c.Op == "stage" {
		return "disk only", nil
	}
	dst := region[q.Slot() : q.Slot()+link.PageSize]
	copy(dst, q[:])
	if !bytes.Equal(dst, q[:]) {
		return nil, errors.New("mapping write failed")
	}
	return q.Digest(), nil
}

func main() {
	if os.Getpid() != 1 {
		panic("guest init only")
	}
	for _, m := range []struct{ fs, path string }{{"proc", "/proc"}, {"sysfs", "/sys"}, {"devtmpfs", "/dev"}} {
		check(syscall.Mount(m.fs, m.path, m.fs, 0, ""))
	}
	check(initNative())
	code, err := os.ReadFile("/program")
	check(err)
	program, err := ccm.Decode(code)
	check(err)
	a := agent{program: program, boot: read("/proc/sys/kernel/random/boot_id")}
	var port *os.File
	check(wait(func() bool { port, err = os.OpenFile("/dev/vport0p1", os.O_RDWR, 0); return err == nil }))
	in, out := json.NewDecoder(port), json.NewEncoder(port)
	check(out.Encode(map[string]string{"boot": a.boot, "cmdline": read("/proc/cmdline"), "kernel": read("/proc/sys/kernel/osrelease")}))
	for {
		var c command
		check(in.Decode(&c))
		value, err := a.run(c)
		if err != nil {
			check(out.Encode(map[string]string{"error": fmt.Sprint(err)}))
		} else {
			check(out.Encode(map[string]any{"ok": value}))
		}
	}
}
