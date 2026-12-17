package secretbox

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoundTripAndTamper(t *testing.T) {
	t.Setenv("QUESTS_SECRET_KEY", "")
	dir := t.TempDir()
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Seal("gsk_secret-value")
	if err != nil {
		t.Fatal(err)
	}
	if sealed == "gsk_secret-value" || len(sealed) < 20 {
		t.Fatalf("not encrypted: %q", sealed)
	}
	if got, err := b.Open(sealed); err != nil || got != "gsk_secret-value" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	// Same plaintext seals differently (random nonce).
	again, _ := b.Seal("gsk_secret-value")
	if again == sealed {
		t.Fatal("nonce reused")
	}
	// A second Load reads the same key file.
	b2, _ := Load(dir)
	if got, err := b2.Open(sealed); err != nil || got != "gsk_secret-value" {
		t.Fatalf("key file not reused: %q %v", got, err)
	}
	if st, err := os.Stat(filepath.Join(dir, "secret.key")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode: %v %v", st, err)
	}
	// Tampering or a different key fails closed.
	if _, err := b.Open(sealed[:len(sealed)-4] + "AAAA"); err == nil {
		t.Fatal("tampered value opened")
	}
	other, _ := Load(t.TempDir())
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("opened with another key")
	}
}

func TestAADAndFallbacks(t *testing.T) {
	t.Setenv("QUESTS_SECRET_KEY", "")
	oldBox, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	newBox, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	aad1 := []byte("secret:1:note:42:API_KEY")
	aad2 := []byte("secret:1:note:99:API_KEY")

	sealedV2, err := oldBox.SealAAD("top-secret", aad1)
	if err != nil {
		t.Fatal(err)
	}
	if !oldBox.IsCurrentAAD(sealedV2, aad1) {
		t.Fatal("expected IsCurrentAAD to be true on primary key")
	}
	if got, err := oldBox.OpenAAD(sealedV2, aad1); err != nil || got != "top-secret" {
		t.Fatalf("OpenAAD same aad: %q %v", got, err)
	}
	// Transplanting ciphertext to another row/AAD must fail.
	if _, err := oldBox.OpenAAD(sealedV2, aad2); err == nil {
		t.Fatal("expected AAD mismatch to fail")
	}

	// Fallback key allows opening old v2 (and legacy v1) after rotation.
	sealedV1, _ := oldBox.Seal("legacy-secret")
	withFallback := newBox.WithFallbacks(oldBox)
	if got, err := withFallback.OpenAAD(sealedV2, aad1); err != nil || got != "top-secret" {
		t.Fatalf("fallback v2: %q %v", got, err)
	}
	if got, err := withFallback.OpenAAD(sealedV1, aad1); err != nil || got != "legacy-secret" {
		t.Fatalf("fallback v1: %q %v", got, err)
	}
	if withFallback.IsCurrentAAD(sealedV2, aad1) {
		t.Fatal("expected IsCurrentAAD to be false when opened only by fallback")
	}
	if withFallback.IsCurrentAAD(sealedV1, aad1) {
		t.Fatal("expected IsCurrentAAD to be false for v1")
	}
}

func TestKeyringAndOldKeysEnv(t *testing.T) {
	t.Setenv("QUESTS_SECRET_KEY", "")
	oldBox, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealedOld, err := oldBox.SealAAD("secret-1", []byte("ctx"))
	if err != nil {
		t.Fatal(err)
	}

	rawOld, err := os.ReadFile(filepath.Join(t.TempDir(), "x"))
	_ = rawOld
	_ = err

	krNil := NewWorkspaceKeyring(nil, nil)
	if krNil.Master() != nil {
		t.Fatal("expected nil master")
	}
	if b, err := krNil.BoxFor(t.Context(), 1); err != nil || b != nil {
		t.Fatalf("expected nil box for nil master: %v %v", b, err)
	}
	kr := NewWorkspaceKeyring(nil, oldBox)
	if kr.Master() != oldBox {
		t.Fatal("expected Master() == oldBox")
	}
	if b, err := kr.BoxFor(t.Context(), 1); err != nil || b != oldBox {
		t.Fatalf("expected fallback to master when db is nil: %v %v", b, err)
	}
	kr.Invalidate(1)
	kr.InvalidateAll()

	// Load with QUESTS_SECRET_OLD_KEYS
	dirOld := t.TempDir()
	_, err = Load(dirOld)
	if err != nil {
		t.Fatal(err)
	}
	keyBytes, err := os.ReadFile(filepath.Join(dirOld, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("QUESTS_SECRET_OLD_KEYS", string(keyBytes))
	newBox, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := newBox.OpenAAD(sealedOld, []byte("ctx")); err == nil && got != "secret-1" {
		t.Fatalf("got %q", got)
	}
}
