package service

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const (
	sourceIDPrefix = "S"
	titleSeparator = " › "
	labelFormat    = "[%d.%d]"
	labelOpen      = "["
	labelClose     = "]"
	labelDot       = "."
)

type evidenceBlock struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// sourceRegistry numbers sources run-wide (R10) and keeps their blocks for the citation check (2b-8).
type sourceRegistry struct {
	mu      sync.Mutex
	byChunk map[string]int
	blocks  map[int][]evidenceBlock
	next    int
}

func newSourceRegistry() *sourceRegistry {
	return &sourceRegistry{byChunk: map[string]int{}, blocks: map[int][]evidenceBlock{}}
}

// sourcesSnapshotVersion is the layout of ParkedRun.Sources; the continuation refuses a version it does not know.
const sourcesSnapshotVersion = 1

// sourcesSnapshot is the registry as a parked run stores it: every source number a chunk got and the blocks the run
// returned for it, so a continuation goes on numbering where the parked run stopped.
type sourcesSnapshot struct {
	Version int                        `json:"version"`
	ByChunk map[string]int             `json:"byChunk"`
	Blocks  map[string][]evidenceBlock `json:"blocks"`
}

// snapshot returns the registry as JSON and its counter: the number of the last source it handed out (the next new
// source is the counter plus one). A continuation seeds the registry with both.
func (s *sourceRegistry) snapshot() (json.RawMessage, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	blocks := make(map[string][]evidenceBlock, len(s.blocks))
	for n, list := range s.blocks {
		blocks[strconv.Itoa(n)] = list
	}
	raw, err := json.Marshal(sourcesSnapshot{Version: sourcesSnapshotVersion, ByChunk: s.byChunk, Blocks: blocks})
	return raw, s.next, err
}

// restore seeds the registry from a parked run's snapshot, so the continuation goes on numbering where it stopped. An
// empty snapshot (a run that never searched) leaves the registry as it is; a snapshot it does not understand is an error.
func (s *sourceRegistry) restore(raw json.RawMessage, next int) error {
	if len(raw) == 0 {
		return nil
	}
	var snap sourcesSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return fmt.Errorf("decode sources snapshot: %w", err)
	}
	if snap.Version != sourcesSnapshotVersion {
		return fmt.Errorf("sources snapshot version %d", snap.Version)
	}
	blocks := make(map[int][]evidenceBlock, len(snap.Blocks))
	for key, list := range snap.Blocks {
		n, err := strconv.Atoi(key)
		if err != nil {
			return fmt.Errorf("sources snapshot block %q: %w", key, err)
		}
		blocks[n] = list
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byChunk, s.blocks, s.next = snap.ByChunk, blocks, next
	if s.byChunk == nil {
		s.byChunk = map[string]int{}
	}
	return nil
}

// number gives chunkID its run-wide number: the first one it was given, or the next one if it is new.
func (s *sourceRegistry) number(chunkID string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.byChunk[chunkID]; ok {
		return n, false
	}
	s.next++
	s.byChunk[chunkID] = s.next
	return s.next, true
}

func (s *sourceRegistry) remember(n int, blocks []evidenceBlock) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocks[n] = blocks
}

// evidence is the blocks the run returned for source n, in label order; none for a source it never returned.
func (s *sourceRegistry) evidence(n int) []evidenceBlock {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.blocks[n])
}

