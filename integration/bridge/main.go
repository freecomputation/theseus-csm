package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	ccm "github.com/freecomputation/theseus-ccm"
	"github.com/freecomputation/theseus-csm/block"
	link "github.com/freecomputation/theseus-csm/integration"
	"github.com/freecomputation/theseus-csm/integration/continuation"
)

const size = link.PageSize

func offset(g int) uint64 { return uint64(g+1) << 20 }

var task string // set only by the native guest build

var wrong = errors.New("wrong owner")

func validate(program ccm.Program, raw []byte, g int, digest string) (link.Page, error) {
	var p link.Page
	if len(raw) != 3*size || g < 0 || g >= rounds {
		return p, invalid
	}
	copy(p[:], raw[:size])
	if p.Generation() != uint64(g) || p.Epoch() != uint64(g) {
		return p, link.ErrStale
	}
	if _, e := p.Restore(program, raw[size:2*size], raw[2*size:], digest); e != nil {
		return p, e
	}
	if p[224] != 1 && p[224] != 2 {
		return p, invalid
	}
	if (int(p[224])-1+g)%2 != role-1 {
		return p, wrong
	}
	return p, nil
}

func step(program ccm.Program, g int, digest string) (string, error) {
	f, e := os.OpenFile(disk, os.O_RDWR, 0)
	if e != nil {
		return "", e
	}
	defer f.Close()
	if e = refresh(f); e != nil {
		return "", e
	}
	d, e := block.Open(f, 8<<20, "/bin/driver-v1")
	if e != nil {
		return "", e
	}
	defer d.Close()
	length := 3 * size
	if task != "" {
		length += continuation.Size
	}
	read := func(i int) ([]byte, error) {
		return d.Do(block.Request{Op: block.Read, Offset: offset(i), Length: uint32(length)}, nil)
	}
	tail, e := read(g + 1)
	if e != nil {
		return "", e
	}
	if !bytes.Equal(tail, make([]byte, len(tail))) {
		return "", link.ErrStale
	}
	raw, e := read(g)
	if e != nil {
		return "", e
	}
	frame := raw[3*size:]
	raw = raw[:3*size]
	p, e := validate(program, raw, g, digest)
	if e != nil {
		return "", e
	}
	if task != "" {
		if e = continuation.Check(raw[2*size:], frame, g); e != nil {
			return "", e
		}
	} else if string(raw[2*size+320:2*size+328]) == "CSMTASK1" {
		return "", continuation.ErrFrame
	}
	budget := uint64(777)
	if g+1 == rounds {
		budget = 10000
	}
	q, e := p.Next(program, raw[size:2*size], raw[2*size:], digest, uint64(g+1), budget)
	if e != nil {
		return "", e
	}
	image, e := advance("/tmp", raw[2*size:], g, sha256.Sum256(q[88:224]))
	if e != nil {
		return "", e
	}
	if task != "" {
		frame, e = continuation.Resume(task, "/tmp", raw[2*size:], image, frame, g)
		if e != nil {
			return "", e
		}
	}
	sum := sha256.Sum256(image)
	copy(q[56:88], sum[:])
	data := make([]byte, length)
	copy(data, q[:])
	copy(data[size:], q[:])
	copy(data[2*size:], image)
	copy(data[3*size:], frame)
	var swap error
	swapped := false
	_, e = d.Do(block.Request{Op: block.Write, Offset: offset(g + 1), Length: uint32(length), Data: data}, func() {
		if !swapped {
			swapped = true
			swap = d.Swap("/bin/driver-v2", "v2")
		}
	})
	if e != nil {
		return "", e
	}
	if swap != nil {
		return "", swap
	}
	if !swapped {
		return "", errors.New("no driver swap")
	}
	if _, e = d.Do(block.Request{Op: block.Flush}, nil); e != nil {
		return "", e
	}
	return q.Digest(), nil
}

func main() {
	if os.Getenv("CSM_BRIDGE") != "isolated" {
		panic("guest only")
	}
	code, e := os.ReadFile("/program")
	if e != nil {
		panic(e)
	}
	program, e := ccm.Decode(code)
	if e != nil {
		panic(e)
	}
	fmt.Println("csm-ready", runtime.GOOS)
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			fmt.Println("csm-error syntax")
			continue
		}
		g, e := strconv.Atoi(fields[0])
		if e != nil || g < 0 || g >= rounds || len(fields[1]) != 64 {
			fmt.Println("csm-error grant")
			continue
		}
		result, e := step(program, g, fields[1])
		if e != nil {
			fmt.Println("csm-error", e)
		} else {
			fmt.Println("csm-commit", result)
		}
	}
}
