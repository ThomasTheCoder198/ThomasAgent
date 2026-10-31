package service

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/firebase/genkit/go/ai"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const (
	followUpQuestion = "còn trong thử việc thì sao"
	followUpHistory  = "nghỉ phép bao nhiêu ngày"
)

// followUpRun is a run that can only decide whether to call chat.fast: it has no models, so a rewrite that started
// would panic on the nil Models, and a guard that holds returns before it gets there.
func followUpRun(t *testing.T, cfg config.ChatConfig) *run {
	t.Helper()
	return &run{ctx: t.Context(), svc: &RunServiceImpl{deps: RunDeps{Config: cfg}}}
}

func twoTurns() []*ai.Message {
	return []*ai.Message{
		ai.NewUserTextMessage(followUpHistory), ai.NewModelTextMessage("12 ngày"), ai.NewUserTextMessage(followUpQuestion),
	}
}

func TestWithFollowUpHint_GuardsMakeNoCall(t *testing.T) {
	on := config.ChatConfig{FollowUpRewriteEnabled: true, FollowUpMaxOutputTokens: 128}
	cases := map[string]struct {
		cfg      config.ChatConfig
		messages []*ai.Message
		mutate   func(*run)
	}{
		"switch off":    {cfg: config.ChatConfig{FollowUpMaxOutputTokens: 128}, messages: twoTurns()},
		"first message": {cfg: on, messages: []*ai.Message{ai.NewUserTextMessage(followUpQuestion)}},
		"model-only history": {cfg: on, messages: []*ai.Message{
			ai.NewModelTextMessage("Xin chào"), ai.NewUserTextMessage(followUpQuestion),
		}},
		"no messages": {cfg: on},
		"fast path":   {cfg: on, messages: twoTurns(), mutate: func(r *run) { r.noTools = true }},
		"run cap":     {cfg: on, messages: twoTurns(), mutate: func(r *run) { r.budgetStopped = true }},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := followUpRun(t, tc.cfg)
			if tc.mutate != nil {
				tc.mutate(r)
			}
			out := r.withFollowUpHint(tc.messages)
			require.Equal(t, tc.messages, out)
			require.Zero(t, r.step, "no step is reserved when no call starts")
		})
	}
}

func TestFollowUpPromptText_RendersTheLastTurnsAndTheQuestionAsData(t *testing.T) {
	var turns []*ai.Message
	for i := 0; i < followUpTurnsMax+2; i++ {
		turns = append(turns, ai.NewUserTextMessage("hỏi "+string(rune('a'+i))), ai.NewModelTextMessage("đáp "+string(rune('a'+i))))
	}
	text := followUpPromptText(turns, followUpQuestion)

	require.True(t, strings.HasPrefix(text, followUpPrompt))
	require.Equal(t, followUpTurnsMax, strings.Count(text, "Người dùng: ")+strings.Count(text, "Trợ lý: "), "only the last turns are shown")
	require.NotContains(t, text, "hỏi a", "older turns are left out")
	require.Contains(t, text, "Trợ lý: đáp "+string(rune('a'+followUpTurnsMax+1)))
	require.True(t, strings.HasSuffix(text, "Câu mới nhất: "+followUpQuestion))
}

func TestFollowUpPromptText_ClipsLongTurns(t *testing.T) {
	long := strings.Repeat("ạ", followUpTurnMaxRunes*3)
	text := followUpPromptText([]*ai.Message{ai.NewModelTextMessage(long)}, followUpQuestion)

	require.Less(t, utf8.RuneCountInString(text), followUpTurnMaxRunes+utf8.RuneCountInString(followUpPrompt)+200)
	require.True(t, utf8.ValidString(text))
}

func TestFollowUpHintMessages_CopyTheSliceAndLeaveTheOriginalUntouched(t *testing.T) {
	in := twoTurns()
	original := lastUserText(in)
	out := hintedMessages(in, "Nghỉ phép năm của nhân viên thử việc là mấy ngày?")

	require.Equal(t, original, lastUserText(in), "the stored message is not mutated")
	require.NotSame(t, in[len(in)-1], out[len(out)-1])
	require.True(t, strings.HasPrefix(lastUserText(out), original), "the user's own text stays the prefix")
	require.Contains(t, lastUserText(out), "Gợi ý tìm kiếm")
	require.Equal(t, in[:len(in)-1], out[:len(out)-1], "earlier messages are shared as they are")
}

func TestIsStandaloneReply_AcceptsTheMarkerWithStrayPunctuationAndCase(t *testing.T) {
	for _, reply := range []string{followUpStandalone, " " + followUpStandalone + ".\n", "\"độc_lập\""} {
		require.True(t, isStandaloneReply(reply), "%q", reply)
	}
	for _, reply := range []string{"", "Nghỉ phép mấy ngày?", followUpStandalone + " vì câu đã đủ nghĩa"} {
		require.False(t, isStandaloneReply(reply), "%q", reply)
	}
}
