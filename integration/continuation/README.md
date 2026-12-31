# theseus-csm · milestone 7

carry a cooperative native amd64 task between linux and netbsd. represent
the continuation as a versioned register frame, a writable data mapping
and a private stack mapping. use the same task instructions on both
systems with native adapters for file and pipe operations.

## acceptance criteria

- resume at distinct native instruction addresses with live registers,
  stack locals and data spanning transfers in both directions.
- compare every exported byte to a separate model and the final result
  to a native run without intermediate checkpoints.
- exercise read, write, seek and a failed pipe seek on each system.
- bind each image to the active theseus-ccm generation, reject damaged
  images and disallow arbitrary entry points or stack addresses.

the scope is a single explicitly checkpointable task on the same isa.
a fresh local process hosts each resumed slice. the representation
does not import arbitrary binaries, kernel threads or opaque kernel state.

## reproduce

follow the [paired vm setup](../bridge/README.md#run). use an amd64
linux build host with gcc, gnu binutils and cmp. from the repository
root run

```sh
make continuation
```

the [build script](elf/build.sh) produces two freestanding static elf
files with a fixed text base of 0x401000. the netbsd file carries the
netbsd ident note. the build compares the first 2,144 bytes of text
through the end of the common task, including the resume and save code.
the adapters occupy the same addresses in both files. use trusted
builds in disposable guests only.

## continuation format

the [native code](elf/task.S) executes six slices. each slice consumes
one input word, updates three live accumulator registers, two stack
locals and a running total in the data mapping. it writes one output
word and checks the file position. a call at each yield site places
the actual next instruction address on the task stack. save pops it
into the frame and exports exactly 12,288 bytes.

| offset | bytes | meaning |
| ---: | ---: | --- |
| 0 | 8 | CSMAMD01 format identifier |
| 8 | 8 | completed slices |
| 16 | 16 | rip and rsp |
| 32 | 16 | rbx data base and rbp stack local address |
| 48 | 32 | r12, r13, r14 and r15 |
| 80 | 4016 | opaque padding carried unchanged |
| 4096 | 4096 | writable data at 0x405000 |
| 8192 | 4096 | private stack at 0x406000 |

words are little-endian. the initial pc is 0x401100. a slice advances
the saved pc by 256 bytes. 0x401700 marks completion and cannot resume.
the loader checks the generation, legal pc, stack pointer, data pointer
and frame pointer before entering the task. the platform executable
provides the code. the controller never supplies executable memory.
the first page lives at 0x404000. temporary loader and transport state
is private to each process.

## kernel interface

the [guest worker](image.go) supplies a local input pipe on descriptor
3 and a regular output file on descriptor 4. it repopulates the pipe
from the input stored in the data page and reconstructs the output
prefix and cursor from prior results. the task uses native system calls.

| operation | linux amd64 | netbsd amd64 |
| --- | --- | --- |
| read | 0 | 3 |
| write | 1 | 4 |
| seek current position | 8 | 199 with padding before offset |
| exit | 60 | 1 |

the seek adapter converts netbsd's carry flag and positive errno to
a negative result. each slice requires a pipe seek to return -29
(ESPIPE), an exact eight-byte read and write, and a regular-file seek
to return the expected cursor. short transfers abort the trial. the
worker checks the complete output file and its shared offset after exit.

## verification and limits

the [controller](../cross.py) supplies fresh random starting bytes.
an [independent model](../model.py) computes each expected register
frame, stack and data page. the starting guest also runs the task from
start to finish without intermediate exports or reloads. both that run
and the last migrated slice must match the model's final sha256. the
controller compares every actual image byte against its prediction.

each milestone 6 record gains three pages after its resource page.
bytes 320 through 391 of that resource page contain CSMTASK1, the
current image digest and the expected final digest. the ccm record
binds the resource page by digest. admission checks precede execution.
the worker submits the new image and ccm snapshot in the same driver
write. the controller verifies the write and its history. the same
[single-controller limitations](../bridge/README.md#limits) apply.

only registers live under this task's calling convention are preserved.
flags, floating-point state, tls, identity, signals, arbitrary mappings
and in-flight system calls are outside the format. fixed addresses and
a common amd64 instruction set are required. the two kernels stay up
and execution pauses at the yield sites.
