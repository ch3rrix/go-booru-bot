// Command go-booru-bot runs the Telegram bot. It reads its keys from the environment or from .env.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"

	_ "github.com/joho/godotenv/autoload"

	"go-booru-bot/internal/derpibooru"
	"go-booru-bot/internal/e621"
	"go-booru-bot/internal/telegram"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	b, err := telegram.New(
		os.Getenv("TG_BOT_TOKEN"),
		os.Getenv("WEBAPP_URL"),
		derpibooru.NewClient(os.Getenv("DB_API_KEY")),
		e621.NewClient(os.Getenv("E621_USERNAME"), os.Getenv("E621_API_KEY")),
	)
	if err != nil {
		log.Fatalf("\nBOT INIT ERROR: %v\n----------\n", err)
	}

	b.Start(ctx)
}
