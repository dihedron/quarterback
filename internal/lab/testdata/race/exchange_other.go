//go:build !linux

package main

import "os"

// exchange takes three steps here: for a moment there is nothing at a.
func exchange(a, b string) {
	_ = os.Rename(a, b+".away")
	_ = os.Rename(b, a)
	_ = os.Rename(b+".away", b)
}
