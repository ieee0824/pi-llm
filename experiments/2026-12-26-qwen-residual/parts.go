//go:build qwf

package main

type parts struct {
	Base, Position, Corrections, Matched, Spills int
}

func (p parts) bytes() int { return p.Base + p.Position + p.Corrections }
