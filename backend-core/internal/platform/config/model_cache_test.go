package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestModelCacheTTL(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, time.Hour, cfg.LLM.ModelCacheTTL)
	t.Setenv("CORE_LLM_MODEL_CACHE_TTL", "20m")
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, 20*time.Minute, cfg.LLM.ModelCacheTTL)
	for _, value := range []string{"0s", "-1s", "1ns"} {
		t.Setenv("CORE_LLM_MODEL_CACHE_TTL", value)
		_, err = Load()
		require.ErrorContains(t, err, "CORE_LLM_MODEL_CACHE_TTL")
	}
}
