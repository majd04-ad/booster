package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

// bluezStateDir is where BlueZ keeps what it paired, and where the generator
// looks for the keyboards.
const bluezStateDir = "/var/lib/bluetooth"

// writeBluezState writes what BlueZ keeps of a controller with a BR/EDR and
// an LE keyboard paired to it, and returns the directory.
func writeBluezState(t *testing.T) string {
	t.Helper()

	const adapter = "00:1A:7D:DA:71:13"
	dir := t.TempDir()
	write := func(path, content string) {
		path = filepath.Join(dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	write(adapter+"/12:34:56:78:9A:BC/info", `[General]
Name=Example Keyboard
Class=0x000540
SupportedTechnologies=BR/EDR;
Trusted=true
Blocked=false
Services=00001124-0000-1000-8000-00805f9b34fb;

[LinkKey]
Key=D3F47A6E2E5BC1A5B6C4AD3E2D2F1A0B
Type=4
PINLength=0
`)
	write(adapter+"/F1:2A:3B:4C:5D:6E/info", `[General]
Name=Example LE Keyboard
Appearance=0x03c1
AddressType=static
SupportedTechnologies=LE;
Trusted=true
Blocked=false
Services=00001812-0000-1000-8000-00805f9b34fb;

[IdentityResolvingKey]
Key=8E1D2A9C4B3F5E6D7A8B9C0D1E2F3A4B

[LongTermKey]
Key=0123456789ABCDEF0123456789ABCDEF
Authenticated=0
EncSize=16
EDiv=40219
Rand=14102912364589137713
`)
	return dir
}

// TestBluetoothWithoutController boots an image that carries paired keyboards
// on a machine that has no Bluetooth controller, as when the dongle is
// unplugged or rfkill holds the controller back. Bluetooth is one way to the
// passphrase prompt among others, and must not keep the boot from the rest.
func TestBluetoothWithoutController(t *testing.T) {
	t.Parallel()

	// the generator is pointed at the test's pairings in a mount namespace
	// of its own, see generateInitRamfs
	if _, err := os.Stat(bluezStateDir); err != nil {
		t.Skipf("no %s to stand in for: %v", bluezStateDir, err)
	}
	if out, err := exec.Command("unshare", "--user", "--map-root-user", "--mount", "true").CombinedOutput(); err != nil {
		t.Skipf("unprivileged mount namespaces are not available: %v: %s", err, out)
	}

	vm, err := buildVmInstance(t, Opts{
		bluetoothDir: writeBluezState(t),
		disk:         "assets/luks2.img",
		kernelArgs:   []string{"rd.luks.name=639b8fdd-36ba-443e-be3e-e5b335935502=cryptroot", "root=/dev/mapper/cryptroot"},
	})
	require.NoError(t, err)
	defer vm.Shutdown()

	// The stack is in the image and starts: the kernel says so once hidp,
	// the last of its modules, is loaded. That and the prompt come in
	// either order, and the passphrase is typed after both.
	const hidpLoaded, prompt = "Bluetooth: HIDP socket layer initialized", "Enter passphrase for cryptroot:"
	re := regexp.MustCompile("(" + regexp.QuoteMeta(hidpLoaded) + "|" + regexp.QuoteMeta(prompt) + ")")
	seen := make(map[string]bool)
	for len(seen) < 2 {
		matches, err := vm.ConsoleExpectRE(re)
		require.NoError(t, err)
		seen[matches[0]] = true
	}
	require.NoError(t, vm.ConsoleWrite("1234\n"))
	require.NoError(t, vm.ConsoleExpect("Hello, booster!"))
}
