package main

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func getVideoResultFromE621(post Post, query string, mimetype string) *models.InlineQueryResultVideo {
	artist := strings.Join(post.Tags.Artist, ", ")
	if artist != "" {
		artist = fmt.Sprintf("Artist: %s, ", artist)
	}
	title := trimDescription(artist+strings.Join(post.Tags.Character, ", "), 80)
	if title == "" {
		title = query
	}
	url := post.File.URL

	if strings.HasSuffix(url, ".mp4") {
		v := []string{
			post.Sample.Alternatives.Original.Url,
			post.Sample.Alternatives.Variants.Mp4.Url,
			post.Sample.Alternatives.Samples.S1080p.Url,
			post.Sample.Alternatives.Samples.S720p.Url,
			post.Sample.Alternatives.Samples.S480p.Url,
		}

		for _, u := range v {
			if strings.HasSuffix(u, ".mp4") {
				url = u
			}
		}
	} else {
		log.Printf("\nERROR while checking extension\nPost Preview: %v\nPost Sample: %v\n---------\n", post.Preview, post.Sample)
	}

	return &models.InlineQueryResultVideo{
		ID:           strconv.Itoa(post.ID),
		VideoURL:     url,
		ThumbnailURL: post.Preview.URL,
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
	if len(s) <= max {
		return s
	}
	return fmt.Sprintf("%s...\n", s[:max])
}

func downloadImageToTmp(fileURL string) (string, error) {
	u, err := url.Parse(fileURL)
	if err != nil {
		return "", fmt.Errorf("parse url: %w", err)
	}

	base := filepath.Base(u.Path)
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == "/" {
		return "", fmt.Errorf("url path has no filename: %q", u.Path)
	}

	destPath := filepath.Join(os.TempDir(), base)
	tmpPath := destPath + ".part"

	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("new request %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("http get %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download failed: %s", resp.Status)
	}

	f, err := os.Create(tmpPath)
	if err != nil {
		return "", fmt.Errorf("Create tmp file: %w", err)
	}

	_, cpErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if cpErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("write file: %w", cpErr)
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("Close file: %w", closeErr)
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("rename file: %w", err)
	}
	return destPath, nil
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

func displayPNG(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	writeChunked(map[string]string{
		"a": "T",
		"f": "100",
	}, data)

	fmt.Println()
	return nil
}

func displayJPEG(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	img, err := jpeg.Decode(f)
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

	fmt.Println()
	return nil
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
