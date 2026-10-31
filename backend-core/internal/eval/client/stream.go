// Package client drives core's real HTTP API as a black box: login, the chat stream and the Run Inspector.
package client

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

// The UI Message Stream v1 chunk types the runner reads (internal/chat/uistream).
const (
	chunkStart          = "start"
	chunkTextDelta      = "text-delta"
	chunkToolOutput     = "tool-output-available"
	chunkToolError      = "tool-output-error"
	chunkSourceDocument = "source-document"
	chunkCitations      = "data-citations"
	chunkRegenerated    = "data-citation-regenerated"
	chunkError          = "error"
	chunkFinish         = "finish"
	dataPrefix          = "data: "
	doneSentinel        = "[DONE]"
	finishReasonStop    = "stop"
	maxFrameBytes       = 4 << 20
)

type streamChunk struct {
	Type            string `json:"type"`
	Delta           string `json:"delta"`
	ErrorText       string `json:"errorText"`
	FinishReason    string `json:"finishReason"`
	SourceID        string `json:"sourceId"`
	Filename        string `json:"filename"`
	MessageMetadata struct {
		RunID string `json:"runId"`
	} `json:"messageMetadata"`
	ProviderMetadata struct {
		Thomas struct {
			BlockIDs  []string `json:"blockIds"`
			PageStart int      `json:"pageStart"`
			PageEnd   int      `json:"pageEnd"`
		} `json:"thomas"`
	} `json:"providerMetadata"`
	Output json.RawMessage `json:"output"`
	Data   json.RawMessage `json:"data"`
}

type searchOutput struct {
	Results []struct {
		Blocks []struct {
			BlockID string `json:"blockId"`
			Label   string `json:"label"`
			Text    string `json:"text"`
		} `json:"blocks"`
	} `json:"results"`
}

type streamParser struct {
	turn     model.Turn
	answer   strings.Builder
	blockTxt map[string]string
	blockLbl map[string]string
	blockIDs map[string][]string
	failure  error
	finished bool
}

// ParseStream reads one UI Message Stream v1 body (the encoder's own golden files parse as they are). An `error`
// part is an error, never an empty answer; a body with no `finish` chunk is a truncated stream.
func ParseStream(body io.Reader) (model.Turn, error) {
	p := &streamParser{blockTxt: map[string]string{}, blockLbl: map[string]string{}, blockIDs: map[string][]string{}}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(nil, maxFrameBytes)
	for scanner.Scan() {
		payload, ok := strings.CutPrefix(strings.TrimRight(scanner.Text(), "\r"), dataPrefix)
		if !ok || payload == doneSentinel {
			continue
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return model.Turn{}, fmt.Errorf("eval: unreadable stream chunk: %w", err)
		}
		p.apply(chunk)
	}
	if err := scanner.Err(); err != nil {
		return model.Turn{}, fmt.Errorf("eval: read chat stream: %w", err)
	}
	return p.result()
}

func (p *streamParser) apply(c streamChunk) {
	switch c.Type {
	case chunkStart:
		if id, err := uuid.Parse(c.MessageMetadata.RunID); err == nil {
			p.turn.RunID = id
		}
	case chunkTextDelta:
		p.answer.WriteString(c.Delta)
	case chunkToolOutput:
		p.readBlocks(c.Output)
	case chunkToolError:
		// The turn may still finish; the runner decides whether a failed tool call degraded the answer (R-8q).
		p.turn.ToolErrorCodes = append(p.turn.ToolErrorCodes, errors.CodeFromErrorText(c.ErrorText))
	case chunkSourceDocument:
		thomas := c.ProviderMetadata.Thomas
		p.turn.Sources = append(p.turn.Sources, model.Source{ID: c.SourceID, FileName: c.Filename, PageStart: thomas.PageStart, PageEnd: thomas.PageEnd})
		p.blockIDs[c.SourceID] = thomas.BlockIDs
	case chunkCitations, chunkRegenerated:
		p.applyCitationPart(c)
	case chunkError:
		p.failure = errors.New(errors.CodeFromErrorText(c.ErrorText))
	case chunkFinish:
		p.finished = true
		p.turn.FinishReason = c.FinishReason
	}
}

// applyCitationPart reads the two parts the citation check adds: its flags and the regenerated answer (M6 6.2-3).
func (p *streamParser) applyCitationPart(c streamChunk) {
	if c.Type == chunkRegenerated {
		p.readRegenerated(c.Data)
		return
	}
	p.readFlags(c.Data)
}

func (p *streamParser) readBlocks(raw json.RawMessage) {
	var out searchOutput
	if json.Unmarshal(raw, &out) != nil {
		return // another tool's output (kb_read_section ...) has no results to join
	}
	for _, result := range out.Results {
		for _, block := range result.Blocks {
			p.blockTxt[block.BlockID] = block.Text
			p.blockLbl[block.BlockID] = block.Label
		}
	}
}

func (p *streamParser) readFlags(raw json.RawMessage) {
	var data struct {
		Flags []struct {
			SourceID    string  `json:"sourceId"`
			Claim       string  `json:"claim"`
			Probability float64 `json:"probability"`
		} `json:"flags"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	for _, flag := range data.Flags {
		p.turn.Flags = append(p.turn.Flags, model.CitationFlag{SourceID: flag.SourceID, Claim: flag.Claim, Probability: flag.Probability})
	}
}

func (p *streamParser) readRegenerated(raw json.RawMessage) {
	var data struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &data) == nil {
		p.turn.Regenerated = data.Text
	}
}

func (p *streamParser) result() (model.Turn, error) {
	if p.failure != nil {
		// The run id survives a failed stream so the runner can still count what the failed chat cost.
		return model.Turn{RunID: p.turn.RunID}, p.failure
	}
	if !p.finished {
		return model.Turn{}, errors.ErrEvalStreamTruncated
	}
	for i := range p.turn.Sources {
		for _, id := range p.blockIDs[p.turn.Sources[i].ID] {
			if text, ok := p.blockTxt[id]; ok {
				p.turn.Sources[i].BlockTexts = append(p.turn.Sources[i].BlockTexts, text)
				p.turn.Sources[i].BlockLabels = append(p.turn.Sources[i].BlockLabels, p.blockLbl[id])
			}
		}
	}
	p.turn.Answer = p.answer.String()
	if p.turn.FinishReason == "" {
		p.turn.FinishReason = finishReasonStop
	}
	return p.turn, nil
}
