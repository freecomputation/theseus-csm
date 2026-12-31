# milestone 5 · native process results

on 2026-12-31, `make native-switch` passed in both directions with
[theseus-csm 5a56886](https://github.com/freecomputation/theseus-csm/commit/5a5688669697b0bd87f6fcc590de69ec735e3a72)
and [theseus-ccm 2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc).
each trial used a separate disposable amd64 vm with debian cloud kernels,
qemu 10.0.13 under tcg, criu 4.1.1 and go 1.24.4.

| log | linux switch | vcpus | image bytes | switch to guest ready |
| --- | --- | ---: | ---: | ---: |
| [forward](forward.log) | 6.12.107 → 6.12.117 | 1 | 300,032 | 12.865 s |
| [reverse](reverse.log) | 6.12.117 → 6.12.107 | 2 | 300,032 | 19.257 s |

both guests changed boot id with zero machine resets and retained the
same qemu pid within each trial. times exclude checkpoint creation and
process restore. the full application pause was longer.

## observed state

- parent 5000 and child 5001 resumed with input and output offsets of
  1,234 bytes. the parent finished at input offset 8,192.
- fingerprints over 65,536 heap bytes and 4,096 stack bytes matched
  after incorporating a fresh challenge. the output digest matched
  all 8,192 input bytes followed by the 32 challenge bytes.
- the controller verified the image at ccm generation 1. both final
  snapshots after 4,003 instructions matched all 136 reference bytes.
  the common sha256 was
  `befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038`.

## rejection checks

the trials rejected switching with the native tree still active,
a stale parent at dump and restore, a wrong receipt, an old boot grant
and a duplicate restore. an earlier development run exposed a stale
epoch after kexec. passing the controller's next epoch allowed the new
guest to validate the same checkpoint without relaxing the stale check.

the integration tests also rejected altered and truncated records,
unbounded lengths, unsafe paths and incorrect source or generation.
five race-enabled test repetitions and go vet passed. the six block
regression tests passed three times.

see the [test procedure and limits](README.md) for the pause,
file staging and recovery assumptions.
