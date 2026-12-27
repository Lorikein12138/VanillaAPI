//go:build unit

package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkbenchDefaultMediaPolicy(t *testing.T) {
	require.Contains(t, DefaultCSPPolicy, "media-src 'self' blob:;")
	require.NotContains(t, DefaultCSPPolicy, "script-src 'self' blob:")
}
