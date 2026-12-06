package mailmsg

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestMessage_RejectsHeaderInjectionAndBadAddress(t *testing.T) {
	for name, m := range map[string]Message{
		"newline in subject": {To: "a@example.test", Subject: "x\r\nBcc: y@example.test", Text: "t"},
		"newline in to":      {To: "a@example.test\r\nBcc: y@example.test", Subject: "s", Text: "t"},
		"not an address":     {To: "nobody", Subject: "s", Text: "t"},
		"empty body":         {To: "a@example.test", Subject: "s"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, m.Validate(), errors.ErrInternalError)
		})
	}
	require.NoError(t, Message{To: "a@example.test", Subject: "s", Text: "t"}.Validate())
}
