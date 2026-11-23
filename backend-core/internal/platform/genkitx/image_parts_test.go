package genkitx_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

// pngBytes is any bytes: the fake provider never decodes the image, the test only follows them to the wire.
var pngBytes = []byte("\x89PNG\r\n\x1a\nfake-image")

func imageMessage() *ai.Message {
	return ai.NewMessage(ai.RoleUser, nil,
		ai.NewTextPart("what is this?"),
		ai.NewMediaPart("image/png", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngBytes)))
}

func sendImage(t *testing.T, m genkitx.ChatModel) {
	t.Helper()
	opts := append(m.Options(64), ai.WithMessages(imageMessage()))
	_, err := genkit.Generate(context.Background(), m.G, opts...)
	require.NoError(t, err)
}

func requestJSON(t *testing.T, body map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	return string(raw)
}

func TestCompatOAI_SendsImageURLPart(t *testing.T) {
	for kind, base := range map[llmmodel.ProviderKind]string{llmmodel.KindOpenAICompatible: "", llmmodel.KindOpenRouter: "/api/v1"} {
		t.Run(string(kind), func(t *testing.T) {
			server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "a cat"})
			registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
			m, err := registry.Chat(context.Background(), resolved(kind, server.URL+base, "sk-test", "v1"))
			require.NoError(t, err)
			sendImage(t, m)

			body := requestJSON(t, server.Requests()[0].Body)
			require.Contains(t, body, `"type":"image_url"`)
			require.Contains(t, body, `"url":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(pngBytes)+`"`)
			require.Contains(t, body, "what is this?")
		})
	}
}

func TestAnthropic_SendsImageBlock(t *testing.T) {
	server := genkitxtest.NewAnthropicServer(t, genkitxtest.Turn{Text: "a cat"})
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
	m, err := registry.Chat(context.Background(), resolved(llmmodel.KindAnthropic, server.URL, "sk-ant", "v1"))
	require.NoError(t, err)
	sendImage(t, m)

	body := requestJSON(t, server.Requests()[0].Body)
	require.Contains(t, body, `"type":"image"`)
	require.Contains(t, body, `"media_type":"image/png"`)
	require.Contains(t, body, `"data":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"`)
}

func TestGoogle_SendsInlineData(t *testing.T) {
	server := genkitxtest.NewGoogleServer(t, genkitxtest.Turn{Text: "a cat"})
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
	m, err := registry.Chat(context.Background(), resolved(llmmodel.KindGoogle, server.URL+"/v1beta", "g-key", "v1"))
	require.NoError(t, err)
	sendImage(t, m)

	body := requestJSON(t, server.Requests()[0].Body)
	require.Contains(t, body, `"inlineData"`)
	require.Contains(t, body, `"mimeType":"image/png"`)
	require.Contains(t, body, `"data":"`+base64.StdEncoding.EncodeToString(pngBytes)+`"`)
}
