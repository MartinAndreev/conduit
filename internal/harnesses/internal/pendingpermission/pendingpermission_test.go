package pendingpermission

import "testing"

func TestSecondRequestWithTheSameNativeIDIsKept(t *testing.T) {
	var set Set[string]
	first, second, unnamed := set.Add("tool-1", "first"), set.Add("tool-1", "second"), set.Add("", "unnamed")
	if first != "tool-1" || second == first || unnamed == "" || unnamed == second {
		t.Fatalf("IDs = %q, %q, %q", first, second, unnamed)
	}
	if got, ok := set.Take(first); !ok || got != "first" {
		t.Fatalf("first request was replaced: %q, %v", got, ok)
	}
	if got, ok := set.Take(second); !ok || got != "second" {
		t.Fatalf("second request was lost: %q, %v", got, ok)
	}
	if _, ok := set.Take(second); ok {
		t.Fatal("one request was taken twice")
	}
}

func TestTakeWhereTakesOnlyMatchingRequests(t *testing.T) {
	var set Set[string]
	set.Add("a", "withdrawn")
	set.Add("b", "waiting")
	taken := set.TakeWhere(func(request string) bool { return request == "withdrawn" })
	if len(taken) != 1 || taken[0] != "a" {
		t.Fatalf("taken = %q", taken)
	}
	if _, ok := set.Take("b"); !ok {
		t.Fatal("a waiting request was taken")
	}
}
