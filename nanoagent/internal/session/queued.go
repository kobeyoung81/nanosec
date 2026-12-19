package session

import (
	"bufio"
	"encoding/json"
	"os"
	"sort"
	"strings"

	"github.com/kobeyoung81/nanosec/nanoprotocol"
)

// QueuedSession is one session whose durable metadata still holds messages
// queued behind a pending question.
type QueuedSession struct {
	SessionID string
	Messages  []nanoprotocol.InboundMessage
}

// SessionIDs lists every session file in the store directory. Only `.jsonl`
// files count; the id is recovered from the file name the same way filePath
// encodes it.
func (s *Store) SessionIDs() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".jsonl")
		ids = append(ids, strings.ReplaceAll(name, "_", ":"))
	}
	sort.Strings(ids)
	return ids, nil
}

// QueuedSessions scans the first line (metadata) of every session file and
// returns only the sessions whose `_question_queue` holds at least one message.
// Session bodies are never read: startup recovery must stay cheap.
func (s *Store) QueuedSessions() ([]QueuedSession, error) {
	ids, err := s.SessionIDs()
	if err != nil {
		return nil, err
	}
	var out []QueuedSession
	for _, id := range ids {
		msgs := queuedMessagesOnDisk(s.filePath(id))
		if len(msgs) == 0 {
			continue
		}
		out = append(out, QueuedSession{SessionID: id, Messages: msgs})
	}
	return out, nil
}

func queuedMessagesOnDisk(path string) []nanoprotocol.InboundMessage {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	if !scanner.Scan() {
		return nil
	}
	var head struct {
		Type     string            `json:"_type"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &head); err != nil || head.Type != "metadata" {
		return nil
	}
	raw := head.Metadata["_question_queue"]
	if raw == "" {
		return nil
	}
	var queue []nanoprotocol.InboundMessage
	if err := json.Unmarshal([]byte(raw), &queue); err != nil {
		return nil
	}
	return queue
}
