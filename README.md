# theseus-csm

continuous systems machine is the operating system counterpart to
[theseus-ccm](https://github.com/freecomputation/theseus-ccm).

[![A computation can outlive the kernel that started it.](downloads/theseus-csm-quote.png)](downloads/theseus-csm-quote.png)

[download the quote card (png)](https://freecomputation.org/downloads/theseus-csm-quote.png)

theseus-ccm preserves computational state. theseus-csm carries the
execution state and operating-system resources needed to resume it.
we tested two distinct cases. a linux guest changed kernel versions
and reconstructed a process tree. a cooperative native amd64 task
moved between running linux and netbsd guests. both experiments
paused execution and compared the result with a continuous reference.

## milestone 7 · native execution across linux and netbsd

[run the experiment](integration/continuation/README.md) · [results and logs](integration/continuation/results.md)

`make continuation` transfers a native instruction pointer, live
registers, a data page and a private stack at defined yield sites.
the task uses local system calls on each kernel. the controller
compares every exported byte with an independent model and checks
the final state against native execution without intermediate saves.
each slice runs in a fresh process on the receiving guest.

## milestone 6 · linux and netbsd resource handoff

[run the experiment](integration/bridge/README.md) · [results and log](integration/bridge/results.md)

`make cross-kernel` alternates a theseus-ccm workload between two
running amd64 guests. each worker reconstructs a file, duplicated
descriptors with a shared cursor and a pipe containing unread bytes.
the controller checks every generation against a separate calculation.
the two kernels remain running and the workload pauses at each transfer.

## milestone 5 · native process checkpoint and restore

[run the experiment](integration/native/README.md) · [results and logs](integration/native/results.md)

`make native-switch` uses criu to checkpoint a native c parent and
busybox cat child before a guest kernel change. the successor validates
the source boot and theseus-ccm generation before restoring the tree.
the test checks private memory fingerprints, process ids, file offsets
and pipe output across a pause in execution.

## milestone 4 · in-place guest kernel replacement

[results and serial logs](integration/kernel-results.md)

[the kernel experiment](integration/kernel.md) uses linux kexec inside
a disposable vm. in direct mode, the successor restores ccm from the same
attached shared memory and nvme disk. in rolling mode, a peer advances
ccm during the primary guest's kernel change. both modes compare the
complete final checkpoint with a separate continuous ccm run.

use `make kernel-switch` with two distinct kernel images and the
[ccm checkout](integration/README.md#run). the guest userspace restarts.
the host kernel and qemu process remain running.

## milestone 3 · memory and device ownership between kernels

[trial results and logs](integration/results.md)

[the integration experiment](integration/README.md) moves an ivshmem
region and virtual nvme disk between two live linux kernel instances.
each guest executes the actual theseus-ccm evaluator and switches the
milestone 2 driver during checkpoint publication. the controller compares
every accepted generation with a separately paced reference and every
final checkpoint with a continuous run.

run `make integration-test` for the record tests or `make handoff` for both
vm trials after following the [setup instructions](integration/README.md#run).
this uses one trusted host controller. it does not replace the host kernel
or use replicated ccm ownership.

## milestone 2 · live virtual block driver replacement

[block](block/README.md) switches a user-space driver during a single
outstanding read or write. the replacement inherits the same open backing
store and resumes at the next sector with the original request handle.
the linux test uses direct i/o through /dev/nbd0. the netbsd test drives
the same portable implementation against a virtual nvme disk. guest
kernels and their underlying drivers stay loaded.

[verification results and guest logs](tests/milestone-2.md) · [run the example](block/README.md#run-the-portable-experiment)

## milestone 1 · live service replacement

verified on netbsd 11.1 and linux amd64 in three qemu guests. [test results and logs](tests/results.md)

theseus-csm replaces a running sequence service with a different executable while clients
remain connected. a supervisor owns the local socket and pauses dispatch
between requests. the old service exports its counter and request sequence.
the new service must import and report the same state before it receives
traffic. if validation fails, dispatch resumes on the original process.

success requires a changed service pid, an unchanged client connection,
no gaps or duplicates under concurrent load and a tested rejection path.
the supervisor and kernel remain running throughout the experiment.

## run locally

use go 1.22 or newer, make and a unix system with local sockets. no root
privileges, network listener, external packages or etcd cluster are needed.
from the repository root, run this example with python 3 as the client.

```sh
make
d=$(mktemp -d)
./bin/csm "$d/service" ./bin/sequence-v1 ./bin/sequence-v2 &
pid=$!
python3 - "$d/service" <<'PY'
import socket, sys, time
with socket.socket(socket.AF_UNIX) as client:
    client.settimeout(10)
    for attempt in range(100):
        try:
            client.connect(sys.argv[1])
            break
        except (FileNotFoundError, ConnectionRefusedError):
            time.sleep(0.02)
    else:
        raise RuntimeError("supervisor did not start")
    with client.makefile("rb") as replies:
        for command in ("add 4294967295", "swap v2", "add 2", "swap v1", "status"):
            client.sendall((command + "\n").encode())
            print(command, "=>", replies.readline().decode().strip())
PY
kill "$pid"
wait "$pid"
rmdir "$d"
```

each reply is `ok <version> <worker-pid> <sequence> <total>`. the pid
changes on replacement. the sequence advances only on add. the example
crosses a 32-bit carry boundary and ends at sequence 2, total 4294967297.
both fields use unsigned 64-bit arithmetic modulo 2^64.

## how replacement works

1. the supervisor owns the unix listener, accepted connections and input
   buffers. one lock orders all requests, including swaps. clients can
   queue work during the pause.
2. the active process exports schema 1, sequence and total over a private
   json pipe. the supervisor checks these against its last accepted state.
3. a new executable imports the snapshot. v1 uses a single 64-bit word.
   v2 stores two 32-bit words with explicit carry. the candidate must
   report the expected version and state on import and a second export.
4. on success the supervisor switches the active process, kills and reaps
   the old one, then resumes dispatch. on rejection it discards the
   candidate and retains the old process. each pipe exchange has a
   three-second watchdog.

## limits

this is a cooperative in-memory service. use trusted binaries in a trusted
directory and a private socket directory (0700). anyone with socket access
can request a swap between the configured executables. only use short
newline-delimited requests (under 256 bytes). a swap pauses responses.
there is no durable storage, automatic crash recovery or general process
migration. an active worker failure or invalid active reply stops dispatch
with `error unavailable`. a lost reply does not mean an add was rolled back.
restarting the supervisor resets the state and drops all connections.
no kernel, device or supervisor is replaced in this milestone.

## verification

`make test` builds both versions and runs the integration suite on a host
with unix sockets and /bin/sh. [milestone 1 results](tests/results.md)
record the original service-only trials. both vm runners now include the
block suite and create a separate disposable 8 mib qemu nvme disk.
they need qemu-system-x86_64 with tcg, timeout, truncate and python 3.
the host checks the disk image after guest shutdown. no physical disk
or host nbd device is used.

### linux amd64

run on linux amd64 with a kernel that includes serial console, initramfs,
sysfs, devtmpfs, unix sockets and nvme. supply its matching standalone
nbd module (.ko or .ko.xz, with xz installed for the latter) and static
busybox with cpio, mount, insmod, uname, sh and poweroff. the runner
boots separate one- and four-vcpu guests.

```sh
KERNEL=/path/to/vmlinuz BUSYBOX=/path/to/busybox \
NBD_MODULE=/path/to/nbd.ko.xz sh tests/vm.sh
```

### netbsd amd64

the netbsd 11.1 runner needs an extracted base set, nbmakefs and a boot
iso with a generic kernel at /netbsd. the tested grub bios iso uses
this embedded configuration with serial, bsd and iso9660 support:

```
serial --unit=0 --speed=115200
terminal_input serial
terminal_output serial
knetbsd --serial=com0,115200 --root=sd0a (cd)/netbsd
boot
```

```sh
BASE=/path/to/extracted-base BOOT_ISO=/path/to/boot.iso \
MAKEFS=/path/to/nbmakefs sh tests/netbsd-vm.sh
```

keep CSM_TEST_DISK and CSM_TEST_INIT unset outside the disposable guests.
the vm tests write to a marked scratch disk. ordinary local tests use
temporary files.
