package xjb_encryption

import "testing"

func TestLibXJBVersion(t *testing.T) {
	got := GetEncryptionLibVersion()
	t.Logf("libxjb version = %q", got)
	if got != "v0.0.91" {
		t.Fatalf("libxjb version = %q, want v0.0.91", got)
	}
}
