// Package merryround implements Merry-Go-Round sharding: deterministic,
// per-client server traversal via linear walks on a d-dimensional torus
// with pairwise-coprime side lengths.
package merryround

import (
	"encoding/binary"
	"sort"
	"sync"

	"golang.org/x/crypto/blake2b"
)

// Preset side-length slices (all distinct primes ⇒ pairwise coprime).
var (
	SidesTiny   = []int64{3, 5, 7}            // N =       105
	SidesSmall  = []int64{5, 7, 11, 13}       // N =     5 005
	SidesMedium = []int64{7, 11, 13, 17, 19}  // N =   323 323
	SidesLarge  = []int64{11, 13, 17, 19, 23} // N = 1 062 347
)

// Ring maintains a dynamic set of server addresses arranged on the
// merry-go-round and supports per-client deterministic traversal.
type Ring struct {
	mu      sync.RWMutex
	sides   []int64
	n       int64
	servers map[string]int64 // addr -> merry-go-round position
}

// New creates a Ring with the given pairwise-coprime side lengths.
func New(sides []int64) (*Ring, error) {
	s := make([]int64, len(sides))
	copy(s, sides)

	for i := 0; i < len(s); i++ {
		for j := i + 1; j < len(s); j++ {
			if gcd(s[i], s[j]) != 1 {
				return nil, &NotCoprimeError{I: i, A: s[i], J: j, B: s[j]}
			}
		}
	}

	n := int64(1)
	for _, si := range s {
		n *= si
	}

	return &Ring{
		sides:   s,
		n:       n,
		servers: make(map[string]int64),
	}, nil
}

// Add inserts a server by address string. No-op if already present.
func (r *Ring) Add(addr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.servers[addr]; ok {
		return
	}
	r.servers[addr] = merryRoundPosition(addr, r.sides)
}

// Remove deletes a server by address string. No-op if absent.
func (r *Ring) Remove(addr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.servers, addr)
}

// Walk returns all server addresses sorted by their merry-go-round position
// relative to the given client ID.
func (r *Ring) Walk(clientID string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	type entry struct {
		addr string
		pos  int64
	}

	clientH := hash32(clientID)
	clientStart := point(clientH, r.sides)
	clientStep := step(clientH, r.sides)

	entries := make([]entry, 0, len(r.servers))
	for addr := range r.servers {
		pos := walkPosition(addr, clientStart, clientStep, r.sides, r.n)
		entries = append(entries, entry{addr, pos})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].pos < entries[j].pos
	})

	result := make([]string, len(entries))
	for i, e := range entries {
		result[i] = e.addr
	}
	return result
}

// Position returns the 0-based index at which addr appears in clientID's walk.
// The second return value is false if addr is not in the ring.
func (r *Ring) Position(addr, clientID string) (int64, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if _, ok := r.servers[addr]; !ok {
		return 0, false
	}

	clientH := hash32(clientID)
	clientStart := point(clientH, r.sides)
	clientStep := step(clientH, r.sides)

	return walkPosition(addr, clientStart, clientStep, r.sides, r.n), true
}

// ---------- internal arithmetic ----------

func gcd(a, b int64) int64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func extendedGCD(a, b int64) (g, x, y int64) {
	x, y = 1, 0
	x1, y1 := int64(0), int64(1)
	for b != 0 {
		q := a / b
		a, b = b, a-q*b
		x, x1 = x1, x-q*x1
		y, y1 = y1, y-q*y1
	}
	return a, x, y
}

func modinv(a, m int64) int64 {
	_, x, _ := extendedGCD(((a%m)+m)%m, m)
	return ((x % m) + m) % m
}

func crt(residues []struct{ r, m int64 }) int64 {
	N := int64(1)
	for _, rm := range residues {
		N *= rm.m
	}
	x := int64(0)
	for _, rm := range residues {
		Ni := N / rm.m
		x += rm.r * Ni * modinv(Ni, rm.m)
	}
	return ((x % N) + N) % N
}

// ---------- hashing ----------

func hash32(s string) int64 {
	h, _ := blake2b.New(4, nil)
	h.Write([]byte(s))
	return int64(binary.LittleEndian.Uint32(h.Sum(nil)))
}

func point(h int64, sides []int64) []int64 {
	coords := make([]int64, len(sides))
	for i, n := range sides {
		coords[i] = h % n
		h /= n
	}
	return coords
}

func step(h int64, sides []int64) []int64 {
	st := make([]int64, len(sides))
	for i, n := range sides {
		v := h % n
		if v == 0 {
			v = 1
		}
		for gcd(v, n) != 1 {
			v = (v + 1) % n
			if v == 0 {
				v = 1
			}
		}
		st[i] = v
		h /= n
	}
	return st
}

func merryRoundPosition(addr string, sides []int64) int64 {
	h := hash32(addr)
	coords := point(h, sides)
	residues := make([]struct{ r, m int64 }, len(sides))
	for i, n := range sides {
		residues[i] = struct{ r, m int64 }{coords[i], n}
	}
	return crt(residues)
}

func walkPosition(addr string, clientStart, clientStep, sides []int64, N int64) int64 {
	serverH := hash32(addr)
	serverCoords := point(serverH, sides)

	residues := make([]struct{ r, m int64 }, len(sides))
	for i, n := range sides {
		diff := ((serverCoords[i]-clientStart[i])%n + n) % n
		ti := (diff * modinv(clientStep[i], n)) % n
		residues[i] = struct{ r, m int64 }{ti, n}
	}
	return crt(residues)
}

// NotCoprimeError is returned by New when side lengths are not pairwise coprime.
type NotCoprimeError struct {
	I int
	A int64
	J int
	B int64
}

func (e *NotCoprimeError) Error() string {
	return "sides are not pairwise coprime"
}
