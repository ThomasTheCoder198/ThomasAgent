package model

import (
	"encoding/json"
	"regexp"

	"github.com/google/uuid"
)

// CitationMarker matches a model citation, [n] or [n.k] (R10 labels): group 1 is the source number, group 2 the block.
// One pattern for the citation check and for callers that only need the cited sources.
var CitationMarker = regexp.MustCompile(`\[(\d+)(?:\.(\d+))?\]`)

// CitationLocator is providerMetadata.thomas of a source-document part (index wire contracts). Locators are ragx's
// Locator objects passed through as they came.
type CitationLocator struct {
	// AttachmentID is set only for a source that is a chat attachment (inline page or attachment_search result); its
	// KBID is then the nil UUID, written as "" on the wire, and FileID is the attachment id.
	AttachmentID *uuid.UUID `json:"attachmentId,omitempty"`
	FileID       uuid.UUID  `json:"fileId"`
	KBID         uuid.UUID  `json:"kbId"`
	FileName     string     `json:"fileName"`
	// FileVersion is the ingested version the blocks belong to (Codex round 2 #4): the Evidence Viewer keys its
	// preview cache by it, because ragx block ids are positional and survive a reingest. 0 (omitted) = unknown.
	FileVersion int               `json:"fileVersion,omitempty"`
	KBName      string            `json:"kbName"`
	Section     []string          `json:"section"`
	PageStart   *int              `json:"pageStart"`
	PageEnd     *int              `json:"pageEnd"`
	BlockIDs    []string          `json:"blockIds"`
	Score       float64           `json:"score"`
	Locators    []json.RawMessage `json:"locators"`
	// N, Title and Snippet are set on widget runs only: the visitor's locator is this subset (R10) and reads the same
	// live and from history; the frame reads the source title from the locator. The snippet is the cited blocks' text
	// cut at a word boundary.
	N       int    `json:"n,omitempty"`
	Title   string `json:"title,omitempty"`
	Snippet string `json:"snippet,omitempty"`
}

// locatorWire writes and reads a locator with kbId as a string (an attachment source has none, and the contract allows
// "") and every field in the original wire order, so stored messages and the widget layout keep their bytes.
type locatorWire struct {
	AttachmentID *uuid.UUID        `json:"attachmentId,omitempty"`
	FileID       uuid.UUID         `json:"fileId"`
	KBID         string            `json:"kbId"`
	FileName     string            `json:"fileName"`
	FileVersion  int               `json:"fileVersion,omitempty"`
	KBName       string            `json:"kbName"`
	Section      []string          `json:"section"`
	PageStart    *int              `json:"pageStart"`
	PageEnd      *int              `json:"pageEnd"`
	BlockIDs     []string          `json:"blockIds"`
	Score        float64           `json:"score"`
	Locators     []json.RawMessage `json:"locators"`
	N            int               `json:"n,omitempty"`
	Title        string            `json:"title,omitempty"`
	Snippet      string            `json:"snippet,omitempty"`
}

func (l CitationLocator) MarshalJSON() ([]byte, error) {
	wire := locatorWire{AttachmentID: l.AttachmentID, FileID: l.FileID, FileName: l.FileName, FileVersion: l.FileVersion, KBName: l.KBName,
		Section: l.Section, PageStart: l.PageStart, PageEnd: l.PageEnd, BlockIDs: l.BlockIDs, Score: l.Score, Locators: l.Locators,
		N: l.N, Title: l.Title, Snippet: l.Snippet}
	if l.KBID != uuid.Nil {
		wire.KBID = l.KBID.String()
	}
	return json.Marshal(wire)
}

func (l *CitationLocator) UnmarshalJSON(raw []byte) error {
	var wire locatorWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return err
	}
	*l = CitationLocator{AttachmentID: wire.AttachmentID, FileID: wire.FileID, FileName: wire.FileName, FileVersion: wire.FileVersion,
		KBName: wire.KBName, Section: wire.Section, PageStart: wire.PageStart, PageEnd: wire.PageEnd, BlockIDs: wire.BlockIDs,
		Score: wire.Score, Locators: wire.Locators, N: wire.N, Title: wire.Title, Snippet: wire.Snippet}
	if wire.KBID != "" {
		id, err := uuid.Parse(wire.KBID)
		if err != nil {
			return err
		}
		l.KBID = id
	}
	return nil
}

type CitationFlag struct {
	SourceID    string  `json:"sourceId"`
	Claim       string  `json:"claim"`
	Probability float64 `json:"probability"`
}

// RunUsage is the data-usage part; costUsd is null when the provider reports no cost. ContextWindow is the
// effective window of the chat model (R18), so the web's context meter needs no second lookup (index amendment 7).
type RunUsage struct {
	RunID         string   `json:"runId"`
	InputTokens   int64    `json:"inputTokens"`
	OutputTokens  int64    `json:"outputTokens"`
	CostUSD       *float64 `json:"costUsd"`
	TTFTMS        int64    `json:"ttftMs"`
	DurationMS    int64    `json:"durationMs"`
	ContextWindow int      `json:"contextWindow"`
}

// CitationMarkerWithSpace matches a marker together with the space before it, so removing it leaves "ngày [1.2]."
// as "ngày.".
var CitationMarkerWithSpace = regexp.MustCompile(`\s*\[\d+(?:\.\d+)?\]`)
