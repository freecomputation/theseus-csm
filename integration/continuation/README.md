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
