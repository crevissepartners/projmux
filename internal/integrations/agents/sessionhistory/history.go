// Package sessionhistory keeps the append-only record of which provider
// conversations a Claude, Codex or Antigravity Agent has moved through.
//
// The Registry holds one conversation per Agent: `status.sessionRef` is
// overwritten when the Agent moves to another conversation (a `/clear`, a
// resume of another session). This package is the memory of the refs it
// replaced. It lives outside the Registry on purpose: the Registry schema and
// its version stay exactly as they are, and a history that only grows has no
// business inside a file every transaction rewrites.
//
// The file is one JSON object per line. Writers only ever append a complete
// line; readers skip a line they cannot parse and count it. The observed rows
// and the Registry's current row never read a provider transcript: their
// transcript path is the one the provider hook reported, recorded as a path.
// The one reader of transcript contents is Backfill (backfill.go), run only by
// the explicit `agent sessions backfill` command: it opens the top-level Claude
// transcripts read-only and uses them for nothing but attributing a past
// session to the Agent its delivered coordination frames name. Attribute
// (attribute.go), run only by the explicit `agent sessions attribute`, reads
// nothing but this file and the current Registry.
package sessionhistory

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	localstate "github.com/crevissepartners/projmux/internal/state"
)

// FileName is the history file inside the projmux state directory, next to
// the Registry directory, `termination-receipts.jsonl`, and
// `deletion-records.jsonl`.
const FileName = "agent-session-history.jsonl"

const (
	ProviderClaude      = "claude"
	ProviderCodex       = "codex"
	ProviderAntigravity = "antigravity"
)

// Supported reports whether conversations of provider are recorded.
func Supported(provider string) bool {
	return provider == ProviderClaude || provider == ProviderCodex || provider == ProviderAntigravity
}

// Source says where one row came from.
type Source string

const (
	// SourceObserved is a line a projmux writer appended when it committed a
	// Claude Agent's move to a different conversation.
	SourceObserved Source = "observed"
	// SourceCurrent is added by the read side for the conversation the
	// Registry currently records for the Agent. It is never written to the
	// file.
	SourceCurrent Source = "current"
	// SourceEstimated is a row Backfill reconstructed after the fact from a
	// transcript that predates this history: the session's delivered
	// projmux coordination frames name exactly one target Agent. It is the
	// only source that carries lastRecordAt.
	SourceEstimated Source = "estimated"
)

// Record is one row. The JSON keys are a stable contract: the file stores
// them and `agent sessions list -o json` prints them.
//
// ProjectUID, WindowUID, and AgentName are the Agent's affiliation, a
// snapshot of the working Registry at write time (ResolveAffiliation). An
// observed row carries each key only as far as the Agent -> Window -> Project
// chain resolved then; a key is empty (and omitted) when its link was
// missing, and nothing is guessed. Rows written before the keys existed, and
// the current and estimated rows, carry none of them.
//
// AffiliationBasis says where a row's affiliation came from when it is not
// its writer's own transaction. Observed rows leave it empty: their
// affiliation is the one recorded at write time. Only Attribute
// (attribute.go), run by the explicit `agent sessions attribute`, writes it,
// as `registry`: the affiliation the current Registry gave an older row's
// Agent when the user ran it.
type Record struct {
	AgentUID       string    `json:"agentUID"`
	Provider       string    `json:"provider"`
	SessionID      string    `json:"sessionId"`
	TranscriptPath string    `json:"transcriptPath"`
	ObservedAt     time.Time `json:"observedAt"`
	Source         Source    `json:"source"`
	// LastRecordAt is the timestamp of the transcript's last record. Only an
	// estimated row carries it (its observedAt is the first record's); an
	// observed or current row omits the key.
	LastRecordAt *time.Time `json:"lastRecordAt,omitempty"`
	ProjectUID   string     `json:"projectUID,omitempty"`
	WindowUID    string     `json:"windowUID,omitempty"`
	AgentName    string     `json:"agentName,omitempty"`
	// AffiliationBasis is BasisRegistry on a row Attribute wrote, and empty
	// on every other row.
	AffiliationBasis Basis `json:"affiliationBasis,omitempty"`
}

// normalized returns record with its instants in UTC.
func (r Record) normalized() Record {
	r.ObservedAt = r.ObservedAt.UTC()
	if r.LastRecordAt != nil {
		last := r.LastRecordAt.UTC()
		r.LastRecordAt = &last
	}
	return r
}

// frame is the one on-disk encoding of a row: the JSON object between a
// leading and a trailing newline.
func frame(record Record) ([]byte, error) {
	body, err := json.Marshal(record.normalized())
	if err != nil {
		return nil, fmt.Errorf("agent session history: marshal record: %w", err)
	}
	framed := make([]byte, 0, len(body)+2)
	framed = append(framed, '\n')
	framed = append(framed, body...)
	return append(framed, '\n'), nil
}

