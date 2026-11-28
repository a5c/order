package telemetry

import "testing"

func TestCollectSmoke(t *testing.T) {
	r, err := Collect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if r.Hostname == "" {
		t.Fatal("hostname empty")
	}
	if r.OS == "" {
		t.Fatal("os empty")
	}
	if r.CollectedAt.IsZero() {
		t.Fatal("collected_at empty")
	}
	if len(r.Interfaces) == 0 {
		t.Fatal("expected at least one interface")
	}
	if !r.Battery.Available && r.Battery.State != "unavailable" {
		t.Fatalf("missing battery should be unavailable, got %+v", r.Battery)
	}
}
