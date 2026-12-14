package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/wpsec/ARTEX-local/runner"
)

func TestStoreArtifactPreservesOpaqueBytes(t *testing.T) {
	dir := t.TempDir()
	want := []byte{0x00, 0xff, 0x10, 'x', '\n'}
	saved, err := storeArtifact(dir, "backup.snapshot", int64(len(want)), bytes.NewReader(want))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, saved.Name))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("saved bytes=%v, want %v", got, want)
	}
	hash := sha256.Sum256(want)
	if saved.SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("SHA-256=%s, want %x", saved.SHA256, hash)
	}
}

func TestStoreArtifactRejectsOversizeAndIncompleteStream(t *testing.T) {
	if _, err := storeArtifact(t.TempDir(), "large.image", runner.MaxArtifactBytes+1, bytes.NewReader(nil)); err == nil {
		t.Fatal("expected oversized artifact to be rejected")
	}
	dir := t.TempDir()
	if _, err := storeArtifact(dir, "partial.db", 5, bytes.NewReader([]byte("abc"))); err == nil {
		t.Fatal("expected truncated artifact to be rejected")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("incomplete transfer left visible files: %v", entries)
	}
}

func TestStoreArtifactEnforcesTaskQuotaAndUniqueNames(t *testing.T) {
	dir := t.TempDir()
	first, err := storeArtifact(dir, "evidence.db", 1, bytes.NewReader([]byte("1")))
	if err != nil {
		t.Fatal(err)
	}
	second, err := storeArtifact(dir, "evidence.db", 1, bytes.NewReader([]byte("2")))
	if err != nil {
		t.Fatal(err)
	}
	if first.Name == second.Name {
		t.Fatalf("duplicate name was reused: %q", first.Name)
	}
	for i := 0; i < maxTaskArtifactFiles-2; i++ {
		name := fmt.Sprintf("quota-%03d.bin", i)
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := storeArtifact(dir, "overflow.bin", 0, bytes.NewReader(nil)); err == nil {
		t.Fatal("expected task file-count quota to be enforced")
	}
}

func TestTaskArtifactsDirRequiresTaskWorkspace(t *testing.T) {
	if got := taskArtifactsDir("", 12); got != "" {
		t.Fatalf("empty workspace produced artifact directory %q", got)
	}
	if got := taskArtifactsDir("/tmp/work/tasks/12", 12); got != filepath.Join("/tmp/work/tasks/12", "artifacts") {
		t.Fatalf("artifact directory=%q", got)
	}
}