// all is every block the run returned, in source and label order.
func (s *sourceRegistry) all() []evidenceBlock {
	s.mu.Lock()
	defer s.mu.Unlock()
	numbers := make([]int, 0, len(s.blocks))
	for n := range s.blocks {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	var out []evidenceBlock
	for _, n := range numbers {
		out = append(out, s.blocks[n]...)
	}
	return out
}

// present returns the tool data both the model and the tool part see (B2-2, index amendment 7): kb_search and kb_read_section are
// renumbered run-wide and their new sources are cited as they appear; other tools pass through as valid JSON.
func (r *run) present(tool ragx.ToolName, data json.RawMessage) (json.RawMessage, error) {
	switch tool {
	case ragx.ToolKBSearch:
		return r.presentSearch(data)
	case ragx.ToolKBReadSection:
		return r.presentSection(data)
	case ragx.ToolAttachmentSearch:
		return r.presentAttachmentSearch(data)
	}
	if !json.Valid(data) {
		return nil, errors.ErrRagxUnavailable
	}
	return data, nil
}

func (r *run) presentSearch(data json.RawMessage) (json.RawMessage, error) {
	return r.presentResults(data, false)
}

// presentResults numbers a search output run-wide. With attachment set the output is attachment_search's: its fileId is
// the attachment id, and each new source is cited as an attachment page, not a KB passage.
func (r *run) presentResults(data json.RawMessage, attachment bool) (json.RawMessage, error) {
	var out ragx.KbSearchOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.ErrRagxUnavailable.WithCause(err)
	}
	for i := range out.Results {
		result := &out.Results[i]
		key := result.ChunkId
		if attachment {
			key = attachmentChunkPrefix + key
		}
		n, isNew := r.sources.number(key)
		result.Source = n
		blocks := make([]evidenceBlock, 0, len(result.Blocks))
		blockIDs := make([]string, 0, len(result.Blocks))
		locators := make([]json.RawMessage, 0, len(result.Blocks))
		for k := range result.Blocks {
			block := &result.Blocks[k]
			block.Label = fmt.Sprintf(labelFormat, n, blockIndex(block.Label, k))
			blocks = append(blocks, evidenceBlock{Label: block.Label, Text: block.Text})
			blockIDs = append(blockIDs, block.BlockId)
			locator, err := json.Marshal(block.Locator)
			if err != nil {
				return nil, err
			}
			locators = append(locators, locator)
		}
		if !isNew {
			continue
		}
		cited := citedSource{
			FileID: result.FileId, FileName: result.FileName, FileVersion: result.FileVersion, Section: result.Section,
			PageStart: result.PageStart, PageEnd: result.PageEnd, Score: float64(result.Score),
			Blocks: blocks, BlockIDs: blockIDs, Locators: locators,
		}
		if attachment {
			id := result.FileId
			cited.AttachmentID = &id
		}
		r.cite(n, cited)
	}
	return json.Marshal(out)
}

// sectionKeyPrefix keeps a section's registry key apart from a search chunk id.
const sectionKeyPrefix = "section:"

// labelledSectionBlock is a section block as the model reads it: the same label a search block carries.
type labelledSectionBlock struct {
	ragx.SectionBlock
	Label string `json:"label"`
}

// presentedSection is kb_read_section's output plus the run-wide source number, so the model can cite what it read.
type presentedSection struct {
	ragx.KbReadSectionOutput
	Source int                    `json:"source"`
	Blocks []labelledSectionBlock `json:"blocks"`
}

// presentSection numbers a section read like a search hit (an answer built from kb_outline -> kb_read_section must
// cite too): its blocks get [n.k] labels and its first read emits the source document with the same locator shape.
func (r *run) presentSection(data json.RawMessage) (json.RawMessage, error) {
	var out ragx.KbReadSectionOutput
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.ErrRagxUnavailable.WithCause(err)
	}
	n, isNew := r.sources.number(sectionKeyPrefix + out.NodeId.String())
	presented := presentedSection{KbReadSectionOutput: out, Source: n, Blocks: make([]labelledSectionBlock, 0, len(out.Blocks))}
	blocks := make([]evidenceBlock, 0, len(out.Blocks))
	blockIDs := make([]string, 0, len(out.Blocks))
	locators := make([]json.RawMessage, 0, len(out.Blocks))
	for k, block := range out.Blocks {
		label := fmt.Sprintf(labelFormat, n, k+1)
		presented.Blocks = append(presented.Blocks, labelledSectionBlock{SectionBlock: block, Label: label})
		blocks = append(blocks, evidenceBlock{Label: label, Text: block.Text})
		blockIDs = append(blockIDs, block.BlockId)
		locator, err := json.Marshal(block.Locator)
		if err != nil {
			return nil, err
		}
		locators = append(locators, locator)
	}
	if isNew {
		// A section read carries no file version, score or page range; the locator leaves them unknown, as it does for 0.
		r.cite(n, citedSource{
			FileID: out.FileId, FileName: out.FileName, Section: out.Path,
			Blocks: blocks, BlockIDs: blockIDs, Locators: locators,
		})
	}
	return json.Marshal(presented)
}

