// Package telegram answers the bot's commands and inline queries.
package telegram

import (
	"log"
	"strings"
	"unicode/utf16"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"go-booru-bot/internal/derpibooru"
	"go-booru-bot/internal/e621"
)

// handlers has everything that the handlers share between updates.
type handlers struct {
	derpibooru *derpibooru.Client
	e621       *e621.Client
	webappURL  string // address of the page in webapp/. Without it, the inline mode has no search button

	inlineDebouncer *Debouncer // a new query has to cancel the user's previous one
	trendingCache   trendingCache
}

func newHandlers(webappURL string, dbClient *derpibooru.Client, e621Client *e621.Client) *handlers {
	return &handlers{derpibooru: dbClient, e621: e621Client, webappURL: webappURL, inlineDebouncer: NewDebouncer()}
}

// New connects to Telegram and registers all handlers. Call Start on the result to run the bot.
func New(token, webappURL string, dbClient *derpibooru.Client, e621Client *e621.Client) (*bot.Bot, error) {
	h := newHandlers(webappURL, dbClient, e621Client)

	b, err := bot.New(token,
		bot.WithDefaultHandler(h.inline_handler),
		bot.WithErrorsHandler(func(err error) {
			log.Printf("\nBOT HANDLER ERROR: %v\n----------\n", err)
		}),
	)
	if err != nil {
		return nil, err
	}

	if webappURL != "" && !strings.HasPrefix(webappURL, "https://") {
		log.Printf("\nWEBAPP_URL must start with https://, the search button is off\n----------\n")
	}

	b.RegisterHandlerMatchFunc(matchFeatured, h.featured_handler)

	b.RegisterHandler(bot.HandlerTypeMessageText, "start", bot.MatchTypeCommand, start_handler)
	b.RegisterHandler(bot.HandlerTypeMessageText, "trending", bot.MatchTypeCommand, h.trending_handler)
	b.RegisterHandlerMatchFunc(matchFunc, echo_handler)

	return b, nil
}

func matchFeatured(update *models.Update) bool {
	if update.Message == nil {
		return false
	}
	// Entity offsets count UTF-16 code units, not bytes
	text := utf16.Encode([]rune(update.Message.Text))
	for _, e := range update.Message.Entities {
		if e.Type == models.MessageEntityTypeBotCommand {
			cmd := string(utf16.Decode(text[e.Offset+1 : e.Offset+e.Length]))

			if idx := strings.Index(cmd, "@"); idx != -1 {
				cmd = cmd[:idx]
			}
			if cmd == "featured" {
				return true
			}
		}
	}
	return false
}
