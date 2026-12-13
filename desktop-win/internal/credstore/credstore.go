package credstore

import "errors"

var ErrNotFound = errors.New("credstore: credential not found")

// Store persists sensitive PAT credentials outside plaintext config files (Windows Credential Manager on Windows).
type Store interface {
	SaveToken(accountKey, token string) error
	LoadToken(accountKey string) (string, error)
	DeleteToken(accountKey string) error
}

// TargetName returns a namespaced Windows Credential Manager target identifier.
func TargetName(accountKey string) string {
	return "KanriDesktop:" + accountKey
}

type prefixedStore struct {
	base   Store
	prefix string
}

// NewPrefixed isolates credentials per multi-account profile while preserving
// legacy keys when namespace is empty or "default".
func NewPrefixed(base Store, namespace string) Store {
	if base == nil || namespace == "" || namespace == "default" {
		return base
	}
	return &prefixedStore{base: base, prefix: namespace + ":"}
}

func (p *prefixedStore) SaveToken(accountKey, token string) error {
	return p.base.SaveToken(p.prefix+accountKey, token)
}

func (p *prefixedStore) LoadToken(accountKey string) (string, error) {
	return p.base.LoadToken(p.prefix + accountKey)
}

func (p *prefixedStore) DeleteToken(accountKey string) error {
	return p.base.DeleteToken(p.prefix + accountKey)
}
