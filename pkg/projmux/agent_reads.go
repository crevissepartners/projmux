package projmux

import (
	"context"
	"sync"

	"github.com/crevissepartners/projmux/internal/config"
	metadata "github.com/crevissepartners/projmux/internal/core/metadata"
	store "github.com/crevissepartners/projmux/internal/integrations/metadata"
	"github.com/crevissepartners/projmux/internal/services/resources"
	"github.com/crevissepartners/projmux/pkg/projmux/core"
)

// AgentReads reads the questions, approvals and process hosts of many Agents
// with one Registry read. Each method returns what the Client method it names
// returns, with the same refusals. It writes nothing and is safe for concurrent
// use.
//
// Every place that method reads the Registry stats the file: the held Registry
// is used while the file is the same one, and it is read again there when the
// file changed. So a change made during a read is judged as the Client method
// judges it, and the file is opened once plus once per change seen, whatever
// the number of Agents. A read whose stats before and after differ, or that
// fails, is not reused. Nor is one the file alone did not decide, an empty file
// or an older schema: that is read again at every place.
type AgentReads struct {
	// client is the Client whose Registry reads go through load.
	client Client

	mu       sync.Mutex
	held     bool
	identity store.RegistryFileIdentity
	// registry is shared by every read; none of them may change it.
	registry metadata.Registry
}

// NewAgentReads returns a shared reader over the Client's paths. It reads no
// file.
func (c *Client) NewAgentReads() *AgentReads {
	r := &AgentReads{client: *c}
	r.client.loadRegistry = r.load
	return r
}

// ListQuestionsWithSource is Client.ListQuestionsWithOptions with
// IncludeSource.
func (r *AgentReads) ListQuestionsWithSource(ctx context.Context, agentRef string) (core.QuestionList, error) {
	return r.client.ListQuestionsWithOptions(ctx, agentRef, core.QuestionListOptions{IncludeSource: true})
}

// ListApprovalsFileOnly is Client.ListApprovalsWithOptions with FileOnly.
func (r *AgentReads) ListApprovalsFileOnly(ctx context.Context, agentRef string) (core.ApprovalList, error) {
	return r.client.ListApprovalsWithOptions(ctx, agentRef, core.ApprovalListOptions{FileOnly: true})
}

// ReadStoredQuestions is Client.ReadStoredQuestions.
func (r *AgentReads) ReadStoredQuestions(ctx context.Context, agentRef string) (core.QuestionList, error) {
	return r.client.ReadStoredQuestions(ctx, agentRef)
}

// ReadStoredQuestion is Client.ReadStoredQuestion.
func (r *AgentReads) ReadStoredQuestion(ctx context.Context, agentRef, questionID string) (core.QuestionView, error) {
	return r.client.ReadStoredQuestion(ctx, agentRef, questionID)
}

// ReadRegistrySnapshot is Client.ReadRegistrySnapshot.
func (r *AgentReads) ReadRegistrySnapshot(ctx context.Context) (core.RegistrySnapshot, error) {
	return r.client.ReadRegistrySnapshot(ctx)
}

// ReadAgentProcess is Client.ReadAgentProcess. Only the Registry read is shared:
// no call reuses an earlier answer about the host.
func (r *AgentReads) ReadAgentProcess(ctx context.Context, req core.AgentProcessRequest) (core.AgentProcessSnapshot, error) {
	return r.client.ReadAgentProcess(ctx, req)
}

// loadAgentReadsRegistry is resources.Load that also reports whether the file's
// content alone decided the result. Replaced only by package tests.
var loadAgentReadsRegistry = func(paths config.Paths) (metadata.Registry, bool, error) {
	registry, decided, err := store.NewDefaultStore(paths).LoadDegradedReadOnlyDecided()
	if err != nil {
		return registry, false, &resources.Failure{Code: "registry-unavailable", Cause: err}
	}
	return registry, decided, nil
}

// load is the Registry read of the shared reader. The lock makes concurrent
// first reads one read.
func (r *AgentReads) load() (metadata.Registry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	before, beforeErr := statSnapshotRegistry(r.client.paths)
	if r.held && beforeErr == nil && before == r.identity {
		return r.registry, nil
	}
	r.held = false
	registry, decided, err := loadAgentReadsRegistry(r.client.paths)
	if err != nil {
		return registry, err
	}
	if decided && beforeErr == nil {
		if after, afterErr := statSnapshotRegistry(r.client.paths); afterErr == nil && after == before {
			r.held, r.identity, r.registry = true, after, registry
		}
	}
	return registry, nil
}

// readRegistry is the Registry read of the question, approval, snapshot and
// process reads: a shared reader's when this Client serves one, else the file.
func (c *Client) readRegistry() (metadata.Registry, error) {
	if c.loadRegistry != nil {
		return c.loadRegistry()
	}
	return resources.Load(c.paths)
}
