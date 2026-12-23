package telegram

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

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
	refuse   string // Telegram refuses to send this URL, e.g. because the file is missing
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
		if method == "answerInlineQuery" {
			body = `{"ok":true,"result":true}`
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return nil, err
		}
		f.telegram = append(f.telegram, telegramCall{method, r.MultipartForm.Value})
		if f.refuse != "" && (r.FormValue("animation")+r.FormValue("video") == f.refuse ||
			strings.Contains(r.FormValue("rich_message"), f.refuse)) {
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

func setup(t *testing.T, site func(*http.Request) (int, string)) (*fakeWeb, *bot.Bot, *handlers) {
	t.Helper()
	web := &fakeWeb{site: site}
	original := http.DefaultTransport
	http.DefaultTransport = web
	t.Cleanup(func() { http.DefaultTransport = original })

	b, err := bot.New("test-token", bot.WithSkipGetMe())
	if err != nil {
		t.Fatal(err)
	}
	return web, b, newHandlers("", derpibooru.NewClient(""), e621.NewClient("", ""))
}

func (f *fakeWeb) onlyCall(t *testing.T, method string) map[string][]string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.telegram) != 1 || f.telegram[0].method != method {
		t.Fatalf("want exactly one %s call, got %+v", method, f.telegram)
	}
	return f.telegram[0].params
}

var linkRe = regexp.MustCompile(`\[View on \w+\]\(https://[^)]*\)`)

// checkMarkdownV2 fails on what Telegram rejects: unescaped reserved characters
// and captions over 1024 characters.
func checkMarkdownV2(t *testing.T, s string) {
	t.Helper()
	if n := utf8.RuneCountInString(s); n > 1024 {
		t.Errorf("caption is %d characters, Telegram allows 1024", n)
	}
	rest := []rune(linkRe.ReplaceAllString(s, ""))
	for i := 0; i < len(rest); i++ {
		if rest[i] == '\\' {
			i++
			continue
		}
		if strings.ContainsRune("_*[]()~`>#+-=|{}.!", rest[i]) {
			t.Errorf("unescaped %q in %q", rest[i], s)
			return
		}
	}
}

func message(text string) *models.Update {
	return &models.Update{Message: &models.Message{
		Text: text,
		From: &models.User{FirstName: "Ann-Marie", Username: "ann"},
	}}
}

func inlineQuery(query string) *models.Update {
	return &models.Update{InlineQuery: &models.InlineQuery{
		ID: "1", Query: query, From: &models.User{ID: 42, Username: "ann"},
	}}
}

// Trimmed copies of real https://e621.net/posts.json?mode=extended entries.
var e621Posts = `[
 {"id":1,"description":"a.png","tags":{"artist":["x"],"character":[]},"files":{
  "meta":{"ext":"png"},"original":{"url":"https://static1.e621.net/1.png"},
  "preview":{"jpg":"https://static1.e621.net/preview/1.jpg"},"video":null}},
 {"id":2,"description":"` + strings.Repeat("long. ", 400) + `","tags":{"artist":["x"],"character":["y"]},"files":{
  "meta":{"ext":"webm"},"original":{"url":"https://static1.e621.net/2.webm"},
  "preview":{"jpg":"https://static1.e621.net/preview/2.jpg"},
  "video":{"has":true,
   "original":{"fps":23.98,"url":"https://static1.e621.net/2.webm"},
   "variants":{"mp4":{"fps":23.98,"url":"https://static1.e621.net/2_alt.mp4"}},
   "samples":{"480p":{"fps":23.98,"url":"https://static1.e621.net/2_480p.mp4"}}}}},
 {"id":3,"description":"","tags":{"artist":[],"character":[]},"files":{
  "meta":{"ext":"mp4"},"original":{"url":"https://static1.e621.net/3.mp4"},
  "preview":{"jpg":"https://static1.e621.net/preview/3.jpg"},
  "video":{"has":true,"original":{"fps":30.0,"url":"https://static1.e621.net/3.mp4"},"variants":{},"samples":{}}}},
 {"id":4,"description":"webm without an mp4 version","tags":{"artist":[],"character":[]},"files":{
  "meta":{"ext":"webm"},"original":{"url":"https://static1.e621.net/4.webm"},
  "preview":{"jpg":"https://static1.e621.net/preview/4.jpg"},
  "video":{"has":true,"original":{"fps":30.0,"url":"https://static1.e621.net/4.webm"},"variants":{},"samples":{}}}},
 {"id":5,"description":"deleted","tags":{"artist":[],"character":[]},"files":{
  "meta":{"ext":"png"},"original":{"url":null},"preview":{"jpg":null},"video":null}}
]`

