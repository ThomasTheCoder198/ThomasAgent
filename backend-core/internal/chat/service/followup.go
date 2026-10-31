package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	followUpPrompt = "Cho đoạn hội thoại và câu hỏi mới nhất. Nếu câu mới nhất phụ thuộc vào ngữ cảnh trước (đại từ, \"còn ... thì sao\", câu cụt), " +
		"viết lại thành MỘT câu hỏi độc lập, cùng ngôn ngữ, giữ nguyên số và tên riêng. Nếu đã độc lập, trả lời đúng một từ: ĐỘC_LẬP.\n\n"
	followUpStandalone = "ĐỘC_LẬP"
	followUpHintFormat = "\n\n[Gợi ý tìm kiếm: câu hỏi độc lập là %q]"
	followUpTurnsMax   = 4 // prior turns shown to the rewriter (named; promoted to config if tuning needs it)
	followUpMaxRunes   = 500
	// followUpTurnMaxRunes bounds one shown turn, so a long cited answer cannot make the rewrite call cost more than the question needs.
	followUpTurnMaxRunes = 600
	// followUpMarkerTrim is the stray punctuation and quoting a small model puts around the one-word marker.
	followUpMarkerTrim     = " \t\r\n.!\"'“”‘’`"
	stepDetailKindFollowUp = "followup"
	followUpUserLabel      = "Người dùng: "
	followUpAssistantLabel = "Trợ lý: "
	followUpLatestLabel    = "Câu mới nhất: "
	logFollowUpFailed      = "chat follow-up rewrite failed"
)

// followUpDetail is the Inspector detail of a follow-up rewrite: metadata only (M4 R7), never the question or its rewrite.
type followUpDetail struct {
	Kind       string `json:"kind"`
	Standalone bool   `json:"standalone"`
}

// withFollowUpHint is M6 measure 2: when the newest user message depends on earlier turns ("còn ... thì sao"), chat.fast
// restates it as a standalone question and the model gets that as a search hint after the user's own text. The hint
// lives in the returned copy only; the stored message and the caller's slice are never touched. Every outcome that is
// not a usable rewrite (switch off, first message, fast path, run cap, no chat.fast, a failed or odd reply) returns
// messages as they were, and no failure fails the run.
func (r *run) withFollowUpHint(messages []*ai.Message) []*ai.Message {
	last, ok := r.followUpApplies(messages)
	if !ok {
		return messages
	}
	fast := r.fastModel(r.ctx)
	if fast == nil {
		return messages
	}
	step := r.beginStep() // reserved first: the ledger row and the run_steps row share it
	callKey := r.nextCallKey()
	started := r.svc.deps.Now()
	rewritten, usage, err := r.followUpQuery(r.ctx, step, callKey, fast, messages[:last], messages[last].Text())
	if !r.recordFollowUp(step, rewritten, usage, err, started) {
		return messages
	}
	return hintedMessages(messages, rewritten)
}

// followUpApplies is every reason not to call chat.fast, and the index of the question when none holds: the switch is
// on, the full path is active, an earlier user message exists, and the run may still housekeep (no Stop, lease loss or cap).
func (r *run) followUpApplies(messages []*ai.Message) (int, bool) {
	if !r.svc.deps.Config.FollowUpRewriteEnabled || r.noTools {
		return -1, false
	}
	last := lastUserIndex(messages)
	if last < 0 || !slices.ContainsFunc(messages[:last], func(m *ai.Message) bool { return m.Role == ai.RoleUser }) {
		return -1, false
	}
	return last, r.mayHousekeep()
}

