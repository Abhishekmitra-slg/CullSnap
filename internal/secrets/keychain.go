package secrets

import "github.com/zalando/go-keyring"

// keychainService is apart from the service of the cloud sign-in tokens.
const keychainService = "CullSnap AI keys"

// keychain is what a store needs of the system's keychain. Tests give a store one
// of their own, so that they never touch a real keychain. Errors are those of
// go-keyring.
type keychain interface {
	Get(id string) (string, error)
	Set(id, value string) error
	Delete(id string) error
}

type systemKeychain struct{}

func (systemKeychain) Get(id string) (string, error) { return keyring.Get(keychainService, id) }

func (systemKeychain) Set(id, value string) error { return keyring.Set(keychainService, id, value) }

func (systemKeychain) Delete(id string) error { return keyring.Delete(keychainService, id) }
