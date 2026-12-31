package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"testing"

	ccm "github.com/freecomputation/theseus-ccm"
	link "github.com/freecomputation/theseus-csm/integration"
)

func seed() []byte {
	b := make([]byte, size)
	copy(b, "CSMFILE1")
	binary.BigEndian.PutUint32(b[8:], 13)
	binary.BigEndian.PutUint32(b[12:], 0640)
	for i := 0; i < fileSize+width; i++ {
		b[header+i] = byte(i)
	}
	return b
}

func TestResources(t *testing.T) {
	dir := t.TempDir()
	image := seed()
	want := bytes.Clone(image[header : header+fileSize])
	for g := 0; g < rounds; g++ {
		next := sha256.Sum256(image)
		copy(want[13+g*width:], image[header+fileSize:header+fileSize+width])
		out, e := advance(dir, image, g, next)
		if e != nil {
			t.Fatal(e)
		}
		if g+1 == rounds {
			next = [width]byte{}
		}
		if !bytes.Equal(out[header:header+fileSize], want) || !bytes.Equal(out[header+fileSize:header+fileSize+width], next[:]) || binary.BigEndian.Uint32(out[8:]) != uint32(13+width*(g+1)) {
			t.Fatal("wrong resource state", g)
		}
		image = out
	}
	for _, i := range []int{0, 8, 12} {
		bad := seed()
		bad[i] ^= 1
		if _, e := advance(dir, bad, 0, [width]byte{}); e == nil {
			t.Fatal("accepted bad header", i)
		}
	}
}

func TestBinding(t *testing.T) {
	program, e := ccm.Decode([]byte{1, 0, 0, 42, 7, 0, 0, 0})
	if e != nil {
		t.Fatal(e)
	}
	s := program.Start([16]byte{3}).Snapshot()
	var p link.Page
	copy(p[:], "TCSM0001")
	p[224] = role
	h := sha256.Sum256(seed())
	copy(p[56:88], h[:])
	copy(p[88:], s[:])
	raw := bytes.Join([][]byte{p[:], p[:], seed()}, nil)
	if _, e := validate(program, raw, 0, p.Digest()); e != nil {
		t.Fatal(e)
	}
	for _, i := range []int{0, 88, 224, size + 88, 2*size + 8, 2*size + header, 2*size + header + fileSize} {
		bad := bytes.Clone(raw)
		bad[i] ^= 1
		if _, e := validate(program, bad, 0, p.Digest()); e == nil {
			t.Fatal("accepted corruption", i)
		}
	}
	if _, e := validate(program, raw[:len(raw)-1], 0, p.Digest()); e == nil {
		t.Fatal("accepted truncation")
	}
	if _, e := validate(program, raw, 1, p.Digest()); e == nil {
		t.Fatal("accepted different generation")
	}
}
