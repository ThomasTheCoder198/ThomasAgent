package client_test

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	require.NoError(t, err)
	return body
}

// internal/chat/uistream/testdata/kb-run.sse is the golden UI Message Stream v1 body the encoder produces.
func TestSSE_ParsesAnswerSourcesFlagsAndRunId(t *testing.T) {
	body := readFixture(t, "../../chat/uistream/testdata/kb-run.sse")
	turn, err := client.ParseStream(bytes.NewReader(body))
	require.NoError(t, err)
	require.Equal(t, uuid.MustParse("11111111-2222-4333-8444-555555555555"), turn.RunID) // start.messageMetadata.runId
	require.Equal(t, "Khách được hoàn tiền trong 7 ngày [1].", turn.Answer)              // text-delta chunks, never reasoning
	require.Len(t, turn.Sources, 1)
	require.Equal(t, "S1", turn.Sources[0].ID)
	require.Equal(t, "policy.pdf", turn.Sources[0].FileName)
	require.Equal(t, 3, turn.Sources[0].PageStart)
	require.Equal(t, []string{"Khách được hoàn tiền trong 7 ngày."}, turn.Sources[0].BlockTexts, "joined by blockIds from the kb_search result")
	require.Equal(t, []string{"[1.1]"}, turn.Sources[0].BlockLabels, "the [n.k] label the model cites a block with (6.1-9)")
	require.Equal(t, []model.CitationFlag{{SourceID: "S1", Claim: "Khách được hoàn tiền trong 7 ngày", Probability: 0.2}}, turn.Flags)
	require.Equal(t, "stop", turn.FinishReason) // a finish chunk without a finishReason and without an error part
	require.Equal(t, []errors.Code{errors.CodeDependencyTimeout}, turn.ToolErrorCodes, "the tool-output-error part of kb_read_section (R-8q)")
}

func TestSSE_AnErrorStreamIsAnErrorNotAnEmptyAnswer(t *testing.T) {
	_, err := client.ParseStream(bytes.NewReader(readFixture(t, "../../chat/uistream/testdata/error.sse")))
	require.Error(t, err) // error.sse is the encoder's golden error body: the run failed, the item is not scored
	require.NotErrorIs(t, err, errors.ErrEvalStreamTruncated)
	require.ErrorIs(t, err, errors.ErrProviderUnavailable)
}

func TestSSE_ABodyWithoutAFinishChunkIsATruncatedStream(t *testing.T) {
	_, err := client.ParseStream(strings.NewReader("data: {\"type\":\"start\",\"messageId\":\"m\",\"messageMetadata\":{\"runId\":\"11111111-2222-4333-8444-555555555555\"}}\n\n"))
	require.ErrorIs(t, err, errors.ErrEvalStreamTruncated)
}

func TestSSE_AFinishReasonOtherThanStopIsKept(t *testing.T) {
	body := "data: {\"type\":\"start\",\"messageId\":\"m\",\"messageMetadata\":{\"runId\":\"11111111-2222-4333-8444-555555555555\"}}\n\n" +
		"data: {\"type\":\"finish\",\"finishReason\":\"length\"}\n\ndata: [DONE]\n\n"
	turn, err := client.ParseStream(strings.NewReader(body))
	require.NoError(t, err)
	require.Equal(t, "length", turn.FinishReason)
}
