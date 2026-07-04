# Merry-Go-Round sharding — Go translation notes

This package implements Merry-Go-Round sharding: deterministic, per-client
server traversal via linear walks on a torus.  The Python reference
implementation is in `torus.py`.  This README is a set of notes for the Go
translator.

---

## Algorithm summary

Each server address is hashed to a 32-bit integer, then decomposed into
coordinates `(c_0, c_1, ..., c_{d-1})` in a hyperrectangle with pairwise-coprime
side lengths `n_0, n_1, ..., n_{d-1}`.  Because the sides are pairwise coprime,
the torus `ℤ_{n_0} × ... × ℤ_{n_{d-1}}` is cyclic of order `N = ∏ nᵢ`, so a
linear walk with a step vector whose components are each coprime to their
respective side visits every point exactly once.

A client address is hashed to a *step vector* by the same decomposition, with
the constraint that each component `vᵢ` satisfies `gcd(vᵢ, nᵢ) = 1`.

The position of a server along a client's walk is recovered in O(d) time via
the Chinese Remainder Theorem — no search, no stored trajectory.

---

## Public API (suggested)

```go
package torus

type Ring struct { ... }

func New(sides []int64) (*Ring, error)   // validates pairwise coprimality
func (r *Ring) Add(addr string)
func (r *Ring) Remove(addr string)
func (r *Ring) Walk(clientID string) []string          // sorted by torus position
func (r *Ring) Position(addr, clientID string) (int64, bool)  // (pos, found)
```

Preset side-length slices to export as package-level vars:

```go
var (
    SidesTiny   = []int64{3, 5, 7}                 // N =       105
    SidesSmall  = []int64{5, 7, 11, 13}            // N =     5 005
    SidesMedium = []int64{7, 11, 13, 17, 19}       // N =   323 323
    SidesLarge  = []int64{11, 13, 17, 19, 23}      // N = 1 062 347
)
```

---

## Translation notes

### 1. Use `int64` throughout, not `int`

Intermediate CRT products reach `(N/mᵢ) * modinv * rᵢ`, which for
`SidesMedium` (N ≈ 323 k) stays well within int64, but will silently overflow
`int` on 32-bit platforms or if larger side sets are used.  Use `int64`
everywhere in the arithmetic core.

### 2. Use iterative extended GCD, not recursive

The Python version is recursive.  Prefer the iterative form in Go:

```go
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
```

### 3. Hash: blake2b, little-endian, 4-byte digest

The Python hash is:

```python
digest = hashlib.blake2b(s.encode(), digest_size=4).digest()
return int.from_bytes(digest, "little")
```

The exact Go equivalent is:

```go
import (
    "encoding/binary"
    "golang.org/x/crypto/blake2b"
)

func hash32(s string) int64 {
    h, _ := blake2b.New(4, nil)   // 4-byte digest, no key
    h.Write([]byte(s))
    return int64(binary.LittleEndian.Uint32(h.Sum(nil)))
}
```

Do **not** use `binary.BigEndian` or manual byte shifts — endianness must match
the Python reference exactly for cross-language interoperability.

### 4. The step-vector nudge loop needs a guard

When a hash component is 0 (or shares a factor with the side length for
non-prime sides), Python nudges `v` upward until `gcd(v, n) == 1`.  In Go:

```go
func toStep(v, n int64) int64 {
    if v == 0 {
        v = 1
    }
    for gcd(v, n) != 1 {
        v = (v + 1) % n
        if v == 0 {
            v = 1
        }
    }
    return v
}
```

For prime sides this loop executes at most once (only `v == 0` is bad).
For prime-power sides it always terminates because `φ(n) ≥ 1`, but add a
panic or returned error if somehow it spins beyond `n` iterations.

### 5. Add a `sync.RWMutex`

The intended use is a long-lived object mutated by gossip (Add/Remove) and
read by request handlers (Walk/Position) concurrently.  Go's `map` is not
safe for concurrent read+write:

```go
type Ring struct {
    mu      sync.RWMutex
    sides   []int64
    n       int64
    servers map[string]int64   // addr -> torus position
}
```

- `Add` / `Remove` → `r.mu.Lock()` / `r.mu.Unlock()`
- `Walk` / `Position` → `r.mu.RLock()` / `r.mu.RUnlock()`

### 6. Walk returns `[]string`, not an iterator

`Walk` must sort all S entries by torus position before returning, so there is
no benefit to laziness.  Return `[]string` directly.  If Go 1.23 range
functions (`iter.Seq[string]`) are desired that is fine, but do not use a
goroutine+channel just for this.

---

## Correctness test: known-good output

The following inputs and outputs are taken from a verified Python run and
should be used as table-driven tests to confirm that the hash and CRT
arithmetic are bit-for-bit identical across languages.

**Sides:** `[5, 7, 11, 13]`  — N = 5005

**Servers added** (in this order):
```
2001:db8::0000  through  2001:db8::0013   (20 servers, hex suffix)
```

**Expected Walk order:**

| client | walk (address suffix in hex, left = rank 0) |
|--------|---------------------------------------------|
| alice  | b 12 a 7 d 0 10 9 5 8 1 3 c 11 6 f 2 e 4 13 |
| bob    | b c e 8 9 3 5 13 a 2 10 0 1 f 7 4 11 d 6 12 |
| carol  | e 13 1 6 0 11 4 c 7 5 3 b 12 2 10 a 8 9 d f |

**Expected torus positions** (absolute, in [0, 5005)):

| addr suffix | alice | bob  | carol |
|-------------|-------|------|-------|
| 0           | 1720  | 2444 | 1375  |
| 1           | 2980  | 2969 |  780  |
| 2           | 4090  | 2359 | 3235  |
| 3           | 3201  | 1071 | 2626  |
| 4           | 4503  | 3115 | 2178  |
| 5           | 2381  | 1206 | 2616  |
| 6           | 3658  | 3895 | 1008  |
| 7           |  911  | 3096 | 2476  |
| 8           | 2745  | 1024 | 3890  |
| 9           | 2107  | 1068 | 4517  |
| a           |  851  | 1641 | 3696  |
| b           |  189  |  102 | 2809  |
| c           | 3626  |  116 | 2326  |
| d           | 1187  | 3783 | 4872  |
| e           | 4367  |  818 |  272  |
| f           | 3746  | 3026 | 4891  |
| 10          | 1884  | 2417 | 3379  |
| 11          | 3656  | 3346 | 1716  |
| 12          |  641  | 4056 | 2961  |
| 13          | 4989  | 1387 |  304  |

**After adding** `2001:db8::ffff`:

| client | torus pos | walk rank (of 21) |
|--------|-----------|-------------------|
| alice  | 4101      | 17                |
| bob    | 2876      | 12                |
| carol  | 4346      | 17                |