// validForAppend refuses a row no reader would keep.
func validForAppend(record Record) error {
	if !Supported(record.Provider) || strings.TrimSpace(record.AgentUID) == "" || strings.TrimSpace(record.SessionID) == "" {
		return fmt.Errorf("agent session history: refusing an incomplete record for agent %q", record.AgentUID)
	}
	return nil
}

// Path is the history file of one state directory.
func Path(stateDir string) string {
	return filepath.Join(stateDir, FileName)
}

// RecordFor projects a Claude session, Codex thread or Antigravity conversation
// ref onto the existing row format. Codex has no transcript path in this contract.
func RecordFor(agentUID string, ref *coremetadata.AgentSessionRef, source Source) (Record, bool) {
	agentUID = strings.TrimSpace(agentUID)
	if agentUID == "" || ref == nil {
		return Record{}, false
	}
	var sessionID, transcriptPath string
	switch ref.Provider {
	case ProviderClaude:
		if ref.Claude == nil {
			return Record{}, false
		}
		sessionID, transcriptPath = strings.TrimSpace(ref.Claude.SessionID), ref.Claude.TranscriptPath
	case ProviderCodex:
		if ref.Codex == nil {
			return Record{}, false
		}
		sessionID = strings.TrimSpace(ref.Codex.ThreadID)
	case ProviderAntigravity:
		if ref.Antigravity == nil {
			return Record{}, false
		}
		sessionID, transcriptPath = strings.TrimSpace(ref.Antigravity.ConversationID), ref.Antigravity.TranscriptPath
	default:
		return Record{}, false
	}
	if sessionID == "" {
		return Record{}, false
	}
	return Record{
		AgentUID:       agentUID,
		Provider:       ref.Provider,
		SessionID:      sessionID,
		TranscriptPath: transcriptPath,
		ObservedAt:     ref.ObservedAt.UTC(),
		Source:         source,
	}, true
}

// Affiliation is where an Agent sat in the Registry: its own name, its
// Window, and that Window's Project.
type Affiliation struct {
	ProjectUID string
	WindowUID  string
	AgentName  string
}

// ResolveAffiliation reads agentUID's affiliation from reg, link by link: the
// Agent's name when the Agent exists, its Window when the Agent's ownerRef is
// a Window that exists, and that Window's Project when the Window's ownerRef
// is a Project that exists. Each key is set only as far as the chain holds;
// a nil Registry or a missing Agent is the empty Affiliation.
func ResolveAffiliation(reg *coremetadata.Registry, agentUID string) Affiliation {
	var affiliation Affiliation
	agentUID = strings.TrimSpace(agentUID)
	if reg == nil || agentUID == "" {
		return affiliation
	}
	agent, ok := reg.Agent(agentUID)
	if !ok {
		return affiliation
	}
	affiliation.AgentName = agent.Metadata.Name
	owner := agent.Metadata.OwnerRef
	if owner == nil || owner.Kind != coremetadata.KindWindow {
		return affiliation
	}
	window, ok := reg.Window(owner.UID)
	if !ok {
		return affiliation
	}
	affiliation.WindowUID = window.Metadata.UID
	owner = window.Metadata.OwnerRef
	if owner == nil || owner.Kind != coremetadata.KindProject {
		return affiliation
	}
	if project, ok := reg.Project(owner.UID); ok {
		affiliation.ProjectUID = project.Metadata.UID
	}
	return affiliation
}

// complete reports whether the whole Agent -> Window -> Project chain
// resolved.
func (a Affiliation) complete() bool {
	return a.ProjectUID != "" && a.WindowUID != "" && a.AgentName != ""
}

// ObservedRecordFor is the one constructor of an observed row: RecordFor with
// SourceObserved, plus the Agent's affiliation resolved from reg, which a
// writer passes as the working Registry of the transaction that committed the
// ref. A chain that does not resolve leaves the affiliation keys empty; it
// never refuses the row.
func ObservedRecordFor(reg *coremetadata.Registry, agentUID string, ref *coremetadata.AgentSessionRef) (Record, bool) {
	record, ok := RecordFor(agentUID, ref, SourceObserved)
	if !ok {
		return Record{}, false
	}
	affiliation := ResolveAffiliation(reg, record.AgentUID)
	record.ProjectUID, record.WindowUID, record.AgentName = affiliation.ProjectUID, affiliation.WindowUID, affiliation.AgentName
	return record, true
}

