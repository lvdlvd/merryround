# Merry-Go-Round sharding

Deterministic, per-client server traversal: every client sees all servers in
its own fixed pseudo-random order, and the position of any server in any
client's order is computed in O(d) time with no search and no stored state.

```
go get github.com/lvdlvd/merryround
```

## The idea

Picture a merry-go-round with N seats. Every server is hashed to a fixed seat.
Every client is hashed to a starting seat *and* a personal stride, and rides
the merry-go-round by repeatedly jumping that stride. Because the stride is
coprime to N, the ride visits every seat exactly once before repeating — so
each client induces a total order over all servers, different per client, but
completely determined by the client's ID.

This gives you rendezvous-hashing-like properties with an extra one: not just
"which server is first for this client", but the client's entire failover
sequence, and the ability to ask "at what rank does server X appear in client
Y's sequence" in constant time per dimension.

Concretely, the seats form a d-dimensional torus `ℤ_{n₀} × … × ℤ_{n_{d-1}}`
with pairwise-coprime side lengths, which is cyclic of order `N = ∏ nᵢ`.
Hashes are decomposed into per-dimension coordinates; a client's stride is
made coprime to each side. The rank of a server along a client's walk is
recovered with the Chinese Remainder Theorem.

## API

```go
import "github.com/lvdlvd/merryround"

r, err := merryround.New(merryround.SidesSmall) // validates pairwise coprimality

r.Add("2001:db8::1")    // hash server onto its seat; no-op if present
r.Remove("2001:db8::1") // no-op if absent

// All servers in this client's deterministic order (rank 0 first).
order := r.Walk("client-42")

// Rank of one server in one client's order, without materializing the walk.
pos, ok := r.Position("2001:db8::1", "client-42")
```

`Ring` is safe for concurrent use: `Add`/`Remove` (e.g. driven by gossip) may
race with `Walk`/`Position` in request handlers.

Preset side lengths (all distinct primes, hence pairwise coprime):

| preset        | sides              | N (seats) |
|---------------|--------------------|-----------|
| `SidesTiny`   | 3, 5, 7            | 105       |
| `SidesSmall`  | 5, 7, 11, 13       | 5 005     |
| `SidesMedium` | 7, 11, 13, 17, 19  | 323 323   |
| `SidesLarge`  | 11, 13, 17, 19, 23 | 1 062 347 |

Any custom sides work as long as they are pairwise coprime; `New` returns a
`*NotCoprimeError` otherwise.

## Cross-language determinism

Identifiers are hashed with BLAKE2b (4-byte digest, little-endian), so walks
are reproducible across languages and machines. A Python reference
implementation lives in [py/](py/), and the Go tests pin the walk orders and
positions to known-good values from the Python run — the two implementations
agree bit for bit.
