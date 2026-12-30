package antigravity

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
)

func (c *ACP) replaying() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loadSession
}

// Recheck after reading: Run can already be waiting on stdout when
// Open sends session/load. Release the large buffer after each image.
func (c *ACP) readLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	limit := c.limit
	for {
		part, err := reader.ReadSlice('\n')
		size := len(line) + len(part)
		if err == bufio.ErrBufferFull {
			size++ // room for the required newline
		}
		if size > limit {
			if limit == c.limit && c.replaying() != "" {
				limit += base64.StdEncoding.EncodedLen(MaxImageBytes)
			}
			if size > limit {
				return nil, errProtocol
			}
		}
		if err == nil && line == nil {
			return part, nil
		}
		if err != nil && err != bufio.ErrBufferFull {
			// Discard an unfinished line. Preserve EOF so the owner can
			// distinguish child exit from loss of the output pipe.
			return nil, err
		}
		line = append(line, part...)
		if err == nil {
			return line, nil
		}
	}
}

func isReplayImage(line []byte, session string, limit int) bool {
	if session == "" {
		return false
	}
	var frame struct {
		Version           string `json:"jsonrpc"`
		Method            string
		ID, Result, Error json.RawMessage
		Params            struct {
			SessionID string
			Update    struct {
				SessionUpdate string
				Content       struct {
					Type string
					Data string
				}
			}
		}
	}
	if json.Unmarshal(line, &frame) != nil || frame.Version != "2.0" || frame.Method != "session/update" || frame.ID != nil || frame.Result != nil || frame.Error != nil {
		return false
	}
	update := frame.Params.Update
	if frame.Params.SessionID != session || update.SessionUpdate != "user_message_chunk" || update.Content.Type != "image" {
		return false
	}
	decoder := base64.NewDecoder(base64.StdEncoding, strings.NewReader(update.Content.Data))
	n, err := io.Copy(io.Discard, decoder)
	return err == nil && n <= MaxImageBytes && len(line)-base64.StdEncoding.EncodedLen(int(n)) <= limit
}
