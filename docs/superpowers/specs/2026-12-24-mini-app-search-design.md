# Mini App image search

**Goal:** search, preview and send booru images from any chat, without typing
`db …` / `e621 …` queries by hand.

## Approaches

- **Inline widget** (first idea): not possible. Inline widgets only work on
  Telegram's test server, and widgets have no text input, no web images and no
  way to send to a chat.
- **Mini App with its own server:** works, but needs a public HTTPS backend.
- **Mini App as a static page** (chosen): both sites allow requests from any
  web page, so no server is needed.

## How it works

1. The bot shows an "Open image search" button above its inline results,
   including for an empty query. The address comes from `WEBAPP_URL`; without
   it there is no button.
2. `webapp/index.html` searches Derpibooru or e621 and shows thumbnails, then a
   large preview with the artist. Swiping sideways in the preview goes to the
   next or previous result, swiping up or down closes it. The arrow keys do the
   same, and they also move between the thumbnails.
3. "Send" returns to the chat with `db id:<id>` or `e621 id:<id>` typed in. The
   bot answers with that one image and the user taps it. Telegram does not let
   a Mini App opened this way post by itself.

## Rules

- No API keys in the page: it is public. Derpibooru uses its default filter.
- The page only lists files the bot can send: images, and e621 videos with an
  mp4 version. No GIFs.
- Files over 5 MB (Telegram's photo limit) are sent as the site's smaller version.
- Typed inline searches keep working.
- Tags are separated by commas for both sites, in the page and in typed searches.
  For e621, `red fox, solo` becomes `red_fox solo`.
- The page suggests tags for the word at the cursor, from three letters on, most used first.
- Telegram doesn't let a bot suggest text for the input field. If a typed search finds nothing,
  the bot completes its last tag with the most used match and names that tag in the button.
- The host must allow requests to other sites. SourceHut Pages does not.
