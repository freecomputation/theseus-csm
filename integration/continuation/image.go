// Package continuation binds one cooperative native task to a ccm resource page.
package continuation

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
)

const Page = 4096
const Size = 3 * Page
const Manifest = 320
const End = 392

var ErrFrame = errors.New("invalid native continuation")

func valid(frame []byte, g int) bool {
	if len(frame) != Size || g < 0 || g > 6 || string(frame[:8]) != "CSMAMD01" {
		return false
	}
	field := func(off int) uint64 { return binary.LittleEndian.Uint64(frame[off : off+8]) }
	return field(8) == uint64(g) && field(16) == uint64(0x401100+256*g) && field(24) == 0x406ff0 && field(32) == 0x405000 && field(40) == 0x406ff8 && field(72) == uint64(g)
}

func Check(page, frame []byte, g int) error {
	if len(page) != Page || string(page[Manifest:328]) != "CSMTASK1" || !valid(frame, g) {
		return ErrFrame
	}
	sum := sha256.Sum256(frame)
	if !bytes.Equal(sum[:], page[328:360]) {
		return ErrFrame
	}
	return nil
}

// Pass the state over a regular file so the single fixed-width input read
// cannot be split by a pipe buffer boundary. Fds 3 and 4 are the task ABI.
func run(path, dir string, frame []byte, g, stop int) ([]byte, error) {
	input, e := os.CreateTemp(dir, "frame")
	if e != nil {
		return nil, e
	}
	defer os.Remove(input.Name())
	defer input.Close()
	if _, e = input.WriteAt(frame, 0); e != nil {
		return nil, e
	}
	file, e := os.CreateTemp(dir, "result")
	if e != nil {
		return nil, e
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, e = file.Write(frame[Page+128 : Page+128+8*g]); e != nil {
		return nil, e
	}
	r, w, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	_, e = w.Write(frame[Page+8*g : Page+8*stop])
	w.Close()
	if e != nil {
		return nil, e
	}
	cmd := exec.Command(path)
	if stop-g > 1 {
		cmd.Args = append(cmd.Args, "continuous")
	}
	cmd.Stdin = input
	cmd.ExtraFiles = []*os.File{r, file}
	out, e := cmd.Output()
	if e != nil {
		return nil, fmt.Errorf("native slice %d-%d: %w", g, stop, e)
	}
	if !valid(out, stop) {
		return nil, ErrFrame
	}
	pos, e := file.Seek(0, 1)
	if e != nil || pos != int64(stop*8) {
		return nil, ErrFrame
	}
	written, e := os.ReadFile(file.Name())
	if e != nil || !bytes.Equal(written, out[Page+128:Page+128+stop*8]) {
		return nil, ErrFrame
	}
	return out, nil
}

// Resume runs the unbroken reference on the starting system. Its expected
// final digest comes from the controller's model, never a guest checkpoint.
func Resume(path, dir string, old, next, frame []byte, g int) ([]byte, error) {
	if g < 0 || g >= 6 || len(next) != Page || Check(old, frame, g) != nil {
		return nil, ErrFrame
	}
	if g == 0 {
		full, e := run(path, dir, frame, 0, 6)
		if e != nil {
			return nil, e
		}
		sum := sha256.Sum256(full)
		if !bytes.Equal(sum[:], old[360:End]) {
			return nil, errors.New("continuous native mismatch")
		}
	}
	out, e := run(path, dir, frame, g, g+1)
	if e != nil {
		return nil, e
	}
	sum := sha256.Sum256(out)
	if g == 5 && !bytes.Equal(sum[:], old[360:End]) {
		return nil, errors.New("resumed native mismatch")
	}
	copy(next[Manifest:End], old[Manifest:End])
	copy(next[328:360], sum[:])
	return out, nil
}