// recordFollowUp stores the step row for one rewrite and reports whether its reply is a usable hint. An error is also
// one warning (a Stop or deadline that ended the run is not worth one); an odd or standalone reply is no error.
func (r *run) recordFollowUp(step int, rewritten string, usage genkitx.Usage, err error, started time.Time) bool {
	detail := followUpDetail{Kind: stepDetailKindFollowUp}
	switch {
	case err != nil:
		r.recordStep(step, stepKindRewrite, "", outcomeError, err, usage, started, detail)
		if r.ctx.Err() == nil {
			r.svc.deps.Log.WarnContext(r.ctx, logFollowUpFailed, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
		}
		return false
	case isStandaloneReply(rewritten):
		detail.Standalone = true
		r.recordStep(step, stepKindRewrite, "", outcomeSuccess, nil, usage, started, detail)
		return false
	case rewritten == "" || utf8.RuneCountInString(rewritten) > followUpMaxRunes:
		r.recordStep(step, stepKindRewrite, "", outcomeSkipped, nil, usage, started, detail)
		return false
	}
	r.recordStep(step, stepKindRewrite, "", outcomeSuccess, nil, usage, started, detail)
	return true
}

// followUpQuery asks chat.fast for one standalone question (or the standalone marker). The turns and the question go
// in as data under a prompt that says what to do with them. step and callKey are the ones withFollowUpHint reserved.
func (r *run) followUpQuery(ctx context.Context, step int, callKey string, fast *genkitx.ChatModel, turns []*ai.Message, question string) (string, genkitx.Usage, error) {
	started := r.svc.deps.Now()
	opts := append(fast.Options(r.svc.deps.Config.FollowUpMaxOutputTokens), ai.WithMessages(ai.NewUserTextMessage(followUpPromptText(turns, question))))
	boundCtx, cancel := context.WithTimeout(ctx, r.svc.deps.Config.HousekeepingTimeout)
	defer cancel()
	callCtx, attempts := genkitx.WithAttempts(boundCtx)
	resp, err := genkit.Generate(callCtx, fast.G, opts...)
	usage := genkitx.UsageOf(resp)
	err = genkitx.ToAppError(err)
	if r.ctx.Err() != nil { // the run ended meanwhile; an expired housekeeping timeout is a failed rewrite, not a cancellation
		err = context.Canceled
	}
	r.addUsage(r.logLLM(step, callKey, llmmodel.RoleChatFast, r.fastResolved, usage, llmTiming{started: started, attempts: attempts.Count()}, finishReason(resp), err))
	if err != nil {
		return "", usage, err
	}
	return strings.TrimSpace(resp.Text()), usage, nil
}

// followUpPromptText is the rewrite request: the instruction, the last followUpTurnsMax turns, then the newest question.
func followUpPromptText(turns []*ai.Message, question string) string {
	var b strings.Builder
	b.WriteString(followUpPrompt)
	for _, turn := range turns[max(0, len(turns)-followUpTurnsMax):] {
		label := followUpAssistantLabel
		if turn.Role == ai.RoleUser {
			label = followUpUserLabel
		}
		b.WriteString(label)
		b.WriteString(clipRunes(turn.Text(), followUpTurnMaxRunes))
		b.WriteString("\n")
	}
	b.WriteString(followUpLatestLabel)
	b.WriteString(question)
	return b.String()
}

// hintedMessages returns a copy of messages whose last user message carries the hint as one more text part. Earlier
// messages are shared; the original message and slice are not modified.
func hintedMessages(messages []*ai.Message, rewritten string) []*ai.Message {
	last := lastUserIndex(messages)
	if last < 0 {
		return messages
	}
	hinted := *messages[last]
	hinted.Content = append(slices.Clone(hinted.Content), ai.NewTextPart(fmt.Sprintf(followUpHintFormat, rewritten)))
	out := slices.Clone(messages)
	out[last] = &hinted
	return out
}

// isStandaloneReply reports that chat.fast judged the question already standalone.
func isStandaloneReply(reply string) bool {
	return strings.EqualFold(strings.Trim(reply, followUpMarkerTrim), followUpStandalone)
}

func lastUserIndex(messages []*ai.Message) int {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == ai.RoleUser {
			return i
		}
	}
	return -1
}

func clipRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
