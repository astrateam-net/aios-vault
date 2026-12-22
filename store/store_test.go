package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astrateam-net/aios-vault/store"
)

func TestFileStoreRoundTripAndOverride(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	overridePath := filepath.Join(t.TempDir(), "custom-codex.token")
	fs := store.NewFileStore(dir, map[string]string{"codex": overridePath})

	if _, err := fs.Get("claude"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if err := fs.Set("claude", "agv_test_claude"); err != nil {
		t.Fatalf("Set claude: %v", err)
	}
	if err := fs.Set("codex", "agv_test_codex"); err != nil {
		t.Fatalf("Set codex: %v", err)
	}

	gotClaude, err := fs.Get("claude")
	if err != nil || gotClaude != "agv_test_claude" {
		t.Fatalf("Get claude = (%q, %v)", gotClaude, err)
	}
	gotCodex, err := fs.Get("codex")
	if err != nil || gotCodex != "agv_test_codex" {
		t.Fatalf("Get codex = (%q, %v)", gotCodex, err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(overridePath)
		if err != nil {
			t.Fatalf("stat override: %v", err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", mode)
		}
	}

	if err := fs.Delete("claude"); err != nil {
		t.Fatalf("Delete claude: %v", err)
	}
	if _, err := fs.Get("claude"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestWriteKeyPair(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	priv := filepath.Join(dir, "keys", "claude_ed25519")
	pub := priv + ".pub"

	if err := store.WriteKeyPair(priv, pub, []byte("PRIVATE-BODY\n"), []byte("ssh-ed25519 AAAA\n")); err != nil {
		t.Fatalf("WriteKeyPair: %v", err)
	}
	gotPriv, err := os.ReadFile(priv)
	if err != nil || string(gotPriv) != "PRIVATE-BODY\n" {
		t.Fatalf("unexpected private key: %q (%v)", string(gotPriv), err)
	}
	gotPub, err := os.ReadFile(pub)
	if err != nil || string(gotPub) != "ssh-ed25519 AAAA\n" {
		t.Fatalf("unexpected public key: %q (%v)", string(gotPub), err)
	}
}
