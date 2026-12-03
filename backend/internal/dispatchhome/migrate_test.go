package dispatchhome

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCopyTreeCopiesAndLeavesTheSourceAlone(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "pet")
	write(t, filepath.Join(src, ".mcp.json"), "{}")
	write(t, filepath.Join(src, "files", "a.pdf"), "pdf")
	write(t, filepath.Join(src, "files", "deep", "b.txt"), "b")
	n, err := CopyTree(src, dst)
	if err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if read(t, filepath.Join(dst, "files", "deep", "b.txt")) != "b" || read(t, filepath.Join(dst, ".mcp.json")) != "{}" {
		t.Fatal("content differs")
	}
	if read(t, filepath.Join(src, "files", "a.pdf")) != "pdf" {
		t.Fatal("the source was changed")
	}
}

func TestCopyTreeNeverOverwritesAndIsRepeatable(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "files", "a.txt"), "old")
	write(t, filepath.Join(dst, "files", "a.txt"), "NEW work since the move")
	if n, err := CopyTree(src, dst); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if read(t, filepath.Join(dst, "files", "a.txt")) != "NEW work since the move" {
		t.Fatal("an existing file was overwritten")
	}
	write(t, filepath.Join(src, "files", "c.txt"), "c")
	if n, _ := CopyTree(src, dst); n != 1 {
		t.Fatalf("second run copied %d, want only the new file", n)
	}
}

func TestCopyTreeEdges(t *testing.T) {
	if n, err := CopyTree(filepath.Join(t.TempDir(), "missing"), t.TempDir()); err != nil || n != 0 {
		t.Fatalf("a missing source should be a no-op: %d %v", n, err)
	}
	d := t.TempDir()
	write(t, filepath.Join(d, "x"), "x")
	if n, err := CopyTree(d, d); err != nil || n != 0 {
		t.Fatalf("copying onto itself: %d %v", n, err)
	}
	file := filepath.Join(t.TempDir(), "f")
	write(t, file, "x")
	if _, err := CopyTree(file, t.TempDir()); err == nil {
		t.Fatal("a file as a source should be an error")
	}
	// A symlink is not followed (it could point at anything).
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "real"), "r")
	if err := os.Symlink("/etc/hosts", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if n, _ := CopyTree(src, dst); n != 1 {
		t.Fatalf("copied %d, want 1", n)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link")); err == nil {
		t.Fatal("a symlink was recreated")
	}
}
