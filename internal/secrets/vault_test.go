package secrets

import "testing"

func TestVaultRoundTrip(t *testing.T) {
	v, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Set("home-policy", "POL-123"); err != nil {
		t.Fatal(err)
	}
	v2, err := Open(v.Dir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := v2.Resolve("secret://home-policy")
	if err != nil || got != "POL-123" {
		t.Fatalf("got %q err %v", got, err)
	}
	plain, err := v2.Resolve("not-a-secret")
	if err != nil || plain != "not-a-secret" {
		t.Fatalf("plain %q %v", plain, err)
	}
	names, err := v2.Names()
	if err != nil || len(names) != 1 || names[0] != "home-policy" {
		t.Fatalf("names %#v %v", names, err)
	}
}
