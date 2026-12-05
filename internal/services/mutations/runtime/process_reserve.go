package runtime

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ReservedLaunchSidecar is the sidecar kind of a frozen launch. Nothing writes
// it any more; a delete still removes one an earlier build left.
const ReservedLaunchSidecar = "created-launches"

// CreatedLaunchPath is the frozen launch file of one reserved Agent.
func CreatedLaunchPath(registryPath, uid string) string {
	if registryPath == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(uid))
	return filepath.Join(filepath.Dir(filepath.Dir(registryPath)), ReservedLaunchSidecar, fmt.Sprintf("%x.json", digest[:]))
}

// RemoveCreatedLaunch deletes a deleted Agent's frozen launch; missing is success.
func RemoveCreatedLaunch(registryPath, uid string) error {
	path := CreatedLaunchPath(registryPath, uid)
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
