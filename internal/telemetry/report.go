// Package telemetry collects a device snapshot. Missing sensors are marked
// unavailable; they are not failures.
package telemetry

import "time"

// Report is one agent observation.
type Report struct {
	Hostname              string    `json:"hostname"`
	OS                    string    `json:"os"`
	Platform              string    `json:"platform"`
	PlatformVersion       string    `json:"platform_version"`
	KernelVersion         string    `json:"kernel_version"`
	UptimeSeconds         uint64    `json:"uptime_seconds"`
	SerialNumber          string    `json:"serial_number"`
	SerialAvailable       bool      `json:"serial_available"`
	Interfaces            []NetIF   `json:"interfaces"`
	Disks                 []Disk    `json:"disks"`
	Battery               Battery   `json:"battery"`
	Temperatures          []Temp    `json:"temperatures"`
	TemperaturesAvailable bool      `json:"temperatures_available"`
	DNSServers            []string  `json:"dns_servers"`
	CollectedAt           time.Time `json:"collected_at"`
}

// NetIF is one network interface with every address the host reported.
type NetIF struct {
	Name    string   `json:"name"`
	MAC     string   `json:"mac"`
	MTU     int      `json:"mtu"`
	Up      bool     `json:"up"`
	IPv4    []string `json:"ipv4"`
	IPv6    []string `json:"ipv6"`
	Gateway string   `json:"gateway,omitempty"`
	DNS     []string `json:"dns"`
}

// Disk is one mounted volume.
type Disk struct {
	Device     string `json:"device"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype"`
	TotalBytes uint64 `json:"total_bytes"`
	UsedBytes  uint64 `json:"used_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
	Available  bool   `json:"available"`
}

// Battery is omitted from the "error" path when the machine has no battery.
type Battery struct {
	Available bool    `json:"available"`
	Percent   float64 `json:"percent,omitempty"`
	Charging  bool    `json:"charging"`
	State     string  `json:"state"`
}

// Temp is one sensor reading in Celsius.
type Temp struct {
	Sensor  string  `json:"sensor"`
	Celsius float64 `json:"celsius"`
}

func emptyReport() Report {
	return Report{
		Interfaces:   []NetIF{},
		Disks:        []Disk{},
		Temperatures: []Temp{},
		DNSServers:   []string{},
		Battery:      Battery{Available: false, State: "unavailable"},
	}
}
