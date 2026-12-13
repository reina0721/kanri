//go:build windows

package credstore

import (
	"errors"
	"strings"

	"github.com/danieljoos/wincred"
)

// WindowsStore stores PAT secrets in the Windows Credential Manager (DPAPI-backed, per-user).
type WindowsStore struct{}

func New() Store {
	return &WindowsStore{}
}

func (w *WindowsStore) SaveToken(accountKey, token string) error {
	if strings.TrimSpace(accountKey) == "" || strings.TrimSpace(token) == "" {
		return errors.New("credstore: accountKey and token are required")
	}
	cred := wincred.NewGenericCredential(TargetName(accountKey))
	cred.UserName = accountKey
	cred.CredentialBlob = []byte(token)
	cred.Persist = wincred.PersistLocalMachine
	return cred.Write()
}

func (w *WindowsStore) LoadToken(accountKey string) (string, error) {
	if strings.TrimSpace(accountKey) == "" {
		return "", ErrNotFound
	}
	cred, err := wincred.GetGenericCredential(TargetName(accountKey))
	if err != nil {
		return "", ErrNotFound
	}
	return string(cred.CredentialBlob), nil
}

func (w *WindowsStore) DeleteToken(accountKey string) error {
	if strings.TrimSpace(accountKey) == "" {
		return nil
	}
	cred, err := wincred.GetGenericCredential(TargetName(accountKey))
	if err != nil {
		return nil
	}
	return cred.Delete()
}
