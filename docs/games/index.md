---
title: Games
description: Keep video games for a platform, look for them on your Sources, send them to your Downloader and have them placed in a Games folder.
level: Setup
---

Games keeps video games, one platform each, and fetches them the way HolyArrs fetches movies: it searches your Sources, sends the best Release to your Downloader and places the finished files in a folder.

Only people who look after the Library see Games. A Kid never does.

## Before you start

You need three things, all under **Settings > Games**:

1. **A lookup key.** Game names, covers and platforms come from IGDB, or from RAWG when only its key is set.
   - IGDB: sign in at [dev.twitch.tv](https://dev.twitch.tv/console/apps), register an application (category *Application Integration*, any OAuth redirect such as `http://localhost`), then copy its **Client ID** and make a **Client secret**.
   - RAWG: get a free key at [rawg.io/apidocs](https://rawg.io/apidocs).
2. **A Games folder** HolyArrs can write to, such as `/data/games`. In Docker, mount it into the container first.
3. **A Torznab or Newznab Source.** Sources from Jackett or Prowlarr work. Feeds and the built-in sites have no game categories, so they are never asked.

The keys are kept encrypted in the key store. Settings show only whether each is set.

## Add a game

1. Open **Games** in the sidebar and choose **Add a game**.
2. Type a name and choose **Look up**.
3. Pick the platform and choose **Add**. With **Look for it on the Sources at once** ticked, HolyArrs searches right away and sends the best Release that fits.

A game can be kept for more than one platform; each is its own entry.

## How a Release is picked

A search asks each Source for the game's name in the categories of its platform:

| Platform | Categories asked |
|---|---|
| PC | 4000, 4050 |
| macOS | 4030 |
| PlayStation 4 | 1180 |
| PlayStation 3 | 1080 |
| Xbox One | 1140 |
| Xbox 360 | 1050, 1070 |
| Wii U, Wii, 3DS, DS, Vita, PSP | their own Console categories |
| Switch, PlayStation 5, newer and older machines | 1000, 1090 |

A Source's own categories for the kind `game` win when it has them.

Each Release gets a score. It must:

- hold every word of the game's name, in order;
- not be for another platform. Where a platform shares the Console category with others (Switch, PlayStation 5), its name must say the platform, such as `NSW` or `PS5`;
- not be another game of the series (`Half-Life 2` is not `Half-Life`), a game of another year, a soundtrack or trainer, or only an update or add-on;
- pass your size limits, seeders and blocked words.

Your preferred words and protocol count for it. An automatic search sends the best Release that fits and scores at least 100. The rest stay on the game's page, where you can **Send** any of them, even one that does not fit, or **Turn down** one so it is never picked.

## Downloads and the Games folder

Game downloads go to the Downloader category set under **Settings > Games** (`games` by default), apart from movies and shows, so nothing takes a game for a Library title. They show on the game's page, not on the Downloads screen.

Every minute HolyArrs reads the Downloader. When a game finishes, its files are placed in:

```
<Games folder>/<Platform>/<Name (Year)>/
```

| Setting | What happens |
|---|---|
| Hard link (default) | A second name for the same data, so it takes no extra space; a copy when the folders are on different disks. |
| Copy | A full copy. |
| Move | The files move. A torrent is always linked or copied instead, so it keeps seeding. |

Archives are placed as they come; HolyArrs does not unpack games. A file already there with the same size is left alone, and one with another size stops the placing, so nothing is overwritten.

If HolyArrs cannot see the finished files, add a path pair to the Downloader under **Settings > Downloaders**, as for movies.

## When a download fails

When the Downloader says a download failed, or no longer has it 15 minutes after it was sent, HolyArrs turns that Release down and looks for the game again. A game in your Games folder is not searched again. Choose **Look for it again** on its page if its files are gone.

## Automatic searches

Every 15 minutes HolyArrs searches up to five games that are being looked for and were not searched within the hours set under **Settings > Games** (12 by default). Turn **Search on its own** off on a game's page to search it only by hand. With the Sources part off, only searches you start run.

The Games part can be turned off under **Settings > Parts**. Its pages, searches and placing stop until it is on again.
