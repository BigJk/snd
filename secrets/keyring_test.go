//go:build !android

package secrets

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestKeyring stores, reads and deletes a credential in the credential store of the operating system.
// It only runs with SND_KEYRING_TEST=1, because it needs a usable store and writes to it.
func TestKeyring(t *testing.T) {
	if os.Getenv("SND_KEYRING_TEST") != "1" {
		t.Skip("set SND_KEYRING_TEST=1 to test the credential store of the operating system")
	}

	k := Keyring{Service: fmt.Sprintf("Sales & Dungeons Test %d", time.Now().UnixNano())}
	if info := k.Info(); !info.Available {
		t.Fatalf("store not available: %s", info.Problem)
	}
	t.Cleanup(func() { _ = k.Delete("repository/test") })

	if _, err := k.Get("repository/test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	for _, secret := range []string{"first-token", "second-token"} {
		if err := k.Set("repository/test", secret); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Get("repository/test"); err != nil || got != secret {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if err := k.Delete("repository/test"); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Get("repository/test"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestUnavailableStoreKeepsNothing(t *testing.T) {
	s := Unavailable{Reason: "test"}
	if err := s.Set("name", "token"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Set: %v", err)
	}
	if _, err := s.Get("name"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("Get: %v", err)
	}
}

func TestCheck(t *testing.T) {
	for _, bad := range []string{"", "a\nb", "a\rb", string(make([]byte, MaxLength+1))} {
		if Check(bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := Check("token"); err != nil {
		t.Error(err)
	}
}