func TestE621InlineQuery(t *testing.T) {
	web, b, h := setup(t, func(r *http.Request) (int, string) {
		if ua := r.Header.Get("User-Agent"); ua == "" || strings.HasPrefix(ua, "Go-http-client") {
			return http.StatusForbidden, `{"success":false,"code":"user_agent"}`
		}
		if r.URL.Query().Get("mode") != "extended" {
			return http.StatusOK, `[{"id":1,"tags":["flat","list"]}]`
		}
		return http.StatusOK, e621Posts
	})

	h.process_inline_query(context.Background(), b, inlineQuery("e621 fox"), "e621 fox")

	var results []struct {
		ID           string `json:"id"`
		PhotoURL     string `json:"photo_url"`
		VideoURL     string `json:"video_url"`
		ThumbnailURL string `json:"thumbnail_url"`
		Caption      string `json:"caption"`
	}
	if err := json.Unmarshal([]byte(web.onlyCall(t, "answerInlineQuery")["results"][0]), &results); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"1": "https://static1.e621.net/1.png",
		"2": "https://static1.e621.net/2_480p.mp4",
		"3": "https://static1.e621.net/3.mp4",
	}
	if len(results) != len(want) {
		t.Errorf("got %d results, want %d: %+v", len(results), len(want), results)
	}
	for _, r := range results {
		if got := r.PhotoURL + r.VideoURL; got != want[r.ID] {
			t.Errorf("post %s: got URL %q, want %q", r.ID, got, want[r.ID])
		}
		if r.ThumbnailURL == "" {
			t.Errorf("post %s has no thumbnail", r.ID)
		}
		checkMarkdownV2(t, r.Caption)
	}
}

func TestInlineQueriesAreDebounced(t *testing.T) {
	web, b, h := setup(t, func(*http.Request) (int, string) { return http.StatusOK, `{"images":[{"id":1}]}` })

	for _, q := range []string{"db p", "db po", "db pony"} {
		h.inline_handler(context.Background(), b, inlineQuery(q))
	}
	time.Sleep(600 * time.Millisecond)

	web.mu.Lock()
	defer web.mu.Unlock()
	if web.siteHits != 1 {
		t.Errorf("three quick keystrokes made %d searches, want 1", web.siteHits)
	}
}

func TestFeaturedSurvivesAPIError(t *testing.T) {
	web, b, h := setup(t, func(*http.Request) (int, string) { return http.StatusInternalServerError, "" })

	h.featured_handler(context.Background(), b, message("/featured"))

	if len(web.telegram) != 0 {
		t.Errorf("sent %+v without an image", web.telegram)
	}
}

func TestFeaturedCaption(t *testing.T) {
	web, b, h := setup(t, func(*http.Request) (int, string) {
		return http.StatusOK, `{"image":{"id":7,"description":"` + strings.Repeat("Hi! ", 500) + `",
			"tags":["safe","artist:some-one","oc (pony)"],"representations":{"full":"https://derpicdn.net/7.png"}}}`
	})

	h.featured_handler(context.Background(), b, message("/featured"))

	checkMarkdownV2(t, web.onlyCall(t, "sendPhoto")["caption"][0])
}

