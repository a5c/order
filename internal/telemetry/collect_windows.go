//go:build windows

package telemetry

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

const windowsProbe = `
$ErrorActionPreference = 'SilentlyContinue'
$serial = (Get-CimInstance -ClassName Win32_BIOS).SerialNumber
if (-not $serial) { $serial = (Get-CimInstance -ClassName Win32_ComputerSystemProduct).IdentifyingNumber }
$battery = @(Get-CimInstance -ClassName Win32_Battery | Select-Object EstimatedChargeRemaining, BatteryStatus)
$temps = @(Get-CimInstance -Namespace root/wmi -ClassName MSAcpi_ThermalZoneTemperature | Select-Object InstanceName, CurrentTemperature)
$routes = @(Get-NetRoute -DestinationPrefix '0.0.0.0/0','::/0' | Select-Object InterfaceAlias, NextHop, DestinationPrefix)
$dns = @(Get-DnsClientServerAddress | Select-Object InterfaceAlias, ServerAddresses)
[pscustomobject]@{ serial = $serial; battery = $battery; temperatures = $temps; routes = $routes; dns = $dns } | ConvertTo-Json -Compress -Depth 6
`

func enrichPlatform(ctx context.Context, r *Report) {
	pctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", windowsProbe)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
	out, err := cmd.Output()
	if err != nil {
		return
	}
	_ = ParseWindowsBundle(out, r)
}
