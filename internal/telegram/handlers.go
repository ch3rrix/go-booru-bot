package telegram

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Telegram does not accept larger photos in inline results
const maxPhotoSize = 5_000_000

func echo_handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    update.Message.Chat.ID,
		Text:      update.Message.Text,
		ParseMode: models.ParseModeMarkdown,
	})
}

func matchFunc(update *models.Update) bool {
	if update.Message == nil {
		return false
	}
	return update.Message.Text == "hello"
}

func start_handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	b.SendMessage(ctx, &bot.SendMessageParams{
		ChatID: update.Message.Chat.ID,
		Text: bot.EscapeMarkdown(fmt.Sprintf("Hello, %s!",
			update.Message.From.FirstName)),
		ParseMode: models.ParseModeMarkdown,
	})
}

func (h *handlers) featured_handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	log.Printf("\nLOG: @%s entered /featured\n----------\n", update.Message.From.Username)
	response, dbErr := h.derpibooru.FeaturedImage()

	if dbErr != nil {
		log.Printf("\nERROR: could not get featured image: %v\n---------\n", dbErr)
		return
	}
	tags := response.Image.Tags
	if len(tags) > 5 {
		tags = tags[:5]
	}
	caption := mdParse(trimDescription(response.Image.Description, 400)) + // captions are limited to 1024 characters
		fmt.Sprintf("\n\n[View on Derpibooru](https://derpibooru.org/images/%d)", response.Image.ID) +
		fmt.Sprintf("\nTags: %s", mdParse(strings.Join(tags, ", ")))

	var err error
	if response.Image.MimeType == "image/gif" {
		for _, animation := range []string{response.Image.Representations.Mp4, response.Image.Representations.Full} {
			if animation == "" {
				continue
			}
			_, err = b.SendAnimation(ctx, &bot.SendAnimationParams{
				ChatID:     update.Message.Chat.ID,
				Animation:  &models.InputFileString{Data: animation},
				HasSpoiler: response.Image.Spoilered,
				Caption:    caption,
				ParseMode:  models.ParseModeMarkdown,
			})
			if err == nil {
				break
			}
		}
	} else {
		_, err = b.SendPhoto(ctx, &bot.SendPhotoParams{
			ChatID:     update.Message.Chat.ID,
			Photo:      &models.InputFileString{Data: response.Image.Representations.Full},
			HasSpoiler: response.Image.Spoilered,
			Caption:    caption,
			ParseMode:  models.ParseModeMarkdown,
		})
	}
	if err != nil {
		log.Printf("\nSEND FEATURED ERROR: %v\n----------\n", err)
	}
}

func (h *handlers) inline_handler(ctx context.Context, b *bot.Bot, update *models.Update) {

	if update.InlineQuery == nil {
		return
	}

	userID := update.InlineQuery.From.ID

	h.inlineDebouncer.Do(userID, 200*time.Millisecond, func() {
		h.process_inline_query(ctx, b, update, update.InlineQuery.Query)
	})

}

func (h *handlers) process_inline_query(ctx context.Context, b *bot.Bot, update *models.Update, query string) {
	page := 1
	if update.InlineQuery.Offset != "" {
		page, _ = strconv.Atoi(update.InlineQuery.Offset)
	}

	log.Printf("\n@%s: %s\n-----------", update.InlineQuery.From.Username, query)

	nextOffset := "" // tells Telegram there is nothing more to load
	var results []*models.InlineQueryResultPhoto
	var videoResults []*models.InlineQueryResultVideo
	if q, ok := strings.CutPrefix(query, "e621"); ok && q != "" { // e621
		query = q
		posts, err := h.e621.SearchPosts(strings.Fields(query), 20, page)
		if err != nil {
			log.Printf("\nE621 QUERY ERROR: %v\n----------\n", err)
			return
		}
		if len(posts) == 0 {
			log.Printf("\nE621 QUERY: no images found for query: %s\n----------\n", update.InlineQuery.Query)
		} else {
			nextOffset = strconv.Itoa(page + 1)
			for _, post := range posts {
				if post.Files.Original.URL == "" {
					continue // no file to show, e.g. a deleted post
				}
				post.Description = trimDescription(post.Description, 100)
				switch post.Files.Meta.Ext {
				case "png", "jpg", "jpeg", "webp":
					photoURL := post.Files.Original.URL
					if post.Files.Meta.Size > maxPhotoSize && post.Files.Sample.JPG != "" {
						photoURL = post.Files.Sample.JPG
					}
					results = append(results, &models.InlineQueryResultPhoto{
						ID:           strconv.Itoa(post.ID),
						PhotoURL:     photoURL,
						ThumbnailURL: post.Files.Preview.JPG,
						Caption: mdParse(post.Description) +
							fmt.Sprintf("\n\n[View on e621](https://e621.net/posts/%d)", post.ID),
						ParseMode: models.ParseModeMarkdown,
						Title:     query,
					})
				case "mp4", "webm":
					if video := getVideoResultFromE621(post, query, "video/mp4"); video != nil {
						videoResults = append(videoResults, video)
					}
				}
			}
		}
	} else if q, ok := strings.CutPrefix(query, "db"); ok && q != "" { // Derpibooru
		query = q
		search, err := h.derpibooru.SearchImages(query, page, 20)
		if err != nil {
			log.Printf("\nDB QUERY ERROR: %v\n----------\n", err)
			return
		}

		if len(search.Images) == 0 {
			log.Printf("DB QUERY: no images found for query: %s\n----------\n", update.InlineQuery.Query)
		} else {
			nextOffset = strconv.Itoa(page + 1)
		}
		for _, image := range search.Images {
			image.Description = trimDescription(image.Description, 100)
			switch image.MimeType {
			case "image/jpeg", "image/jpg", "image/png", "image/webp":
				photoURL := image.Representations.Full
				if image.Size > maxPhotoSize && image.Representations.Large != "" {
					photoURL = image.Representations.Large
				}
				results = append(results, &models.InlineQueryResultPhoto{
					ID:           strconv.Itoa(image.ID),
					PhotoURL:     photoURL,
					ThumbnailURL: image.Representations.Thumb,
					Caption:      mdParse(image.Description) + fmt.Sprintf("\n\n[View on Derpibooru](https://derpibooru.org/images/%d)", image.ID),
					ParseMode:    models.ParseModeMarkdown,
					Title:        query,
				})
			} // switch
		} // for
		/* Derpibooru */
	}

	var inline []models.InlineQueryResult
	for _, result := range results {
		inline = append(inline, result)
	}
	for _, result := range videoResults {
		inline = append(inline, result)
	}

	var button *models.InlineQueryResultsButton
	if strings.HasPrefix(h.webappURL, "https://") { // Telegram refuses anything else
		button = &models.InlineQueryResultsButton{
			Text:   "Open image search",
			WebApp: &models.WebAppInfo{URL: h.webappURL},
		}
	}

	_, err := b.AnswerInlineQuery(ctx, &bot.AnswerInlineQueryParams{
		InlineQueryID: update.InlineQuery.ID, /*+ bot.RandomString(6)*/
		Results:       inline,
		IsPersonal:    *bot.True(),
		CacheTime:     10,
		NextOffset:    nextOffset,
		Button:        button,
	})
	if err != nil {
		log.Printf("\nANSWER INLINE QUERY ERROR: %v\n----------\n", err)
		return
	}
}
