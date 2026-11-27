//go:build linux

package main

// typeOnly types text without creating the virtual mouse (no administrator rights needed).
func typeOnly(s string) error { return typer.Type(s) }
