package main

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

// Linux x86-64 kexec_file_load. Only the disposable initramfs includes
// the target files. The control channel cannot supply a path or cmdline.
const fileLoad = 320

func (a *agent) kernel(c command) (any, error) {
	if a.task != nil {
		return nil, errors.New("native process active")
	}
	if a.granted {
		return nil, errors.New("active grant")
	}
	if os.Getpid() != 1 || !strings.Contains(" "+read("/proc/cmdline")+" ", " csm_transition=enabled ") || read("/sys/class/virtio-ports/vport0p1/name") != "csm.control" {
		return nil, errors.New("transition unavailable")
	}
	if c.Op == "switch" {
		if !a.loaded || read("/sys/kernel/kexec_loaded") != "1" {
			return nil, errors.New("no staged kernel")
		}
		syscall.Sync()
		return nil, syscall.Reboot(syscall.LINUX_REBOOT_CMD_KEXEC)
	}
	if a.loaded {
		return nil, errors.New("kernel already staged")
	}
	path := "/next.kernel"
	if c.Op == "invalid" {
		path = "/program"
	}
	kernel, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer kernel.Close()
	initrd, err := os.Open("/next.initrd")
	if err != nil {
		return nil, err
	}
	defer initrd.Close()
	cmd := []byte("console=ttyS0 loglevel=7 panic=-1 random.trust_cpu=on csm_from=" + a.boot + "\x00")
	_, _, errno := syscall.Syscall6(fileLoad, kernel.Fd(), initrd.Fd(), uintptr(len(cmd)), uintptr(unsafe.Pointer(&cmd[0])), 0, 0)
	if errno != 0 {
		if c.Op == "invalid" && errno == syscall.ENOEXEC && read("/sys/kernel/kexec_loaded") == "0" {
			return "invalid image rejected", nil
		}
		return nil, errno
	}
	if c.Op == "invalid" || read("/sys/kernel/kexec_loaded") != "1" {
		return nil, errors.New("unexpected load state")
	}
	a.loaded = true
	return "staged", nil
}
