package main

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/trevorphillipscoding/puffsy-sdk/puffsy"
	"github.com/trevorphillipscoding/puffsy-sdk/sdktest"
)

const (
	board   puffsy.ID = 55 // the starboard channel
	lounge  puffsy.ID = 66 // where members talk
	ada     puffsy.ID = 42
	message puffsy.ID = 900
)

var sentAt = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// starboard is the Module with its channel set to the board, and its
// threshold left at the default of 3.
func starboard(t *testing.T) *sdktest.Host {
	t.Helper()
	h := sdktest.New(t, Module)
	h.AddChannel(board)
	if err := h.SetChannel("channel", board); err != nil {
		t.Fatal(err)
	}
	return h
}

// says delivers ada's message in the lounge.
func says(t *testing.T, h *sdktest.Host, id puffsy.ID, text string) {
	t.Helper()
	r := h.DeliverMessageSend(puffsy.MessageSend{
		ChannelID: lounge, MessageID: id, AuthorID: ada, Username: "ada", SentAt: sentAt, Content: text,
	})
	if r.Err != nil {
		t.Fatalf("message send: %v", r.Err)
	}
}

// star delivers member's ⭐ on message in the lounge.
func star(h *sdktest.Host, id, member puffsy.ID) sdktest.Result {
	return h.DeliverReactionAdd(puffsy.ReactionAdd{
		ChannelID: lounge, MessageID: id, MemberID: member, Username: "member" + member.String(), Emoji: "⭐", MessageAuthorID: ada,
	})
}

func unstar(h *sdktest.Host, id, member puffsy.ID) sdktest.Result {
	return h.DeliverReactionRemove(puffsy.ReactionRemove{ChannelID: lounge, MessageID: id, MemberID: member, Emoji: "⭐"})
}

// stars delivers ⭐ from members 1 to n, failing on any error, and returns
// what the last one did.
func stars(t *testing.T, h *sdktest.Host, id puffsy.ID, n int) sdktest.Result {
	t.Helper()
	var r sdktest.Result
	for m := 1; m <= n; m++ {
		if r = star(h, id, puffsy.ID(m)); r.Err != nil {
			t.Fatalf("star from %d: %v", m, r.Err)
		}
	}
	return r
}

func jumpLink(id puffsy.ID) string {
	return "https://discord.com/channels/" + sdktest.DefaultServerID.String() + "/" + lounge.String() + "/" + id.String()
}

// expectRepost checks that content and embeds are the repost of ada's
// message id, with count stars and text.
func expectRepost(t *testing.T, content string, embeds []puffsy.Embed, id puffsy.ID, count int, text string) {
	t.Helper()
	if want := "⭐ **" + strconv.Itoa(count) + "**"; content != want {
		t.Errorf("repost says %q, want %q", content, want)
	}
	if len(embeds) != 1 {
		t.Fatalf("repost has %d embeds, want 1", len(embeds))
	}
	e := embeds[0]
	if e.Description != text {
		t.Errorf("repost's text is %q, want %q", e.Description, text)
	}
	source := "<@" + ada.String() + "> in <#" + lounge.String() + "> · [Jump to the message](" + jumpLink(id) + ")"
	if len(e.Fields) != 1 || e.Fields[0].Value != source {
		t.Errorf("repost's fields are %+v, want one with %q", e.Fields, source)
	}
}

func TestAMessageReachingTheThresholdIsRepostedWithItsTextAndAJumpLink(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "the best idea anyone ever had")

	if r := stars(t, h, message, 2); len(r.Messages) != 0 {
		t.Fatalf("after 2 stars got %+v, want nothing posted yet", r.Messages)
	}
	r := star(h, message, 3)

	if r.Err != nil || len(r.Messages) != 1 {
		t.Fatalf("third star: got %+v, want one repost", r)
	}
	m := r.Messages[0]
	if m.ChannelID != board {
		t.Errorf("reposted in %d, want the board %d", m.ChannelID, board)
	}
	expectRepost(t, m.Content, m.Embeds(), message, 3, "the best idea anyone ever had")
	e := m.Embeds()[0]
	if e.Author == nil || e.Author.Name != "ada" {
		t.Errorf("repost's author is %+v, want ada", e.Author)
	}
	if !e.Timestamp.Equal(sentAt) {
		t.Errorf("repost's time is %v, want when the message was sent, %v", e.Timestamp, sentAt)
	}
}

