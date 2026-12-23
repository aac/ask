package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aac/ask/internal/core"
)

// TestHarvestCLICleansSourceNames pins act-a7d0a2: a file name chosen by
// the source reaches stderr without its control characters.
func TestHarvestCLICleansSourceNames(t *testing.T) {
	mainDir, wtDir := t.TempDir(), t.TempDir()
	base := time.Date(2026, 5, 15, 10, 0, 0, 0, time.UTC)
	harvestSeedAt(t, mainDir, "01HXMAIN0000000000000000A")
	harvestSeedAt(t, wtDir, "01HXWORK0000000000000000B",
		core.NewItem("ask-aaaa", "t", core.UrgencyNormal, core.StatusOpen, base))
	stray := filepath.Join(wtDir, ".ask", "items", "x\x1b[2Jy.json")
	if err := os.WriteFile(stray, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	inDir(t, mainDir)

	code, stdout, stderr := subsRun(t, "harvest", "--from", wtDir)
	if code != 5 || stdout != "" {
		t.Errorf("exit %d, stdout %q; want 5 and nothing", code, stdout)
	}
	if strings.ContainsRune(stderr, 0x1b) || !strings.Contains(stderr, "x [2Jy.json") {
		t.Errorf("stderr must name the stray without its ESC byte, got %q", stderr)
	}
}
