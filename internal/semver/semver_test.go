package semver

import "testing"

func TestCompare(t *testing.T) {
	ordered := []string{"0.9.9", "0.10.0-alpha", "0.10.0-alpha.1", "0.10.0-alpha.2", "0.10.0-beta", "0.10.0", "0.10.1", "1.0.0"}
	for i, a := range ordered {
		for j, b := range ordered {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(a, b); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestValid(t *testing.T) {
	for version, want := range map[string]bool{
		"1.2.3": true, "1.2.3-rc.1": true, "v1.2.3": false, "1.2": false, "": false, "0.0.0-dev+abc": false, "1.2.3\n": false,
	} {
		if Valid(version) != want {
			t.Errorf("Valid(%q) = %v", version, !want)
		}
	}
}
