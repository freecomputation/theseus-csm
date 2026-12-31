package main

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"syscall"

	link "github.com/freecomputation/theseus-csm/integration"
)

const rounds = 6
const width = 32
const fileSize = 256
const header = 16

var invalid = errors.New("invalid resource image")

// The fixture has one file description with two aliases and one FIFO.
// Its sole writer knows exactly how many bytes are pending at quiescence.
func advance(dir string, image []byte, generation int, next [width]byte) ([]byte, error) {
	if len(image) != link.PageSize || generation < 0 || generation >= rounds || string(image[:8]) != "CSMFILE1" {
		return nil, invalid
	}
	pos := int(binary.BigEndian.Uint32(image[8:12]))
	mode := os.FileMode(binary.BigEndian.Uint32(image[12:16]))
	if pos != 13+width*generation || mode != 0640 {
		return nil, invalid
	}
	f, e := os.CreateTemp(dir, "resource")
	if e != nil {
		return nil, e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(image[header : header+fileSize]); e != nil {
		return nil, e
	}
	if e = f.Chmod(mode); e != nil {
		return nil, e
	}
	if _, e = f.Seek(int64(pos), io.SeekStart); e != nil {
		return nil, e
	}
	fd, e := syscall.Dup(int(f.Fd()))
	if e != nil {
		return nil, e
	}
	alias := os.NewFile(uintptr(fd), "alias")
	defer alias.Close()
	r, w, e := os.Pipe()
	if e != nil {
		return nil, e
	}
	defer r.Close()
	defer w.Close()
	pending := image[header+fileSize : header+fileSize+width]
	if _, e = w.Write(pending); e != nil {
		return nil, e
	}
	if n, e := io.CopyN(alias, r, width); e != nil || n != width {
		return nil, invalid
	}
	cursor, e := f.Seek(0, io.SeekCurrent)
	if e != nil || cursor != int64(pos+width) {
		return nil, invalid
	}
	info, e := f.Stat()
	if e != nil || info.Mode().Perm() != mode || info.Size() != fileSize {
		return nil, invalid
	}
	out := make([]byte, link.PageSize)
	copy(out, image[:8])
	binary.BigEndian.PutUint32(out[8:12], uint32(cursor))
	binary.BigEndian.PutUint32(out[12:16], uint32(info.Mode().Perm()))
	if _, e = f.ReadAt(out[header:header+fileSize], 0); e != nil {
		return nil, e
	}
	if generation+1 < rounds {
		if _, e = w.Write(next[:]); e != nil {
			return nil, e
		}
	}
	if e = w.Close(); e != nil {
		return nil, e
	}
	// Drain only after closing the sole writer, so EOF bounds the capture.
	queue, e := io.ReadAll(io.LimitReader(r, width+1))
	if e != nil || (generation+1 < rounds && len(queue) != width) || (generation+1 == rounds && len(queue) != 0) {
		return nil, invalid
	}
	copy(out[header+fileSize:], queue)
	return out, nil
}
