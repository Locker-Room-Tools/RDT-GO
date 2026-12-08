package scripts

import (
	_ "embed"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

//go:embed install.sh
var shellInstaller string

//go:embed install.ps1
var powerShellInstaller string

func Uninstall(component, binDir string) ([]byte, error) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux", "darwin":
		args := []string{"-s", "--", "--uninstall", component}
		if binDir != "" {
			args = append(args, "--bin-dir", binDir)
		}
		cmd = exec.Command("sh", args...)
		cmd.Stdin = strings.NewReader(shellInstaller)
	case "windows":
		// Pass filesystem paths as values without interpolating them into PowerShell code.
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$options = @{ Uninstall = $env:RDT_UNINSTALL_COMPONENT }
if ($env:RDT_UNINSTALL_BIN_DIR) { $options.BinDir = $env:RDT_UNINSTALL_BIN_DIR }
try {
    & ([scriptblock]::Create([Console]::In.ReadToEnd())) @options
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}
`)
		cmd.Env = append(cmd.Environ(), "RDT_UNINSTALL_COMPONENT="+component, "RDT_UNINSTALL_BIN_DIR="+binDir)
		cmd.Stdin = strings.NewReader(powerShellInstaller)
	default:
		return nil, fmt.Errorf("uninstall is unavailable on %s", runtime.GOOS)
	}
	return cmd.CombinedOutput()
}