func TestTheRepostIsEditedAsTheCountChanges(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")
	stars(t, h, message, 3)

	r := star(h, message, 4)
	if r.Err != nil || len(r.Messages) != 0 || len(r.Edits) != 1 {
		t.Fatalf("fourth star: got %+v, want the repost edited", r)
	}
	edit := r.Edits[0]
	if edit.ChannelID != board || edit.MessageID != 1 { // the fake's first message
		t.Errorf("edited %d/%d, want the repost", edit.ChannelID, edit.MessageID)
	}
	expectRepost(t, edit.Content, edit.Embeds(), message, 4, "hello")

	// Taking stars off, even below the threshold, keeps the repost and
	// edits its count.
	unstar(h, message, 4)
	unstar(h, message, 3)
	r = unstar(h, message, 2)
	if r.Err != nil || len(r.Edits) != 1 || len(r.Deletes) != 0 {
		t.Fatalf("unstar: got %+v, want the repost edited", r)
	}
	expectRepost(t, r.Edits[0].Content, r.Edits[0].Embeds(), message, 1, "hello")

	// Coming back up to the threshold edits it again rather than posting
	// another.
	stars(t, h, message, 3)
	r = star(h, message, 5)
	if len(r.Messages) != 0 || len(r.Edits) != 1 {
		t.Fatalf("star after unstars: got %+v, want only an edit", r)
	}
	expectRepost(t, r.Edits[0].Content, r.Edits[0].Embeds(), message, 4, "hello")
}

func TestAStarDeliveredTwiceCountsOnce(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")

	star(h, message, 1)
	star(h, message, 1) // puffsy delivers at least once
	r := star(h, message, 2)

	if r.Err != nil || len(r.Messages) != 0 {
		t.Fatalf("got %+v, want 2 stars, below the threshold", r)
	}
	if r := unstar(h, message, 7); r.Err != nil { // never starred: no effect
		t.Fatal(r.Err)
	}
	unstar(h, message, 1)
	unstar(h, message, 1)
	stars(t, h, message, 2) // 1 comes back, 2 is a duplicate
	if r := star(h, message, 3); len(r.Messages) != 1 {
		t.Fatalf("got %+v, want the repost at the third member's star", r)
	} else {
		expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "hello")
	}
}