// Append adds one complete line to the history file of stateDir.
//
// The line is framed with a leading and a trailing newline and written with
// one O_APPEND write, like the termination journal: the leading delimiter
// seals a partial tail another process left behind, so a torn write costs at
// most its own line. The write also holds an exclusive flock on the file, so
// concurrent appenders cannot interleave even where a single write is not
// atomic. The lock is released before the fsync, so the next appender never
// queues behind it; Append still returns only after its own fsync. The
// directory and file are created private.
func Append(stateDir string, record Record) error {
	if strings.TrimSpace(stateDir) == "" {
		return errors.New("agent session history: no state directory")
	}
	if err := validForAppend(record); err != nil {
		return err
	}
	framed, err := frame(record)
	if err != nil {
		return err
	}
	file, err := openLocked(stateDir, os.O_WRONLY, lockWait)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(framed); err != nil {
		return fmt.Errorf("agent session history: append: %w", err)
	}
	return unlockAndSync(file)
}

// syncFile flushes a written history file. It is a variable only so tests can
// stall the fsync.
var syncFile = (*os.File).Sync

// unlockAndSync releases the lock openLocked took, then fsyncs the file, so
// the fsync runs outside the lock hold. An unlock error is ignored: closing
// the file, which every caller defers, releases the lock anyway.
func unlockAndSync(file *os.File) error {
	_ = unix.Flock(int(file.Fd()), unix.LOCK_UN)
	if err := syncFile(file); err != nil {
		return fmt.Errorf("agent session history: sync: %w", err)
	}
	return nil
}

// lockWait bounds how long an appender queues behind another one. Holders
// keep the lock for one small write, or for Backfill's or Attribute's read of
// the history file and its one append; none holds it across the fsync.
const (
	lockWait          = time.Second
	lockRetryInterval = 2 * time.Millisecond
)

// openLocked creates the private state directory and history file when
// missing, opens the file for appending with the extra access flag, and takes
// its exclusive lock. A successful write releases it before its fsync
// (unlockAndSync); on every other path it is released when the file is closed.
func openLocked(stateDir string, access int, wait time.Duration) (*os.File, error) {
	path := Path(stateDir)
	if err := localstate.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("agent session history: create state dir: %w", err)
	}
	// #nosec G304 -- the path is resolved from projmux's own state directory.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|access, localstate.PrivateFileMode)
	if err != nil {
		return nil, fmt.Errorf("agent session history: open: %w", err)
	}
	if err := lockAppend(file, wait); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("agent session history: lock: %w", err)
	}
	return file, nil
}

// lockAppend takes the exclusive advisory lock of the open history file,
// waiting at most wait. It is released by unlockAndSync, or when the file is
// closed.
func lockAppend(file *os.File, wait time.Duration) error {
	fd := int(file.Fd())
	deadline := time.Now().Add(wait)
	err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
	for errors.Is(err, unix.EWOULDBLOCK) && time.Now().Before(deadline) {
		time.Sleep(lockRetryInterval)
		err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
	}
	return err
}

// ReadResult is the parsed history file.
type ReadResult struct {
	// Records are the usable rows, in file order.
	Records []Record
	// Corrupt counts non-empty lines that were skipped: lines that are not
	// JSON, and JSON rows missing the agent uid or the session id. It is
	// counted over the whole file, not per Agent.
	Corrupt int
}

// Read parses the history file of stateDir and keeps the rows of agentUID, or
// every row when agentUID is empty. A missing file is an empty history.
func Read(stateDir, agentUID string) (ReadResult, error) {
	var result ReadResult
	if strings.TrimSpace(stateDir) == "" {
		return result, nil
	}
	// #nosec G304 -- the path is resolved from projmux's own state directory.
	file, err := os.Open(Path(stateDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return result, nil
		}
		return result, fmt.Errorf("agent session history: open: %w", err)
	}
	defer file.Close()
	return readRecords(file, agentUID)
}