// citedSource is what a first-seen source contributes to its locator, whichever tool returned it.
type citedSource struct {
	// AttachmentID is set when the source is a chat attachment: the locator then has no KB and always carries a snippet.
	AttachmentID *uuid.UUID
	FileID       uuid.UUID
	FileName     string
	FileVersion  int
	Section      []string
	PageStart    *int
	PageEnd      *int
	Score        float64
	Blocks       []evidenceBlock
	// Evidence is what the citation check reads for this source when it differs from Blocks (an attachment page is one
	// block for the snippet but several paragraphs for the judge); empty means Blocks.
	Evidence []evidenceBlock
	BlockIDs []string
	Locators []json.RawMessage
}

// cite remembers source n's blocks for the citation check and emits its source document (widget runs add N and snippet).
func (r *run) cite(n int, c citedSource) {
	if len(c.Evidence) > 0 {
		r.sources.remember(n, c.Evidence)
	} else {
		r.sources.remember(n, c.Blocks)
	}
	locator := model.CitationLocator{
		FileID: c.FileID, KBID: r.agent.KBID, FileName: c.FileName, FileVersion: c.FileVersion, KBName: r.agent.KBName,
		Section: nonNil(c.Section), PageStart: c.PageStart, PageEnd: c.PageEnd, BlockIDs: c.BlockIDs,
		Score: c.Score, Locators: c.Locators,
	}
	title := sourceTitle(c.Section, c.FileName)
	switch {
	case c.AttachmentID != nil:
		// The web shows an attachment passage from its snippet alone (no download), so the snippet is always written.
		locator.AttachmentID, locator.KBID, locator.KBName = c.AttachmentID, uuid.Nil, ""
		locator.Snippet = snippetOf(c.Blocks, r.svc.deps.SnippetMaxRunes)
	case r.channel == model.ChannelWidget:
		locator.N, locator.Title, locator.Snippet = n, title, snippetOf(c.Blocks, r.svc.deps.SnippetMaxRunes)
	}
	r.emit(model.SourceDocument{
		SourceID: sourceIDPrefix + strconv.Itoa(n), Title: title, FileName: c.FileName,
		Locator: locator,
	})
}

// nonNil keeps a locator's section an array on the wire: the viewer joins it and a null would break it.
func nonNil(section []string) []string {
	if section == nil {
		return []string{}
	}
	return section
}

// blockIndex reads k from ragx's "[n.k]"; a label it cannot read keeps its position.
func blockIndex(label string, position int) int {
	inner := strings.TrimSuffix(strings.TrimPrefix(label, labelOpen), labelClose)
	if _, k, ok := strings.Cut(inner, labelDot); ok {
		if value, err := strconv.Atoi(k); err == nil {
			return value
		}
	}
	return position + 1
}

func sourceTitle(section []string, fileName string) string {
	if len(section) == 0 {
		return fileName
	}
	return strings.Join(section, titleSeparator)
}

const (
	snippetEllipsis = "…"
	snippetJoiner   = " "
)

// snippetOf is R10's snippet: the cited blocks' text joined and, when over max runes, cut at the last word boundary
// before max with an ellipsis. A first word longer than max is cut hard. max <= 0 keeps the whole text.
func snippetOf(blocks []evidenceBlock, max int) string {
	texts := make([]string, 0, len(blocks))
	for _, b := range blocks {
		if text := strings.TrimSpace(b.Text); text != "" {
			texts = append(texts, text)
		}
	}
	runes := []rune(strings.Join(texts, snippetJoiner))
	if max <= 0 || len(runes) <= max {
		return string(runes)
	}
	cut := max
	if !unicode.IsSpace(runes[max]) {
		for cut > 0 && !unicode.IsSpace(runes[cut-1]) {
			cut--
		}
		if cut == 0 {
			cut = max
		}
	}
	return strings.TrimRightFunc(string(runes[:cut]), unicode.IsSpace) + snippetEllipsis
}
