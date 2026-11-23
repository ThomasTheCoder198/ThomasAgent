package config

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAttachmentDefaults_MatchTheSharedContract keeps the config.yaml limits equal to contracts/chat-attachment.json
// (ruling R3); ragx and the web read the same file.
func TestAttachmentDefaults_MatchTheSharedContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/chat-attachment.json")
	require.NoError(t, err)
	var contract struct {
		MaxPerMessage      int   `json:"maxPerMessage"`
		MaxPerConversation int   `json:"maxPerConversation"`
		MaxFileBytes       int64 `json:"maxFileBytes"`
	}
	require.NoError(t, json.Unmarshal(raw, &contract))
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, contract.MaxPerMessage, cfg.Attachment.MaxPerMessage)
	require.Equal(t, contract.MaxPerConversation, cfg.Attachment.MaxPerConversation)
	require.Equal(t, contract.MaxFileBytes, cfg.Attachment.MaxFileBytes)
}

func TestAttachmentConfig_RejectsBadValues(t *testing.T) {
	good := AttachmentConfig{MaxPerMessage: 20, MaxPerConversation: 100, MaxFileBytes: 1, Retention: 1, PurgeInterval: 1, PurgeBatch: 1, PurgeTimeout: 1, OrphanGrace: 1, ListFetchConcurrency: 1}
	require.Empty(t, good.validate())
	bad := good
	bad.MaxPerMessage = 101
	require.NotEmpty(t, bad.validate())
	bad = good
	bad.Retention = 0
	require.NotEmpty(t, bad.validate())
}
