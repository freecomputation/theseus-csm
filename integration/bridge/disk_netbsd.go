package main

import "os"

const disk = "/dev/rld0d"
const role = 2

// The raw character device bypasses the block cache.
func refresh(*os.File) error { return nil }
