package processhost

import (
	"encoding/json"
	"time"

	"github.com/crevissepartners/projmux/internal/integrations/agents/codexappserver"
)

// Compaction is a context compaction the provider reported as running.
// StartedAt is when this host observed its start, in UTC. It lives only in the
// Handle: nothing records it, so it ends with the host.
type Compaction struct {
	StartedAt time.Time `json:"startedAt"`
}

// startCompactionLocked records a running compaction. item is the provider's
// identity for it and turn the turn that owns it, each empty when the provider
// names none; a repeated report of the same one keeps its first start.
func (p *Handle) startCompactionLocked(item, turn string) {
	if p.compaction != nil && p.compactionItem == item {
		return
	}
	p.compaction = &Compaction{StartedAt: time.Now().UTC()}
	p.compactionItem, p.compactionTurn = item, turn
}

func (p *Handle) endCompactionLocked() {
	p.compaction, p.compactionItem, p.compactionTurn = nil, "", ""
}

// compactionSnapshotLocked reports the running compaction only while the
// provider can still end it: a stopping, exited or unknown host reports none.
func (p *Handle) compactionSnapshotLocked() *Compaction {
	if p.compaction == nil || p.state != "ready" && p.state != "starting" {
		return nil
	}
	running := *p.compaction
	return &running
}

// observeClaudeCompactionLocked follows the system frames of a Claude
// compaction. A status frame without a status field says nothing about it.
func (p *Handle) observeClaudeCompactionLocked(subtype string, status json.RawMessage) {
	var value string
	switch {
	case subtype == "compact_boundary", subtype == "status" && string(status) == "null":
		p.endCompactionLocked()
	case subtype == "status" && json.Unmarshal(status, &value) == nil && value == "compacting":
		p.startCompactionLocked("", "")
	}
}

// observeCompactionLocked follows the contextCompaction item. Any other item,
// or params that name none, leave the state as it is.
func (c *codexAdapter) observeCompactionLocked(n codexappserver.Notification) {
	if n.Method != "item/started" && n.Method != "item/completed" {
		return
	}
	var event struct {
		TurnID string `json:"turnId"`
		Item   struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"item"`
	}
	if json.Unmarshal(n.Params, &event) != nil || event.Item.ID == "" {
		return
	}
	switch {
	case n.Method == "item/started" && event.Item.Type == "contextCompaction":
		c.p.startCompactionLocked(event.Item.ID, event.TurnID)
	case n.Method == "item/completed" && event.Item.ID == c.p.compactionItem:
		c.p.endCompactionLocked()
	}
}
