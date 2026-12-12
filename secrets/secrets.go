// Package secrets keeps credentials, like the tokens of package repositories, out of the S&D
// database and settings. They are stored in the credential store of the platform:
//
//   - Windows: Credential Manager
//   - macOS: Keychain
//   - Linux and BSD: Secret Service over D-Bus (GNOME Keyring, KWallet, KeePassXC, ...)
//   - Android: encrypted with a key from the Android Keystore (provided by the app, see Bridge)
//
// There is no plaintext fallback. If no store is available, for example on a headless server, storing
// a credential fails with ErrUnavailable and only repositories without a credential can be used.
package secrets

import (
	"errors"
	"fmt"
	"strings"
)

var (
	// ErrNotFound is returned by Get if no credential is stored under the name.
	ErrNotFound = errors.New("credential not found")
	// ErrUnavailable is returned if the platform has no usable credential store.
	ErrUnavailable = errors.New("no secure credential store is available")
)

// MaxLength is the maximum length of a credential (Windows accepts up to 2560 bytes).
const MaxLength = 2048

// Store is a secure credential store.
type Store interface {
	Get(name string) (string, error)
	Set(name string, secret string) error
	Delete(name string) error
	// Info describes the store for the user interface.
	Info() Info
}

// Info describes a store.
type Info struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Problem   string `json:"problem,omitempty"`
}

// Check rejects credentials that can't be stored or sent as a header value.
func Check(secret string) error {
	switch {
	case secret == "":
		return errors.New("the credential is empty")
	case len(secret) > MaxLength:
		return fmt.Errorf("the credential is longer than %d bytes", MaxLength)
	case strings.ContainsAny(secret, "\r\n\x00"):
		return errors.New("the credential must not contain line breaks")
	}
	return nil
}

// Memory keeps credentials in memory. It is meant for tests.
type Memory map[string]string

func (m Memory) Get(name string) (string, error) {
	if v, ok := m[name]; ok {
		return v, nil
	}
	return "", ErrNotFound
}

func (m Memory) Set(name string, secret string) error {
	if err := Check(secret); err != nil {
		return err
	}
	m[name] = secret
	return nil
}

func (m Memory) Delete(name string) error {
	delete(m, name)
	return nil
}

func (m Memory) Info() Info { return Info{Name: "Memory", Available: true} }

// Unavailable is used where no secure store exists.
type Unavailable struct {
	Reason string
}

func (u Unavailable) Get(string) (string, error) {
	return "", fmt.Errorf("%w: %s", ErrUnavailable, u.Reason)
}
func (u Unavailable) Set(string, string) error { return fmt.Errorf("%w: %s", ErrUnavailable, u.Reason) }
func (u Unavailable) Delete(string) error      { return nil }
func (u Unavailable) Info() Info               { return Info{Name: "None", Problem: u.Reason} }

// Bridge is implemented by apps that provide their own store, like the Android app. GetSecret returns
// an empty string if nothing is stored under the name.
type Bridge interface {
	GetSecret(name string) (string, error)
	SetSecret(name string, secret string) error
	DeleteSecret(name string) error
}

// BridgeStore turns a Bridge into a Store.
type BridgeStore struct {
	Bridge Bridge
	Name   string
}

func (b BridgeStore) Get(name string) (string, error) {
	v, err := b.Bridge.GetSecret(name)
	if err == nil && v == "" {
		return "", ErrNotFound
	}
	return v, err
}

func (b BridgeStore) Set(name string, secret string) error {
	if err := Check(secret); err != nil {
		return err
	}
	return b.Bridge.SetSecret(name, secret)
}

func (b BridgeStore) Delete(name string) error { return b.Bridge.DeleteSecret(name) }

func (b BridgeStore) Info() Info { return Info{Name: b.Name, Available: true} }
