package tests

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type client struct {
	net.Conn
	in *bufio.Reader
}

func connect(t *testing.T, sock string) *client {
	t.Helper()
	end := time.Now().Add(8 * time.Second)
	for {
		c, err := net.Dial("unix", sock)
		if err == nil {
			t.Cleanup(func() { c.Close() })
			return &client{c, bufio.NewReader(c)}
		}
		if time.Now().After(end) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func launch(t *testing.T, alternate string) string {
	t.Helper()
	bin := os.Getenv("CSM_BIN")
	if bin == "" {
		bin = "../bin"
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "s")
	v2 := filepath.Join(bin, "sequence-v2")
	if alternate != "" {
		v2 = filepath.Join(dir, "candidate")
		if alternate != "missing" {
			if err := os.WriteFile(v2, []byte("#!/bin/sh\n"+alternate+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.Command(filepath.Join(bin, "csm"), sock, filepath.Join(bin, "sequence-v1"), v2)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		timer := time.AfterFunc(6*time.Second, func() { cmd.Process.Kill() })
		defer timer.Stop()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	})
	return sock
}

func (c *client) ask(q string) (string, error) {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := fmt.Fprintln(c, q); err != nil {
		return "", err
	}
	line, err := c.in.ReadString('\n')
	if err != nil {
		return "", err
	}
	return line[:len(line)-1], nil
}

type result struct {
	version    string
	pid        int
	seq, total uint64
}

func (c *client) query(q string) (result, error) {
	var r result
	line, err := c.ask(q)
	if err != nil {
		return r, err
	}
	_, err = fmt.Sscanf(line, "ok %s %d %d %d", &r.version, &r.pid, &r.seq, &r.total)
	if err != nil {
		return r, fmt.Errorf("%s: %q: %w", q, line, err)
	}
	return r, nil
}
func must(t *testing.T, c *client, q string) result {
	t.Helper()
	r, err := c.query(q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLive(t *testing.T) {
	sock := launch(t, "")
	c := connect(t, sock)
	admin := connect(t, sock)
	a := must(t, c, "add 4294967295")
	if a.version != "v1" || a.seq != 1 || a.total != 4294967295 {
		t.Fatal(a)
	}
	// Leave an unfinished request buffered on the original connection.
	if _, err := fmt.Fprint(c, "ad"); err != nil {
		t.Fatal(err)
	}
	b := must(t, admin, "swap v2")
	if b.version != "v2" || b.pid == a.pid || b.seq != a.seq || b.total != a.total {
		t.Fatal(a, b)
	}
	if syscall.Kill(a.pid, 0) != syscall.ESRCH {
		t.Fatal("old process still present")
	}
	d := must(t, c, "d 2")
	if d.pid != b.pid || d.seq != 2 || d.total != 4294967297 {
		t.Fatal(d)
	}
	e := must(t, c, "swap v1")
	if e.version != "v1" || e.pid == d.pid || e.seq != d.seq || e.total != d.total {
		t.Fatal(e)
	}
	t.Logf("v1 pid=%d -> v2 pid=%d -> v1 pid=%d, total=%d", a.pid, b.pid, e.pid, e.total)
	for _, q := range []string{"", "add -1", "add 18446744073709551616", "swap ./unknown", "status extra"} {
		if line, err := c.ask(q); err != nil || line != "error input" {
			t.Fatal(q, line, err)
		}
	}
	if must(t, c, "status") != e {
		t.Fatal("invalid input mutated state")
	}
	if r := must(t, c, "add 18446744073709551615"); r.total != 4294967296 || r.seq != 3 {
		t.Fatal(r)
	}
}

func TestReject(t *testing.T) {
	const good = `{"Version":"v2","Snapshot":{"Schema":1,"Sequence":1,"Total":91}}`
	for _, tc := range []struct{ name, script string }{
		{"missing", "missing"},
		{"crash", "exit 1"},
		{"malformed", "echo bad"},
		{"timeout", "read a; read b"},
		{"wrong_version", "read a; echo '" + strings.Replace(good, "v2", "v1", 1) + "'"},
		{"bad_schema", "read a; echo '" + strings.Replace(good, "Schema\":1", "Schema\":2", 1) + "'"},
		{"corrupt_export", "read a; echo '" + good + "'; read b; echo '" + strings.Replace(good, "91", "92", 1) + "'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := connect(t, launch(t, tc.script))
			before := must(t, c, "add 91")
			if line, err := c.ask("swap v2"); err != nil || line != "error rejected" {
				t.Fatal(line, err)
			}
			if after := must(t, c, "status"); after != before {
				t.Fatal(after)
			}
			if r := must(t, c, "add 7"); r.pid != before.pid || r.seq != 2 || r.total != 98 {
				t.Fatal(r)
			}
		})
	}
}

func TestActiveLoss(t *testing.T) {
	c := connect(t, launch(t, ""))
	pid := must(t, c, "add 5").pid
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"add 7", "status", "swap v2"} {
		if line, err := c.ask(q); err != nil || line != "error unavailable" {
			t.Fatal(line, err)
		}
	}
}

func TestConcurrent(t *testing.T) {
	const clients, perClient, swaps = 8, 250, 20
	sock := launch(t, "")
	admin := connect(t, sock)
	prev := must(t, admin, "status")
	type event struct {
		r   result
		n   uint64
		err error
	}
	events := make(chan event, clients*perClient)
	start := make(chan struct{})
	for i := 1; i <= clients; i++ {
		c := connect(t, sock)
		go func(n uint64) {
			<-start
			for j := 0; j < perClient; j++ {
				r, err := c.query(fmt.Sprintf("add %d", n))
				events <- event{r, n, err}
				if err != nil {
					return
				}
			}
		}(uint64(i))
	}
	close(start)
	// Check the complete ordered history, including every handoff boundary.
	history := make([]event, clients*perClient+1)
	boundaries := []result{prev}
	for i := 1; i < len(history); i++ {
		e := <-events
		if e.err != nil {
			t.Fatal(e.err)
		}
		if e.r.seq == 0 || e.r.seq >= uint64(len(history)) || history[e.r.seq].n != 0 {
			t.Fatal("bad sequence", e)
		}
		history[e.r.seq] = e
		if i%95 == 0 && len(boundaries) <= swaps {
			target := "v2"
			if prev.version == "v2" {
				target = "v1"
			}
			r := must(t, admin, "swap "+target)
			if r.pid == prev.pid || r.version != target || r.seq < prev.seq || r.seq < uint64(i) || r.seq >= uint64(len(history)) {
				t.Fatal(prev, r)
			}
			boundaries = append(boundaries, r)
			prev = r
		}
	}
	var sum uint64
	owner := boundaries[0]
	k := 1
	for i, e := range history[1:] {
		sum += e.n
		if e.r.total != sum || e.r.pid != owner.pid || e.r.version != owner.version {
			t.Fatal(i, e, owner, sum)
		}
		for k < len(boundaries) && boundaries[k].seq == uint64(i+1) {
			if boundaries[k].total != sum {
				t.Fatal(boundaries[k], sum)
			}
			owner = boundaries[k]
			k++
		}
	}
	final := must(t, admin, "status")
	if k != swaps+1 || final.seq != clients*perClient || final.total != sum || sum != 9000 || final.pid != owner.pid {
		t.Fatal(k, final)
	}
	t.Logf("%d persistent clients, %d adds, %d swaps, total %d", clients, final.seq, swaps, sum)
}

func TestQueuedRequests(t *testing.T) {
	c := connect(t, launch(t, ""))
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := fmt.Fprint(c, "add 7\nswap v2\nadd 12\nswap v1\nstatus\n"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []result{{"v1", 0, 1, 7}, {"v2", 0, 1, 7}, {"v2", 0, 2, 19}, {"v1", 0, 2, 19}, {"v1", 0, 2, 19}} {
		line, err := c.in.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		var got result
		var pid int
		if _, err = fmt.Sscanf(line, "ok %s %d %d %d", &got.version, &pid, &got.seq, &got.total); err != nil || got != expected || pid <= 0 {
			t.Fatal(line, err)
		}
	}
}
