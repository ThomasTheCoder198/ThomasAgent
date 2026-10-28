package model_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

func TestNewExportLine_IsASchemaV2LineTheOwnerLabelsByHand(t *testing.T) {
	id := uuid.MustParse("0a1b2c3d-1111-4222-8333-444455556666")
	line := model.NewExportLine(model.Candidate{ID: id, Question: "Con trong thử việc thì sao?", Label: model.LabelBad, Note: "thiếu điều 5 & 6",
		History: []model.HistoryTurn{{Role: "user", Text: "Nghỉ phép mấy ngày?"}}})

	raw, err := json.Marshal(line)
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"c-0a1b2c3d","question":"Con trong thử việc thì sao?",
		"history":[{"role":"user","text":"Nghỉ phép mấy ngày?"}],"expectedAnswer":"","expected":[],"note":"label=bad; thiếu điều 5 & 6"}`, string(raw))
	require.NotContains(t, string(raw), "answer\":\"6", "the model's answer is not copied: the owner writes expectedAnswer")
}

func TestNewExportLine_EmptyHistoryAndNoteStayWellFormed(t *testing.T) {
	line := model.NewExportLine(model.Candidate{ID: uuid.New(), Question: "q", Label: model.LabelGood})
	raw, err := json.Marshal(line)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"history":[]`)
	require.Contains(t, string(raw), `"note":"label=good"`)
}
