# `go-booru-bot`

### Description

This is a straightforward Telegram bot for sending images from **derpibooru.org** (and now from e621) directly within your chats. It uses **inline queries**, so you can search for and share images without leaving the conversation.

---

### Status

#### Working Features :heavy_check_mark:

* **Inline Queries**: Search for images by typing `@go-booru-bot [db|e621] [your query]`.
* **/featured Command**: Use this command to quickly view the most popular or "featured" images from derpibooru.org.
* **/trending Command**: Shows trending posts from both sites, each in its own carousel. e621 posts are limited to the "safe" rating, see `trendingE621Tags` in `trending.go`.

---

### Current status

* Recently I've updated the e621 API (login api key handling).
* main2() function has been added. This is a preparation for a CLI app, it queries Derpibooru and prints images using Kitty's Terminal Graphics Protocol (https://sw.kovidgoyal.net/kitty/graphics-protocol).
