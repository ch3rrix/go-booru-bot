# `go-booru-bot`

### Description

This is a straightforward Telegram bot for sending images from **derpibooru.org** (and now from e621) directly within your chats. It uses **inline queries**, so you can search for and share images without leaving the conversation.

---

### Status

#### Working Features :heavy_check_mark:

* **Inline Queries**: Search for images by typing `@go-booru-bot [db|e621] [your query]`. Tags are separated by commas on both sites, for example `e621 red fox, solo`. If nothing is found, the bot completes the last tag: `db solo, rainbow da` shows results for `solo, rainbow dash`.
* **/featured Command**: Use this command to quickly view the most popular or "featured" images from derpibooru.org.
* **/trending Command**: Shows trending posts from both sites, each in its own carousel. e621 posts are limited to the "safe" rating, see `trendingE621Tags` in `internal/telegram/trending.go`.

---

### Running

Put the keys in a `.env` file. Only `TG_BOT_TOKEN` is required:

```
TG_BOT_TOKEN=
DB_API_KEY=
E621_USERNAME=
E621_API_KEY=
```

Then run these in the same folder:

```
go run ./cmd/go-booru-bot     # the bot
go run ./cmd/booru-cli        # search Derpibooru in the terminal
go build ./cmd/go-booru-bot   # build the bot as a single file
```

---

### Project layout

* `cmd/go-booru-bot`: starts the bot
* `cmd/booru-cli`: the CLI app
* `internal/telegram`: commands and inline queries
* `internal/derpibooru`, `internal/e621`: API clients for the two sites

---

### Image search page

`webapp/index.html` is a Telegram Mini App for searching, previewing and sending images. The bot shows an "Open image search" button above its inline results when `WEBAPP_URL` is set in `.env`:

```
WEBAPP_URL=https://<user>.github.io/go-booru-bot/webapp/
```

* **Locally**: `python3 -m http.server 8080 --bind 127.0.0.1 --directory webapp`, then open http://localhost:8080. Searching and previewing work in a browser. Telegram only opens `https://` addresses, so sending needs a public one.
* **GitHub Pages**: in the repository settings, open Pages, choose "Deploy from a branch" and the `/ (root)` folder.

The page is public, so never put API keys in it.

---

### Current status

* Recently I've updated the e621 API (login api key handling).
* `cmd/booru-cli` is the start of a CLI app. It queries Derpibooru and prints images using Kitty's Terminal Graphics Protocol (https://sw.kovidgoyal.net/kitty/graphics-protocol).
