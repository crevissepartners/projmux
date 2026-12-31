package questions

import (
	"context"
	"errors"
	"fmt"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
)

// heldStore is the file an Agent's held questions are saved in. Antigravity
// forms have their own, which an owner from before them never reads.
func heldStore(st *agentquestion.Store, agent coremetadata.Agent) *agentquestion.Store {
	if antigravity(agent) {
		return st.FormStore()
	}
	return st
}

func antigravity(agent coremetadata.Agent) bool {
	return coremetadata.NormalizeProvider(agent.Spec.Provider) == "antigravity"
}

// hostRecords reads an Agent's held and async records. held is returned even
// when the async read fails.
func hostRecords(st *agentquestion.Store, agent coremetadata.Agent) (held, async []agentquestion.Record, err error) {
	held, err = heldStore(st, agent).List(agent.Metadata.UID)
	if err != nil {
		return nil, nil, err
	}
	async, err = st.AsyncStore().List(agent.Metadata.UID)
	if err != nil {
		return held, nil, err
	}
	return held, async, nil
}

// savedRead collects what a read that survives a damaged file could not read:
// the View.Delivery of each such file and its error.
type savedRead struct {
	unreadable []string
	errs       []error
}

func (r *savedRead) note(delivery string, err error) {
	if err != nil {
		r.unreadable = append(r.unreadable, delivery)
		r.errs = append(r.errs, err)
	}
}

// failed is the error of a read that no saved question file answered.
func (r *savedRead) failed() error {
	if len(r.errs) < len(savedDeliveries) {
		return nil
	}
	return errors.Join(r.errs...)
}

// savedDeliveries is the View.Delivery of each saved question file.
var savedDeliveries = []string{deliveryHeld, deliveryAsync, deliveryCLIAsync}

const (
	deliveryHeld     = "held-question"
	deliveryAsync    = "async"
	deliveryCLIAsync = "async-message"
)

// readableHostRecords is hostRecords for a read that survives a damaged file:
// each file is read on its own, and one that cannot be read is noted in r.
func readableHostRecords(st *agentquestion.Store, agent coremetadata.Agent, r *savedRead) (held, async []agentquestion.Record) {
	held, err := heldStore(st, agent).List(agent.Metadata.UID)
	r.note(deliveryHeld, err)
	async, err = st.AsyncStore().List(agent.Metadata.UID)
	r.note(deliveryAsync, err)
	return held, async
}

// cliHistory reads an Agent's CLI async records and files each in byID.
func cliHistory(st *agentquestion.Store, agentUID string, byID map[string]agentquestion.CLIAsyncRecord) ([]agentquestion.Record, error) {
	cli, err := st.CLIAsyncStore().List(agentUID)
	if err != nil {
		return nil, err
	}
	var records []agentquestion.Record
	for _, r := range cli {
		byID[r.ID] = r
		records = append(records, r.Record)
	}
	return records, nil
}

// ownedCLI reads the Agent's CLI async record of id.
func ownedCLI(st *agentquestion.Store, agentUID, id string) (agentquestion.CLIAsyncRecord, bool, error) {
	r, found, err := st.CLIAsyncStore().Get(id)
	if err != nil {
		return agentquestion.CLIAsyncRecord{}, false, err
	}
	return r, found && r.AgentUID == agentUID, nil
}

// ownedSaved reads the Agent's async record of id and, without one, its held
// record. An async record is read first, so an unreadable held store does not
// hide it.
func ownedSaved(st *agentquestion.Store, agent coremetadata.Agent, id string) (agentquestion.Record, bool, error) {
	r, found, err := ownedAsync(st, agent.Metadata.UID, id)
	if err != nil || found {
		return r, found, err
	}
	return ownedHeld(st, agent, id)
}

func ownedAsync(st *agentquestion.Store, agentUID, id string) (agentquestion.Record, bool, error) {
	r, found, err := st.AsyncStore().Get(id)
	if err != nil || !found || r.AgentUID != agentUID || r.Delivery != "async" {
		return agentquestion.Record{}, false, err
	}
	return r, true, nil
}

func ownedHeld(st *agentquestion.Store, agent coremetadata.Agent, id string) (agentquestion.Record, bool, error) {
	r, found, err := heldStore(st, agent).Get(id)
	if err != nil {
		return agentquestion.Record{}, false, err
	}
	return r, found && r.AgentUID == agent.Metadata.UID, nil
}

func (c Service) emptyList(agent coremetadata.Agent) List {
	list := List{AgentUID: agent.Metadata.UID, AgentName: agent.Metadata.Name, Channel: "off", Policy: "native", Questions: []View{}}
	// Antigravity forms are always held: nothing else can show them.
	if antigravity(agent) || c.Answering != nil && c.Answering() == config.AgentQuestionAnsweringProjmux {
		list.Channel, list.Policy = "on", "projmux"
	}
	return list
}

