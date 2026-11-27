package main

import "fmt"

// dryInput prints what would happen instead of moving the mouse (--dry-run; handy for checks / support).
type dryInput struct{}

func (dryInput) Name() string            { return "dry run (prints events only)" }
func (dryInput) Move(dx, dy int)         { fmt.Printf("move %d %d\n", dx, dy) }
func (dryInput) Button(i int, down bool) { fmt.Printf("button %d %v\n", i, down) }
func (dryInput) Scroll(w, p int)         { fmt.Printf("scroll %d %d\n", w, p) }
func (dryInput) Key(u int, down bool)    { fmt.Printf("key 0x%x %v\n", u, down) }
func (dryInput) Consumer(u int)          { fmt.Printf("media 0x%x\n", u) }
func (dryInput) Text(s string)           { fmt.Printf("text %q\n", s) }
func (dryInput) Close()                  {}
