package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	_ "golang.org/x/image/webp"
)

type TicketRepository interface {
	Config(context.Context) (domain.TicketConfig, error)
	SaveConfig(context.Context, domain.TicketActor, domain.TicketConfig) (domain.TicketConfig, error)
	Categories(context.Context, domain.TicketActor) ([]domain.TicketCategory, error)
	SaveCategory(context.Context, domain.TicketActor, domain.TicketCategory) (domain.TicketCategory, error)
	Templates(context.Context, domain.TicketActor) ([]domain.TicketTemplate, error)
	SaveTemplate(context.Context, domain.TicketActor, domain.TicketTemplate) (domain.TicketTemplate, error)
	People(context.Context, domain.TicketActor, bool, string) ([]domain.TicketPerson, error)
	References(context.Context, domain.TicketActor, int64, string, string) ([]domain.TicketReference, error)
	List(context.Context, domain.TicketActor, domain.TicketFilters) (domain.TicketList, error)
	Get(context.Context, domain.TicketActor, int64, int64) (domain.TicketDetail, error)
	Create(context.Context, domain.TicketActor, domain.TicketCreate) (domain.TicketDetail, error)
	Reply(context.Context, domain.TicketActor, int64, domain.TicketReply) (domain.TicketDetail, error)
	Edit(context.Context, domain.TicketActor, int64, int64, domain.TicketEdit) (domain.TicketDetail, error)
	Update(context.Context, domain.TicketActor, int64, domain.TicketUpdate) (domain.TicketDetail, error)
	MarkRead(context.Context, domain.TicketActor, int64, int64) error
	UnreadCount(context.Context, domain.TicketActor) (int, error)
	Download(context.Context, domain.TicketActor, int64, int64) (domain.TicketAttachment, []byte, error)
	Stats(context.Context, domain.TicketActor, int) (domain.TicketStats, error)
	AutoClose(context.Context, int) (int, error)
	EnqueueOverdue(context.Context, int) (int, error)
	ClaimNotifications(context.Context, int) ([]domain.TicketNotificationJob, error)
	CompleteNotification(context.Context, domain.TicketNotificationJob, bool) error
	NotificationRecipientEligible(context.Context, domain.TicketNotificationJob) (bool, error)
	AttachmentUsage(context.Context) (int64, error)
}

type TicketService struct{ TicketRepository }

func NewTicketService(repo TicketRepository) *TicketService {
	return &TicketService{TicketRepository: repo}
}

const TicketMiB = int64(1024 * 1024)

func ValidateTicketFiles(config domain.TicketConfig, files []domain.TicketFile) ([]domain.TicketFile, error) {
	if len(files) > config.MaxAttachmentsPerMessage {
		return nil, domain.ErrTicketLimit
	}
	validated := make([]domain.TicketFile, 0, len(files))
	for _, file := range files {
		if len(file.Filename) == 0 || len(file.Filename) > 255 || !utf8.ValidString(file.Filename) || strings.ContainsAny(file.Filename, "/\\\x00\r\n") || file.Filename == "." || file.Filename == ".." || len(file.Content) == 0 {
			return nil, domain.ErrTicketInvalid
		}
		if int64(len(file.Content)) > int64(config.MaxAttachmentMiB)*TicketMiB {
			return nil, domain.ErrTicketLimit
		}
		mime := http.DetectContentType(file.Content)
		ext := strings.ToLower(filepath.Ext(file.Filename))
		switch ext {
		case ".png":
			if mime != "image/png" {
				return nil, domain.ErrTicketInvalid
			}
		case ".jpg", ".jpeg":
			if mime != "image/jpeg" {
				return nil, domain.ErrTicketInvalid
			}
		case ".webp":
			if mime != "image/webp" {
				return nil, domain.ErrTicketInvalid
			}
		case ".log", ".txt":
			if !strings.HasPrefix(mime, "text/plain") || !utf8.Valid(file.Content) || strings.ContainsRune(string(file.Content), 0) {
				return nil, domain.ErrTicketInvalid
			}
			mime = "text/plain"
		default:
			return nil, domain.ErrTicketInvalid
		}
		if strings.HasPrefix(mime, "image/") {
			config, format, err := image.DecodeConfig(bytes.NewReader(file.Content))
			if err != nil || config.Width <= 0 || config.Height <= 0 || "image/"+format != mime {
				return nil, domain.ErrTicketInvalid
			}
		}
		digest := sha256.Sum256(file.Content)
		file.MIMEType = mime
		file.Digest = hex.EncodeToString(digest[:])
		validated = append(validated, file)
	}
	return validated, nil
}
