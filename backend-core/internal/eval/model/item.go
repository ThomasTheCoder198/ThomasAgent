package model

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The category codes of the golden set (spec §5). A3 is the follow-up category.
const (
	CategoryNoRetrieval  = "A1"
	CategoryDocumentQA   = "A2"
	CategoryFollowUp     = "A3"
	CategoryOutOfScope   = "A4"
	CategoryNoEvidence   = "A5"
	CategoryAggregation  = "A6"
	SubtypeFigure        = "figure"
	RoleUser             = "user"
	RoleAssistant        = "assistant"
	minPage              = 1
	setLineErrorFormat   = "line %d: %s"
	maxSetLineBytes      = 1 << 20
	errInvalidJSONFormat = "invalid JSON: %v"
)

// HistoryTurn is one earlier turn of an A3 item; only the user turns are replayed live.
type HistoryTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Expected is where the answer lives: the file by its manifest name, an optional page and a quote. A figure item
// may have no quote (its evidence is {file, page}); everything else needs one.
type Expected struct {
	File  string `json:"file"`
	Page  *int   `json:"page,omitempty"`
	Quote string `json:"quote"`
}

// Item is one line of set.jsonl, schema v2 (index "Golden item"). Only the fields the runner reads are kept.
type Item struct {
	ID             string        `json:"id"`
	Lang           string        `json:"lang"`
	Category       string        `json:"category"`
	Subtype        string        `json:"subtype,omitempty"`
	Style          string        `json:"style,omitempty"`
	Format         string        `json:"format,omitempty"`
	Question       string        `json:"question"`
	History        []HistoryTurn `json:"history,omitempty"`
	ExpectedAnswer string        `json:"expectedAnswer,omitempty"`
	Expected       []Expected    `json:"expected"`
}

// NoEvidence reports whether the category expects an answer that says nothing was found (A1, A4, A5).
func (i Item) NoEvidence() bool {
	return i.Category == CategoryNoRetrieval || i.Category == CategoryOutOfScope || i.Category == CategoryNoEvidence
}

// WarmupTexts are the user turns an A3 item replays live before its scored question.
func (i Item) WarmupTexts() []string {
	var texts []string
	for _, turn := range i.History {
		if turn.Role == RoleUser {
			texts = append(texts, turn.Text)
		}
	}
	return texts
}

// WarmupTurns counts the user turns the A3 items of a set replay live; each one is a chat run the estimate counts.
func WarmupTurns(items []Item) int {
	total := 0
	for _, item := range items {
		total += len(item.WarmupTexts())
	}
	return total
}

// Normalize is the quote-matching form: NFC, lower case, whitespace collapsed (golden.NORMAL_FORM in ragx).
func Normalize(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(norm.NFC.String(text)), unicode.IsSpace), " ")
}

// ParseSet reads the JSONL set with the loader rules of 6.1-1; a broken line is an error that names the line.
func ParseSet(r io.Reader) ([]Item, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, maxSetLineBytes)
	var items []Item
	seen := map[string]bool{}
	for number := 1; scanner.Scan(); number++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item Item
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf(setLineErrorFormat, number, fmt.Sprintf(errInvalidJSONFormat, err))
		}
		if err := item.validate(); err != nil {
			return nil, fmt.Errorf(setLineErrorFormat, number, err.Error())
		}
		if seen[item.ID] {
			return nil, fmt.Errorf(setLineErrorFormat, number, fmt.Sprintf("duplicate id %q", item.ID))
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	return items, scanner.Err()
}

func (i Item) validate() error {
	if i.ID == "" || i.Question == "" {
		return fmt.Errorf("id and question are required")
	}
	if err := i.validateHistory(); err != nil {
		return err
	}
	if i.NoEvidence() && len(i.Expected) > 0 {
		return fmt.Errorf("%s items must have an empty expected", i.Category)
	}
	if i.Category == CategoryDocumentQA && len(i.Expected) == 0 {
		return fmt.Errorf("%s items need a non-empty expected", CategoryDocumentQA)
	}
	return i.validateEvidence()
}

func (i Item) validateHistory() error {
	if len(i.History) > 0 && i.Category != CategoryFollowUp {
		return fmt.Errorf("history is only allowed on %s items, not %s", CategoryFollowUp, i.Category)
	}
	if i.Category == CategoryFollowUp && len(i.History) == 0 {
		return fmt.Errorf("%s items need a non-empty history", CategoryFollowUp)
	}
	return nil
}

func (i Item) validateEvidence() error {
	for _, entry := range i.Expected {
		if entry.Page != nil && *entry.Page < minPage {
			return fmt.Errorf("expected page must be at least %d, got %d", minPage, *entry.Page)
		}
		if entry.Quote == "" && (i.Subtype != SubtypeFigure || entry.Page == nil) {
			return fmt.Errorf("expected quote may be empty only on a %s item with a page", SubtypeFigure)
		}
	}
	return nil
}

// SuitsFastPath reports whether the router's fast path is the right one for the item: A1 and A4 need no retrieval.
func (i Item) SuitsFastPath() bool {
	return i.Category == CategoryNoRetrieval || i.Category == CategoryOutOfScope
}
