package limits

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPersistencePrecedenceValidationReset(t *testing.T) {
	old := Path()
	t.Cleanup(func() { mu.Lock(); filename = old; mu.Unlock() })
	Configure(t.TempDir())
	n := int64(2048)
	if err := Change("upload_bytes", &n); err != nil {
		t.Fatal(err)
	}
	if Get("upload_bytes") != n {
		t.Fatal("saved value missing")
	}
	t.Setenv("QUESTS_MAX_UPLOAD_MB", "3")
	rows, err := List()
	if err != nil || rows["upload_bytes"].Value != 3<<20 || rows["upload_bytes"].Source != "env" {
		t.Fatal(rows, err)
	}
	t.Setenv("QUESTS_MAX_UPLOAD_MB", "")
	Configure(filepath.Dir(Path()))
	if Get("upload_bytes") != n {
		t.Fatal("restart lost value")
	}
	bad := int64(-1)
	if Change("upload_bytes", &bad) == nil || Change("not_a_limit", &n) == nil {
		t.Fatal("invalid accepted")
	}
	if err := Change("upload_bytes", nil); err != nil {
		t.Fatal(err)
	}
	if Get("upload_bytes") != Specs["upload_bytes"].Default {
		t.Fatal("reset failed")
	}
	if _, err := os.Stat(Path() + ".audit.jsonl"); err != nil {
		t.Fatal(err)
	}
}

func TestRestartBudgetsReportAppliedValues(t *testing.T) {
	old := Path()
	mu.RLock()
	oldStartup := startup
	mu.RUnlock()
	t.Cleanup(func() { mu.Lock(); filename = old; startup = oldStartup; mu.Unlock() })
	Configure(t.TempDir())
	Freeze()
	n := int64(9)
	if err := Change("egress_concurrency", &n); err != nil {
		t.Fatal(err)
	}
	if Applied("egress_concurrency") != 4 || Get("egress_concurrency") != 9 {
		t.Fatal("pending restart not distinguished")
	}
	Freeze()
	if Applied("egress_concurrency") != 9 {
		t.Fatal("restart did not apply")
	}
}

func TestStreamWarn(t *testing.T) {
	old := Path()
	t.Cleanup(func() { mu.Lock(); filename = old; mu.Unlock(); ResetStreamProbes() })
	Configure(t.TempDir())
	big := int64(300 << 20)
	if err := Change("upload_bytes", &big); err != nil {
		t.Fatal(err)
	}
	// No verdict for the value yet: no warn (the probes run against the live clamd).
	rows, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if rows["upload_bytes"].Warn != "" || rows["git_bytes"].Warn != "" {
		t.Fatalf("unprobed values must not warn: %q / %q", rows["upload_bytes"].Warn, rows["git_bytes"].Warn)
	}
	SetStreamProbe(big, true) // clamd rejected a 300M stream
	SetStreamProbe(1<<30, false)
	rows, _ = List()
	if rows["upload_bytes"].Warn == "" {
		t.Fatal("a rejected probe must warn")
	}
	if rows["git_bytes"].Warn != "" { // the 1G probe passed
		t.Fatalf("a passing probe must not warn: %q", rows["git_bytes"].Warn)
	}
	if rows["attachment_bytes"].Warn != "" {
		t.Fatalf("the workspace quota is scanned per file, it must not warn: %q", rows["attachment_bytes"].Warn)
	}
	SetStreamProbe(big, false)
	rows, _ = List()
	if rows["upload_bytes"].Warn != "" {
		t.Fatalf("a passing probe clears the warn: %q", rows["upload_bytes"].Warn)
	}
	ResetStreamProbes()
	if StreamProbed(big) {
		t.Fatal("reset must drop verdicts")
	}
}

func TestHumanBytes(t *testing.T) {
	for n, want := range map[int64]string{
		25 << 20:  "25M",
		200 << 20: "200M",
		1 << 30:   "1G",
		1 << 10:   "1K",
		7:         "7B",
		1536:      "1536B", // not an exact K multiple: plain bytes
	} {
		if got := HumanBytes(n); got != want {
			t.Errorf("HumanBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
