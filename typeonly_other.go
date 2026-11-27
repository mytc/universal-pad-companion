//go:build !linux

package main

func typeOnly(s string) error {
	in, err := newInput()
	if err != nil {
		return err
	}
	in.Text(s)
	return nil
}
