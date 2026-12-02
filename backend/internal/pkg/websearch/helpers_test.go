package websearch

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearchRequestFailureKeepsProxyClassificationWithoutExposingCause(t *testing.T) {
	cause := errors.New("socks credentials fake-proxy-secret")
	err := searchRequestFailure("brave", "request failed", cause)
	require.ErrorIs(t, err, cause)
	require.True(t, isProxyError(err))
	require.EqualError(t, err, "brave: request failed")
}
