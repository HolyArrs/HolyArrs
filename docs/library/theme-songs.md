---
title: Theme songs
description: Save each movie's and TV show's theme song in its folder, so compatible players play it when you open the title.
level: Start
---

Save a movie's or TV show's theme song as `theme.mp3` in the title's own folder. Plex, Jellyfin, Emby, Kodi and other compatible players then play it when you open the title, and it stays with your files if you rebuild your media server.

This is a held-back feature. Add `theme_songs` to `HOLYARRS_FLAGS` and restart to turn it on. See [Held-back features](../run/updates.md#held-back-features).

## Turn theme songs on

1. Open **Settings > Libraries > Folders**.
2. In the **Theme songs** card, switch on **Download theme songs for movies**, **Download theme songs for TV shows** or both.

Both are off until you turn them on, also after an update. Each one only changes what it names. Turning one off stops new theme songs for that kind and deletes nothing.

| Title | Where the file goes |
|---|---|
| Movie | `Movies/<movie_title> (<year>)/theme.mp3` |
| TV show | `Shows/<show_title> (<year>)/theme.mp3` |

HolyArrs looks for a title's theme once, after its first import. An import never waits for it or fails because of it.

## Find one title's theme

1. Open the movie or show, go to its **Library** tab and open **Settings**.
2. In the **Details** group, find the **Theme song** row and press **Find theme song**.

When more than one theme fits, the row says so. Press **Review** to play each one, open the page it came from and press **Use this one**. With no usable theme, **Review** shows the pages to look at, and you can give your own MP3 file instead.

To look for every title that has no theme yet, press **Fill missing themes** in the **Theme songs** card.

## What HolyArrs never does

- It never replaces a `theme.mp3` that is already in the folder, whoever put it there. This includes a file you give by hand. Delete the old file first to save another.
- It never writes in a look-only folder, or in a folder that holds more than one title.
- It never saves a file that is not MP3 audio, such as an error page.

## Where theme songs come from

HolyArrs asks [ThemerrDB](https://github.com/Themerr/ThemerrDB) first, by the title's TMDB or IMDb id and its kind, so a movie and a show with the same name never mix. ThemerrDB names a YouTube page. HolyArrs keeps that page as a link for you to review and does not save audio from it.

It then searches TelevisionTunes by name. It compares the name, the original name, the year and the kind, never takes a movie's TV adaptation on its own, and prefers **Main Theme** over openings, endings and other versions. Only one clear match is saved by itself. The addresses are listed in [Outside addresses](../run/outside-hosts.md#other-addresses).

## If it does not work

**Symptom:** the **Theme song** row is missing.
**Fix:** check that `theme_songs` is in `HOLYARRS_FLAGS`, and that you may manage the Library.

**Symptom:** the row says the title has no folder of its own.
**Cause:** the title has no files yet, is in a look-only folder, or shares its folder with other titles.

**Symptom:** **No theme song found for this title**.
**Fix:** press **Review** to open the pages HolyArrs looked at, then give your own MP3 file.

## Related

- [Trailers](trailers.md)
- [Library folders](folders.md)
