package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"go-booru-bot/internal/derpibooru"
	"go-booru-bot/internal/e621"
)

// fakeWeb replaces http.DefaultTransport, so nothing here touches the network.
type fakeWeb struct {
	mu       sync.Mutex
	site     func(*http.Request) (int, string) // answers every non-Telegram request
	siteHits int
	refuse   string // Telegram refuses messages with this URL, e.g. because the file is missing
	telegram []telegramCall
}

type telegramCall struct {
	method string
	params map[string][]string
}

func (f *fakeWeb) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	status, body := http.StatusOK, `{"ok":true,"result":{}}`
	if r.URL.Host == "api.telegram.org" {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return nil, err
		}
		f.telegram = append(f.telegram, telegramCall{method, r.MultipartForm.Value})
		if f.refuse != "" && strings.Contains(r.FormValue("rich_message"), f.refuse) {
			status, body = http.StatusBadRequest, `{"ok":false,"error_code":400,"description":"Bad Request: failed to get HTTP URL content"}`
		}
	} else {
		f.siteHits++
		status, body = f.site(r)
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    r,
	}, nil
}

func setup(t *testing.T, site func(*http.Request) (int, string)) (*fakeWeb, *bot.Bot) {
	t.Helper()
	web := &fakeWeb{site: site}
	original := http.DefaultTransport
	http.DefaultTransport = web
	t.Cleanup(func() { http.DefaultTransport = original })

	b, err := bot.New("test-token", bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	return web, b
}

func newTestHandlers() *handlers {
	return newHandlers(derpibooru.NewClient(""), e621.NewClient("", ""))
}

func message(text string) *models.Update {
	return &models.Update{Message: &models.Message{
		Text: text,
		From: &models.User{FirstName: "Ann-Marie", Username: "ann"},
	}}
}

// trendingSites answers like both sites do. A site in broken answers with an error.
func trendingSites(t *testing.T, broken ...string) func(*http.Request) (int, string) {
	return func(r *http.Request) (int, string) {
		if slices.Contains(broken, r.URL.Host) {
			return http.StatusBadGateway, ``
		}
		q := r.URL.Query()
		var posts []string
		switch r.URL.Host + r.URL.Path {
		case "derpibooru.org/api/v1/json/search":
			if q.Get("sf") != "wilson_score" || !strings.Contains(q.Get("q"), "3 days ago") {
				t.Errorf("Derpibooru was asked for %v", q)
			}
			for i := 1; i <= 12; i++ {
				mime, ext, mp4 := "image/png", "png", "null"
				switch i {
				case 3:
					mime, ext, mp4 = "image/gif", "gif", `"https://derpicdn.net/3/full.mp4"`
				case 4:
					mime, ext = "video/webm", "webm"
				}
				posts = append(posts, fmt.Sprintf(`{"id":%d,"score":%d,"spoilered":%t,"mime_type":"%s","tags":["safe","artist:<b>Tom & \"J\""],
					"representations":{"full":"https://derpicdn.net/%[1]d/view.%[5]s","large":"https://derpicdn.net/%[1]d/large.%[5]s",
					"medium":"https://derpicdn.net/%[1]d/medium.%[5]s","mp4":%[6]s}}`, i, 500-i, i == 2, mime, ext, mp4))
			}
			return http.StatusOK, `{"images":[` + strings.Join(posts, ",") + `]}`
		case "e621.net/posts.json":
			if tags := q.Get("tags"); tags != "order:hot rating:s" {
				t.Errorf("e621 was asked for %q", tags)
			}
			for i := 11; i <= 22; i++ {
				ext, url, video := "png", fmt.Sprintf(`"https://static1.e621.net/%d.png"`, i), "null"
				switch i {
				case 12: // deleted
					url = "null"
				case 13:
					ext, video = "webm", `{"variants":{"mp4":{"url":"https://static1.e621.net/13.mp4"}},"samples":{"480p":{"url":"https://static1.e621.net/13_480p.mp4"}}}`
				case 14: // a video without an mp4 is shown as a picture
					ext = "webm"
				case 15:
					ext, url = "gif", `"https://static1.e621.net/15.gif"`
				}
				posts = append(posts, fmt.Sprintf(`{"id":%d,"stats":{"score":{"total":%d}},"tags":{"artist":["sound_warning","some_one_(artist)"]},
					"files":{"meta":{"ext":"%s"},"original":{"url":%s},"sample":{"jpg":"https://static1.e621.net/%[1]ds.jpg"},"video":%[5]s}}`, i, 900-i, ext, url, video))
			}
			return http.StatusOK, `[` + strings.Join(posts, ",") + `]`
		}
		t.Errorf("unexpected request to %s", r.URL)
		return http.StatusNotFound, ``
	}
}

// richMessages returns the HTML of all rich messages that the bot tried to send.
func richMessages(t *testing.T, web *fakeWeb) (sent []string) {
	t.Helper()
	for _, call := range web.telegram {
		switch call.method {
		case "sendChatAction":
		case "sendRichMessage":
			var message models.InputRichMessage
			if err := json.Unmarshal([]byte(call.params["rich_message"][0]), &message); err != nil {
				t.Fatal(err)
			}
			if !message.SkipEntityDetection {
				t.Error("artist names must not become hashtags or mentions")
			}
			sent = append(sent, message.HTML)
		default:
			t.Errorf("unexpected %s", call.method)
		}
	}
	return sent
}

var slideRe = regexp.MustCompile(`<(img|video) src="https://[^/]+/([^"]+)"`)

func slides(html string) string {
	var found []string
	for _, slide := range slideRe.FindAllStringSubmatch(html, -1) {
		found = append(found, slide[1]+" "+slide[2])
	}
	return strings.Join(found, ", ")
}

const (
	dbSlides   = "img 1/large.png, video 3/full.mp4, video 4/large.mp4, img 5/large.png, img 6/large.png, img 7/large.png, img 8/large.png, img 9/large.png"
	e621Slides = "img 11s.jpg, video 13_480p.mp4, img 14s.jpg, video 15.gif, img 16s.jpg, img 17s.jpg, img 18s.jpg, img 19s.jpg"
)

func TestTrending(t *testing.T) {
	h := newTestHandlers()
	web, b := setup(t, trendingSites(t))

	h.trending_handler(context.Background(), b, message("/trending"))

	sent := richMessages(t, web)
	if len(sent) != 1 {
		t.Fatalf("sent %d rich messages, want 1", len(sent))
	}
	// Without the spoilered and the deleted post
	if got, want := slides(sent[0]), dbSlides+", "+e621Slides; got != want {
		t.Errorf("slides = %s\nwant %s", got, want)
	}
	if n := strings.Count(sent[0], "<tg-slideshow>"); n != 2 {
		t.Errorf("%d carousels, want one for each site", n)
	}
	for _, want := range []string{
		`<li><a href="https://derpibooru.org/images/1">&lt;b&gt;Tom &amp; &#34;J&#34;</a> ▲ 499</li>`,
		`<li><a href="https://e621.net/posts/11">some one</a> ▲ 889</li>`,
	} {
		if !strings.Contains(sent[0], want) {
			t.Errorf("%s is missing in %s", want, sent[0])
		}
	}
	if n := strings.Count(sent[0], "<li>"); n != 16 {
		t.Errorf("%d posts in the lists, want 16", n)
	}

	// The sites are not asked again for the next person
	hits := web.siteHits
	h.trending_handler(context.Background(), b, message("/trending"))
	if web.siteHits != hits || len(richMessages(t, web)) != 2 {
		t.Errorf("the second /trending made %d requests and sent %d messages", web.siteHits-hits, len(richMessages(t, web))-1)
	}
}

func TestTrendingWithRefusedFile(t *testing.T) {
	h := newTestHandlers()
	web, b := setup(t, trendingSites(t))
	web.refuse = "https://derpicdn.net/3/full.mp4"

	h.trending_handler(context.Background(), b, message("/trending"))

	sent := richMessages(t, web)
	if len(sent) != 2 {
		t.Fatalf("sent %d rich messages, want 2", len(sent))
	}
	want := "img 1/medium.png, img 5/medium.png, img 6/medium.png, img 7/medium.png, img 8/medium.png, img 9/medium.png, " +
		"img 11s.jpg, img 13s.jpg, img 14s.jpg, img 15s.jpg, img 16s.jpg, img 17s.jpg, img 18s.jpg, img 19s.jpg"
	if got := slides(sent[1]); got != want {
		t.Errorf("slides = %s\nwant %s", got, want)
	}
	// The list has the same posts as the carousel
	if n := strings.Count(sent[1], "<li>"); n != 14 {
		t.Errorf("%d posts in the lists, want 14", n)
	}
}

func TestTrendingWithBrokenSites(t *testing.T) {
	for _, tt := range []struct{ broken, want string }{{"e621.net", dbSlides}, {"derpibooru.org", e621Slides}} {
		h := newTestHandlers()
		web, b := setup(t, trendingSites(t, tt.broken))
		h.trending_handler(context.Background(), b, message("/trending"))
		if sent := richMessages(t, web); len(sent) != 1 || slides(sent[0]) != tt.want || strings.Count(sent[0], "<h3>") != 1 {
			t.Errorf("without %s: %q", tt.broken, sent)
		}
		if time.Now().Before(h.trendingCache.expires) {
			t.Errorf("without %s: an incomplete message must not be kept", tt.broken)
		}
	}

	h := newTestHandlers()
	web, b := setup(t, trendingSites(t, "e621.net", "derpibooru.org"))
	h.trending_handler(context.Background(), b, message("/trending"))
	if last := web.telegram[len(web.telegram)-1]; last.method != "sendMessage" {
		t.Errorf("without both sites: %+v", last)
	}
}
