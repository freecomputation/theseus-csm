# theseus-csm

continuous systems machine is the operating system counterpart to
[theseus-ccm](https://github.com/freecomputation/theseus-ccm).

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
with unix sockets and /bin/sh. for two isolated linux guests on linux/amd64,
provide qemu-system-x86_64, timeout, a linux kernel with built-in initramfs,
serial console, devtmpfs and unix sockets, and static busybox with cpio,
mount, uname, sh and poweroff.

```sh
KERNEL=/path/to/vmlinuz BUSYBOX=/path/to/busybox sh tests/vm.sh
```

the runner builds a temporary initramfs and boots separate one- and
four-vcpu guests under tcg, without a disk or network adapter. it requires
an explicit pass from each guest. see [milestone 1 results](tests/results.md).
