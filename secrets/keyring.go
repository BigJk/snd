//go:build !android

package secrets

import (
	"errors"
	"fmt"
	"runtime"

	"github.com/zalando/go-keyring"
)

// Keyring stores credentials in the credential store of the operating system.
type Keyring struct {
	// Service is the name the credentials are stored under.
	Service string
}

// Default returns the credential store of the operating system.
func Default() Store {
	return Keyring{Service: "Sales & Dungeons"}
}

func (k Keyring) name() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows Credential Manager"
	case "darwin":
		return "macOS Keychain"
	}
	return "Secret Service"
}

// check finds out whether the store works by looking up a name that is never written.
func (k Keyring) check() error {
	if _, err := keyring.Get(k.Service, "availability-check"); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("%w: %s: %v", ErrUnavailable, k.name(), err)
	}
	return nil
}

func (k Keyring) Get(name string) (string, error) {
	v, err := keyring.Get(k.Service, name)
	switch {
	case errors.Is(err, keyring.ErrNotFound):
		return "", ErrNotFound
	case err != nil:
		if unavailable := k.check(); unavailable != nil {
			return "", unavailable
		}
		return "", fmt.Errorf("%s: %w", k.name(), err)
	}
	return v, nil
}

func (k Keyring) Set(name string, secret string) error {
	if err := Check(secret); err != nil {
		return err
	}
	if err := k.check(); err != nil {
		return err
	}
	if err := keyring.Set(k.Service, name, secret); err != nil {
		return fmt.Errorf("%s: %w", k.name(), err)
	}
	return nil
}

func (k Keyring) Delete(name string) error {
	err := keyring.Delete(k.Service, name)
	if err == nil || errors.Is(err, keyring.ErrNotFound) || k.check() != nil {
		// Nothing can be stored in a store that isn't available.
		return nil
	}
	return fmt.Errorf("%s: %w", k.name(), err)
}

func (k Keyring) Info() Info {
	info := Info{Name: k.name(), Available: true}
	if err := k.check(); err != nil {
		info.Available, info.Problem = false, err.Error()
	}
	return info
}
