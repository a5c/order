package telemetry

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net"
	"strconv"
	"strings"

	"github.com/a5c/order/internal/registry"
)

// ParseResolvConf extracts nameserver addresses.
func ParseResolvConf(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" && !seen[fields[1]] {
			seen[fields[1]] = true
			out = append(out, fields[1])
		}
	}
	return out
}

// ParseProcNetRoute returns interface name to IPv4 default gateway.
func ParseProcNetRoute(text string) map[string]string {
	bestMetric := map[string]int{}
	bestGW := map[string]string{}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		if f[1] != "00000000" {
			continue
		}
		gw, err := hexIPv4LE(f[2])
		if err != nil || gw == "0.0.0.0" {
			continue
		}
		metric, _ := strconv.Atoi(f[6])
		prev, ok := bestMetric[f[0]]
		if !ok || metric < prev {
			bestMetric[f[0]] = metric
			bestGW[f[0]] = gw
		}
	}
	return bestGW
}

// ParseProcNetIPv6Route returns interface name to IPv6 default gateway.
func ParseProcNetIPv6Route(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		if f[0] != strings.Repeat("0", 32) || f[1] != "00" {
			continue
		}
		gw, err := hexIPv6(f[4])
		if err != nil || gw == "::" {
			continue
		}
		out[f[9]] = gw
	}
	return out
}

func hexIPv4LE(h string) (string, error) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 4 {
		return "", errString("ipv4")
	}
	return net.IPv4(b[3], b[2], b[1], b[0]).String(), nil
}

func hexIPv6(h string) (string, error) {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 16 {
		return "", errString("ipv6")
	}
	return net.IP(b).String(), nil
}

type plainError string

func (e plainError) Error() string { return string(e) }

func errString(s string) error { return plainError(s) }

// ParseBatterySysfs reads Linux power_supply capacity and status files.
func ParseBatterySysfs(capacity, status string) Battery {
	capacity = strings.TrimSpace(capacity)
	status = strings.TrimSpace(status)
	if capacity == "" && status == "" {
		return Battery{Available: false, State: "unavailable"}
	}
	pct, err := strconv.ParseFloat(capacity, 64)
	if err != nil {
		return Battery{Available: false, State: "unavailable"}
	}
	b := Battery{Available: true, Percent: pct, State: "unknown"}
	switch strings.ToLower(status) {
	case "charging":
		b.Charging = true
		b.State = "charging"
	case "discharging":
		b.State = "discharging"
	case "full":
		b.State = "full"
	case "not charging":
		b.State = "not charging"
	default:
		if status != "" {
			b.State = strings.ToLower(status)
		}
	}
	return b
}

// WindowsBundle is the JSON object produced by the agent's PowerShell probe.
type WindowsBundle struct {
	Serial       string          `json:"serial"`
	Battery      json.RawMessage `json:"battery"`
	Temperatures json.RawMessage `json:"temperatures"`
	Routes       json.RawMessage `json:"routes"`
	DNS          json.RawMessage `json:"dns"`
}

type winBattery struct {
	EstimatedChargeRemaining *float64 `json:"EstimatedChargeRemaining"`
	BatteryStatus            *int     `json:"BatteryStatus"`
}

type winTemp struct {
	InstanceName       string   `json:"InstanceName"`
	CurrentTemperature *float64 `json:"CurrentTemperature"`
}

type winRoute struct {
	InterfaceAlias    string `json:"InterfaceAlias"`
	NextHop           string `json:"NextHop"`
	DestinationPrefix string `json:"DestinationPrefix"`
}

type winDNS struct {
	InterfaceAlias  string     `json:"InterfaceAlias"`
	ServerAddresses stringList `json:"ServerAddresses"`
}

// stringList accepts a JSON string or array of strings. PowerShell 5.1 emits both.
type stringList []string

func (s *stringList) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '[' {
		var v []string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = v
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err != nil {
		return err
	}
	if one != "" {
		*s = []string{one}
	}
	return nil
}

