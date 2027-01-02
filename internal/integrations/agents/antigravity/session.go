package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
)

var (
	ErrLoadUnsupported   = errors.New("agy ACP does not support session load")
	ErrOptionUnavailable = errors.New("agy ACP session option unavailable")
)

// ClientCapabilities names only the requests the owner can service. In
// particular, do not offer filesystem or terminal access.
type ClientCapabilities struct {
	Elicitation *ElicitationCapability `json:"elicitation,omitempty"`
}

// ElicitationCapability offers in-band forms, never URL elicitation.
type ElicitationCapability struct {
	Form struct{} `json:"form"`
}

type Initialization struct {
	Version      int `json:"protocolVersion"`
	Capabilities struct {
		LoadSession bool `json:"loadSession"`
		Prompt      struct {
			Image bool `json:"image"`
		} `json:"promptCapabilities"`
	} `json:"agentCapabilities"`
	AuthMethods []struct {
		ID string `json:"id"`
	} `json:"authMethods"`
}

func (c *ACP) Initialize(ctx context.Context, capabilities ClientCapabilities) (Initialization, error) {
	var result Initialization
	if err := c.Call(ctx, "initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": capabilities}, &result); err != nil {
		return Initialization{}, err
	}
	if result.Version != 1 {
		return Initialization{}, errProtocol
	}
	return result, nil
}

type SessionConfig struct {
	Directory, LoadID, Model, Effort, Instructions string
	// Questions offers form elicitation. Set it only when an owner answers.
	Questions bool
	// Grok selects the Grok CLI's option names, rules metadata and errors.
	Grok bool
}

// effortOption is the session option the provider keeps reasoning effort in.
func (cfg SessionConfig) effortOption() string {
	if cfg.Grok {
		return "reasoning_effort"
	}
	return "thought_level"
}

type Session struct {
	ID           string
	Server       Initialization
	instructions string
}

// PromptText takes the owner's admission decision, not a provider update:
// replayed messages must never consume the new launch's first input.
func (s Session) PromptText(text string, first bool) string {
	if !first || s.instructions == "" {
		return text
	}
	return s.instructions + "\n\n" + text
}

type optionValue struct {
	Value   string        `json:"value"`
	Name    string        `json:"name"`
	Group   string        `json:"group"`
	Options []optionValue `json:"options"`
}

type configOption struct {
	ID      string          `json:"id"`
	Type    string          `json:"type"`
	Current json.RawMessage `json:"currentValue"`
	Options []optionValue   `json:"options"`
}

type sessionResult struct {
	ID     string         `json:"sessionId"`
	Config []configOption `json:"configOptions"`
}

// Open owns the handshake on a fresh stream. A failed load must never
// silently start a different conversation. Discard the stream on any error.
func (c *ACP) Open(ctx context.Context, cfg SessionConfig) (Session, error) {
	session, err := c.open(ctx, cfg)
	if cfg.Grok {
		err = grokRefusal(err)
	}
	return session, err
}

func (c *ACP) open(ctx context.Context, cfg SessionConfig) (Session, error) {
	if !filepath.IsAbs(cfg.Directory) {
		return Session{}, errProtocol
	}
	if cfg.LoadID != "" && !IsUUIDLike(cfg.LoadID) {
		return Session{}, ErrInvalidResumeID
	}
	var capabilities ClientCapabilities
	if cfg.Questions {
		capabilities.Elicitation = &ElicitationCapability{}
	}
	server, err := c.Initialize(ctx, capabilities)
	if err != nil {
		return Session{}, err
	}
	params := map[string]any{"cwd": cfg.Directory, "mcpServers": []any{}}
	method := "session/new"
	if cfg.LoadID != "" {
		if !server.Capabilities.LoadSession {
			return Session{}, ErrLoadUnsupported
		}
		params["sessionId"] = cfg.LoadID
		method = "session/load"
	}
	// Grok appends rules to the system prompt of a new session only. A loaded
	// session keeps its first prompt, so there they precede the first input.
	instructions := cfg.Instructions
	if cfg.Grok && cfg.LoadID == "" && instructions != "" {
		params["_meta"] = map[string]any{"rules": instructions}
		instructions = ""
	}
	var result sessionResult
	if err := c.Call(ctx, method, params, &result); err != nil {
		return Session{}, err
	}
	if cfg.LoadID != "" {
		if result.ID != "" && result.ID != cfg.LoadID {
			return Session{}, errProtocol
		}
		result.ID = cfg.LoadID
	}
	if !IsUUIDLike(result.ID) {
		return Session{}, ErrInvalidResumeID
	}
	if err := c.configure(ctx, result, cfg); err != nil {
		return Session{}, err
	}
	return Session{ID: result.ID, Server: server, instructions: instructions}, nil
}

// The server returns a replacement list after each change. A model change
// can add or remove thought levels, so never reuse the initial list.
func (c *ACP) configure(ctx context.Context, result sessionResult, cfg SessionConfig) error {
	requested := []struct{ id, want string }{{"model", cfg.Model}, {cfg.effortOption(), cfg.Effort}}
	for _, r := range requested {
		if r.want == "" {
			continue
		}
		value, current, err := result.choice(r.id, r.want)
		if err != nil && cfg.Grok {
			return result.unoffered(r.id, r.want)
		}
		if err != nil {
			return err
		}
		if current == value {
			continue
		}
		params := map[string]string{"sessionId": result.ID, "configId": r.id, "value": value}
		var updated sessionResult
		if err := c.Call(ctx, "session/set_config_option", params, &updated); err != nil {
			return err
		}
		result.Config = updated.Config
		_, actual, err := result.choice(r.id, r.want)
		if err != nil || actual != value {
			return ErrOptionUnavailable
		}
	}
	for _, r := range requested {
		if r.want == "" {
			continue
		}
		value, current, err := result.choice(r.id, r.want)
		if err != nil || current != value {
			return ErrOptionUnavailable
		}
	}
	return nil
}

func (r sessionResult) choice(id, want string) (string, string, error) {
	var current, selected string
	for _, opt := range r.Config {
		if opt.ID != id {
			continue
		}
		if selected != "" || opt.Type != "select" || json.Unmarshal(opt.Current, &current) != nil || current == "" {
			return "", "", ErrOptionUnavailable
		}
		for _, item := range opt.Options {
			values := []optionValue{item}
			if item.Group != "" {
				values = item.Options
			}
			for _, v := range values {
				match := v.Value == want
				if id == "thought_level" {
					if want == "xhigh" {
						want = "extra"
					}
					match = strings.EqualFold(v.Value, want) || strings.EqualFold(v.Name, want)
				}
				if !match {
					continue
				}
				if selected != "" || v.Value == "" {
					return "", "", ErrOptionUnavailable
				}
				selected = v.Value
			}
		}
		if selected == "" {
			return "", "", ErrOptionUnavailable
		}
	}
	if selected == "" {
		return "", "", ErrOptionUnavailable
	}
	return selected, current, nil
}
