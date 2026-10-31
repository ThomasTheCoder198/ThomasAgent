package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func TestFlaggedClaims_ListsEachClaimOnceOnItsOwnLine(t *testing.T) {
	flags := []model.CitationFlag{
		{SourceID: "S1", Claim: "Miễn phí đổi trả."}, {SourceID: "S2", Claim: "Miễn phí đổi trả."}, {SourceID: "S2", Claim: "Hoàn tiền 30 ngày."},
	}

	require.Equal(t, "- Miễn phí đổi trả.\n- Hoàn tiền 30 ngày.", flaggedClaims(flags))
}

func TestTakeRegeneration_NeverExceedsTheMax(t *testing.T) {
	for limit, want := range map[int]int{0: 0, 1: 1, 2: 2} {
		r := &run{svc: &RunServiceImpl{deps: RunDeps{Config: config.ChatConfig{CitationRegenerateMax: limit}}}}
		taken := 0
		for range 5 {
			if r.takeRegeneration() {
				taken++
			}
		}
		require.Equal(t, want, taken, "max %d", limit)
	}
}

func TestEvidenceBlock_QuotesEveryBlockInSourceOrderAndIsEmptyWithoutSearches(t *testing.T) {
	r := &run{sources: newSourceRegistry()}
	require.Empty(t, r.evidenceBlock())

	r.sources.remember(2, []evidenceBlock{{Label: "[2.1]", Text: "Phí đổi trả là 50.000 đồng."}})
	r.sources.remember(1, []evidenceBlock{{Label: "[1.1]", Text: "Hoàn tiền trong 7 ngày."}, {Label: "[1.2]", Text: "Qua ngân hàng."}})

	require.Equal(t, regenerateEvidenceHeading+"[1.1] Hoàn tiền trong 7 ngày.\n[1.2] Qua ngân hàng.\n[2.1] Phí đổi trả là 50.000 đồng.", r.evidenceBlock())
}