func TestFeaturedFiles(t *testing.T) {
	const cdn = "https://derpicdn.net/7/"
	const (
		photo = `"mime_type":"image/png","representations":{"full":"` + cdn + `view.png","large":"` + cdn + `large.png"}`
		gif   = `"mime_type":"image/gif","representations":{"full":"` + cdn + `view.gif","mp4":"` + cdn + `full.mp4"}`
		noMp4 = `"mime_type":"image/gif","representations":{"full":"` + cdn + `view.gif","mp4":null}`
		video = `"mime_type":"video/webm","representations":{"full":"` + cdn + `view.webm","large":"` + cdn + `large.webm","medium":"` + cdn + `medium.webm","mp4":null}`
	)
	for _, tt := range []struct {
		name, image, refuse string
		method, field       string
		want                []string
	}{
		{"photo", `"size":4000000,"width":4000,"height":3000,` + photo, "", "sendPhoto", "photo", []string{"view.png"}},
		{"photo over 5 MB", `"size":5100000,"width":4000,"height":3000,` + photo, "", "sendPhoto", "photo", []string{"large.png"}},
		{"photo with too many pixels", `"size":900000,"width":7000,"height":3001,` + photo, "", "sendPhoto", "photo", []string{"large.png"}},
		{"gif", gif, "", "sendAnimation", "animation", []string{"full.mp4"}},
		{"gif whose mp4 is missing", gif, "full.mp4", "sendAnimation", "animation", []string{"full.mp4", "view.gif"}},
		{"gif without an mp4", noMp4, "", "sendAnimation", "animation", []string{"view.gif"}},
		{"video", video, "", "sendVideo", "video", []string{"large.mp4"}},
		{"video that is too big", video, "large.mp4", "sendVideo", "video", []string{"large.mp4", "medium.mp4"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			web, b, h := setup(t, func(*http.Request) (int, string) {
				return http.StatusOK, `{"image":{"id":7,"spoilered":true,"description":"Hi!","tags":["safe"],` + tt.image + `}}`
			})
			if tt.refuse != "" {
				web.refuse = cdn + tt.refuse
			}

			h.featured_handler(context.Background(), b, message("/featured"))

			var sent []string
			for _, call := range web.telegram {
				if call.method != tt.method {
					t.Fatalf("used %s, want %s", call.method, tt.method)
				}
				if call.params["has_spoiler"] == nil {
					t.Error("the spoiler is missing")
				}
				checkMarkdownV2(t, call.params["caption"][0])
				sent = append(sent, strings.TrimPrefix(call.params[tt.field][0], cdn))
			}
			if !slices.Equal(sent, tt.want) {
				t.Errorf("sent %v, want %v", sent, tt.want)
			}
		})
	}
}

func TestStartGreeting(t *testing.T) {
	web, b, _ := setup(t, nil)

	start_handler(context.Background(), b, message("/start"))

	checkMarkdownV2(t, web.onlyCall(t, "sendMessage")["text"][0])
}

