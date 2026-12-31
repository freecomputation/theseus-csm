// sequence is a private, single-owner service. Only the supervisor sees its pipes.
package main

import (
	"encoding/json"
	"math/bits"
	"os"

	"github.com/freecomputation/theseus-csm/internal/wire"
)

var version = "v1"

// v2 stores the counter as two words and propagates carry explicitly.
type counter struct {
	whole     uint64
	low, high uint32
}

func (c *counter) add(n uint64) {
	if version == "v1" {
		c.whole += n
		return
	}
	lo, carry := bits.Add32(c.low, uint32(n), 0)
	c.low = lo
	c.high, _ = bits.Add32(c.high, uint32(n>>32), carry)
}
func (c counter) value() uint64 {
	if version == "v1" {
		return c.whole
	}
	return uint64(c.high)<<32 | uint64(c.low)
}

func main() {
	if version != "v1" && version != "v2" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	var c counter
	var seq uint64
	ready := false
	for {
		var r wire.Request
		if in.Decode(&r) != nil {
			return
		}
		if !ready {
			if r.Op != "import" || r.Snapshot.Schema != 1 {
				return
			}
			seq = r.Snapshot.Sequence
			c.add(r.Snapshot.Total)
			ready = true
		} else {
			switch r.Op {
			case "add":
				c.add(r.Input)
				seq++
			case "export":
			default:
				return
			}
		}
		if out.Encode(wire.Reply{Version: version, Snapshot: wire.State{Schema: 1, Sequence: seq, Total: c.value()}}) != nil {
			return
		}
	}
}
