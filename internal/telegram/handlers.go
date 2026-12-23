package telegram

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"go-booru-bot/internal/derpibooru"
	"go-booru-bot/internal/e621"
)

// Telegram does not accept larger photos
const (
	maxPhotoSize       = 5_000_000 // bytes
	maxPhotoDimensions = 10_000    // width + height in pixels
)

// photoURL returns the original image, or a smaller version if Telegram would refuse the original.
func photoURL(image derpibooru.Image) string {
	tooLarge := image.Size > maxPhotoSize || image.Width+image.Height > maxPhotoDimensions
	if tooLarge && image.Representations.Large != "" {
		return image.Representations.Large
	}
	return image.Representations.Full
}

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
	image := response.Image
	tags := image.Tags
	if len(tags) > 5 {
		tags = tags[:5]
	}
	caption := mdParse(trimDescription(image.Description, 400)) + // captions are limited to 1024 characters
		fmt.Sprintf("\n\n[View on Derpibooru](https://derpibooru.org/images/%d)", image.ID) +
		fmt.Sprintf("\nTags: %s", mdParse(strings.Join(tags, ", ")))

	urls := []string{photoURL(image)}
	send := func(url string) error {
		_, err := b.SendPhoto(ctx, &bot.SendPhotoParams{
			ChatID:     update.Message.Chat.ID,
			Photo:      &models.InputFileString{Data: url},
			HasSpoiler: image.Spoilered,
			Caption:    caption,
			ParseMode:  models.ParseModeMarkdown,
		})
		return err
	}
	switch image.MimeType {
	case "image/gif":
		// The mp4 is much smaller, and Telegram refuses GIFs over 20 MB. But Derpibooru
		// lists an mp4 for old GIFs that have none, so the GIF itself comes second.
		urls = []string{image.Representations.Mp4, image.Representations.Full}
		send = func(url string) error {
			_, err := b.SendAnimation(ctx, &bot.SendAnimationParams{
				ChatID:     update.Message.Chat.ID,
				Animation:  &models.InputFileString{Data: url},
				HasSpoiler: image.Spoilered,
				Caption:    caption,
				ParseMode:  models.ParseModeMarkdown,
			})
			return err
		}
	case "video/webm":
		// Telegram needs an mp4. Derpibooru has one next to each webm, but does not list it.
		// The smaller one comes second, in case the first is over 20 MB.
		urls = []string{
			strings.Replace(image.Representations.Large, ".webm", ".mp4", 1),
			strings.Replace(image.Representations.Medium, ".webm", ".mp4", 1),
		}
		send = func(url string) error {
			_, err := b.SendVideo(ctx, &bot.SendVideoParams{
				ChatID:     update.Message.Chat.ID,
				Video:      &models.InputFileString{Data: url},
				HasSpoiler: image.Spoilered,
				Caption:    caption,
				ParseMode:  models.ParseModeMarkdown,
			})
			return err
		}
	}

	var err error
	for _, url := range urls {
		if url == "" {
			continue
		}
		// Only a refused file is worth another try
		if err = send(url); !errors.Is(err, bot.ErrorBadRequest) {
			break
		}
	}
	if err != nil {
		log.Printf("\nSEND FEATURED ERROR: %v\n----------\n", err)
	}
}

// How long to wait for the next keystroke. Derpibooru refuses too many searches in a short time
const inlineDelay = 350 * time.Millisecond

// Starts the offset of the next pages if the last tag was completed
const completedOffset = "completed "

func (h *handlers) inline_handler(ctx context.Context, b *bot.Bot, update *models.Update) {

	if update.InlineQuery == nil {
		return
	}

	userID := update.InlineQuery.From.ID

	h.inlineDebouncer.Do(userID, inlineDelay, func() {
		h.process_inline_query(ctx, b, update, update.InlineQuery.Query)
	})

}

func (h *handlers) process_inline_query(ctx context.Context, b *bot.Bot, update *models.Update, query string) {
	page := 1
	offset, completing := strings.CutPrefix(update.InlineQuery.Offset, completedOffset)
	if offset != "" {
		page, _ = strconv.Atoi(offset)
	}

	log.Printf("\n@%s: %s\n-----------", update.InlineQuery.From.Username, query)

	nextOffset := ""   // tells Telegram there is nothing more to load
	site := ""         // for the search page
	completedTag := "" // set if the last tag was unfinished
	var results []*models.InlineQueryResultPhoto
	var videoResults []*models.InlineQueryResultVideo
	if q, ok := strings.CutPrefix(query, "e621"); ok && q != "" { // e621
		site = "e621"
		search := func(query string) ([]e621.Post, error) {
			return h.e621.SearchPosts(e621Tags(query), 20, page)
		}
		var posts []e621.Post
		var err error
		posts, query, completedTag, err = searchOrComplete(q, page == 1, completing, search, h.e621.SuggestTag)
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
		site = "db"
		search := func(query string) ([]derpibooru.Image, error) {
			response, err := h.derpibooru.SearchImages(strings.Join(splitTags(query), ", "), page, 20)
			if err != nil {
				return nil, err
			}
			return response.Images, nil
		}
		var images []derpibooru.Image
		var err error
		images, query, completedTag, err = searchOrComplete(q, page == 1, completing, search, h.derpibooru.SuggestTag)
		if err != nil {
			log.Printf("\nDB QUERY ERROR: %v\n----------\n", err)
			return
		}

		if len(images) == 0 {
			log.Printf("DB QUERY: no images found for query: %s\n----------\n", update.InlineQuery.Query)
		} else {
			nextOffset = strconv.Itoa(page + 1)
		}
		for _, image := range images {
			image.Description = trimDescription(image.Description, 100)
			switch image.MimeType {
			case "image/jpeg", "image/jpg", "image/png", "image/webp":
				results = append(results, &models.InlineQueryResultPhoto{
					ID:           strconv.Itoa(image.ID),
					PhotoURL:     photoURL(image),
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

	if completedTag != "" {
		nextOffset = completedOffset + nextOffset
	}

	var button *models.InlineQueryResultsButton
	if strings.HasPrefix(h.webappURL, "https://") { // Telegram refuses anything else
		button = &models.InlineQueryResultsButton{
			Text:   "Open image search",
			WebApp: &models.WebAppInfo{URL: searchPageURL(h.webappURL, site, strings.Join(splitTags(query), ", "))},
		}
	}
	if completedTag != "" { // say what is shown instead of the typed text
		if button == nil {
			button = &models.InlineQueryResultsButton{StartParameter: "inline"} // opens the chat with the bot
		}
		button.Text = fmt.Sprintf("Showing “%s”", completedTag)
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