func TestMatchFeatured(t *testing.T) {
	for _, tt := range []struct {
		text           string
		offset, length int // in UTF-16 code units, as Telegram sends them
		want           bool
	}{
		{"/featured", 0, 9, true},
		{"/featured@some_bot", 0, 18, true},
		{"/start", 0, 6, false},
		{"привет 🦊 /featured", 10, 9, true},
	} {
		update := message(tt.text)
		update.Message.Entities = []models.MessageEntity{
			{Type: models.MessageEntityTypeBotCommand, Offset: tt.offset, Length: tt.length},
		}
		if got := matchFeatured(update); got != tt.want {
			t.Errorf("matchFeatured(%q) = %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestTrimDescriptionKeepsValidUTF8(t *testing.T) {
	if got, want := trimDescription("aпривет", 4), "aпри...\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := trimDescription("привет", 6); got != "привет" {
		t.Errorf("trimmed a string that fits: %q", got)
	}
}

func TestTagsAreWrittenTheSameWay(t *testing.T) {
	for _, tt := range []struct{ query, want string }{
		{"db pinkie pie, solo", "pinkie pie, solo"},
		{"e621 red fox, solo", "red_fox solo"},
		{"db pinkie pie", "pinkie pie"},
		{"e621 red fox", "red_fox"},
		{"db pinkie pie,solo, ", "pinkie pie, solo"}, // still typing the next tag
		{"e621 red  fox,solo,, ", "red_fox solo"},
		{"db safe, -solo, artist:some_one", "safe, -solo, artist:some_one"},
		{"e621 red_fox, -solo, order:score", "red_fox -solo order:score"},
		{"db (pinkie pie, solo) || rarity", "(pinkie pie, solo) || rarity"},
		{"db id:7", "id:7"},
		{"e621 id:7", "id:7"},
	} {
		var got string
		_, b, h := setup(t, func(r *http.Request) (int, string) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/posts.json"):
				got = r.URL.Query().Get("tags")
			case strings.HasSuffix(r.URL.Path, "/search"):
				got = r.URL.Query().Get("q")
			}
			if r.URL.Host == "e621.net" {
				return http.StatusOK, `[]`
			}
			return http.StatusOK, `{"images":[]}`
		})

		h.process_inline_query(context.Background(), b, inlineQuery(tt.query), tt.query)

		if got != tt.want {
			t.Errorf("%q searched for %q, want %q", tt.query, got, tt.want)
		}
	}
}

// tagSites answers like both sites do: images only for the given search, and a few tags to complete.
func tagSites(found string, searches *[]string) func(*http.Request) (int, string) {
	return func(r *http.Request) (int, string) {
		q := r.URL.Query()
		switch r.URL.Host + r.URL.Path {
		case "derpibooru.org/api/v1/json/search":
			*searches = append(*searches, q.Get("q")+" #"+q.Get("page"))
			if strings.Count(q.Get("q"), "(") != strings.Count(q.Get("q"), ")") {
				return http.StatusBadRequest, `{"error":"Imbalanced parentheses."}`
			}
			if q.Get("q") == found {
				return http.StatusOK, `{"images":[{"id":1,"mime_type":"image/png","representations":{"full":"https://derpicdn.net/1.png"}}]}`
			}
			return http.StatusOK, `{"images":[]}`
		case "derpibooru.org/api/v1/json/search/tags":
			switch strings.ToLower(q.Get("q")) {
			case "pinki*":
				return http.StatusOK, `{"tags":[{"name":"pinkie pie","images":292009},{"name":"pinkie pride","images":1784}]}`
			case `pinkie pie \(g*`:
				return http.StatusOK, `{"tags":[{"name":"pinkie pie (g3)","images":1671}]}`
			case "rarity*":
				return http.StatusOK, `{"tags":[{"name":"rarity is a marshmallow","images":9},{"name":"rarity","images":5}]}`
			case "old name*":
				return http.StatusOK, `{"tags":[{"name":"old name","images":0,"aliased_tag":"new+name"}]}`
			}
			return http.StatusOK, `{"tags":[]}`
		case "e621.net/posts.json":
			*searches = append(*searches, q.Get("tags")+" #"+q.Get("page"))
			if q.Get("tags") == found {
				return http.StatusOK, `[{"id":1,"files":{"meta":{"ext":"png"},"original":{"url":"https://static1.e621.net/1.png"}}}]`
			}
			return http.StatusOK, `[]`
		case "e621.net/tags/autocomplete.json":
			if r.Header.Get("User-Agent") == "" {
				return http.StatusForbidden, ``
			}
			switch q.Get("search[name_matches]") {
			case "red_fo":
				return http.StatusOK, `[{"name":"red_fox","post_count":72270,"antecedent_name":null}]`
			case "red_fi":
				return http.StatusOK, `[{"name":"fire","post_count":69648,"antecedent_name":"red_fire"}]`
			case "pinkei":
				return http.StatusOK, `[{"name":"mr.pink","post_count":1259,"antecedent_name":null}]`
			}
			return http.StatusOK, `[]`
		}
		return http.StatusNotFound, ``
	}
}

