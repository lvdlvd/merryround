package merryround

import (
	"fmt"
	"testing"
)

func servers20() []string {
	s := make([]string, 20)
	for i := 0; i < 20; i++ {
		s[i] = fmt.Sprintf("2001:db8::%04x", i)
	}
	return s
}

func setupRing(t *testing.T) *Ring {
	t.Helper()
	r, err := New(SidesSmall)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range servers20() {
		r.Add(s)
	}
	return r
}

func suffix(addr string) string {
	// "2001:db8::000a" -> "a"
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			s := addr[i+1:]
			// strip leading zeros
			j := 0
			for j < len(s)-1 && s[j] == '0' {
				j++
			}
			return s[j:]
		}
	}
	return addr
}

func TestWalkOrder(t *testing.T) {
	r := setupRing(t)

	expected := map[string][]string{
		"alice": {"b", "12", "a", "7", "d", "0", "10", "9", "5", "8", "1", "3", "c", "11", "6", "f", "2", "e", "4", "13"},
		"bob":   {"b", "c", "e", "8", "9", "3", "5", "13", "a", "2", "10", "0", "1", "f", "7", "4", "11", "d", "6", "12"},
		"carol": {"e", "13", "1", "6", "0", "11", "4", "c", "7", "5", "3", "b", "12", "2", "10", "a", "8", "9", "d", "f"},
	}

	for client, want := range expected {
		got := r.Walk(client)
		if len(got) != len(want) {
			t.Fatalf("%s: got %d servers, want %d", client, len(got), len(want))
		}
		for i, addr := range got {
			s := suffix(addr)
			if s != want[i] {
				t.Errorf("%s: walk[%d] = %s, want %s", client, i, s, want[i])
			}
		}
	}
}

func TestPositions(t *testing.T) {
	r := setupRing(t)

	// expected[suffix] = {alice, bob, carol}
	expected := map[string][3]int64{
		"0":  {1720, 2444, 1375},
		"1":  {2980, 2969, 780},
		"2":  {4090, 2359, 3235},
		"3":  {3201, 1071, 2626},
		"4":  {4503, 3115, 2178},
		"5":  {2381, 1206, 2616},
		"6":  {3658, 3895, 1008},
		"7":  {911, 3096, 2476},
		"8":  {2745, 1024, 3890},
		"9":  {2107, 1068, 4517},
		"a":  {851, 1641, 3696},
		"b":  {189, 102, 2809},
		"c":  {3626, 116, 2326},
		"d":  {1187, 3783, 4872},
		"e":  {4367, 818, 272},
		"f":  {3746, 3026, 4891},
		"10": {1884, 2417, 3379},
		"11": {3656, 3346, 1716},
		"12": {641, 4056, 2961},
		"13": {4989, 1387, 304},
	}

	clients := []string{"alice", "bob", "carol"}

	for suffixStr, positions := range expected {
		addr := fmt.Sprintf("2001:db8::%04s", suffixStr)
		// fix: %04s pads with spaces, need to pad with zeros
		// manually construct the address
		switch len(suffixStr) {
		case 1:
			addr = "2001:db8::000" + suffixStr
		case 2:
			addr = "2001:db8::00" + suffixStr
		}

		for ci, client := range clients {
			pos, ok := r.Position(addr, client)
			if !ok {
				t.Errorf("Position(%s, %s) not found", addr, client)
				continue
			}
			if pos != positions[ci] {
				t.Errorf("Position(%s, %s) = %d, want %d", addr, client, pos, positions[ci])
			}
		}
	}
}

func TestAddNewServer(t *testing.T) {
	r := setupRing(t)
	r.Add("2001:db8::ffff")

	expected := map[string]struct {
		pos  int64
		rank int
	}{
		"alice": {4101, 17},
		"bob":   {2876, 12},
		"carol": {4346, 17},
	}

	for client, want := range expected {
		pos, ok := r.Position("2001:db8::ffff", client)
		if !ok {
			t.Fatalf("%s: ffff not found", client)
		}
		if pos != want.pos {
			t.Errorf("%s: pos = %d, want %d", client, pos, want.pos)
		}

		walk := r.Walk(client)
		rank := -1
		for i, addr := range walk {
			if addr == "2001:db8::ffff" {
				rank = i
				break
			}
		}
		if rank != want.rank {
			t.Errorf("%s: rank = %d, want %d", client, rank, want.rank)
		}
	}
}

func TestNewRejectsNonCoprime(t *testing.T) {
	_, err := New([]int64{6, 10, 7})
	if err == nil {
		t.Fatal("expected error for non-coprime sides")
	}
}

func TestRemove(t *testing.T) {
	r := setupRing(t)
	r.Remove("2001:db8::0000")
	_, ok := r.Position("2001:db8::0000", "alice")
	if ok {
		t.Fatal("expected not found after remove")
	}
	walk := r.Walk("alice")
	if len(walk) != 19 {
		t.Fatalf("expected 19 servers, got %d", len(walk))
	}
}
