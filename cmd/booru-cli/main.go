// Command booru-cli searches Derpibooru and shows the images in the terminal.
// The terminal has to support Kitty's graphics protocol.
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"

	_ "github.com/joho/godotenv/autoload"

	"go-booru-bot/internal/derpibooru"
)

func main() {
	reader := bufio.NewReader(os.Stdin)
	fmt.Print("Enter your query: ")
	query, err := reader.ReadString('\n')
	if err != nil {
		fmt.Printf("Read error: %v\n", err)
		return
	}
	db := derpibooru.NewClient(os.Getenv("DB_API_KEY"))
	search, err := db.SearchImages(query, 1, 5)
	if err != nil {
		log.Fatal(err)
	}
	for _, image := range search.Images {
		fmt.Printf("Full image URL: %s\n", image.Representations.Full)
		displayImage(image)
		fmt.Println()
	}
}
