package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AgentIdleSleepFileName holds how long a process Agent stays idle before its
// owner stops the provider: a duration such as `30m`, or `off`.
const AgentIdleSleepFileName = "agent-idle-sleep"

const (
	// DefaultAgentIdleSleep applies when nothing is stored.
	DefaultAgentIdleSleep = 30 * time.Minute
	// MinAgentIdleSleep is the shortest accepted idle time.
	MinAgentIdleSleep = time.Minute
	// AgentIdleSleepOffWord stores and shows the disabled setting.
	AgentIdleSleepOffWord = "off"
)

func (p Paths) AgentIdleSleepFile() string {
	return filepath.Join(p.ConfigDir, AgentIdleSleepFileName)
}

// ParseAgentIdleSleep reads one setting word. Zero is off. false means the word
// names no setting.
func ParseAgentIdleSleep(value string) (time.Duration, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == AgentIdleSleepOffWord {
		return 0, true
	}
	after, err := time.ParseDuration(value)
	if err != nil || after < MinAgentIdleSleep {
		return 0, false
	}
	return after, true
}

// AgentIdleSleepWord spells a setting the way ParseAgentIdleSleep reads it,
// without the zero units time.Duration prints.
func AgentIdleSleepWord(after time.Duration) string {
	if after <= 0 {
		return AgentIdleSleepOffWord
	}
	word := after.String()
	if strings.HasSuffix(word, "m0s") {
		word = strings.TrimSuffix(word, "0s")
	}
	if strings.HasSuffix(word, "h0m") {
		word = strings.TrimSuffix(word, "0m")
	}
	return word
}

// LoadAgentIdleSleepFile returns the stored idle time, zero for off. Only a
// missing file means the default: a value that cannot be read or understood is
// off, so that a mistake never stops a provider.
func LoadAgentIdleSleepFile(path string) (time.Duration, error) {
	if strings.TrimSpace(path) == "" {
		return 0, nil
	}
	// #nosec G304 -- path is the resolved projmux configuration file supplied by the caller.
	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultAgentIdleSleep, nil
		}
		return 0, fmt.Errorf("read agent idle sleep file: %w", err)
	}
	after, _ := ParseAgentIdleSleep(string(content))
	return after, nil
}

// SaveAgentIdleSleepFile validates before creating directories or files.
func SaveAgentIdleSleepFile(path string, after time.Duration) error {
	if after != 0 && after < MinAgentIdleSleep {
		return fmt.Errorf("agent idle sleep %s is not off and is shorter than %s", after, MinAgentIdleSleep)
	}
	return saveAgentQuestionFile(path, AgentIdleSleepFileName, "agent idle sleep", AgentIdleSleepWord(after))
}