// ParseWindowsBundle applies a PowerShell probe to a report.
func ParseWindowsBundle(raw []byte, report *Report) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	var bundle WindowsBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return err
	}
	serial := registry.NormalizeSerial(bundle.Serial)
	if serial != "" {
		report.SerialNumber = serial
		report.SerialAvailable = true
	}
	bats, err := decodeList[winBattery](bundle.Battery)
	if err != nil {
		return err
	}
	if len(bats) > 0 && bats[0].EstimatedChargeRemaining != nil {
		report.Battery = batteryFromWindows(bats[0])
	}
	temps, err := decodeList[winTemp](bundle.Temperatures)
	if err != nil {
		return err
	}
	for _, t := range temps {
		if t.CurrentTemperature == nil || t.InstanceName == "" {
			continue
		}
		c := (*t.CurrentTemperature / 10) - 273.15
		if c < -40 || c > 150 {
			continue
		}
		report.Temperatures = append(report.Temperatures, Temp{Sensor: t.InstanceName, Celsius: c})
	}
	if len(report.Temperatures) > 0 {
		report.TemperaturesAvailable = true
	}
	routes, err := decodeList[winRoute](bundle.Routes)
	if err != nil {
		return err
	}
	dnsRows, err := decodeList[winDNS](bundle.DNS)
	if err != nil {
		return err
	}
	applyWindowsNet(report, routes, dnsRows)
	return nil
}

func batteryFromWindows(b winBattery) Battery {
	out := Battery{Available: true, Percent: *b.EstimatedChargeRemaining, State: "unknown"}
	if b.BatteryStatus == nil {
		return out
	}
	switch *b.BatteryStatus {
	case 1, 4, 5:
		out.State = "discharging"
	case 2:
		out.Charging = true
		out.State = "ac"
	case 3:
		out.State = "full"
	case 6, 7, 8, 9:
		out.Charging = true
		out.State = "charging"
	default:
		out.State = "unknown"
	}
	return out
}

func applyWindowsNet(report *Report, routes []winRoute, dnsRows []winDNS) {
	gw := map[string]string{}
	for _, r := range routes {
		name := strings.ToLower(r.InterfaceAlias)
		hop := strings.TrimSpace(r.NextHop)
		if name == "" || hop == "" || hop == "0.0.0.0" || hop == "::" {
			continue
		}
		if _, ok := gw[name]; !ok {
			gw[name] = hop
		}
	}
	dns := map[string][]string{}
	seenHost := map[string]bool{}
	for _, row := range dnsRows {
		name := strings.ToLower(row.InterfaceAlias)
		var addrs []string
		for _, a := range row.ServerAddresses {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			addrs = append(addrs, a)
			if !seenHost[a] {
				seenHost[a] = true
				report.DNSServers = append(report.DNSServers, a)
			}
		}
		if len(addrs) > 0 {
			dns[name] = addrs
		}
	}
	for i := range report.Interfaces {
		key := strings.ToLower(report.Interfaces[i].Name)
		if g, ok := gw[key]; ok {
			report.Interfaces[i].Gateway = g
		}
		if d, ok := dns[key]; ok {
			report.Interfaces[i].DNS = d
		}
	}
}

func decodeList[T any](raw json.RawMessage) ([]T, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	if raw[0] == '[' {
		var list []T
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, err
		}
		return list, nil
	}
	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []T{one}, nil
}

// ApplyGateways copies parsed gateway maps onto interfaces. IPv4 wins when both exist.
func ApplyGateways(report *Report, v4, v6 map[string]string, dns []string) {
	if dns == nil {
		dns = []string{}
	}
	report.DNSServers = dns
	for i := range report.Interfaces {
		name := report.Interfaces[i].Name
		if g, ok := v4[name]; ok {
			report.Interfaces[i].Gateway = g
		} else if g, ok := v6[name]; ok {
			report.Interfaces[i].Gateway = g
		}
		if len(dns) > 0 && !report.Interfaces[i].loopback() && report.Interfaces[i].Gateway != "" {
			report.Interfaces[i].DNS = append([]string{}, dns...)
		}
	}
}

func (n NetIF) loopback() bool {
	return strings.EqualFold(n.Name, "lo") || strings.EqualFold(n.Name, "lo0")
}
