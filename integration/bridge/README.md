# theseus-csm · milestone 6

move a computation with operating-system resources between running
linux and netbsd guests on amd64. use a shared disposable raw nvme
namespace and one trusted controller. each guest runs a native build
of the same cooperative worker.

## acceptance criteria

- start on each operating system and alternate through both directions.
- preserve a regular file's bytes and permissions, a shared cursor on
  duplicated descriptors, and the unread contents of a pipe.
- bind each resource image to the current theseus-ccm snapshot and
  previous record. independently verify every generation, the final
  byte stream and the continuous reference computation.
- reject damaged state, wrong grants and replay. swap user-space
  block drivers during publication on both systems.

this tests reconstruction of selected kernel resources at a cooperative
boundary. neither kernel interprets the other's process image. native
registers, pids, arbitrary syscalls and the host kernel are outside scope.
