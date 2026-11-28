//go:build !windows

package telemetry

import (
	"context"
	"os"

	"github.com/a5c/order/internal/registry"
	"github.com/shirou/gopsutil/v4/sensors"
)

func enrichPlatform(ctx context.Context, r *Report) {
	if b, err := os.ReadFile("/sys/class/dmi/id/product_serial"); err == nil {
		if s := registry.NormalizeSerial(string(b)); s != "" {
			r.SerialNumber = s
			r.SerialAvailable = true
		}
	}
	if !r.SerialAvailable {
		if b, err := os.ReadFile("/sys/class/dmi/id/board_serial"); err == nil {
			if s := registry.NormalizeSerial(string(b)); s != "" {
				r.SerialNumber = s
				r.SerialAvailable = true
			}
		}
	}
	if capB, err := os.ReadFile("/sys/class/power_supply/BAT0/capacity"); err == nil {
		status, _ := os.ReadFile("/sys/class/power_supply/BAT0/status")
		r.Battery = ParseBatterySysfs(string(capB), string(status))
	} else if capB, err := os.ReadFile("/sys/class/power_supply/BAT1/capacity"); err == nil {
		status, _ := os.ReadFile("/sys/class/power_supply/BAT1/status")
		r.Battery = ParseBatterySysfs(string(capB), string(status))
	}
	if temps, err := sensors.TemperaturesWithContext(ctx); err == nil {
		for _, t := range temps {
			if t.Temperature < -40 || t.Temperature > 150 {
				continue
			}
			r.Temperatures = append(r.Temperatures, Temp{Sensor: t.SensorKey, Celsius: t.Temperature})
		}
		if len(r.Temperatures) > 0 {
			r.TemperaturesAvailable = true
		}
	}
	route, _ := os.ReadFile("/proc/net/route")
	v6, _ := os.ReadFile("/proc/net/ipv6_route")
	resolv, _ := os.ReadFile("/etc/resolv.conf")
	ApplyGateways(r, ParseProcNetRoute(string(route)), ParseProcNetIPv6Route(string(v6)), ParseResolvConf(string(resolv)))
}