func TestWithoutContentTheRepostHasAJumpLinkAndNoText(t *testing.T) {
	h := starboard(t)
	h.WithoutMessageContent()
	says(t, h, message, "puffsy can't read this right now")

	r := stars(t, h, message, 3)

	if r.Err != nil || len(r.Messages) != 1 {
		t.Fatalf("got %+v, want one repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "")
	if a := r.Messages[0].Embeds()[0].Author; a == nil || a.Name != "ada" {
		t.Errorf("repost's author is %+v, want ada, which comes without content", a)
	}
}

func TestWithoutReadMessageContentTheRepostHasNoText(t *testing.T) {
	h := starboard(t)
	h.Withhold(puffsy.ReadMessageContent)
	says(t, h, message, "private")

	r := stars(t, h, message, 3)

	if r.Err != nil || len(r.Messages) != 1 {
		t.Fatalf("got %+v, want one repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "")
}

func TestAMessageItNeverSawIsRepostedWithoutText(t *testing.T) {
	h := starboard(t) // the message was sent before starboard was installed

	r := stars(t, h, message, 3)

	if r.Err != nil || len(r.Messages) != 1 {
		t.Fatalf("got %+v, want one repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "")
	e := r.Messages[0].Embeds()[0]
	if e.Author != nil || !e.Timestamp.IsZero() {
		t.Errorf("repost has author %+v and time %v, want neither, since starboard never saw the message", e.Author, e.Timestamp)
	}
}

func TestOtherEmojiDontCount(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")

	for m := puffsy.ID(1); m <= 5; m++ {
		r := h.DeliverReactionAdd(puffsy.ReactionAdd{ChannelID: lounge, MessageID: message, MemberID: m, Emoji: "🌟"})
		if r.Err != nil || len(r.Messages) != 0 {
			t.Fatalf("got %+v, want nothing", r)
		}
	}
}

func TestACustomThresholdIsUsed(t *testing.T) {
	h := starboard(t)
	if err := h.SetInteger("threshold", 1); err != nil {
		t.Fatal(err)
	}
	says(t, h, message, "hello")

	if r := star(h, message, 1); len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost at the first star", r)
	}
}

func TestAThresholdBelowOneMeansOne(t *testing.T) {
	h := starboard(t)
	if err := h.SetInteger("threshold", -4); err != nil {
		t.Fatal(err)
	}

	if r := star(h, message, 1); len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost at the first star", r)
	}
}

func TestNothingHappensWhileTheChannelIsUnset(t *testing.T) {
	h := sdktest.New(t, Module)
	h.AddChannel(board)
	says(t, h, message, "hello")

	r := stars(t, h, message, 5)

	if len(r.Messages) != 0 || len(h.Collection("messages").IDs()) != 0 || len(h.Collection("stars").IDs()) != 0 {
		t.Fatalf("got %+v and stored %v, %v, want nothing", r, h.Collection("messages").IDs(), h.Collection("stars").IDs())
	}
}

func TestStarsInTheStarboardChannelDontCount(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")
	repost := stars(t, h, message, 3)
	if len(repost.Messages) != 1 {
		t.Fatalf("got %+v, want a repost", repost)
	}

	for m := puffsy.ID(10); m < 15; m++ {
		r := h.DeliverReactionAdd(puffsy.ReactionAdd{ChannelID: board, MessageID: 1, MemberID: m, Emoji: "⭐", MessageAuthorID: 7})
		if r.Err != nil || len(r.Messages) != 0 || len(r.Edits) != 0 {
			t.Fatalf("star on the repost: got %+v, want nothing", r)
		}
	}
}

func TestEditingTheMessageEditsTheRepost(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "helo")
	stars(t, h, message, 3)

	r := h.DeliverMessageEdit(puffsy.MessageEdit{
		ChannelID: lounge, MessageID: message, AuthorID: ada, Username: "ada", SentAt: sentAt, Content: "hello",
	})

	if r.Err != nil || len(r.Edits) != 1 {
		t.Fatalf("got %+v, want the repost edited", r)
	}
	expectRepost(t, r.Edits[0].Content, r.Edits[0].Embeds(), message, 3, "hello")
}

func TestAnEditStarboardCantReadKeepsTheTextItHad(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")
	h.WithoutMessageContent()

	r := h.DeliverMessageEdit(puffsy.MessageEdit{ChannelID: lounge, MessageID: message, AuthorID: ada, Username: "ada", SentAt: sentAt, Content: "changed"})
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	r = stars(t, h, message, 3)

	if len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "hello")
}

func TestAnEditBeforeTheRepostIsUsedInIt(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "helo")
	h.DeliverMessageEdit(puffsy.MessageEdit{ChannelID: lounge, MessageID: message, AuthorID: ada, Username: "ada", SentAt: sentAt, Content: "hello"})

	r := stars(t, h, message, 3)

	if len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), message, 3, "hello")
}

func TestDeletingTheMessageDeletesTheRepostAndForgetsIt(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "oops")
	stars(t, h, message, 4)

	r := h.DeliverMessageDelete(puffsy.MessageDelete{ChannelID: lounge, MessageID: message})

	if r.Err != nil || len(r.Deletes) != 1 || r.Deletes[0] != (sdktest.Delete{ChannelID: board, MessageID: 1}) {
		t.Fatalf("got %+v, want the repost deleted", r)
	}
	// Its stars are forgotten a page at a time.
	for _, step := range h.TimePasses(0) {
		if step.Err != nil {
			t.Fatalf("step %s: %v", step.Key, step.Err)
		}
	}
	if ids := h.Collection("messages").IDs(); len(ids) != 0 {
		t.Errorf("messages holds %v, want nothing", ids)
	}
	if ids := h.Collection("stars").IDs(); len(ids) != 0 {
		t.Errorf("stars holds %v, want nothing", ids)
	}
}

