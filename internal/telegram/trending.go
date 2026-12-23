package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	trendingPosts    = 8 // from each site. Telegram may leave out files after the 20th in a message
	trendingE621Tags = "order:hot rating:s"
	trendingMaxAge   = 10 * time.Minute
)

type trendingPost struct {
	link   string
	artist string
	score  int
	slide  string // image or video in the carousel, as HTML
	still  string // a small image, in case Telegram refuses the slide. May be empty
}

type trendingSite struct {
	name  string
	posts []trendingPost
}

type trendingCache struct {
	sync.Mutex
	sites   []trendingSite
	expires time.Time
}

func (h *handlers) trending_handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	chatID := update.Message.Chat.ID
	// Telegram needs some time to load all the files
	b.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: chatID, Action: models.ChatActionUploadPhoto})

	err := errors.New("no posts from either site")
	if sites := h.getTrending(); len(sites) > 0 {
		send := func(stills bool) error {
			_, err := b.SendRichMessage(ctx, &bot.SendRichMessageParams{
				ChatID:      chatID,
				RichMessage: models.InputRichMessage{HTML: trendingHTML(sites, stills), SkipEntityDetection: true},
			})
			return err
		}
		// If Telegram refuses one file, for example because it is too large, it refuses the whole message
		if err = send(false); errors.Is(err, bot.ErrorBadRequest) {
			log.Printf("\nTRENDING: trying again with small images: %v\n----------\n", err)
			err = send(true)
		}
	}
	if err != nil {
		log.Printf("\nTRENDING ERROR: %v\n----------\n", err)
		b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   "Could not show the trending posts. Please try again later.",
		})
	}
}

// getTrending returns the trending posts of the sites that work.
func (h *handlers) getTrending() []trendingSite {
	h.trendingCache.Lock()
	defer h.trendingCache.Unlock()
	if time.Now().Before(h.trendingCache.expires) {
		return h.trendingCache.sites
	}

	loaders := []func() (trendingSite, error){h.trendingFromDerpibooru, h.trendingFromE621}
	loaded := make([]trendingSite, len(loaders))
	var wg sync.WaitGroup
	for i, load := range loaders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if loaded[i], err = load(); err != nil {
				log.Printf("\nTRENDING ERROR: %v\n----------\n", err)
			}
		}()
	}
	wg.Wait()

	var sites []trendingSite
	for _, site := range loaded {
		if len(site.posts) > 0 {
			site.posts = site.posts[:min(len(site.posts), trendingPosts)]
			sites = append(sites, site)
		}
	}
	if len(sites) == len(loaders) {
		h.trendingCache.sites = sites
		h.trendingCache.expires = time.Now().Add(trendingMaxAge)
	}
	return sites
}

func (h *handlers) trendingFromDerpibooru() (trendingSite, error) {
	site := trendingSite{name: "Derpibooru"}
	response, err := h.derpibooru.TrendingImages(3 * trendingPosts)
	if err != nil {
		return site, fmt.Errorf("derpibooru: %w", err)
	}
	for _, image := range response.Images {
		if image.Spoilered {
			continue
		}
		var artists []string
		for _, tag := range image.Tags {
			if artist, ok := strings.CutPrefix(tag, "artist:"); ok {
				artists = append(artists, artist)
			}
		}
		post := trendingPost{
			link:   fmt.Sprintf("https://derpibooru.org/images/%d", image.ID),
			artist: strings.Join(artists, ", "),
			score:  image.Score,
		}
		switch image.MimeType {
		case "image/gif":
			post.slide = videoHTML(image.Representations.Mp4)
		case "video/webm": // Telegram needs an mp4. There is one next to each webm, but it is not listed
			post.slide = videoHTML(strings.Replace(image.Representations.Large, ".webm", ".mp4", 1))
		default:
			post.slide = imageHTML(image.Representations.Large)
			post.still = imageHTML(image.Representations.Medium)
		}
		if post.slide != "" {
			site.posts = append(site.posts, post)
		}
	}
	return site, nil
}

func (h *handlers) trendingFromE621() (trendingSite, error) {
	site := trendingSite{name: "e621"}
	found, err := h.e621.SearchPosts(strings.Fields(trendingE621Tags), 3*trendingPosts, 1)
	if err != nil {
		return site, fmt.Errorf("e621: %w", err)
	}
	for _, post := range found {
		if post.Files.Original.URL == "" {
			continue // a deleted post
		}
		var artists []string
		for _, tag := range post.Tags.Artist {
			switch tag {
			case "conditional_dnp", "avoid_posting", "sound_warning", "epilepsy_warning", "jumpscare_warning":
				continue // e621 lists these as artists too
			}
			artists = append(artists, strings.ReplaceAll(strings.TrimSuffix(tag, "_(artist)"), "_", " "))
		}

		still := imageHTML(post.Files.Sample.JPG)
		slide := still
		video := post.Files.Video
		if post.Files.Meta.Ext == "gif" {
			slide = videoHTML(post.Files.Original.URL)
		}
		// The last match wins, so the smallest version is used
		for _, url := range []string{
			post.Files.Original.URL, video.Variants.Mp4.URL, video.Samples.S720p.URL, video.Samples.S480p.URL,
		} {
			if strings.HasSuffix(url, ".mp4") {
				slide = videoHTML(url)
			}
		}
		if slide == "" {
			continue
		}
		site.posts = append(site.posts, trendingPost{
			link:   fmt.Sprintf("https://e621.net/posts/%d", post.ID),
			artist: strings.Join(artists, ", "),
			score:  post.Stats.Score.Total,
			slide:  slide,
			still:  still,
		})
	}
	return site, nil
}

func imageHTML(url string) string {
	if url == "" {
		return ""
	}
	return fmt.Sprintf(`<img src="%s"/>`, html.EscapeString(url))
}

// videoHTML is for GIFs too.
func videoHTML(url string) string {
	if url == "" {
		return ""
	}
	return fmt.Sprintf(`<video src="%s"></video>`, html.EscapeString(url))
}

// trendingHTML makes a carousel for each site, with a list of the posts below it.
// See https://core.telegram.org/bots/api#rich-html-style
func trendingHTML(sites []trendingSite, stills bool) string {
	var message strings.Builder
	for _, site := range sites {
		var slides, list strings.Builder
		for _, post := range site.posts {
			slide := post.slide
			if stills {
				slide = post.still
			}
			if slide == "" {
				continue
			}
			artist := trimDescription(post.artist, 60)
			if artist == "" {
				artist = "Unknown artist"
			}
			slides.WriteString(slide)
			fmt.Fprintf(&list, `<li><a href="%s">%s</a> ▲ %d</li>`, post.link, html.EscapeString(artist), post.score)
		}
		if slides.Len() == 0 {
			continue
		}
		fmt.Fprintf(&message, "<h3>Trending on %s</h3><tg-slideshow>%s</tg-slideshow>", site.name, slides.String())
		fmt.Fprintf(&message, "<details><summary>Artists and links</summary><ol>%s</ol></details>", list.String())
	}
	return message.String()
}
