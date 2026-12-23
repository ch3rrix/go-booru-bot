package telegram

import (
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"go-booru-bot/internal/e621"
)

// getVideoResultFromE621 returns nil if the post has no mp4 version, the only
// video format Telegram accepts in inline results.
func getVideoResultFromE621(post e621.Post, query string, mimetype string) *models.InlineQueryResultVideo {
	artist := strings.Join(post.Tags.Artist, ", ")
	if artist != "" {
		artist = fmt.Sprintf("Artist: %s, ", artist)
	}
	title := trimDescription(artist+strings.Join(post.Tags.Character, ", "), 80)
	if title == "" {
		title = query
	}

	// The last match wins, so the smallest version is used
	video := post.Files.Video
	url := ""
	for _, u := range []string{
		post.Files.Original.URL,
		video.Variants.Mp4.URL,
		video.Samples.S1080p.URL,
		video.Samples.S720p.URL,
		video.Samples.S480p.URL,
	} {
		if strings.HasSuffix(u, ".mp4") {
			url = u
		}
	}
	if url == "" {
		log.Printf("\nE621: post %d has no mp4 version\n---------\n", post.ID)
		return nil
	}

	return &models.InlineQueryResultVideo{
		ID:           strconv.Itoa(post.ID),
		VideoURL:     url,
		ThumbnailURL: post.Files.Preview.JPG,
		Caption: mdParse(post.Description) +
			fmt.Sprintf("\n\n[View on e621](https://e621.net/posts/%d)", post.ID),
		ParseMode: models.ParseModeMarkdown,
		MimeType:  mimetype,
		Title:     title,
	}
}

// splitTags splits a query like "red fox, solo" into tags. Queries for both sites are written this way.
func splitTags(query string) []string {
	var tags []string
	for _, tag := range strings.Split(query, ",") {
		if tag = strings.TrimSpace(tag); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// e621Tags does the same for e621, where the tag "red fox" is called red_fox.
func e621Tags(query string) []string {
	tags := splitTags(query)
	for i, tag := range tags {
		tags[i] = strings.Join(strings.Fields(tag), "_")
	}
	return tags
}

func mdParse(s string) string {
	return bot.EscapeMarkdownUnescaped(bot.EscapeMarkdown(s))
}

func trimDescription(s string, max int) string {
	// Count runes, not bytes, to avoid cutting a character in half
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return fmt.Sprintf("%s...\n", string(runes[:max]))
}
