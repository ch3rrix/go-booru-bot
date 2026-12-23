package main

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// getVideoResultFromE621 returns nil if the post has no mp4 version, the only
// video format Telegram accepts in inline results.
func getVideoResultFromE621(post Post, query string, mimetype string) *models.InlineQueryResultVideo {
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

func RemoteImageReader(fileURL string) (io.ReadCloser, error) {
	req, err := http.NewRequest(http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		resp.Body.Close()
		return nil, fmt.Errorf("http status: %s", resp.Status)
	}

	return resp.Body, nil
}

const chunkSize = 4096

func writeChunked(cmd map[string]string, payload []byte) {
	encoded := base64.StdEncoding.EncodeToString(payload)

	for len(encoded) > 0 {
		chunk := encoded
		more := false
		if len(chunk) > chunkSize {
			chunk = encoded[:chunkSize]
			more = true
		}
		encoded = encoded[len(chunk):]

		if more {
			cmd["m"] = "1"
		} else {
			cmd["m"] = "0"
		}

		writeCommand(cmd, []byte(chunk))

		for k := range cmd {
			if k != "m" {
				delete(cmd, k)
			}
		}
	}
}

func writeCommand(cmd map[string]string, payload []byte) {
	out := os.Stdout

	fmt.Fprint(out, "\x1b_G")

	first := true
	for k, v := range cmd {
		if !first {
			fmt.Fprint(out, ",")
		}
		fmt.Fprintf(out, "%s=%s", k, v)
		first = false
	}

	if len(payload) > 0 {
		fmt.Fprint(out, ";")
		out.Write(payload)
	}

	fmt.Fprint(out, "\x1b\\")
}

func displayPNG(data io.ReadCloser) error {
	defer data.Close()
	img, err := io.ReadAll(data)
	if err != nil {
		return err
	}
	writeChunked(map[string]string{
		"a": "T",
		"f": "100",
	}, img)

	return nil
}

func displayJPEG(data io.ReadCloser) error {
	defer data.Close()
	img, err := jpeg.Decode(data)
	if err != nil {
		return err
	}

	rgba := toRGBA(img)
	bounds := rgba.Bounds()
	width, height := bounds.Dx(), bounds.Dy()

	writeChunked(map[string]string{
		"a": "T",
		"f": "32",
		"s": fmt.Sprintf("%d", width),
		"v": fmt.Sprintf("%d", height),
	}, rgba.Pix)

	return nil
}

func displayImage(image Image) {
	if image.MimeType == "image/png" {
		data, err := RemoteImageReader(image.Representations.Thumb)
		if err != nil {
			fmt.Printf("error: %v\n", err)
			return
		}
		if err := displayPNG(data); err != nil {
			fmt.Printf("error: %v\n", err)
		}
	}
	if image.MimeType == "image/jpg" || image.MimeType == "image/jpeg" {
		data, err := RemoteImageReader(image.Representations.Thumb)
		if err != nil {
			fmt.Printf("error: %v\n", err)
			return
		}
		if err := displayJPEG(data); err != nil {
			fmt.Printf("error: %v\n", err)
		}
	}
}

func toRGBA(img image.Image) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			out.Set(x-b.Min.X, y-b.Min.Y, img.At(x, y))
		}
	}
	return out
}
