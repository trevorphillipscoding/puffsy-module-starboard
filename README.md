# puffsy-module-starboard

A puffsy Module that collects your Server's best messages. Once a message gets enough ⭐ reactions, it reposts it in the channel you pick, such as:

> ⭐ **5**
> | **ada**
> | the best idea anyone ever had
> | **Source**
> | @ada in #lounge · [Jump to the message](#)

As stars are added and taken off, it edits the repost to show the count. It has no Command. On the Dashboard, its Pages show a leaderboard and let Server Admins take messages off the starboard.

## Install

A Server Admin runs:

```
/puffsy install github.com/trevorphillipscoding/puffsy-module-starboard
```

puffsy asks you to consent to three Capabilities:

- **See messages**, so it hears when a message is sent, edited or deleted, and when a ⭐ is added or taken off;
- **Read messages**, so the repost can show what the message says;
- **Send messages**, so it can post the reposts. Each repost counts toward its messages Budget, the default 60 an hour. Editing a repost's count doesn't.

The consent prompt also shows its Schedule, every day at 04:00 server time, when it forgets old messages nobody starred, and its two Pages, *Leaderboard* and *Moderation*.

## Settings

Set them with `/puffsy settings module:trevorphillipscoding/puffsy-module-starboard`. starboard has no Command, so name it by its repo.

| Setting | What it does | Default |
|---|---|---|
| **Channel** | Where to repost starred messages. Until you pick one, starboard does nothing, and `/puffsy list` shows it needs this Setting. | unset |
| **Threshold** | How many ⭐ reactions a message needs to be reposted. Anything below 1 counts as 1. | 3 |

Clearing the Channel stops starboard. Reposts already made stay where they are and keep their counts current. Changing the Threshold applies from the next star.

## Pages

Server Admins find them on the Dashboard, on the Server's Pages tab and on starboard's Install page.

- **Leaderboard**: the stars given in all, the stars given in the last 7 days against the 7 before, and how many messages were reposted; a bar chart of the stars given each day over the last 14 days; and the 10 members whose messages have the most stars.
- **Moderation**: the messages on the starboard, newest repost first, 25 at a time, each with what it says, who sent it, where, its stars, when it was sent, and a link to it. **Remove from starboard** deletes the repost, after asking. starboard never posts that message again, however many stars it gets, but its stars still count on the leaderboard.

The leaderboard counts from the Release that added the Pages (v0.2.0): stars given before it aren't in its stats, chart or ranking, and taking one of those stars off doesn't change them. Days are UTC days. A star taken off comes off the day it was given and the member it was credited to. Deleting a message takes its stars off its author's ranking, but they stay in the stars given. A repost made before the Pages shows on *Moderation* once its count next changes.

Reposts don't link to the Pages.

## How starboard works

- **What counts.** Each member's ⭐ on a message counts once, whoever they are, the message's author and bots included. Other emoji don't count, and nor do stars on messages in the starboard channel itself, so a repost is never reposted.
- **The repost.** It shows the count, the message's text, who sent it, when, and a link back to it. Nothing in it pings anyone. Once posted, the repost stays, even if stars come off and the count drops below the Threshold; it shows the new count.
- **Without text.** starboard shows a message's text only if it could read the message when it was sent or last edited. puffsy can't read messages without **Read messages**, or while Discord's Message Content intent is off for puffsy. Messages sent before you installed starboard, or that it has forgotten (see below), are reposted the same way: with who sent them, where, and the link, but no text.
- **Edits and deletes.** Editing a reposted message edits its repost to match. Deleting it deletes the repost, and starboard forgets the message. If a moderator deletes a repost, starboard leaves it gone and doesn't post it again.
- **What it keeps.** To show a message's text once it's starred, starboard keeps each message it sees, with its text, in your Server's Collections. The daily clear-up forgets messages that are more than 14 days old and have no stars. Messages with stars, or a repost, are kept until they're deleted.
- **Clearing reactions.** When a moderator clears every reaction on a message at once, Discord doesn't tell puffsy, so starboard keeps the count it had. The stars that were cleared still count, and the repost keeps showing that count.

## Develop

You need Go 1.26 and TinyGo 0.45.

```sh
go test ./...   # the tests drive the Module through sdktest, the SDK's fake puffsy
make release    # test, build module.wasm with TinyGo, and check its manifest
```

Pushing a `v*` tag runs the release workflow, which does the same, attests the build and publishes a GitHub Release with `module.wasm` attached.

| File | Purpose |
|---|---|
| `starboard.go` | The manifest, the message and reaction handlers, the repost, the counts the leaderboard reads, and the daily clear-up. |
| `pages.go` | The Leaderboard and Moderation Pages, and removing a message from the starboard. |
| `starboard_test.go` | Tests through `sdktest`. |
| `Makefile` | `make release` runs the same steps as the release workflow. |
| `.github/workflows/release.yml` | Builds, attests and publishes a Release when you push a tag. |

### For Authors: what this Module shows

starboard is an ordinary Module, with no powers other Modules lack. It's a worked example of:

- **Message Events with and without content.** puffsy keeps no copy of messages, and a reaction carries no text, so starboard keeps what it needs from `MessageSend` and `MessageEdit` in a Collection, keyed by the message's ID. It checks `ContentAvailable` before using `Content`: an edit it can't read leaves the text it had, rather than blanking it.
- **Counting reactions safely.** puffsy delivers an Event at least once, so a plain counter could count a star twice. starboard stores one document per member's star, keyed `<message>:<member>`, and counts a star only when its document is new, and takes one off only when its document existed.
- **Embeds and editing its own messages.** The repost is a `Message` with an embed, sent with `Send`, and kept current with `EditMessage`, which doesn't use the messages Budget. A repost a moderator deleted is no longer the Module's to edit (`CodeNotOwnMessage`), which starboard takes as "leave it gone".
- **An index for clearing up.** A message's `unstarred_at` field is set only while it has no stars and no repost, so the clear-up's query finds just the messages it may forget.
- **Pages.** *Leaderboard* uses stats (one with a change), a bar chart over a time axis, and a table of member cells. Its counts are kept as stars come and go with `Increment`, so drawing the Page reads a handful of documents rather than every star. *Moderation* pages through an index with a cursor parameter (`before`, the last repost's ID), and each row has a destructive button whose parameter names its message. The submit treats that parameter as untrusted and checks the message is still on the starboard.
- **Batches.** The daily clear-up, and forgetting a deleted message's stars, each run as a batch, a page of 100 at a time, with a cursor (a cutoff, or the message's ID) that makes a step safe to run twice.
