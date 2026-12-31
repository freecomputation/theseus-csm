# theseus-csm · milestone 2

the target is a live user-space virtual block driver handoff. a stable
supervisor keeps the client endpoint and open backing store. the driver
owns the current transfer, including its request handle, progress, pending
write bytes or partial read result and cumulative device counters.

## acceptance criteria

- switch between distinct driver processes partway through both a write
  and a read. verify the same request finishes under its original handle.
- preserve queued traffic, device capacity, contents, progress and counters.
  inspect the backing store at the handoff and compare all final bytes.
- validate the candidate before transferring authority. reject an invalid
  candidate without discarding the active transfer. fail closed if the
  active process dies with uncertain pending work.
- run against a linux kernel block frontend and exercise the portable
  path in netbsd. keep the guest kernel and endpoint running throughout.

the replacement boundary is between chunks of one outstanding block
request. individual backing-store system calls must finish before handoff.

## run the portable experiment

from the repository root on linux or netbsd with go 1.22 or newer and make:

```sh
make
go test -count=1 -v ./tests -run '^TestBlock'
```

the default tests use temporary files. they do not need administrative
privileges. the two executables perform positional i/o on inherited fd 3.
v1 moves one 512-byte sector at a time. v2 batches up to two sectors.
both are built from the same source with different version settings.

the following example uses a new scratch file and changes drivers after
the first sector of one write. save it as a go program and run it from
the repository root after make.

```go
package main

import (
    "bytes"
    "fmt"
    "os"

    "github.com/freecomputation/theseus-csm/block"
)

func check(err error) {
    if err != nil { panic(err) }
}

func main() {
    f, err := os.CreateTemp("", "csm-disk-*")
    check(err)
    defer os.Remove(f.Name())
    defer f.Close()
    check(f.Truncate(8192))
    d, err := block.Open(f, 8192, "./bin/driver-v1")
    check(err)
    defer d.Close()
    data := bytes.Repeat([]byte{0x5a}, 4096)
    _, err = d.Do(block.Request{
        Op: block.Write, Handle: 7, Length: 4096, Data: data,
    }, func() {
        before := d.Status()
        if before.Version == "v1" {
            check(d.Swap("./bin/driver-v2", "v2"))
            fmt.Println("cursor", before.Done, "pid", before.PID, "->", d.Status().PID)
        }
    })
    check(err)
    got, err := d.Do(block.Request{Op: block.Read, Handle: 8, Length: 4096}, nil)
    check(err)
    if !bytes.Equal(got, data) { panic("read mismatch") }
    fmt.Println("completed", d.Status().Completed)
}
```

## ownership and limits

the supervisor serializes calls to Do. a second lock protects individual
driver exchanges, allowing Swap from another goroutine between steps.
a new driver must echo the complete imported state and independently
export it again. the old driver is then killed and reaped before the new
one receives a step. the supervisor checks reported progress and retains
a copy of each accepted state. no worker issues autonomous i/o.

Serve accepts the transmission phase of a preconnected network block
device (nbd) stream. it supports read, write, flush and disconnect with
512-byte alignment, up to 128 kib per transfer. the 64-bit request handle
is preserved across swaps. the endpoint holds later frames until the
current request completes. there is no network listener, negotiation,
trim, fua, multi-queue processing or untrusted driver isolation.

the backing file is opened by the caller. use only trusted executables
and an exclusive disposable backing store. candidates inherit a writable
descriptor even during validation. the protocol relies on cooperation.
a failed active exchange takes the device offline. a partial write may
already be visible and is never automatically replayed. there is no
guarantee of crash durability or zero stall. the supervisor, guest kernel,
kernel nbd frontend and underlying nvme driver stay in place. the transfer
of full snapshots on each step favors inspection over throughput.
