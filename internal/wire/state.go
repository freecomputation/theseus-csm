// Package wire defines the portable state shared by both service versions.
package wire

type State struct {
	Schema   uint32
	Sequence uint64
	Total    uint64
}

type Request struct {
	Op       string
	Input    uint64
	Snapshot State
}

type Reply struct {
	Version  string
	Snapshot State
}
