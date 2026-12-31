# milestone 7 · native execution results

[native log](native.log) · [milestone 6 regression](regression.log) · [method](README.md)

tested [theseus-csm 2f822d8](https://github.com/freecomputation/theseus-csm/commit/2f822d804f924114a23108a4e58e383ba81d2a82)
with [theseus-ccm 2dc33dc](https://github.com/freecomputation/theseus-ccm/commit/2dc33dcafc5490cfc5d97103c14cbfd59b27dddc)
on 2026-12-31. both make targets used qemu 10.0.13 with tcg,
go 1.24.4, linux 6.12.107+deb13-cloud-amd64 and netbsd 11.1
generic amd64. logs begin with the first guest kernel banner.

## native trials

| starting guest | vcpus each | handoffs | image comparisons | final native match | final ccm match |
| --- | ---: | ---: | ---: | --- | --- |
| linux | 1 | 5 | 6 | yes | 136/136 bytes |
| netbsd | 2 | 5 | 6 | yes | 136/136 bytes |

each starting system ran an uninterrupted native reference before
the first slice. the six slices alternated between the two guests.
the initial instruction address was 0x401100. each checkpoint captured
the return address at the next yield boundary, ending at 0x401700.
the receiving system used its own syscall adapters. each slice
exercised a pipe read, a file write, a successful file seek and a
rejected pipe seek. the output file reached 48 bytes.

all twelve 12,288-byte images matched the independent model in full.
the two trials used different random inputs. within each trial, the
uninterrupted and resumed native images matched the same expected
sha256. the separate ccm calculation completed 4,003 instructions.
the controller also checked the milestone 6 resources, swapped drivers
during each write and reread every journal entry.

## rejection and regression checks

a separate pair rejected an invalid instruction address on linux,
an invalid stack pointer on netbsd and a data-page mutation on linux.
the two bad addresses had matching digests. the complete disk digest
was unchanged after the negative tests. clean trials rejected wrong
owners, wrong parent digests and duplicate commands.

the original cross-kernel target passed again without the native
extension. the integration module passed ten race-enabled runs and
go vet. the guest bridge and continuation packages also passed
netbsd cross-target vet.

these are checkpointed transfers of a purpose-built native task.
the two kernels remained running. the worker reconstructed selected
state in a fresh process at every turn. this does not show transparent
migration of arbitrary programs or uninterrupted execution.