func TestUnfinishedTagIsCompleted(t *testing.T) {
	for _, tt := range []struct{ query, found, tag, page string }{
		{"db solo, pinki", "solo, pinkie pie", "pinkie pie", "q=solo%2C+pinkie+pie&site=db"},
		{"db solo, pinki, ", "solo, pinkie pie", "pinkie pie", "q=solo%2C+pinkie+pie&site=db"},
		{"db solo, -Pinki", "solo, -pinkie pie", "pinkie pie", "q=solo%2C+-pinkie+pie&site=db"},
		{"db pinkie pie (g", "pinkie pie (g3)", "pinkie pie (g3)", "q=pinkie+pie+%28g3%29&site=db"},
		{"e621 solo, red fo", "solo red_fox", "red fox", "q=solo%2C+red+fox&site=e621"},
		{"e621 red_fo", "red_fox", "red fox", "q=red+fox&site=e621"},
		{"e621 red fi", "fire", "fire", "q=fire&site=e621"}, // another name for the tag
	} {
		t.Run(tt.query, func(t *testing.T) {
			var searches []string
			web, b, h := setup(t, tagSites(tt.found, &searches))
			h.webappURL = "https://example.com/app/"

			h.process_inline_query(context.Background(), b, inlineQuery(tt.query), tt.query)

			params := web.onlyCall(t, "answerInlineQuery")
			if params["results"][0] == "[]" {
				t.Fatalf("found nothing, searched for %q", searches)
			}
			var button models.InlineQueryResultsButton
			json.Unmarshal([]byte(params["button"][0]), &button)
			if want := "Showing “" + tt.tag + "”"; button.Text != want {
				t.Errorf("button = %q, want %q", button.Text, want)
			}
			if want := h.webappURL + "?" + tt.page; button.WebApp.URL != want {
				t.Errorf("button opens %s, want %s", button.WebApp.URL, want)
			}

			// Scrolling down continues with the completed tag
			web.telegram, searches = nil, nil
			next := inlineQuery(tt.query)
			next.InlineQuery.Offset = params["next_offset"][0]
			h.process_inline_query(context.Background(), b, next, tt.query)
			if want := []string{tt.found + " #2"}; !slices.Equal(searches, want) {
				t.Errorf("the second page searched for %q, want %q", searches, want)
			}
		})
	}
}

func TestCompletedTagIsNamedWithoutSearchPage(t *testing.T) {
	var searches []string
	web, b, h := setup(t, tagSites("pinkie pie", &searches))
	h.webappURL = "http://localhost:8080"

	h.process_inline_query(context.Background(), b, inlineQuery("db pinki"), "db pinki")

	button := web.onlyCall(t, "answerInlineQuery")["button"]
	if len(button) != 1 || !strings.Contains(button[0], `"text":"Showing “pinkie pie”"`) ||
		!strings.Contains(button[0], `"start_parameter":"inline"`) {
		t.Errorf("button = %q, want the name of the tag and a start parameter", button)
	}
}

func TestRefusedSearchIsNotRepeated(t *testing.T) {
	for _, query := range []string{"db pinki", "e621 red fo"} {
		requests := 0
		_, b, h := setup(t, func(r *http.Request) (int, string) {
			requests++
			return http.StatusTooManyRequests, ``
		})

		h.process_inline_query(context.Background(), b, inlineQuery(query), query)

		if requests != 1 {
			t.Errorf("%q made %d requests to a site that refuses them, want 1", query, requests)
		}
	}
}

