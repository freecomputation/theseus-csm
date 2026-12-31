# milestone 2 · live virtual block driver handoff

tested netbsd at [b8217cd](https://github.com/freecomputation/theseus-csm/commit/b8217cdc1a688c40a879ad71a69234f57fb214d8)
and linux at [02a48b2](https://github.com/freecomputation/theseus-csm/commit/02a48b2d692b4d647e423f58db3d0193a46d1a01)
with go 1.24.4 and qemu 10.0.13 under tcg on amd64. only the linux test changed between these commits. the logs include
the milestone 1 regressions. candidate failures in those tests are deliberate.

## what moved

one logical block request was still outstanding when the supervisor
reaped its original driver. the successor resumed with the same handle,
logical offset, length, byte cursor, pending data and device counters.
the supervisor retained its endpoint and open backing file. a handoff
waits for a chunk to finish and pauses progress while validating the new
process. neither a kernel module nor a pending hardware command moved.

| guest | raw backing | partial transfer swaps | queued swaps | external swap | kernel nbd swaps |
| --- | --- | ---: | ---: | ---: | ---: |
| netbsd 11.1, 1 vcpu | /dev/rld0d | 20 | 8 | 1 | n/a |
| linux 6.12.117, 1 vcpu | /dev/nvme0n1 | 20 | 8 | 1 | 10 |
| linux 6.12.117, 4 vcpus | /dev/nvme0n1 | 20 | 8 | 1 | 10 |

the 107 successful driver changes exclude failed candidates and all service
tests. the transfer and kernel tests used a dedicated 8 mib qemu nvme
disk in each guest. the queue, external control and fault tests used
separate temporary files. [linux output](m2-linux.log) includes both
boots. the [netbsd excerpt](m2-netbsd.log) retains the kernel and disk
identification, test output and host check.

## checks

- after each non-final chunk of an 8192-byte write, compare the disk
  prefix with the payload and the remaining bytes with zeroes. on the
  matching read, check the accumulated prefix at every boundary. verify
  the exact byte counters and one flush. check the disk again on the
  host after the guest powers off.
- submit a stream containing 32 write/read pairs, one out-of-range read
  and a flush. require 66 replies with the original handles, in order,
  exactly one range error and no surplus bytes.
- pause the first of eight writers, swap from a separate goroutine,
  release the transfer and compare all eight regions with their inputs.
  mutate a returned status copy to check that it cannot change live data.
- reject missing and mismatched candidates mid-write. kill the active
  driver after one sector in a separate test. require the written prefix
  to remain visible, with no automatic replay or successful completion.
  reject malformed lengths, unaligned ranges, offset overflow and
  truncated frames without changing device state.
- on linux, repeat five attach and disconnect cycles per guest. keep one direct-i/o descriptor open across a 16 kib write
  and read. change the driver inside each kernel request. compare the
  full readback and underlying disk with the input, then verify the
  second region independently after shutdown.

the first linux trial attempted i/o when the kernel published a pid,
before it exposed the device capacity. it returned ENOSPC and teardown
stalled. the harness now waits for the expected sector count, opens the
direct-i/o descriptor after that point and closes the server end on
disconnect. a subsequent four-vcpu run reported EBUSY from the control
ioctl and a broken pipe. the harness now masks SIGURG and SIGCHLD only
on the thread running NBD_DO_IT and restores its original signal mask
afterward. this addresses a possible interruption of that blocking call.
the exact trigger was not independently traced. the linked logs are from the corrected run.

the portable tests passed ten shuffled runs and three consecutive runs under the go race
detector on the host. the detector covered the supervisor and tests.
driver executables were built normally. go vet passed. see the
[vm instructions](../README.md#verification) and [driver example](../block/README.md).
