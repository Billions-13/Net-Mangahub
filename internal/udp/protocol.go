// Package udp implements MangaHub chapter notifications over UDP.
// One datagram carries exactly one JSON object. Delivery is best-effort.
package udp

// Message types. See docs/UDP_CONTRACT.md.
const (
	TypeSubscribe    = "subscribe"
	TypeUnsubscribe  = "unsubscribe"
	TypeSubscribed   = "subscribed"
	TypeUnsubscribed = "unsubscribed"
	TypeNewChapter   = "new_chapter"
	TypeError        = "error"
)

const maxDatagram = 4096

// Message is the single wire format used in both directions.
type Message struct {
	Type          string `json:"type"`
	Token         string `json:"token,omitempty"`
	MangaID       string `json:"manga_id,omitempty"`
	Title         string `json:"title,omitempty"`
	TotalChapters int32  `json:"total_chapters,omitempty"`
	ReleasedAt    string `json:"released_at,omitempty"`
	Error         string `json:"error,omitempty"`
}