func TestFinishedTagIsNotCompleted(t *testing.T) {
	for _, tt := range []struct{ query, offset, found string }{
		{"db pinki", "", "pinki"}, // finds something as it is
		{"db rarity", "", "-"},    // exists, there is just no such image
		{"db old name", "", "-"},  // only another name, without images of its own
		{"db pi", "", "-"},        // too short to guess
		{"e621 pinkei", "", "-"},  // the site answers with similar tags, which is too much of a guess
		{"db pinki", "2", "-"},    // the end of the results
		{"db solo, zzz", "", "-"}, // no such tag
	} {
		var searches []string
		web, b, h := setup(t, tagSites(tt.found, &searches))
		update := inlineQuery(tt.query)
		update.InlineQuery.Offset = tt.offset

		h.process_inline_query(context.Background(), b, update, tt.query)

		web.onlyCall(t, "answerInlineQuery")
		if len(searches) != 1 {
			t.Errorf("%q (offset %q) searched for %q, want one search", tt.query, tt.offset, searches)
		}
	}
}

func TestInlineAnswers(t *testing.T) {
	for _, tt := range []struct{ name, query, webapp string }{
		{"empty query", "", "https://example.com/app/"},
		{"no prefix", "fox", "https://example.com/app/"},
		{"prefix only", "db", "https://example.com/app/"},
		{"nothing found", "db nothing", "https://example.com/app/"},
		{"nothing found on e621", "e621 nothing", "https://example.com/app/"},
		{"no web app configured", "", ""},
		{"not https", "", "http://localhost:8080"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			web, b, h := setup(t, func(r *http.Request) (int, string) {
				if r.URL.Host == "e621.net" {
					return http.StatusOK, `[]`
				}
				return http.StatusOK, `{"images":[]}`
			})
			h.webappURL = tt.webapp

			h.process_inline_query(context.Background(), b, inlineQuery(tt.query), tt.query)

			params := web.onlyCall(t, "answerInlineQuery")
			if got := params["results"][0]; got != "[]" {
				t.Errorf("results = %s, want none", got)
			}
			if got := params["next_offset"]; got != nil {
				t.Errorf("next_offset = %v, want none", got)
			}
			button := strings.Join(params["button"], "")
			wantButton := strings.HasPrefix(tt.webapp, "https://")
			if !wantButton && button != "" {
				t.Errorf("unexpected button %s", button)
			}
			if wantButton && !strings.Contains(button, `"web_app":{"url":"https://example.com/app/`) {
				t.Errorf("button = %q does not open the web app", button)
			}
		})
	}
}

func TestLargeFilesUseSmallerVersion(t *testing.T) {
	for query, want := range map[string]string{
		"e621 id:1": "https://static1.e621.net/sample/1.jpg",
		"db id:1":   "https://derpicdn.net/1/large.png",
	} {
		web, b, h := setup(t, func(r *http.Request) (int, string) {
			if r.URL.Host == "e621.net" {
				return http.StatusOK, `[{"id":1,"files":{"meta":{"ext":"png","size":15874075},
					"original":{"url":"https://static1.e621.net/1.png"},
					"preview":{"jpg":"https://static1.e621.net/preview/1.jpg"},
					"sample":{"jpg":"https://static1.e621.net/sample/1.jpg"}}}]`
			}
			return http.StatusOK, `{"images":[{"id":1,"mime_type":"image/png","size":15874075,"representations":{
				"full":"https://derpicdn.net/1.png","large":"https://derpicdn.net/1/large.png"}}]}`
		})

		h.process_inline_query(context.Background(), b, inlineQuery(query), query)

		if got := web.onlyCall(t, "answerInlineQuery")["results"][0]; !strings.Contains(got, `"photo_url":"`+want+`"`) {
			t.Errorf("%s: want photo %s, got %s", query, want, got)
		}
	}
}
