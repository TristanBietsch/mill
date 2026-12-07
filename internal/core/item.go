package core

import (
	"encoding/json"
	"time"
)

// Item is the unit of data flowing between nodes.
type Item struct {
	Data  json.RawMessage `json:"data"`
	Files []FileRef       `json:"files,omitempty"`
	WS    *WorkspaceRef   `json:"ws,omitempty"`
	Meta  ItemMeta        `json:"meta"`
}

// ItemMeta says where an item came from.
type ItemMeta struct {
	ID      string    `json:"id"` // "<node-run>/<port>/<index>", e.g. "plan@1/out/0"
	Run     RunID     `json:"run"`
	Node    string    `json:"node"`
	Port    string    `json:"port"`
	Index   int       `json:"index"`
	Parents []string  `json:"parents,omitempty"`
	TS      time.Time `json:"ts"`
}

// FileRef points at a file attached to an item.
type FileRef struct {
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"` // local read-only view; filled at delivery, never stored
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	MIME   string `json:"mime,omitempty"`
}

// WorkspaceRef points at the workspace an item was produced in.
type WorkspaceRef struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // git | dir | volume
	Path   string `json:"path"`
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"` // commit sha at creation
}

// Usage is what a part reports it consumed. Money is integer micro-USD;
// floats never touch money.
type Usage struct {
	TokensIn, TokensOut, TokensCache int64
	CostMicroUSD                     int64
	Model                            string
}
