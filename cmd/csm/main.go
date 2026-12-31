// csm owns the client connections. A worker owns the service state.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/freecomputation/theseus-csm/internal/wire"
)

type worker struct {
	cmd     *exec.Cmd
	version string
	send    *json.Encoder
	recv    *json.Decoder
}

func (w *worker) stop() {
	_ = w.cmd.Process.Kill()
	_ = w.cmd.Wait()
}

// Kill an unresponsive child to unblock either side of the pipe.
func (w *worker) call(r wire.Request) (wire.State, error) {
	timer := time.AfterFunc(3*time.Second, func() { _ = w.cmd.Process.Kill() })
	var reply wire.Reply
	err := w.send.Encode(r)
	if err == nil {
		err = w.recv.Decode(&reply)
	}
	if !timer.Stop() {
		return wire.State{}, errors.New("timeout")
	}
	if err != nil {
		return wire.State{}, err
	}
	if reply.Version != w.version || reply.Snapshot.Schema != 1 {
		return wire.State{}, errors.New("incompatible reply")
	}
	return reply.Snapshot, nil
}

func start(path, version string, state wire.State) (*worker, error) {
	cmd := exec.Command(path)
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
	w := &worker{cmd, version, json.NewEncoder(in), json.NewDecoder(out)}
	got, err := w.call(wire.Request{Op: "import", Snapshot: state})
	if err == nil && got == state {
		got, err = w.call(wire.Request{Op: "export"})
		if err == nil && got == state {
			return w, nil
		}
	}
	w.stop()
	if err == nil {
		err = errors.New("snapshot mismatch")
	}
	return nil, fmt.Errorf("failed state validation for %s: %w", version, err)
}

type supervisor struct {
	mu     sync.Mutex
	paths  map[string]string
	active *worker
	last   wire.State
}

// Every request and replacement takes the same lock. No mutation can
// intervene between the final export and the ownership change.
func (s *supervisor) dispatch(line string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		return "error unavailable"
	}
	fields := strings.Fields(line)
	r := wire.Request{Op: "export"}
	target := ""
	switch {
	case len(fields) == 1 && fields[0] == "status":
	case len(fields) == 2 && fields[0] == "add":
		n, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return "error input"
		}
		r.Op = "add"
		r.Input = n
	case len(fields) == 2 && fields[0] == "swap" && s.paths[fields[1]] != "":
		target = fields[1]
	default:
		return "error input"
	}

	got, err := s.active.call(r)
	expected := s.last
	if r.Op == "add" {
		expected.Sequence++
		expected.Total += r.Input
	}
	if err != nil || got != expected {
		// An interrupted mutation has an uncertain outcome. Never silently retry.
		s.active.stop()
		s.active = nil
		return "error unavailable"
	}
	s.last = got
	if target != "" {
		next, err := start(s.paths[target], target, got)
		if err != nil {
			log.Print(err)
			return "error rejected"
		}
		old := s.active
		s.active = next
		old.stop()
	}
	return fmt.Sprintf("ok %s %d %d %d", s.active.version, s.active.cmd.Process.Pid, got.Sequence, got.Total)
}

func (s *supervisor) serve(c net.Conn) {
	defer c.Close()
	scan := bufio.NewScanner(c)
	scan.Buffer(make([]byte, 256), 256)
	for scan.Scan() {
		if _, err := fmt.Fprintln(c, s.dispatch(scan.Text())); err != nil {
			return
		}
	}
}

func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: csm socket ./sequence-v1 ./sequence-v2")
	}
	socket := os.Args[1]
	dir, err := os.Stat(filepath.Dir(socket))
	if err != nil || !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		log.Fatal("use a private socket directory (0700)")
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()
	s := supervisor{paths: map[string]string{"v1": os.Args[2], "v2": os.Args[3]}, last: wire.State{Schema: 1}}
	s.active, err = start(s.paths["v1"], "v1", s.last)
	if err != nil {
		ln.Close()
		log.Fatal(err)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() { <-signals; ln.Close() }()
	for {
		c, err := ln.Accept()
		if err != nil {
			break
		}
		go s.serve(c)
	}
	s.mu.Lock()
	if s.active != nil {
		s.active.stop()
		s.active = nil
	}
	s.mu.Unlock()
}
