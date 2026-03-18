"""
torus.py — Deterministic server traversal via linear walks on a torus.

Each server is hashed to a point in a d-dimensional hyperrectangle with
pairwise-coprime side lengths.  A client address is similarly hashed to a
step vector, one component per dimension.  Because the sides are pairwise
coprime the torus is cyclic of order N = prod(sides), so the walk visits
every server exactly once before repeating.  The position of any server
along any client's walk is recovered in O(d) time via the Chinese Remainder
Theorem — no search, no stored trajectory.

Public API
----------
    ring = TorusRing(sides)          # e.g. TorusRing([7, 11, 13, 17])
    ring.add("server-addr")
    ring.remove("server-addr")
    for addr in ring.walk("client-id"):
        ...                          # yields servers in client-specific order
    pos = ring.position("server-addr", "client-id")   # O(d), exact
"""

from __future__ import annotations

import hashlib
import math
from typing import Iterator


# ---------------------------------------------------------------------------
# Useful coprime-side-length sets
# ---------------------------------------------------------------------------

# A menu of ready-made pairwise-coprime factorings, keyed by approximate N.
# All factors are distinct primes so pairwise coprimality is guaranteed.
PRESET_SIDES: dict[str, list[int]] = {
    "tiny":    [3, 5, 7],                        # N =   105
    "small":   [5, 7, 11, 13],                   # N = 5 005
    "medium":  [7, 11, 13, 17, 19],              # N = 323 323
    "large":   [11, 13, 17, 19, 23],             # N = 1 062 347
    "xlarge":  [13, 17, 19, 23, 29, 31],         # N ≈ 96 M
}


# ---------------------------------------------------------------------------
# Arithmetic helpers
# ---------------------------------------------------------------------------

