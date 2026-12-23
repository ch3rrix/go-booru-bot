package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go-booru-bot/internal/derpibooru"
)

func TestDisplayImageSurvivesDownloadError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	for _, mime := range []string{"image/png", "image/jpeg"} {
		image := derpibooru.Image{MimeType: mime}
		image.Representations.Thumb = server.URL
		displayImage(image)
	}
}
