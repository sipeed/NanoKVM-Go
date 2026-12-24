package tailscale

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAptSourceScriptIsPackaged(t *testing.T) {
	if _, err := os.Stat("../../../../debhelper/packages/nanokvm-go/rootfs" + aptSourceScript); err != nil {
		t.Fatal(err)
	}
}

// A repeated uninstall removes the source again and reports whether that worked.
func TestUninstallRemovesTheAptSource(t *testing.T) {
	if isInstalled() {
		t.Skip("would remove Tailscale from this computer")
	}
	packaged := aptSourceScript
	t.Cleanup(func() { aptSourceScript = packaged })
	for exitCode, wantErr := range map[string]bool{"0": false, "1": true} {
		aptSourceScript = filepath.Join(t.TempDir(), "script.sh")
		script := `echo "$1" >>"$0.log"; exit ` + exitCode
		if err := os.WriteFile(aptSourceScript, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := uninstall(); (err != nil) != wantErr {
			t.Errorf("script exit %s: uninstall error = %v", exitCode, err)
		}
		if actions, _ := os.ReadFile(aptSourceScript + ".log"); string(actions) != "remove\n" {
			t.Errorf("script exit %s: actions = %q, want one remove", exitCode, actions)
		}
	}
}
