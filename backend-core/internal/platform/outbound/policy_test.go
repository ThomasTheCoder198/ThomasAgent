package outbound_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

func TestValidateStaticURL(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://apps.example.com/x":    true,
		"http://apps.example.com/x":     false,
		"http://sample-app:8100":        true, // allowlisted below
		"https://10.0.0.5/":             false,
		"https://[fd00::1]/":            false,
		"https://[::ffff:127.0.0.1]/":   false,
		"https://169.254.169.254/":      false,
		"https://2130706433/":           false,
		"https://0177.0.0.1/":           false,
		"https://u:p@apps.example.com/": false,
		"https://apps.example.com/?a=1": false,
		"https://apps.example.com/#f":   false,
	} {
		err := outbound.ValidateStaticURL(raw, []string{"sample-app:8100"})
		require.Equal(t, ok, err == nil, raw)
		if err != nil {
			require.ErrorIs(t, err, errors.ErrValidationFailed, raw)
		}
	}
}

func TestValidatePrivateAllowlist_RefusesNumericHostsButKeepsRealIPLiterals(t *testing.T) {
	require.NoError(t, outbound.ValidatePrivateAllowlist([]string{"127.0.0.1:8080", "sample-app:8100", "[::1]:9000", "host1.example:443"}))
	for _, entry := range []string{"2130706433:80", "0177.0.0.1:80", "example.123:80"} {
		require.Error(t, outbound.ValidatePrivateAllowlist([]string{entry}), entry)
	}
}

func TestValidateStaticURL_RefusesAnEmptyFragmentAndAnEmptyQuery(t *testing.T) {
	for _, raw := range []string{"https://apps.example.com/api#", "https://apps.example.com/api?"} {
		require.ErrorIs(t, outbound.ValidateStaticURL(raw, nil), errors.ErrValidationFailed, raw)
	}
}
