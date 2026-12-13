package browser

import (
	"archive/zip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeZip(t *testing.T, files map[string]string, links map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, body := range files {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o755)
		fw, _ := w.CreateHeader(h)
		fw.Write([]byte(body))
	}
	for name, target := range links {
		h := &zip.FileHeader{Name: name}
		h.SetMode(os.ModeSymlink | 0o777)
		fw, _ := w.CreateHeader(h)
		fw.Write([]byte(target))
	}
	w.Close()
	f.Close()
	return path
}

func TestUnzip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	archive := writeZip(t,
		map[string]string{"chrome-linux64/chrome": "#!/bin/sh\n", "chrome-linux64/lib/a.so": "x"},
		map[string]string{"chrome-linux64/lib/current": "a.so"})
	dest := filepath.Join(t.TempDir(), "out")
	if err := unzip(archive, dest); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dest, "chrome-linux64/chrome"))
	if err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("chrome is not executable: %v %v", fi, err)
	}
	if target, err := os.Readlink(filepath.Join(dest, "chrome-linux64/lib/current")); err != nil || target != "a.so" {
		t.Errorf("link: %q %v", target, err)
	}
}

func TestUnzipRefusesEscapes(t *testing.T) {
	for _, archive := range []string{
		writeZip(t, map[string]string{"../evil": "x"}, nil),
		writeZip(t, nil, map[string]string{"a/link": "../../evil"}),
		writeZip(t, nil, map[string]string{"a/link": "/etc/passwd"}),
	} {
		err := unzip(archive, filepath.Join(t.TempDir(), "out"))
		if err == nil || !strings.Contains(err.Error(), "outside") {
			t.Errorf("got %v", err)
		}
	}
}

func TestFindPrefersExplicitThenInstalled(t *testing.T) {
	dir := t.TempDir()
	platform, err := Platform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err)
	}
	exe := filepath.Join(dir, "150.0.0.0", executable(platform))
	os.MkdirAll(filepath.Dir(exe), 0o755)
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(dir, "current"), []byte("150.0.0.0\n"), 0o644)

	got, err := Find("", dir)
	if err != nil || got != exe {
		t.Errorf("installed: got %q, %v", got, err)
	}

	explicit := filepath.Join(t.TempDir(), "my-chrome")
	os.WriteFile(explicit, []byte("#!/bin/sh\n"), 0o755)
	got, err = Find(explicit, dir)
	if err != nil || got != explicit {
		t.Errorf("explicit: got %q, %v", got, err)
	}

	if _, err := Find(filepath.Join(t.TempDir(), "missing"), dir); err == nil {
		t.Error("a missing CHROME_PATH: want an error")
	}
}