// readRecords parses history lines from r; see Read.
func readRecords(r io.Reader, agentUID string) (ReadResult, error) {
	var result ReadResult
	agentUID = strings.TrimSpace(agentUID)
	reader := bufio.NewReader(r)
	for {
		line, readErr := reader.ReadBytes('\n')
		if trimmed := strings.TrimSpace(string(line)); trimmed != "" {
			var record Record
			if err := json.Unmarshal([]byte(trimmed), &record); err != nil ||
				strings.TrimSpace(record.AgentUID) == "" || strings.TrimSpace(record.SessionID) == "" {
				result.Corrupt++
			} else if agentUID == "" || record.AgentUID == agentUID {
				result.Records = append(result.Records, record.normalized())
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return result, fmt.Errorf("agent session history: read: %w", readErr)
		}
	}
	return result, nil
}

// Merge joins history rows with the Registry's current ref into one row per
// (agentUID, provider, sessionId), in time order.
//
// The rule for a conversation seen more than once:
//
//   - observedAt is the latest observation of it, so a conversation the Agent
//     returned to sorts where it was last entered;
//   - transcriptPath is the one of that latest observation that has one;
//   - lastRecordAt is the latest one any of its rows carries;
//   - source is `current` when current names it, else `observed` when any
//     row is observed, else `estimated`: a backfilled estimate never hides an
//     observation of the same conversation;
//   - projectUID, windowUID, and agentName are each, independently, the
//     non-empty value of the latest row that carries one, so a row without
//     affiliation (a current or estimated row, or an old line) never erases
//     the affiliation an observed row recorded;
//   - affiliationBasis travels with projectUID: it is the basis of the row
//     that supplied the kept projectUID.
//
// Rows are ordered by observedAt; equal instants keep their input order, with
// current last. current may be nil.
func Merge(history []Record, current *Record) []Record {
	type key struct{ agentUID, provider, sessionID string }
	rows := make([]Record, 0, len(history)+1)
	index := map[key]int{}
	affiliations := []affiliationAt{}
	add := func(record Record) {
		k := key{record.AgentUID, record.Provider, record.SessionID}
		at, seen := index[k]
		if !seen {
			index[k] = len(rows)
			rows = append(rows, record)
			var tracked affiliationAt
			tracked.observe(record)
			affiliations = append(affiliations, tracked)
			return
		}
		merged := rows[at]
		affiliations[at].observe(record)
		if !record.ObservedAt.Before(merged.ObservedAt) {
			merged.ObservedAt = record.ObservedAt
			if record.TranscriptPath != "" {
				merged.TranscriptPath = record.TranscriptPath
			}
		} else if merged.TranscriptPath == "" {
			merged.TranscriptPath = record.TranscriptPath
		}
		if record.LastRecordAt != nil && (merged.LastRecordAt == nil || record.LastRecordAt.After(*merged.LastRecordAt)) {
			merged.LastRecordAt = record.LastRecordAt
		}
		if sourceRank(record.Source) > sourceRank(merged.Source) {
			merged.Source = record.Source
		}
		rows[at] = merged
	}
	for _, record := range history {
		add(record)
	}
	if current != nil {
		row := *current
		row.Source = SourceCurrent
		add(row)
	}
	for at := range rows {
		affiliations[at].apply(&rows[at])
	}
	slices.SortStableFunc(rows, func(a, b Record) int { return a.ObservedAt.Compare(b.ObservedAt) })
	return rows
}

// affiliationAt tracks, for one merged row, each affiliation key's value and
// the observedAt of the row that supplied it.
type affiliationAt struct {
	project, window, name       string
	projectAt, windowAt, nameAt time.Time
	// basis is the affiliationBasis of the row that supplied project.
	basis Basis
}

// observe takes each non-empty affiliation key of record that is at least as
// late as the one held; equal instants keep the later row in input order.
func (a *affiliationAt) observe(record Record) {
	take := func(value *string, at *time.Time, candidate string) bool {
		if candidate != "" && (*value == "" || !record.ObservedAt.Before(*at)) {
			*value, *at = candidate, record.ObservedAt
			return true
		}
		return false
	}
	if take(&a.project, &a.projectAt, record.ProjectUID) {
		a.basis = record.AffiliationBasis
	}
	take(&a.window, &a.windowAt, record.WindowUID)
	take(&a.name, &a.nameAt, record.AgentName)
}

func (a affiliationAt) apply(record *Record) {
	record.ProjectUID, record.WindowUID, record.AgentName = a.project, a.window, a.name
	record.AffiliationBasis = a.basis
}

// sourceRank orders sources for Merge: current, then observed, then
// estimated.
func sourceRank(source Source) int {
	switch source {
	case SourceCurrent:
		return 3
	case SourceObserved:
		return 2
	case SourceEstimated:
		return 1
	default:
		return 0
	}
}

// Result is the session list of one Agent.
type Result struct {
	AgentUID string   `json:"agentUID"`
	Sessions []Record `json:"sessions"`
	// CorruptLines is ReadResult.Corrupt of the file that was read.
	CorruptLines int `json:"corruptLines"`
}

// List is the one read of an Agent's sessions: the history file of stateDir
// joined with the conversation agent's `status.sessionRef` currently records,
// through Merge. `projmux agent sessions list` prints exactly these rows. An
// unsupported Agent has no history and no current row.
func List(stateDir string, agent coremetadata.Agent) (Result, error) {
	result := Result{AgentUID: agent.Metadata.UID, Sessions: []Record{}}
	read, err := Read(stateDir, agent.Metadata.UID)
	if err != nil {
		return result, err
	}
	result.CorruptLines = read.Corrupt
	var current *Record
	if row, ok := RecordFor(agent.Metadata.UID, agent.Status.SessionRef, SourceCurrent); ok {
		current = &row
	}
	var history []Record
	for _, record := range read.Records {
		if record.Provider == agent.Spec.Provider && Supported(record.Provider) {
			history = append(history, record)
		}
	}
	result.Sessions = append(result.Sessions, Merge(history, current)...)
	return result, nil
}
