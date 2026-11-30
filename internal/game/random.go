// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: AGPL-3.0-or-later

package game

import (
	"crypto/rand"
	"encoding/binary"
	mathrand "math/rand/v2"
	"sync"
)

// Rand is an injectable random source safe for concurrent use.
// Tests construct one with NewRand(seed) for deterministic rolls.
type Rand struct {
	mu  sync.Mutex
	rng *mathrand.Rand
}

// NewRand returns a deterministic random source seeded with seed.
func NewRand(seed uint64) *Rand {
	return &Rand{
		rng: mathrand.New(mathrand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
	}
}

// NewRandomRand returns an unpredictably seeded random source.
func NewRandomRand() *Rand {
	var b [16]byte
	_, _ = rand.Read(b[:])
	s1 := binary.LittleEndian.Uint64(b[:8])
	s2 := binary.LittleEndian.Uint64(b[8:])
	return &Rand{
		rng: mathrand.New(mathrand.NewPCG(s1, s2)),
	}
}

// Float64 returns a pseudo-random float in [0.0, 1.0).
func (r *Rand) Float64() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rng.Float64()
}

// NormFloat64 returns a normally distributed float with mean 0 and
// standard deviation 1.
func (r *Rand) NormFloat64() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rng.NormFloat64()
}

// IntN returns a pseudo-random int in [0, n).
func (r *Rand) IntN(n int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rng.IntN(n)
}
