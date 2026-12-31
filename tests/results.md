# milestone 1 · live replacement trials

tested revision `9684f2c660e1ec87cba5034187270cc8a9206f0b` with go 1.24.4,
cgo disabled, and qemu 10.0.13 using software emulation. each guest runs
its own supervisor, service processes and clients. there is no migration
between machines. the logs below record guest observations, including
intentional failures injected by the test harness.

## what the tests establish

- **open connection** — send the first two bytes of a request, replace
  v1 with v2 from a second connection and complete the request on the
  original socket. check that the first pid has been reaped. cross the
  32-bit carry boundary and transfer back to v1. verify invalid commands
  leave the state unchanged and arithmetic wraps at 64 bits.
- **rejection** — try a missing executable, immediate exit, malformed
  output, stalled import, wrong version, wrong schema and a candidate
  that reports correct import but corrupt export. after each rejection
  require the original pid, sequence and total, then verify a new add.
- **active worker loss** — kill the current service. subsequent mutation,
  status and replacement requests must return unavailable.
- **concurrency** — eight persistent writers each issue 250 adds while a
  ninth connection requests 20 alternating replacements. reconstruct
  every reply in sequence order, reject gaps or duplicates and verify
  each running total and worker pid against the transfer boundaries.
  the expected total is 250 × (1 + 2 + 3 + 4 + 5 + 6 + 7 + 8) = 9000.
- **queued input** — send five commands in one write, including two
  replacements. require all five replies in order with their expected
  versions and state.

the supervisor serializes operations. these checks do not establish
zero latency, survival of a supervisor crash or exactly-once external i/o.
the suite uses a trusted service with no external side effects.

## guest evidence

[linux serial output](linux.log) · linux 6.12.117+deb13-cloud-amd64,
384 mib ram per guest. both guests passed the full suite, including the
two swaps with a partial request and two swaps in the queued-input test.

| vcpus | live service pids | concurrent adds | concurrent swaps | total |
| --- | --- | ---: | ---: | ---: |
| 1 | 143 → 148 → 152 | 2000 | 20 | 9000 |
| 4 | 170 → 177 → 183 | 2000 | 20 | 9000 |

the first test fixture used a directory that failed the supervisor's
private-directory check. the fixture now sets mode 0700 explicitly.
the logs are from the subsequent complete run.

[netbsd serial excerpt](netbsd.log) · netbsd 11.1 generic amd64,
one vcpu, 512 mib ram. the same suite passed with pids 164 → 192 → 196,
2000 concurrent adds, 20 concurrent swaps and total 9000. the excerpt
includes the kernel identification and all test output. the guest booted
a separate ffs root with tmpfs for /tmp and no network adapter.

to repeat on an existing netbsd amd64 vm, build from the repository root
on a go host and copy the resulting four files from bin into a private
directory in the guest.

```sh
export GOOS=netbsd GOARCH=amd64 CGO_ENABLED=0
make all
go test -c -o bin/check ./tests
```

from that directory inside the guest, run
`CSM_BIN="$PWD" ./check -test.v -test.timeout=240s`.
the linux initramfs script does not boot netbsd.
