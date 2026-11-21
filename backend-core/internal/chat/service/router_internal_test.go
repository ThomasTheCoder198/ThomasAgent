package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

// fastTaken asks a run built with cfg whether decision takes the fast path; fastPath reads only the config.
func fastTaken(t *testing.T, cfg config.ChatConfig, decision RouteDecision) bool {
	t.Helper()
	r := &run{svc: &RunServiceImpl{deps: RunDeps{Config: cfg}}}
	return r.fastPath(decision)
}

func TestRouteFast_UsesThePerRouteThreshold(t *testing.T) {
	smalltalk := RouteDecision{Route: RouteSmalltalk, Confidence: 0.75, Calibrated: true}
	require.True(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85, RouterThresholdSmalltalk: 0.7}, smalltalk)) // 0.75 >= 0.7
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85}, smalltalk))                               // unset -> the global 0.85
	oos := RouteDecision{Route: RouteOutOfScope, Confidence: 0.75, Calibrated: true}
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85, RouterThresholdSmalltalk: 0.7}, oos)) // the smalltalk value never leaks to the other route
	require.True(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85, RouterThresholdOutOfScope: 0.7}, oos))
	uncalibrated := RouteDecision{Route: RouteSmalltalk, Confidence: 0.99, Calibrated: false}
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85, RouterThresholdSmalltalk: 0.1}, uncalibrated)) // a lowered threshold never trusts an uncalibrated decider
}

func TestRouteFast_AKBRouteIsNeverFastWhateverTheThreshold(t *testing.T) {
	low := config.ChatConfig{RouterThreshold: 0.01, RouterThresholdSmalltalk: 0.01, RouterThresholdOutOfScope: 0.01}
	require.False(t, fastTaken(t, low, RouteDecision{Route: RouteKB, Confidence: 0.99, Calibrated: true}))
	require.False(t, fastTaken(t, low, RouteDecision{Route: RouteTool, Confidence: 0.99, Calibrated: true}))
	// a Vietnamese KB question without diacritics ("nghi phep nam may ngay") routed kb with high confidence still takes the full path
	require.False(t, fastTaken(t, low, RouteDecision{Route: RouteKB, Confidence: 0.97, Calibrated: true}))
}

// "4 + 4 bằng mấy": the mass splits between the two fast routes, so confidence reads low although no retrieval is needed.
func TestRouteFast_ASplitBetweenFastRoutesCountsAsOne(t *testing.T) {
	split := RouteDecision{
		Route: RouteOutOfScope, Confidence: 0.45, Calibrated: true,
		Probabilities: map[string]float64{RouteOutOfScope: 0.5, RouteSmalltalk: 0.4, RouteKB: 0.08, RouteTool: 0.02},
	}
	cfg := config.ChatConfig{RouterThreshold: 0.85}
	require.False(t, fastTaken(t, cfg, RouteDecision{Route: split.Route, Confidence: split.Confidence, Calibrated: true})) // confidence alone: 0.45 < 0.85
	require.True(t, fastTaken(t, cfg, split))                                                                              // 0.5 + 0.4 = 0.9 >= 0.85
}

func TestRouteFast_TheFastMassStillHonoursTheThreshold(t *testing.T) {
	d := RouteDecision{
		Route: RouteSmalltalk, Calibrated: true,
		Probabilities: map[string]float64{RouteSmalltalk: 0.4, RouteOutOfScope: 0.3, RouteKB: 0.3},
	}
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85}, d)) // 0.7 < 0.85
	require.True(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.85, RouterThresholdSmalltalk: 0.7}, d))
}

// A kb or tool verdict stays on the full path even when the two fast routes together outweigh it.
func TestRouteFast_AKBVerdictNeverTakesTheFastPathOnMass(t *testing.T) {
	d := RouteDecision{
		Route: RouteKB, Calibrated: true,
		Probabilities: map[string]float64{RouteKB: 0.45, RouteSmalltalk: 0.3, RouteOutOfScope: 0.25},
	}
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.5}, d))
}

func TestRouteFast_AnUncalibratedMassIsNeverTrusted(t *testing.T) {
	d := RouteDecision{Route: RouteSmalltalk, Probabilities: map[string]float64{RouteSmalltalk: 1}}
	require.False(t, fastTaken(t, config.ChatConfig{RouterThreshold: 0.1}, d))
}
