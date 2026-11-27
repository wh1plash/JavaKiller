// Package telegram provides a Telegram Bot API adapter for alert delivery.
package telegram

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api"

	"JavaKiller/internal/domain"
)

var _ domain.AlertNotifier = (*Notifier)(nil)

// Notifier delivers alert messages via Telegram Bot API with lazy client initialization.
type Notifier struct {
	token  string
	chatID string
	client *http.Client
	bot    *tgbotapi.BotAPI
}

// NewNotifier creates a Telegram alert notifier using the provided HTTP client.
func NewNotifier(token, chatID string, client *http.Client) *Notifier {
	return &Notifier{
		token:  token,
		chatID: chatID,
		client: client,
	}
}

// Send delivers a text message to the configured Telegram chat without panicking on network errors.
func (n *Notifier) Send(message string) error {
	if n.token == "" {
		return errors.New("telegram token is empty")
	}

	chatID, err := strconv.ParseInt(n.chatID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse telegram chat ID %q: %w", n.chatID, err)
	}

	if n.bot == nil {
		bot, err := tgbotapi.NewBotAPIWithClient(n.token, n.client)
		if err != nil {
			return fmt.Errorf("init telegram bot API: %w", err)
		}
		n.bot = bot
	}

	msg := tgbotapi.NewMessage(chatID, message)
	if _, err := n.bot.Send(msg); err != nil {
		return fmt.Errorf("send telegram message: %w", err)
	}

	return nil
}
