package telemetry

import (
	"math"
	"testing"
)

func TestParseProcNetRoute(t *testing.T) {
	text := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0001A8C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n" +
		"wlan0\t00000000\t0100A8C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\n"
	got := ParseProcNetRoute(text)
	if got["eth0"] != "192.168.1.1" {
		t.Fatalf("eth0 gateway: %#v", got)
	}
	if got["wlan0"] != "192.168.0.1" {
		t.Fatalf("wlan0 gateway: %#v", got)
	}
}

func TestParseResolvAndIPv6(t *testing.T) {
	dns := ParseResolvConf("# comment\nnameserver 1.1.1.1\nnameserver 2606:4700:4700::1111\noptions edns0\n")
	if len(dns) != 2 || dns[0] != "1.1.1.1" {
		t.Fatalf("dns %#v", dns)
	}
	v6 := "00000000000000000000000000000000 00 00000000000000000000000000000000 00 20010db8000000000000000000000001 00000001 00000000 00000000 00000000 eth0\n"
	got := ParseProcNetIPv6Route(v6)
	if got["eth0"] != "2001:db8::1" {
		t.Fatalf("v6 %#v", got)
	}
}

func TestParseBatterySysfs(t *testing.T) {
	b := ParseBatterySysfs("86\n", "Charging\n")
	if !b.Available || !b.Charging || b.Percent != 86 || b.State != "charging" {
		t.Fatalf("%+v", b)
	}
	missing := ParseBatterySysfs("", "")
	if missing.Available || missing.State != "unavailable" {
		t.Fatalf("%+v", missing)
	}
}

func TestParseWindowsBundle(t *testing.T) {
	raw := []byte(`{
		"serial": "To Be Filled By O.E.M.",
		"battery": {"EstimatedChargeRemaining": 41, "BatteryStatus": 6},
		"temperatures": [{"InstanceName": "ACPI\\ThermalZone\\TZ01_0", "CurrentTemperature": 3012}],
		"routes": {"InterfaceAlias": "Ethernet", "NextHop": "10.0.0.1", "DestinationPrefix": "0.0.0.0/0"},
		"dns": [{"InterfaceAlias": "Ethernet", "ServerAddresses": "8.8.8.8"}]
	}`)
	r := emptyReport()
	r.Interfaces = []NetIF{{Name: "Ethernet", IPv4: []string{}}}
	if err := ParseWindowsBundle(raw, &r); err != nil {
		t.Fatal(err)
	}
	if r.SerialAvailable {
		t.Fatal("placeholder serial should be unavailable")
	}
	if !r.Battery.Available || !r.Battery.Charging || r.Battery.Percent != 41 || r.Battery.State != "charging" {
		t.Fatalf("battery %+v", r.Battery)
	}
	if !r.TemperaturesAvailable || len(r.Temperatures) != 1 {
		t.Fatalf("temps %+v", r.Temperatures)
	}
	want := (3012.0 / 10) - 273.15
	if math.Abs(r.Temperatures[0].Celsius-want) > 0.01 {
		t.Fatalf("celsius %v want %v", r.Temperatures[0].Celsius, want)
	}
	if r.Interfaces[0].Gateway != "10.0.0.1" || len(r.Interfaces[0].DNS) != 1 || r.DNSServers[0] != "8.8.8.8" {
		t.Fatalf("net %+v dns %#v", r.Interfaces[0], r.DNSServers)
	}

	array := []byte(`{"serial":"PF2ABCDE","battery":[{"EstimatedChargeRemaining":100,"BatteryStatus":3}],"temperatures":[],"routes":[],"dns":[]}`)
	r = emptyReport()
	if err := ParseWindowsBundle(array, &r); err != nil {
		t.Fatal(err)
	}
	if !r.SerialAvailable || r.SerialNumber != "PF2ABCDE" {
		t.Fatalf("serial %+v", r)
	}
	if r.Battery.State != "full" || r.Battery.Charging {
		t.Fatalf("full %+v", r.Battery)
	}
	if r.TemperaturesAvailable {
		t.Fatal("empty temps should be unavailable")
	}
}

func TestApplyGateways(t *testing.T) {
	r := emptyReport()
	r.Interfaces = []NetIF{{Name: "eth0"}, {Name: "lo"}}
	ApplyGateways(&r, map[string]string{"eth0": "192.168.1.1"}, nil, []string{"9.9.9.9"})
	if r.Interfaces[0].Gateway != "192.168.1.1" || len(r.Interfaces[0].DNS) != 1 {
		t.Fatalf("%+v", r.Interfaces[0])
	}
	if len(r.Interfaces[1].DNS) != 0 {
		t.Fatalf("loopback should not inherit dns: %+v", r.Interfaces[1])
	}
}
