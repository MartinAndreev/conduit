package fileuri

import (
	"path/filepath"
	"testing"
)

func TestAddressesOfPaths(t *testing.T) {
	for _, c := range []struct {
		path    string
		windows bool
		uri     string
		back    string
	}{
		{"/home/me/a b.txt", false, "file:///home/me/a%20b.txt", "/home/me/a b.txt"},
		{"/home/me/100%#1?.txt", false, "file:///home/me/100%25%231%3F.txt", "/home/me/100%#1?.txt"},
		{`C:\Users\me\a b.txt`, true, "file:///C:/Users/me/a%20b.txt", "C:/Users/me/a b.txt"},
		{`D:\Игри\x.png`, true, "file:///D:/%D0%98%D0%B3%D1%80%D0%B8/x.png", "D:/Игри/x.png"},
		{`\\nas\share\x.png`, true, "file://nas/share/x.png", "//nas/share/x.png"},
	} {
		uri := fromPath(c.path, c.windows)
		if uri != c.uri {
			t.Errorf("address of %s = %s, want %s", c.path, uri, c.uri)
		}
		if back, ok := toPath(uri, c.windows); !ok || back != c.back {
			t.Errorf("path of %s = %s %v, want %s", uri, back, ok, c.back)
		}
	}
}

func TestAddressesThatOthersWrite(t *testing.T) {
	for _, c := range []struct {
		uri     string
		windows bool
		want    string
		ok      bool
	}{
		{"file:///c%3A/repo/main.go", true, "c:/repo/main.go", true},
		{"file://C:/repo/main.go", true, "C:/repo/main.go", true},
		{`file://C:\repo\main.go`, true, "C:/repo/main.go", true},
		{"FILE://localhost/repo/main.go", false, "/repo/main.go", true},
		{"file://elsewhere/repo/main.go", false, "/repo/main.go", false},
		{"https://example.com/x", false, "", false},
		{"/repo/main.go", false, "", false},
		{"file://", false, "", false},
	} {
		got, ok := toPath(c.uri, c.windows)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("path of %s = %q %v, want %q %v", c.uri, got, ok, c.want, c.ok)
		}
	}
}

func TestThereAndBackOnThisSystem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b#1.txt")
	if got, ok := ToPath(FromPath(path)); !ok || got != path {
		t.Fatalf("got %q %v, want %q", got, ok, path)
	}
}
