package integration

import (
	"encoding/binary"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestNativeImage(t *testing.T) {
	n := NativeImage{Source: "boot", Parent: strings.Repeat("1", 64), Generation: 7, Files: map[string][]byte{
		"images/inventory.img": {4, 8, 12}, "work/ready": {5}, "work/output": {6}, "work/started": {}}}
	f, err := os.CreateTemp(t.TempDir(), "nvme")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	receipt, err := n.Store(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := LoadNative(f, receipt, n.Source, n.Parent, n.Generation)
	if err != nil || !reflect.DeepEqual(got, n) {
		t.Fatal(got, err)
	}
	for _, test := range []struct {
		source, parent, receipt string
		gen                     uint64
	}{
		{"other", n.Parent, receipt, 7}, {n.Source, "unrelated", receipt, 7}, {n.Source, n.Parent, "bad", 7}, {n.Source, n.Parent, receipt, 8},
	} {
		if _, e := LoadNative(f, test.receipt, test.source, test.parent, test.gen); !errors.Is(e, ErrImage) {
			t.Fatal("accepted wrong binding", test)
		}
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int64{0, 8, 28, 250, 511} {
		if _, e := f.WriteAt([]byte{raw[ImageOffset+off] ^ 1}, ImageOffset+off); e != nil {
			t.Fatal(e)
		}
		if _, e := LoadNative(f, receipt, n.Source, n.Parent, n.Generation); e == nil {
			t.Fatal("accepted changed bytes", off)
		}
		if _, e := f.WriteAt(raw[ImageOffset+off:ImageOffset+off+1], ImageOffset+off); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := f.WriteAt(binary.BigEndian.AppendUint64(nil, ^uint64(0)), ImageOffset+8); e != nil {
		t.Fatal(e)
	}
	if _, e := LoadNative(f, receipt, n.Source, n.Parent, 7); !errors.Is(e, ErrImage) {
		t.Fatal("unbounded length")
	}
	if e := f.Truncate(ImageOffset + 27); e != nil {
		t.Fatal(e)
	}
	if _, e := LoadNative(f, receipt, n.Source, n.Parent, 7); e == nil {
		t.Fatal("accepted truncated image")
	}
	for _, path := range []string{"images/../probe", "work/..", "/work/output", "work/a/b", "work/", "tmp/data"} {
		n.Files[path] = []byte{1}
		if _, e := n.Store(f); !errors.Is(e, ErrImage) {
			t.Fatal("accepted path", path)
		}
		delete(n.Files, path)
	}
}
