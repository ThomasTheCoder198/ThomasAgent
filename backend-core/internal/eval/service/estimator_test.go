package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func TestEstimator_JudgeIsItemsTimesRepeatsTimesMetricsTimesTokensTimesPrice(t *testing.T) {
	e := NewEstimator(config.EvalConfig{JudgeInputTokens: 1500, JudgeOutputTokens: 60})
	price := Price{InputUSDPerToken: 1e-6, OutputUSDPerToken: 4e-6}
	require.InDelta(t, 200*3*4*(1500*1e-6+60*4e-6), e.Judge(200, 3, price), 1e-9) // 200 items x 3 repeats x 4 metrics
	require.Zero(t, e.Judge(0, 3, price))
}

func TestEstimator_ChatCountsWarmupTurnsAtTheBaselineRunCost(t *testing.T) {
	e := NewEstimator(config.EvalConfig{})
	require.InDelta(t, (40+6)*0.03, e.Chat(40, 6, 0.03), 1e-9)
}

func TestEstimator_IngestIsPagesTimesTheConfiguredRate(t *testing.T) {
	e := NewEstimator(config.EvalConfig{IngestUSDPerPage: 0.01})
	require.InDelta(t, 3.00, e.Ingest(300), 1e-9)
}

func TestPriceFromPerMTok_ConvertsOnce(t *testing.T) {
	p := priceFromPerMTok(1, 4)
	require.InDelta(t, 1e-6, p.InputUSDPerToken, 1e-15)
	require.InDelta(t, 4e-6, p.OutputUSDPerToken, 1e-15)
}
