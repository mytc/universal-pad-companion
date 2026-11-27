package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
)

func fileHash(p string) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil
	}
	return h.Sum(nil)
}

// installedDiffers: is the copy that starts automatically different from this program?
func installedDiffers() bool {
	me, err := os.Executable()
	if err != nil {
		return false
	}
	inst := installedPath()
	if inst == "" || inst == me {
		return false
	}
	a, b := fileHash(me), fileHash(inst)
	return a != nil && b != nil && !bytes.Equal(a, b)
}
