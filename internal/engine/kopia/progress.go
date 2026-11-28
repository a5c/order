package kopia

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	hashedRE   = regexp.MustCompile(`(\d+) hashed`)
	uploadedRE = regexp.MustCompile(`uploaded ([0-9]*\.?[0-9]+) ([KMGT]?B)`)
)

// Progress is one Kopia status line reduced to files hashed and bytes uploaded.
type Progress struct {
	Files int64
	Bytes int64
	Line  string
}

// ParseProgressLine reads a Kopia snapshot progress line. Lines that are not
// progress return ok=false and still keep the text.
func ParseProgressLine(line string) (Progress, bool) {
	line = strings.TrimSpace(line)
	p := Progress{Line: line}
	if line == "" {
		return p, false
	}
	ok := false
	if m := hashedRE.FindStringSubmatch(line); len(m) == 2 {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err == nil {
			p.Files = n
			ok = true
		}
	}
	if m := uploadedRE.FindStringSubmatch(line); len(m) == 3 {
		n, err := strconv.ParseFloat(m[1], 64)
		if err == nil {
			p.Bytes = scaleBytes(n, m[2])
			ok = true
		}
	}
	return p, ok
}

func scaleBytes(n float64, unit string) int64 {
	mult := 1.0
	switch unit {
	case "KB":
		mult = 1000
	case "MB":
		mult = 1000 * 1000
	case "GB":
		mult = 1000 * 1000 * 1000
	case "TB":
		mult = 1000 * 1000 * 1000 * 1000
	}
	return int64(n * mult)
}

// Redact removes a secret from a log line.
func Redact(line, secret string) string {
	if secret == "" || line == "" {
		return line
	}
	return strings.ReplaceAll(line, secret, "***")
}