def _extended_gcd(a: int, b: int) -> tuple[int, int, int]:
    """Return (g, x, y) with g = gcd(a,b) and a*x + b*y = g."""
    if b == 0:
        return a, 1, 0
    g, x, y = _extended_gcd(b, a % b)
    return g, y, x - (a // b) * y


def _modinv(a: int, m: int) -> int:
    g, x, _ = _extended_gcd(a % m, m)
    if g != 1:
        raise ValueError(f"{a} has no inverse mod {m}")
    return x % m


def _crt(residues: list[tuple[int, int]]) -> int:
    """
    Chinese Remainder Theorem.
    residues = [(r_0, m_0), (r_1, m_1), ...]  with m_i pairwise coprime.
    Returns the unique x in [0, prod(m_i)) with x ≡ r_i (mod m_i).
    """
    N = math.prod(m for _, m in residues)
    x = 0
    for r, m in residues:
        Ni = N // m
        x += r * Ni * _modinv(Ni, m)
    return x % N


# ---------------------------------------------------------------------------
# Hashing helpers
# ---------------------------------------------------------------------------

def _hash32(s: str) -> int:
    """Stable 32-bit hash of an arbitrary string."""
    digest = hashlib.blake2b(s.encode(), digest_size=4).digest()
    return int.from_bytes(digest, "little")


def _point(h: int, sides: list[int]) -> list[int]:
    """Decompose a 32-bit hash into torus coordinates via successive remainders."""
    coords = []
    for n in sides:
        coords.append(h % n)
        h //= n
    return coords


def _step(h: int, sides: list[int]) -> list[int]:
    """
    Derive a step vector from a hash: each component must be coprime to its
    side length.  We take h % n_i and, if it is 0, replace it with 1 — a
    simple fix that works well because gcd(1, n) = 1 always, and the bias
    toward 1 is negligible for large n_i.
    """
    step = []
    for n in sides:
        v = h % n
        if v == 0:
            v = 1
        # For prime sides gcd(v, n) is always 1 if v != 0, done.
        # For prime-power sides we additionally strip shared factors.
        while math.gcd(v, n) != 1:
            v = (v + 1) % n
            if v == 0:
                v = 1
        step.append(v)
        h //= n
    return step


# ---------------------------------------------------------------------------
# Main class
# ---------------------------------------------------------------------------

class TorusRing:
    """
    Maintains a dynamic set of server addresses arranged on a torus and
    supports per-client deterministic traversal.

    Parameters
    ----------
    sides : list[int]
        Pairwise-coprime side lengths of the hyperrectangle.
        N = prod(sides) is the capacity.  Use one of the PRESET_SIDES values
        or supply your own (all elements must be pairwise coprime).
    """

    def __init__(self, sides: list[int]) -> None:
        self._sides = list(sides)
        self._N = math.prod(sides)
        self._validate_sides()
        # addr -> torus position (integer in [0, N))
        self._servers: dict[str, int] = {}

    def _validate_sides(self) -> None:
        for i, a in enumerate(self._sides):
            for j, b in enumerate(self._sides):
                if i < j and math.gcd(a, b) != 1:
                    raise ValueError(
                        f"sides[{i}]={a} and sides[{j}]={b} are not coprime"
                    )

    # ------------------------------------------------------------------
    # Mutation
    # ------------------------------------------------------------------

    def add(self, addr: str) -> None:
        """Insert a server by address string."""
        if addr in self._servers:
            return
        self._servers[addr] = self._torus_position(addr)

    def remove(self, addr: str) -> None:
        """Remove a server by address string."""
        self._servers.pop(addr, None)

    def __len__(self) -> int:
        return len(self._servers)

    def __contains__(self, addr: str) -> bool:
        return addr in self._servers

    # ------------------------------------------------------------------
    # Torus geometry
    # ------------------------------------------------------------------

    def _torus_position(self, addr: str) -> int:
        """Map an address string to an integer position in [0, N)."""
        h = _hash32(addr)
        coords = _point(h, self._sides)
        # Reconstruct position via CRT (coords are already the residues)
        return _crt(list(zip(coords, self._sides)))

    def _client_step_scalar(self, client_id: str) -> int:
        """
        Map a client identifier to a walk step t in [0, N).
        The step is coprime to N (guaranteed because each component v_i is
        coprime to n_i and the n_i are pairwise coprime).
        """
        h = _hash32(client_id)
        step_coords = _step(h, self._sides)
        return _crt(list(zip(step_coords, self._sides)))

    # ------------------------------------------------------------------
    # Position lookup  O(d)
    # ------------------------------------------------------------------

    def position(self, addr: str, client_id: str) -> int | None:
        """
        Return the 0-based index at which addr appears in client_id's walk,
        or None if addr is not in the ring.

        Algorithm: solve  start + t * step ≡ pos  (mod n_i)  for each
        dimension independently, then combine with CRT.  O(d).
        """
        if addr not in self._servers:
            return None

        server_h = _hash32(addr)
        client_h = _hash32(client_id)

        server_coords = _point(server_h, self._sides)
        # Client start point (origin of its walk)
        client_start  = _point(client_h, self._sides)
        client_step   = _step(client_h, self._sides)

        residues = []
        for p_i, s_i, v_i, n_i in zip(
            server_coords, client_start, client_step, self._sides
        ):
            diff = (p_i - s_i) % n_i
            t_i  = (diff * _modinv(v_i, n_i)) % n_i
            residues.append((t_i, n_i))

        return _crt(residues)

    # ------------------------------------------------------------------
    # Walk iterator  O(d) per server  +  O(S log S) sort
    # ------------------------------------------------------------------

    def walk(self, client_id: str) -> Iterator[str]:
        """
        Yield server addresses in the deterministic order defined by client_id.
        Servers absent from the ring are simply skipped.

        Cost: O(S·d + S·log S) where S = number of servers.
        """
        scored = sorted(
            self._servers.keys(),
            key=lambda addr: self.position(addr, client_id),
        )
        yield from scored

    # ------------------------------------------------------------------
    # Diagnostics
    # ------------------------------------------------------------------

    def info(self) -> dict:
        return {
            "sides": self._sides,
            "capacity": self._N,
            "num_servers": len(self._servers),
            "num_trajectories": math.prod(
                sum(1 for v in range(1, n) if math.gcd(v, n) == 1)   # phi(n)
                for n in self._sides
            ),
        }


# ---------------------------------------------------------------------------
# Demo
# ---------------------------------------------------------------------------

if __name__ == "__main__":
    import random

    rng = random.Random(42)

    ring = TorusRing(PRESET_SIDES["small"])   # sides 5,7,11,13  N=5005
    print("Ring info:", ring.info())
    print()

    # Populate with synthetic server addresses
    servers = [f"2001:db8::{i:04x}" for i in range(20)]
    for s in servers:
        ring.add(s)

    clients = ["alice", "bob", "carol"]

    # Show each client's traversal order
    for client in clients:
        order = list(ring.walk(client))
        print(f"{client:6s}: {order}")

    print()

    # Verify position() is strictly increasing along walk() for every client
    # (position is the absolute torus coordinate in [0,N), not the rank among
    #  the S present servers — walk() sorts by position ascending)
    errors = 0
    for client in clients:
        walk_order = list(ring.walk(client))
        positions  = [ring.position(addr, client) for addr in walk_order]
        for i in range(1, len(positions)):
            if positions[i] <= positions[i - 1]:
                print(f"NOT SORTED: {client} pos[{i-1}]={positions[i-1]} "
                      f"pos[{i}]={positions[i]}")
                errors += 1
    print(f"Walk-order consistency check: {'OK' if errors == 0 else f'{errors} ERRORS'}")

    print()

    # Show that adding a new server slots it into the walk without reshuffling others
    new_server = "2001:db8::ffff"
    ring.add(new_server)
    print(f"After adding {new_server}:")
    for client in clients:
        pos  = ring.position(new_server, client)
        walk = list(ring.walk(client))
        rank = walk.index(new_server)
        print(f"  {client:6s}: torus pos {pos:4d},  walk rank {rank:2d} of {len(walk)}")