// setItemIDs gives async views their opaque item IDs. Only records actually
// read from the async namespace supply them.
func setItemIDs(list *List, agentUID string, async []agentquestion.Record) {
	ids := map[string]string{}
	for _, r := range async {
		if r.AgentUID == agentUID && r.Delivery == "async" {
			ids[r.ID] = r.RequestID
		}
	}
	for i := range list.Questions {
		if v := &list.Questions[i]; v.Delivery == "async" {
			v.ItemID = ids[v.ID]
		}
	}
}

// answerKey is the key record's saved answers hold prompt's answer under. The
// store that wrote the record decides it, not the provider alone:
//   - The CLI async store (Delivery async-message) keys by question text
//     whatever the provider: its Resolve and load check ValidateAnswers, and its
//     result message reads Answers by text.
//   - The held store keys a Codex answer by question ID and any other by text
//     (Record.validateAnswers, which Store.Answer checks).
//   - The async store holds no answers (validRecord).
//
// A key of one prompt can spell the other field of another.
func answerKey(record agentquestion.Record, prompt Prompt) string {
	if record.Provider == "codex" && record.Delivery != "async-message" {
		return prompt.ID
	}
	return prompt.Question
}

// projectStored appends the stored view of each record: the shared projection,
// which also withholds a secret prompt's answer and a Codex held secret's
// CanAnswer (withholdSecrets).
func (c Service) projectStored(list *List, agent coremetadata.Agent, records []agentquestion.Record, byID map[string]agentquestion.CLIAsyncRecord) {
	for _, record := range records {
		c.projectRecords(list, agent, false, []agentquestion.Record{record}, byID, true)
	}
}

// Stored projects the Agent's saved questions as they are: held, then async,
// then CLI async records, each oldest first. A file that cannot be read is
// named in UnreadableDeliveries and does not hide the others; only when none
// can be read does Stored fail. It asks no host, reads no Registry and writes
// nothing.
func (c Service) Stored(ctx context.Context, agent coremetadata.Agent) (List, error) {
	if err := ctx.Err(); err != nil {
		return List{}, err
	}
	st, err := c.OpenStore()
	if err != nil {
		return List{}, fmt.Errorf("agent question list: %w", err)
	}
	var saved savedRead
	records, async := readableHostRecords(st, agent, &saved)
	records = append(records, async...)
	byID := map[string]agentquestion.CLIAsyncRecord{}
	cli, err := cliHistory(st, agent.Metadata.UID, byID)
	saved.note(deliveryCLIAsync, err)
	if err := saved.failed(); err != nil {
		return List{}, fmt.Errorf("agent question list: %w", err)
	}
	list := c.emptyList(agent)
	list.UnreadableDeliveries = saved.unreadable
	c.projectStored(&list, agent, append(records, cli...), byID)
	setItemIDs(&list, agent.Metadata.UID, async)
	return list, ctx.Err()
}

// StoredQuestion is Stored's view of one question, looked up in the order
// answer and decline use. Only the namespaces up to the one holding it are
// read, and one that cannot be read does not hide the question in the next.
// When no readable file holds id, a file that could not be read is the error:
// the question may be in it, so it is not reported as not found.
func (c Service) StoredQuestion(ctx context.Context, agent coremetadata.Agent, id string) (View, error) {
	if err := ctx.Err(); err != nil {
		return View{}, err
	}
	notFound := Refuse("agent question list", agent, questionReasonNotFound, fmt.Sprintf("has no question %q", id))
	if !agentquestion.ValidID(id) {
		return View{}, notFound
	}
	st, err := c.OpenStore()
	if err != nil {
		return View{}, fmt.Errorf("agent question list: %w", err)
	}
	byID := map[string]agentquestion.CLIAsyncRecord{}
	var record agentquestion.Record
	cli, found, cliErr := ownedCLI(st, agent.Metadata.UID, id)
	if found {
		byID[id], record = cli, cli.Record
	} else {
		var asyncErr, heldErr error
		if record, found, asyncErr = ownedAsync(st, agent.Metadata.UID, id); !found {
			record, found, heldErr = ownedHeld(st, agent, id)
		}
		if err := errors.Join(cliErr, asyncErr, heldErr); !found && err != nil {
			return View{}, fmt.Errorf("agent question list: %w", err)
		}
	}
	if !found {
		return View{}, notFound
	}
	list := c.emptyList(agent)
	c.projectStored(&list, agent, []agentquestion.Record{record}, byID)
	setItemIDs(&list, agent.Metadata.UID, []agentquestion.Record{record})
	// A record whose questions do not parse is in no list either.
	if len(list.Questions) == 0 {
		return View{}, notFound
	}
	return list.Questions[0], ctx.Err()
}
