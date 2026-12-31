package updatesinfra

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MartinAndreev/conduit/internal/updates"
)

type archiveEntry struct {
	name, content, link string
	mode                fs.FileMode
}

func writeZip(t *testing.T, entries []archiveEntry) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "package.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	writer := zip.NewWriter(file)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		content := entry.content
		if entry.link != "" {
			header.SetMode(fs.ModeSymlink | 0o777)
			content = entry.link
		} else {
			header.SetMode(0o644 | entry.mode)
		}
		target, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

func writeTarGz(t *testing.T, headers []tar.Header) string {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "package.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	compressed := gzip.NewWriter(file)
	writer := tar.NewWriter(compressed)
	for _, header := range headers {
		header.Mode = 0o755
		if err := writer.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}

func TestUnpackKeepsWhatAnAppNeeds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a macOS app is not unpacked there")
	}
	archive := writeZip(t, []archiveEntry{
		{name: "Conduit.app/Contents/MacOS/Conduit", content: "program", mode: 0o755},
		{name: "Conduit.app/Contents/Frameworks/A/Versions/1/A", content: "library"},
		{name: "Conduit.app/Contents/Frameworks/A/Versions/Current", link: "1"},
		{name: "Conduit.app/Contents/Frameworks/A/A", link: "Versions/Current/A"},
		{name: "__MACOSX/Conduit.app/._Contents", content: "finder"},
	})
	dir := filepath.Join(t.TempDir(), "new")
	if err := Unpack(archive, dir, true, true); err != nil {
		t.Fatal(err)
	}
	if root, err := packageRoot(dir, updates.InstallMacApp); err != nil || root != "Conduit.app" {
		t.Fatalf("root %q, %v", root, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "Conduit.app/Contents/Frameworks/A/A")); err != nil || string(got) != "library" {
		t.Fatalf("the links do not work: %q, %v", got, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "Conduit.app/Contents/MacOS/Conduit")); err != nil || info.Mode().Perm()&0o100 == 0 && os.PathSeparator == '/' {
		t.Fatalf("the program can't be started: %v, %v", info, err)
	}
}

func TestUnpackRefusesHostilePackages(t *testing.T) {
	zips := map[string][]archiveEntry{
		"parent folder": {{name: "../outside", content: "x"}},
		"hidden parent": {{name: "a/../../outside", content: "x"}},
		"absolute":      {{name: "/tmp/outside", content: "x"}},
		"twice":         {{name: "conduit", content: "a"}, {name: "conduit", content: "b"}},
		"link away":     {{name: "a/link", link: "../../outside"}},
		"absolute link": {{name: "link", link: "/etc"}},
		"dead link":     {{name: "link", link: "nothing"}},
		"write through a link": {
			{name: "deep/er/dir/file", content: "x"}, {name: "link", link: "deep"}, {name: "link/file", content: "x"},
		},
		"chain of links": {
			{name: "x/y/one", link: "../../top"}, {name: "top/file", content: "x"}, {name: "x/y/two", link: "one/../../outside"},
		},
		"too many files": {{name: "1"}, {name: "2"}, {name: "3"}, {name: "4"}, {name: "5"}, {name: "6"}},
		"too large":      {{name: "a", content: "123456"}, {name: "b", content: "123456"}},
	}
	for name, entries := range zips {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			if err := os.WriteFile(filepath.Join(parent, "outside"), []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
			err := unpack(writeZip(t, entries), filepath.Join(parent, "new"), true, true, unpackLimits{files: 5, bytes: 10})
			if updates.ProblemOf(err) != updates.ProblemBadPackage {
				t.Errorf("got %v", err)
			}
			if got, _ := os.ReadFile(filepath.Join(parent, "outside")); string(got) != "mine" {
				t.Errorf("a file outside has changed: %q", got)
			}
		})
	}
	tars := map[string]tar.Header{
		"link":          {Name: "conduit", Typeflag: tar.TypeSymlink, Linkname: "other"},
		"hard link":     {Name: "conduit", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"},
		"device":        {Name: "conduit", Typeflag: tar.TypeChar},
		"pipe":          {Name: "conduit", Typeflag: tar.TypeFifo},
		"parent folder": {Name: "../conduit", Typeflag: tar.TypeReg},
	}
	for name, header := range tars {
		t.Run("tar "+name, func(t *testing.T) {
			err := Unpack(writeTarGz(t, []tar.Header{header}), filepath.Join(t.TempDir(), "new"), false, false)
			if updates.ProblemOf(err) != updates.ProblemBadPackage {
				t.Errorf("got %v", err)
			}
		})
	}
	t.Run("not an archive", func(t *testing.T) {
		junk := filepath.Join(t.TempDir(), "junk")
		if err := os.WriteFile(junk, []byte("junk"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, isZip := range []bool{true, false} {
			if err := Unpack(junk, filepath.Join(t.TempDir(), "new"), isZip, true); updates.ProblemOf(err) != updates.ProblemBadPackage {
				t.Errorf("zip %v: got %v", isZip, err)
			}
		}
	})
}
