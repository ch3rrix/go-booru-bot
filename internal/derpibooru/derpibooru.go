// Package derpibooru is a client for the API of derpibooru.org.
package derpibooru

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go-booru-bot/internal/api"
)

const userAgent = "Go-Booru-Bot/1.0"

type Image struct {
	UploaderID          int       `json:"uploader_id"`
	Spoilered           bool      `json:"spoilered"`
	DuplicateOf         *int      `json:"duplicate_of"`
	DeletionReason      *string   `json:"deletion_reason"`
	ViewURL             string    `json:"view_url"`
	Size                int       `json:"size"`
	TagIDs              []int     `json:"tag_ids"`
	CommentCount        int       `json:"comment_count"`
	Height              int       `json:"height"`
	Faves               int       `json:"faves"`
	MimeType            string    `json:"mime_type"`
	Processed           bool      `json:"processed"`
	Tags                []string  `json:"tags"`
	Description         string    `json:"description"`
	Score               int       `json:"score"`
	Duration            float64   `json:"duration"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
	Uploader            string    `json:"uploader"`
	ThumbnailsGenerated bool      `json:"thumbnails_generated"`
	Downvotes           int       `json:"downvotes"`
	SourceURLs          []string  `json:"source_urls"`
	FirstSeenAt         time.Time `json:"first_seen_at"`
	TagCount            int       `json:"tag_count"`
	HiddenFromUsers     bool      `json:"hidden_from_users"`
	SourceURL           string    `json:"source_url"`
	Format              string    `json:"format"`
	ID                  int       `json:"id"`
	Name                string    `json:"name"`
	WilsonScore         float64   `json:"wilson_score"`
	Width               int       `json:"width"`
	SHA512Hash          string    `json:"sha512_hash"`
	Upvotes             int       `json:"upvotes"`
	AspectRatio         float64   `json:"aspect_ratio"`
	OrigSHA512Hash      string    `json:"orig_sha512_hash"`
	Intensities         struct {
		Nw float64 `json:"nw"`
		Ne float64 `json:"ne"`
		Sw float64 `json:"sw"`
		Se float64 `json:"se"`
	} `json:"intensities"`
	Animated        bool `json:"animated"`
	Representations struct {
		Full       string `json:"full"`
		Small      string `json:"small"`
		ThumbTiny  string `json:"thumb_tiny"`
		ThumbSmall string `json:"thumb_small"`
		Thumb      string `json:"thumb"`
		Medium     string `json:"medium"`
		Large      string `json:"large"`
		Tall       string `json:"tall"`
		Mp4        string `json:"mp4"` // only for GIFs
	} `json:"representations"`
	OrigSize int `json:"orig_size"`
}

type SearchResponse struct {
	Images []Image `json:"images"`
	Total  int     `json:"total"`
}

type FeaturedResponse struct {
	Image Image `json:"image"`
}

type Client struct {
	BaseURL string
	APIKey  string
	Client  *http.Client
}

// NewClient makes a client that uses the filter of the API key's account. The key may be empty.
func NewClient(apiKey string) *Client {
	return &Client{
		BaseURL: "https://derpibooru.org/api/v1/json",
		APIKey:  apiKey,
		Client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *Client) SearchImages(query string, page int, perPage int) (*SearchResponse, error) {
	params := url.Values{}
	params.Set("q", query)
	params.Set("page", strconv.Itoa(page))
	return c.search(params, perPage)
}

// TrendingImages returns the best rated images of the last days, like "Trending" on the site's front page.
func (c *Client) TrendingImages(count int) (*SearchResponse, error) {
	params := url.Values{}
	params.Set("q", "first_seen_at.gt:3 days ago, -mime_type:image/svg+xml")
	params.Set("sf", "wilson_score")
	params.Set("sd", "desc")
	return c.search(params, count)
}

func (c *Client) search(params url.Values, perPage int) (*SearchResponse, error) {
	u, err := url.Parse(c.BaseURL + "/search")
	if err != nil {
		return nil, fmt.Errorf("ERROR (client.search): failed to parse URL: %v", err)
	}
	params.Set("key", c.APIKey)
	params.Set("per_page", strconv.Itoa(perPage))
	u.RawQuery = params.Encode()

	request, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %v", err)
	}

	request.Header.Set("User-Agent", userAgent)

	response, err := c.Client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("failed to make request: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusBadRequest {
		return nil, api.ErrBadQuery
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned status code: %d", response.StatusCode)
	}

	// Parse the JSON response
	var searchResponse SearchResponse
	if err := json.NewDecoder(response.Body).Decode(&searchResponse); err != nil {
		return nil, fmt.Errorf("failed to decode response: %v", err)
	}

	return &searchResponse, nil
}

func (c *Client) FeaturedImage() (*FeaturedResponse, error) {
	u, err := url.Parse(c.BaseURL + "/images/featured")
	if err != nil {
		return nil, fmt.Errorf("failed to parse URL: %v", err)
	}
	params := url.Values{}
	params.Set("key", c.APIKey)
	u.RawQuery = params.Encode()

	request, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("ERROR: failed to create request: %v", err)
	}
	request.Header.Set("User-Agent", userAgent)

	response, err := c.Client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("ERROR: failed to make request: %v", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ERROR: API returned status code: %d", response.StatusCode)
	}

	var featuredResponse FeaturedResponse
	if err := json.NewDecoder(response.Body).Decode(&featuredResponse); err != nil {
		return nil, fmt.Errorf("ERROR: failed to decode response: %v", err)
	}
	return &featuredResponse, nil
}

var escapeTagSearch = strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`, `*`, `\*`, `?`, `\?`, `"`, `\"`)

// SuggestTag returns the most used tag that starts with the text. It returns "" if there is none,
// or if the text already is a tag.
func (c *Client) SuggestTag(text string) (string, error) {
	params := url.Values{}
	params.Set("q", escapeTagSearch.Replace(text)+"*")
	params.Set("per_page", "50") // enough to notice that the text already is a tag

	var response struct {
		Tags []struct {
			Name   string `json:"name"`
			Images int    `json:"images"` // 0 if this is just another name for a tag
		} `json:"tags"`
	}
	if err := api.GetJSON(c.Client, c.BaseURL+"/search/tags?"+params.Encode(), userAgent, &response); err != nil {
		return "", err
	}

	suggestion := ""
	for _, tag := range response.Tags {
		if strings.EqualFold(tag.Name, text) {
			return "", nil
		}
		if suggestion == "" && tag.Images > 0 {
			suggestion = tag.Name
		}
	}
	return suggestion, nil
}
