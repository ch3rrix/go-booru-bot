package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

var E621_USENAME = os.Getenv("E621_USERNAME")
var E621_API_KEY = os.Getenv("E621_API_KEY")

// e621 asks for a contact in the User-Agent
const E621_USER_AGENT = "Go-Booru-Bot/1.0 (by ch3rrix on e621.net)"

// Post represents a single e621 post, as returned with mode=extended
type Post struct {
	ID        int    `json:"id"`
	CreatedAt string `json:"created_at"`
	Stats     struct {
		Score struct {
			Up    int `json:"up"`
			Down  int `json:"down"`
			Total int `json:"total"`
		} `json:"score"`
	} `json:"stats"`
	Tags struct {
		General   []string `json:"general"`
		Species   []string `json:"species"`
		Character []string `json:"character"`
		Artist    []string `json:"artist"`
		Meta      []string `json:"meta"`
		Copyright []string `json:"copyright"`
	} `json:"tags"`
	Files struct {
		Meta struct {
			MD5  string `json:"md5"`
			Ext  string `json:"ext"`
			Size int    `json:"size"`
		} `json:"meta"`
		// URLs are null (empty here) when the file is not available, e.g. for deleted posts
		Original struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			URL    string `json:"url"`
		} `json:"original"`
		Preview ImageFile `json:"preview"`
		Sample  ImageFile `json:"sample"`
		Video   struct {
			Has      bool      `json:"has"`
			Original VideoFile `json:"original"`
			Variants struct {
				Mp4 VideoFile `json:"mp4"`
			} `json:"variants"`
			Samples struct {
				S480p  VideoFile `json:"480p"`
				S720p  VideoFile `json:"720p"`
				S1080p VideoFile `json:"1080p"`
			} `json:"samples"`
		} `json:"video"`
	} `json:"files"`
	Rating      string   `json:"rating"`
	Description string   `json:"description"`
	Sources     []string `json:"sources"`
	Has         struct {
		Children       bool `json:"children"`
		ActiveChildren bool `json:"active_children"`
	} `json:"has"`
	Relationships struct {
		ParentID int   `json:"parent_id"`
		Children []int `json:"children"`
	} `json:"relationships"`
}

type ImageFile struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	JPG    string `json:"jpg"`
	WebP   string `json:"webp"`
}

type VideoFile struct {
	Fps    float64 `json:"fps"`
	Codec  string  `json:"codec"`
	Size   int     `json:"size"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	URL    string  `json:"url"`
}

type E621Client struct {
	BaseURL   string
	UserAgent string
	Client    *http.Client
}

func NewE621Client(userAgent string) *E621Client {
	return &E621Client{
		BaseURL:   "https://e621.net",
		UserAgent: userAgent,
		Client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *E621Client) SearchPosts(tags []string, limit int, page int) ([]Post, error) {
	endpoint := fmt.Sprintf("%s/posts.json", c.BaseURL)

	params := url.Values{}
	params.Add("mode", "extended") // the default mode does not group tags by category

	if len(tags) > 0 {
		tagsQuery := strings.Builder{}
		for i, tag := range tags {
			if i > 0 {
				tagsQuery.WriteByte(' ')
			}
			tagsQuery.WriteString(tag)
		}
		params.Add("tags", tagsQuery.String())
	}

	if limit > 0 {
		if limit > 320 {
			limit = 320
		}
		params.Add("limit", fmt.Sprintf("%d", limit))
	}

	if page > 0 {
		params.Add("page", fmt.Sprintf("%d", page))
	}

	params.Add("login", fmt.Sprintf("%s", E621_USENAME))
	params.Add("api_key", fmt.Sprintf("%s", E621_API_KEY))

	fullURL := fmt.Sprintf("%s?%s", endpoint, params.Encode())
	req, err := http.NewRequest("GET", fullURL, nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	// e621 answers 403 to the default Go User-Agent
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error making request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var posts []Post
	if err := json.NewDecoder(resp.Body).Decode(&posts); err != nil {
		return nil, fmt.Errorf("error decoding response: %w", err)
	}

	return posts, nil
}
