// Package api has what the clients of both sites need.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// ErrBadQuery means that the site could not read the query, for example "(solo" without the other bracket.
var ErrBadQuery = errors.New("the site does not understand the query")

// GetJSON reads the answer of a GET request into result.
func GetJSON(client *http.Client, address, userAgent string, result any) error {
	request, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("API returned status code: %d", response.StatusCode)
	}
	return json.NewDecoder(response.Body).Decode(result)
}
