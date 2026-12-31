package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	link "github.com/freecomputation/theseus-csm/integration"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func initNative() error {
	if absent("/probe") {
		return nil
	}
	for _, m := range []string{"libcrc32c", "nfnetlink", "nf_tables", "af_packet_diag", "unix_diag", "netlink_diag", "inet_diag", "tcp_diag", "udp_diag", "tun", "veth"} {
		path := "/modules/" + read("/proc/sys/kernel/osrelease") + "/" + m + ".ko"
		if out, e := exec.Command("/busybox", "insmod", path).CombinedOutput(); e != nil {
			return fmt.Errorf("%s %s %v", path, out, e)
		}
	}
	if out, e := exec.Command("/busybox", "ip", "link", "set", "lo", "up").CombinedOutput(); e != nil {
		return fmt.Errorf("loopback: %s %v", out, e)
	}
	return syscall.Mount("cgroup2", "/sys/fs/cgroup", "cgroup2", 0, "")
}

func criu(args ...string) error {
	args = append(args, "--images-dir", "/images", "--work-dir", "/tmp", "--log-file", "/tmp/criu.log", "-v4", "--no-default-config")
	cmd := exec.Command("/criu", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		log := read("/tmp/criu.log")
		if len(log) > 2800 {
			log = log[len(log)-2800:]
		}
		return fmt.Errorf("criu %s: %w %s", args[0], err, log)
	}
	return nil
}

func (a *agent) native(c command) (any, error) {
	if absent("/probe") || a.granted {
		return nil, errors.New("native unavailable")
	}
	if c.Op == "dump" || c.Op == "restore" {
		test := c
		test.Op = "inspect"
		test.Budget = 1
		if _, e := a.run(test); e != nil {
			return nil, e
		}
	}
	switch c.Op {
	case "start":
		if !a.loaded || !absent("/work/started") {
			return nil, errors.New("already started")
		}
		if e := os.WriteFile("/proc/sys/kernel/ns_last_pid", []byte("4999"), 0600); e != nil {
			return nil, e
		}
		cmd := exec.Command("/probe")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		a.task = cmd
		if err := wait(func() bool { return !absent("/work/ready") }); err != nil {
			return nil, err
		}
		return read("/work/ready"), nil
	case "dump":
		if a.task == nil {
			return nil, errors.New("no native process")
		}
		if err := criu("dump", "-t", strconv.Itoa(a.task.Process.Pid)); err != nil {
			return nil, err
		}
		_ = a.task.Wait()
		for {
			pid, _ := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
			if pid <= 0 {
				break
			}
		}
		n := link.NativeImage{Source: a.boot, Parent: c.Parent, Generation: c.Generation, Files: make(map[string][]byte)}
		for _, dir := range []string{"images", "work"} {
			entries, e := os.ReadDir("/" + dir)
			if e != nil {
				return nil, e
			}
			for _, entry := range entries {
				if !entry.Type().IsRegular() {
					return nil, errors.New("unexpected image entry")
				}
				k := dir + "/" + entry.Name()
				b, e := os.ReadFile("/" + k)
				if e != nil {
					return nil, e
				}
				n.Files[k] = b
			}
		}
		f, e := os.OpenFile(disk, os.O_RDWR, 0)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		receipt, e := n.Store(f)
		if e != nil {
			return nil, e
		}
		if e = f.Sync(); e != nil {
			return nil, e
		}
		if _, e = link.LoadNative(f, receipt, a.boot, c.Parent, c.Generation); e != nil {
			return nil, e
		}
		a.task = nil
		return receipt, nil
	case "restore":
		if !absent("/restore-attempt") {
			return nil, errors.New("already attempted")
		}
		var source string
		for _, arg := range strings.Fields(read("/proc/cmdline")) {
			if strings.HasPrefix(arg, "csm_from=") {
				source = strings.TrimPrefix(arg, "csm_from=")
			}
		}
		if source == "" || source == a.boot {
			return nil, link.ErrImage
		}
		f, e := os.Open(disk)
		if e != nil {
			return nil, e
		}
		n, e := link.LoadNative(f, c.Receipt, source, c.Parent, c.Generation)
		f.Close()
		if e != nil {
			return nil, e
		}
		if e = os.WriteFile("/restore-attempt", []byte(c.Receipt), 0600); e != nil {
			return nil, e
		}
		for k, b := range n.Files {
			if !absent("/" + k) {
				return nil, errors.New("restore path occupied")
			}
			if e = os.WriteFile("/"+k, b, 0600); e != nil {
				return nil, e
			}
		}
		if e = criu("restore", "-d", "--pidfile", "/tmp/pid"); e != nil {
			return nil, e
		}
		fields := strings.Fields(read("/work/ready"))
		if len(fields) != 5 || fields[0] != read("/tmp/pid") {
			return nil, errors.New("restored pid mismatch")
		}
		for _, pair := range [][2]string{{fields[0], fields[2]}, {fields[1], "1"}} {
			pos := strings.Fields(read("/proc/" + pair[0] + "/fdinfo/" + pair[1]))
			if len(pos) < 2 || pos[0] != "pos:" || pos[1] != "1234" {
				return nil, errors.New("file position mismatch")
			}
		}
		return fields[0] + " " + fields[1] + " offsets=1234,1234", nil
	case "finish":
		raw, e := hex.DecodeString(c.Challenge)
		if e != nil || len(raw) != 32 || !absent("/challenge") || absent("/tmp/pid") {
			return nil, errors.New("invalid challenge")
		}
		if e = os.WriteFile("/challenge.tmp", raw, 0600); e != nil {
			return nil, e
		}
		if e = os.Rename("/challenge.tmp", "/challenge"); e != nil {
			return nil, e
		}
		if e = wait(func() bool { return !absent("/work/done") }); e != nil {
			return nil, e
		}
		result, e := os.ReadFile("/work/output")
		if e != nil {
			return nil, e
		}
		return fmt.Sprintf("%s %x", read("/work/done"), sha256.Sum256(result)), nil
	}
	return nil, errors.New("bad native command")
}
