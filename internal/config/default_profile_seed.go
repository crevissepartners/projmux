package config

import "path/filepath"

// DefaultProfileSeedStateFileName records under StateDir that a first install
// decided whether to create the Default Agent profile. It is state, not a
// setting.
const DefaultProfileSeedStateFileName = "default-profile-seeded"

// DefaultProfileSeedStateFile returns the record that the Default Agent
// profile was created or found unnecessary.
func (p Paths) DefaultProfileSeedStateFile() string {
	return filepath.Join(p.StateDir, DefaultProfileSeedStateFileName)
}
