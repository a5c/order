package telemetry

import (
	"context"
	"net"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	gnet "github.com/shirou/gopsutil/v4/net"
)

var skipFS = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devfs": true, "cgroup": true, "cgroup2": true,
	"pstore": true, "bpf": true, "tracefs": true, "debugfs": true, "securityfs": true,
	"configfs": true, "fusectl": true, "mqueue": true, "hugetlbfs": true, "autofs": true,
	"rpc_pipefs": true, "nsfs": true, "ramfs": true, "binfmt_misc": true, "squashfs": false,
}

// Collect reads the local machine. It returns a report even when some sensors are missing.
func Collect(ctx context.Context) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	r := collectCommon(ctx)
	enrichPlatform(ctx, &r)
	if r.Interfaces == nil {
		r.Interfaces = []NetIF{}
	}
	if r.Disks == nil {
		r.Disks = []Disk{}
	}
	if r.Temperatures == nil {
		r.Temperatures = []Temp{}
	}
	if r.DNSServers == nil {
		r.DNSServers = []string{}
	}
	for i := range r.Interfaces {
		if r.Interfaces[i].IPv4 == nil {
			r.Interfaces[i].IPv4 = []string{}
		}
		if r.Interfaces[i].IPv6 == nil {
			r.Interfaces[i].IPv6 = []string{}
		}
		if r.Interfaces[i].DNS == nil {
			r.Interfaces[i].DNS = []string{}
		}
	}
	r.CollectedAt = time.Now().UTC()
	return r, nil
}

func collectCommon(ctx context.Context) Report {
	r := emptyReport()
	r.OS = runtime.GOOS
	if info, err := host.InfoWithContext(ctx); err == nil && info != nil {
		r.Hostname = info.Hostname
		r.OS = info.OS
		r.Platform = info.Platform
		r.PlatformVersion = info.PlatformVersion
		r.KernelVersion = info.KernelVersion
		r.UptimeSeconds = info.Uptime
	}
	if ifs, err := gnet.InterfacesWithContext(ctx); err == nil {
		for _, ifc := range ifs {
			n := NetIF{
				Name: ifc.Name,
				MAC:  strings.ToLower(ifc.HardwareAddr),
				MTU:  ifc.MTU,
				IPv4: []string{},
				IPv6: []string{},
				DNS:  []string{},
			}
			for _, f := range ifc.Flags {
				if f == "up" {
					n.Up = true
				}
			}
			for _, a := range ifc.Addrs {
				ip := addrIP(a.Addr)
				if ip == "" {
					continue
				}
				parsed := net.ParseIP(ip)
				if parsed == nil {
					continue
				}
				if parsed.To4() != nil {
					n.IPv4 = append(n.IPv4, ip)
				} else {
					n.IPv6 = append(n.IPv6, ip)
				}
			}
			r.Interfaces = append(r.Interfaces, n)
		}
		sort.Slice(r.Interfaces, func(i, j int) bool { return r.Interfaces[i].Name < r.Interfaces[j].Name })
	}
	if parts, err := disk.PartitionsWithContext(ctx, false); err == nil {
		for _, p := range parts {
			if skipFS[p.Fstype] {
				continue
			}
			d := Disk{Device: p.Device, Mountpoint: p.Mountpoint, FSType: p.Fstype}
			if u, err := disk.UsageWithContext(ctx, p.Mountpoint); err == nil && u != nil {
				d.TotalBytes = u.Total
				d.UsedBytes = u.Used
				d.FreeBytes = u.Free
				d.Available = true
			}
			r.Disks = append(r.Disks, d)
		}
		sort.Slice(r.Disks, func(i, j int) bool { return r.Disks[i].Mountpoint < r.Disks[j].Mountpoint })
	}
	return r
}

func addrIP(cidr string) string {
	if ip, _, err := net.ParseCIDR(cidr); err == nil {
		return ip.String()
	}
	if ip := net.ParseIP(cidr); ip != nil {
		return ip.String()
	}
	return ""
}
