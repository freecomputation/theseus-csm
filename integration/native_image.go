package integration

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// The first MiB is reserved for the original block and ccm experiments.
const ImageOffset = 1 << 20
const imageLimit = 6 << 20

var ErrImage = errors.New("native image rejected")

type NativeImage struct {
	Source, Parent string
	Generation     uint64
	Files          map[string][]byte
}

func (n NativeImage) valid() bool {
	if n.Source == "" || len(n.Parent) != 64 || n.Generation == 0 {
		return false
	}
	for _, file := range []string{"images/inventory.img", "work/ready", "work/output", "work/started"} {
		if _, ok := n.Files[file]; !ok {
			return false
		}
	}
	for name := range n.Files {
		dir, base := path.Split(name)
		if (dir != "images/" && dir != "work/") || base == "" || strings.HasPrefix(base, ".") || strings.ContainsRune(name, 0) {
			return false
		}
	}
	return true
}

func (n NativeImage) Store(w io.WriterAt) (string, error) {
	if !n.valid() {
		return "", ErrImage
	}
	payload, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	if len(payload) > imageLimit-16 {
		return "", ErrImage
	}
	record := make([]byte, (16+len(payload)+511)&^511)
	copy(record, "TCSMIMG1")
	binary.BigEndian.PutUint64(record[8:], uint64(len(payload)))
	copy(record[16:], payload)
	if _, err = w.WriteAt(record, ImageOffset); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(record)), nil
}

// The receipt is held outside the guest. Validate before writing any files.
func LoadNative(r io.ReaderAt, receipt, source, parent string, generation uint64) (NativeImage, error) {
	var h [512]byte
	var n NativeImage
	if _, err := r.ReadAt(h[:], ImageOffset); err != nil {
		return n, err
	}
	size := binary.BigEndian.Uint64(h[8:16])
	if string(h[:8]) != "TCSMIMG1" || size == 0 || size > imageLimit-16 {
		return n, ErrImage
	}
	raw := make([]byte, (16+size+511)&^511)
	if _, err := r.ReadAt(raw, ImageOffset); err != nil {
		return n, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != receipt || json.Unmarshal(raw[16:16+size], &n) != nil ||
		!n.valid() || n.Source != source || n.Parent != parent || n.Generation != generation {
		return NativeImage{}, ErrImage
	}
	return n, nil
}
