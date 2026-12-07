// Package ws implements MangaHub room chat over WebSocket.
// See docs/WEBSOCKET_CONTRACT.md.
package ws

import "regexp"

// Message types.
const (
	TypeJoin    = "join"
	TypeJoined  = "joined"
	TypeMessage = "message"
	TypeSystem  = "system"
	TypeError   = "error"
)

const (
	maxFrameBytes = 4096
	maxTextRunes  = 500
)

var roomPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidRoom reports whether a room name is acceptable.
func ValidRoom(name string) bool { return roomPattern.MatchString(name) }

// Message is one JSON text frame.
type Message struct {
	Type     string `json:"type"`
	Room     string `json:"room,omitempty"`
	Username string `json:"username,omitempty"`
	Text     string `json:"text,omitempty"`
	SentAt   string `json:"sent_at,omitempty"`
	Error    string `json:"error,omitempty"`
}