func TestDeletingAMessageWithManyStarsForgetsThemAll(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "popular")
	stars(t, h, message, 250)

	h.DeliverMessageDelete(puffsy.MessageDelete{ChannelID: lounge, MessageID: message})
	steps := h.TimePasses(0)

	if len(steps) != 3 {
		t.Errorf("forgetting took %d steps, want 3 pages of 100", len(steps))
	}
	if ids := h.Collection("stars").IDs(); len(ids) != 0 {
		t.Errorf("stars holds %d documents, want none", len(ids))
	}
}

func TestDeletingAnUnstarredMessageForgetsItsText(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "secret")

	r := h.DeliverMessageDelete(puffsy.MessageDelete{ChannelID: lounge, MessageID: message})

	if r.Err != nil || len(r.Deletes) != 0 {
		t.Fatalf("got %+v, want nothing to delete in Discord", r)
	}
	if ids := h.Collection("messages").IDs(); len(ids) != 0 {
		t.Errorf("messages holds %v, want nothing", ids)
	}
	if steps := h.TimePasses(0); len(steps) != 0 {
		t.Errorf("got %+v, want no batch for a message with no stars", steps)
	}
}

func TestTheDailyClearUpForgetsOldMessagesWithoutStars(t *testing.T) {
	h := starboard(t)
	const old, starred, recent puffsy.ID = 901, 902, 903
	says(t, h, old, "old news")
	says(t, h, starred, "old but starred")
	star(h, starred, 1)
	h.DeliverMessageSend(puffsy.MessageSend{ChannelID: lounge, MessageID: recent, AuthorID: ada, Username: "ada", SentAt: sentAt.AddDate(0, 0, 10), Content: "recent"})

	if r := h.Fire("clear-up", sentAt.AddDate(0, 0, 15)); r.Err != nil {
		t.Fatal(r.Err)
	}
	for _, step := range h.TimePasses(0) {
		if step.Err != nil {
			t.Fatalf("step %s: %v", step.Key, step.Err)
		}
	}

	if got, want := h.Collection("messages").IDs(), []string{starred.String(), recent.String()}; !slices.Equal(got, want) {
		t.Errorf("messages holds %v, want %v: the old one without stars forgotten", got, want)
	}
	// The old message's text is gone, so it's reposted without it.
	r := stars(t, h, old, 3)
	if len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost", r)
	}
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), old, 3, "")
	r = stars(t, h, starred, 3)
	expectRepost(t, r.Messages[0].Content, r.Messages[0].Embeds(), starred, 3, "old but starred")
}

func TestAMessageWhoseStarsAllCameOffIsClearedUpLikeOneWithout(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "meh")
	star(h, message, 1)
	unstar(h, message, 1)

	h.Fire("clear-up", sentAt.AddDate(0, 0, 15))
	h.TimePasses(0)

	if ids := h.Collection("messages").IDs(); len(ids) != 0 {
		t.Errorf("messages holds %v, want nothing", ids)
	}
}

func TestTheClearUpGoesAPageAtATime(t *testing.T) {
	h := starboard(t)
	for i := range 250 {
		says(t, h, message+puffsy.ID(i), "chatter")
	}

	h.Fire("clear-up", sentAt.AddDate(0, 0, 15))
	steps := h.TimePasses(0)

	if len(steps) != 3 {
		t.Errorf("the clear-up took %d steps, want 3 pages of 100", len(steps))
	}
	if ids := h.Collection("messages").IDs(); len(ids) != 0 {
		t.Errorf("messages holds %d documents, want none", len(ids))
	}
}

func TestTheManifestAsksToSeeAndReadMessagesAndToSendMessages(t *testing.T) {
	h := sdktest.New(t, Module)

	m := h.Manifest()
	want := []puffsy.Capability{puffsy.SeeMessages, puffsy.ReadMessageContent, puffsy.SendMessages}
	if !slices.Equal(m.Capabilities, want) {
		t.Errorf("capabilities = %v, want %v", m.Capabilities, want)
	}
	if m.Command != nil {
		t.Errorf("command = %+v, want none", m.Command)
	}
}
