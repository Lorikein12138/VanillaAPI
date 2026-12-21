package service

import (
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestTicketAttachmentContentAndLimits(t *testing.T) {
	config := domain.DefaultTicketConfig()
	_, err := ValidateTicketFiles(config, []domain.TicketFile{{Filename: "log.txt", Content: []byte("error: sample")}})
	require.NoError(t, err)
	_, err = ValidateTicketFiles(config, []domain.TicketFile{{Filename: "log.txt", Content: []byte{0, 1, 2, 3}}})
	require.Error(t, err)
	_, err = ValidateTicketFiles(config, []domain.TicketFile{{Filename: "run.exe", Content: []byte("hello")}})
	require.Error(t, err)
	_, err = ValidateTicketFiles(config, []domain.TicketFile{{Filename: "path/log.txt", Content: []byte("hello")}})
	require.Error(t, err)
	config.MaxAttachmentMiB = 1
	_, err = ValidateTicketFiles(config, []domain.TicketFile{{Filename: "log.txt", Content: make([]byte, 1048577)}})
	require.Error(t, err)
}

func TestTicketRejectsMalformedImageWithValidSignature(t *testing.T) {
	config := domain.DefaultTicketConfig()
	_, err := ValidateTicketFiles(config, []domain.TicketFile{{Filename: "spoof.png", Content: []byte{137, 80, 78, 71, 13, 10, 26, 10}}})
	require.Error(t, err)
}
