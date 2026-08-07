package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"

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

	b.RegisterHandlerMatchFunc(func(update *models.Update) bool {
		if update.Message == nil {
			return false
		}
		for _, e := range update.Message.Entities {
			if e.Type == models.MessageEntityTypeBotCommand {
				cmd := update.Message.Text[e.Offset+1 : e.Offset+e.Length]

				if idx := strings.Index(cmd, "@"); idx != -1 {
					cmd = cmd[:idx]
				}
				if cmd == "featured" {
					return true
				}
			}
		}
		return false
	}, featured_handler)

	b.RegisterHandler(bot.HandlerTypeMessageText, "start", bot.MatchTypeCommand, start_handler)
	b.RegisterHandlerMatchFunc(matchFunc, echo_handler)

	b.Start(ctx)
}

func main2() {
	reader := bufio.NewReader(os.Stdin)
	fmt.Print("Enter your query: ")
	query, err := reader.ReadString('\n')
	if err != nil {
		fmt.Errorf("Read error: %w", err)
		return
	}
	db := NewDerpibooruClient()
	search, err := db.SearchImages(query, 1, 5)
	if err != nil {
		log.Fatal(err)
	}
	for _, image := range search.Images {
		fmt.Printf("Full image URL: %s\n", image.Representations.Full)
		if image.MimeType == "image/png" {
			path, err := downloadImageToTmp(image.Representations.Thumb)
			if err != nil {
				fmt.Printf("error: %w", err)
			}
			displayPNG(path)
		}
		if image.MimeType == "image/jpg" || image.MimeType == "image/jpeg" {
			path, err := downloadImageToTmp(image.Representations.Thumb)
			if err != nil {
				fmt.Printf("error: %w", err)
			}
			displayJPEG(path)
		}
	}
}
