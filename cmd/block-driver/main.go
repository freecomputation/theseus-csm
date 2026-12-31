package main

import (
	"os"

	"github.com/freecomputation/theseus-csm/block"
)

var version = "v1"

func main() {
	disk := os.NewFile(3, "backing")
	if disk == nil {
		return
	}
	defer disk.Close()
	block.RunDriver(version, disk, os.Stdin, os.Stdout)
}
