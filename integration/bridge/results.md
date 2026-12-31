# milestone 6 · linux and netbsd results

[trial log](cross.log) · [reproduction instructions](README.md)

on 2026-12-31, `make cross-kernel` passed with
[theseus-csm 4ad0b28](https://github.com/freecomputation/theseus-csm/commit/4ad0b283afd4fb22419f2a839d16e3ed0ddb5635)
and [theseus-ccm 2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc).
the runner used go 1.24.4, qemu 10.0.13 with tcg, linux
6.12.107+deb13-cloud-amd64 and netbsd 11.1 generic amd64.
the log begins at the first guest kernel banner.

| guest pair | vcpus per guest | commits | cross-kernel transfers | final ccm match |
| --- | ---: | ---: | ---: | ---: |
| damaged records | 1 | 0 | 0 | no execution expected |
| linux first | 1 | 6 | 5 | 136/136 bytes |
| netbsd first | 2 | 6 | 5 | 136/136 bytes |

the first commit establishes a source on each clean run. the next five
alternate between guests, giving five linux-to-netbsd and five
netbsd-to-linux transfers in total. each of the twelve commits included
a v1 to v2 user-space driver swap during the nvme write.

## continuity

both runs advanced the shared file cursor from 13 to 205 in six
32-byte writes. the controller checked all 256 file bytes including
the untouched prefix and suffix, mode 0640 and the pending pipe bytes
at every commit. the last turn emptied the pipe. the controller reread
the initial record and all six successors to check that history survived.

each guest pair completed the same 4,003-instruction calculation.
both final snapshots matched the continuous reference with sha256
`befc3695521865dfa11abb92ce3e08f4f8e02f72a3e587d4f26202472fa6e038`.

## negative tests

both systems rejected a changed checkpoint mirror, a flipped bit in
the saved pipe data and a partially occupied next slot. the controller
compared the full disk digest before boot and after teardown. it was
unchanged. clean trials rejected a grant to the wrong system, a wrong
digest and each replayed commit. the integration module passed ten
race-enabled test repetitions, go vet and a netbsd vet check of the worker.

an initial harness reused a ccm reference directory on the second run.
ccm refused to overwrite it. the recorded run uses independent directories
for both starting systems.

the workload cooperates in resource export and reconstruction. this
experiment uses two running kernels and one trusted controller. it
does not demonstrate transparent process migration, an in-place host
kernel replacement or uninterrupted execution.
