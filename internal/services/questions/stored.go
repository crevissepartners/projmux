package questions

import (
	"context"
	"fmt"
	"maps"

	"github.com/crevissepartners/projmux/internal/config"
	coremetadata "github.com/crevissepartners/projmux/internal/core/metadata"
	"github.com/crevissepartners/projmux/internal/integrations/agents/agentquestion"
)

// hostRecords reads an Agent's held and async records. held is returned even
// when the async read fails.
func hostRecords(st *agentquestion.Store, agentUID string) (held, async []agentquestion.Record, err error) {
	held, err = st.List(agentUID)
	if err != nil {
		return nil, nil, err
	}
	async, err = st.AsyncStore().List(agentUID)
	if err != nil {
		return held, nil, err
	}
	return held, async, nil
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
func ownedSaved(st *agentquestion.Store, agentUID, id string) (agentquestion.Record, bool, error) {
	r, found, err := st.AsyncStore().Get(id)
	if err != nil {
		return agentquestion.Record{}, false, err
	}
	if found && r.AgentUID == agentUID && r.Delivery == "async" {
		return r, true, nil
	}
	r, found, err = st.Get(id)
	if err != nil {
		return agentquestion.Record{}, false, err
	}
	return r, found && r.AgentUID == agentUID, nil
}

func (c Service) emptyList(agent coremetadata.Agent) List {
	list := List{AgentUID: agent.Metadata.UID, AgentName: agent.Metadata.Name, Channel: "off", Policy: "native", Questions: []View{}}
	if c.Answering != nil && c.Answering() == config.AgentQuestionAnsweringProjmux {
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
// except that a set holding a secret prompt keeps only the answers of its other
// prompts, and a Codex held one is not answerable, as answer refuses it. The
// projection ListQuestions and the CLI read is not changed.
func (c Service) projectStored(list *List, agent coremetadata.Agent, records []agentquestion.Record, byID map[string]agentquestion.CLIAsyncRecord) {
	for _, record := range records {
		// The shared projection deletes from the record's own map.
		saved := maps.Clone(record.Answers)
		n := len(list.Questions)
		c.projectRecords(list, agent, false, []agentquestion.Record{record}, byID, true)
		if len(list.Questions) == n {
			continue
		}
		view := &list.Questions[n]
		secret := map[string]bool{}
		for _, prompt := range view.Prompts {
			if prompt.IsSecret {
				secret[answerKey(record, prompt)] = true
			}
		}
		if len(secret) == 0 {
			continue
		}
		// A key a secret prompt also has cannot be told apart: it is left out.
		kept := map[string]string{}
		for _, prompt := range view.Prompts {
			if answer, ok := saved[answerKey(record, prompt)]; ok && !secret[answerKey(record, prompt)] {
				kept[answerKey(record, prompt)] = answer
			}
		}
		view.Answers = kept
		if record.Provider == "codex" && view.Delivery == "held-question" {
			view.CanAnswer = false
		}
	}
}

// Stored projects the Agent's saved questions as they are: held, then async,
// then CLI async records, each oldest first. It asks no host, reads no
// Registry and writes nothing.
func (c Service) Stored(ctx context.Context, agent coremetadata.Agent) (List, error) {
	if err := ctx.Err(); err != nil {
		return List{}, err
	}
	st, err := c.OpenStore()
	if err != nil {
		return List{}, fmt.Errorf("agent question list: %w", err)
	}
	records, async, err := hostRecords(st, agent.Metadata.UID)
	if err != nil {
		return List{}, fmt.Errorf("agent question list: %w", err)
	}
	records = append(records, async...)
	byID := map[string]agentquestion.CLIAsyncRecord{}
	cli, err := cliHistory(st, agent.Metadata.UID, byID)
	if err != nil {
		return List{}, fmt.Errorf("agent question list: %w", err)
	}
	list := c.emptyList(agent)
	c.projectStored(&list, agent, append(records, cli...), byID)
	setItemIDs(&list, agent.Metadata.UID, async)
	return list, ctx.Err()
}

// StoredQuestion is Stored's view of one question, found by id the way answer
// and decline find a saved record. Only the namespaces up to the one holding
// it are read.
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
	cli, found, err := ownedCLI(st, agent.Metadata.UID, id)
	if err != nil {
		return View{}, fmt.Errorf("agent question list: %w", err)
	}
	if found {
		byID[id], record = cli, cli.Record
	} else if record, found, err = ownedSaved(st, agent.Metadata.UID, id); err != nil {
		return View{}, fmt.Errorf("agent question list: %w", err)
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
