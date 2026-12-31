package guard

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	saltName    = "salt"
	cleanName   = "clean"
	typedPrefix = "typed-"

	onlyOwnerDir  = 0o700
	onlyOwnerFile = 0o600
)

// store remembers one session in a folder of small files. Hooks can run at the
// same time, and separate files can't overwrite each other's changes. No file
// holds an address or a text. If any of them is deleted, Fend only asks more.
type store struct {
	parent string
	dir    string
}

func openStore(parent, sessionID string) store {
	name := sha256.Sum256([]byte(sessionID))
	return store{parent: parent, dir: filepath.Join(parent, hex.EncodeToString(name[:]))}
}

// create makes the folder of a new session. A session that is already known
// stays as it is, so a second start can't make it clean again.
func (s store) create(clean bool) error {
	if exists(s.dir) {
		return nil
	}
	if err := os.MkdirAll(s.parent, onlyOwnerDir); err != nil {
		return err
	}
	// Filled first and renamed then, so nobody sees half a session.
	unfinished, err := os.MkdirTemp(s.parent, "new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(unfinished)

	salt := make([]byte, sha256.Size)
	rand.Read(salt)
	if err := os.WriteFile(filepath.Join(unfinished, saltName), salt, onlyOwnerFile); err != nil {
		return err
	}
	if clean {
		if err := os.WriteFile(filepath.Join(unfinished, cleanName), nil, onlyOwnerFile); err != nil {
			return err
		}
	}
	if err := os.Rename(unfinished, s.dir); err != nil && !exists(s.dir) {
		return err
	}
	return nil
}

func (s store) isClean() bool {
	return exists(filepath.Join(s.dir, cleanName))
}

// mark says that the session has read outside text. There is no way back.
func (s store) mark() error {
	err := os.Remove(filepath.Join(s.dir, cleanName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("mark the session: %w", err)
	}
	return nil
}

func (s store) hasTyped(target destination) bool {
	path, err := s.typedPath(target)
	return err == nil && exists(path)
}

func (s store) learn(target destination) error {
	path, err := s.typedPath(target)
	// Without its salt the session learns nothing, so Fend asks.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(path, nil, onlyOwnerFile)
}

func (s store) typedPath(target destination) (string, error) {
	salt, err := os.ReadFile(filepath.Join(s.dir, saltName))
	if err != nil {
		return "", err
	}
	hash := hmac.New(sha256.New, salt)
	hash.Write([]byte(string(target.kind) + ":" + target.value))
	return filepath.Join(s.dir, typedPrefix+hex.EncodeToString(hash.Sum(nil))), nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
