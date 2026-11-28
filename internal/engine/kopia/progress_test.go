package kopia

import "testing"

func TestParseProgressLine(t *testing.T) {
	line := "* 0 hashing, 2 hashed (204.8 KB), 0 cached (0 B), uploaded 1.5 MB, estimating..."
	p, ok := ParseProgressLine(line)
	if !ok || p.Files != 2 || p.Bytes != 1500000 {
		t.Fatalf("%+v ok=%v", p, ok)
	}
	bytesLine := "uploaded 192 B"
	p, ok = ParseProgressLine(bytesLine)
	if !ok || p.Bytes != 192 {
		t.Fatalf("%+v", p)
	}
	if _, ok := ParseProgressLine("Running full maintenance..."); ok {
		t.Fatal("maintenance is not progress")
	}
	if got := Redact("password=s3cret in s3cret", "s3cret"); got != "password=*** in ***" {
		t.Fatal(got)
	}
}
