package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"unicode/utf16"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	_ "github.com/joho/godotenv/autoload"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	opts := []bot.Option{
		bot.WithDefaultHandler(inline_handler),
		bot.WithErrorsHandler(func(err error) {
			log.Printf("\nBOT HANDLER ERROR: %v\n----------\n", err)
		}),
	}

	b, err := bot.New(os.Getenv("TG_BOT_TOKEN"), opts...)
	if err != nil {
		log.Fatalf("\nBOT INIT ERROR: %v\n----------\n", err)
	}

	b.RegisterHandlerMatchFunc(matchFeatured, featured_handler)

	b.RegisterHandler(bot.HandlerTypeMessageText, "start", bot.MatchTypeCommand, start_handler)
	b.RegisterHandler(bot.HandlerTypeMessageText, "trending", bot.MatchTypeCommand, trending_handler)
	b.RegisterHandlerMatchFunc(matchFunc, echo_handler)

	b.Start(ctx)
}

func matchFeatured(update *models.Update) bool {
	if update.Message == nil {
		return false
	}
	// Entity offsets count UTF-16 code units, not bytes
	text := utf16.Encode([]rune(update.Message.Text))
	for _, e := range update.Message.Entities {
		if e.Type == models.MessageEntityTypeBotCommand {
			cmd := string(utf16.Decode(text[e.Offset+1 : e.Offset+e.Length]))

			if idx := strings.Index(cmd, "@"); idx != -1 {
				cmd = cmd[:idx]
			}
			if cmd == "featured" {
				return true
			}
		}
	}
	return false
}

func main2() {
	reader := bufio.NewReader(os.Stdin)
	fmt.Print("Enter your query: ")
	query, err := reader.ReadString('\n')
	if err != nil {
		fmt.Printf("Read error: %v\n", err)
		return
	}
	db := NewDerpibooruClient()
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
