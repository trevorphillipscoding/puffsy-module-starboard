package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/trevorphillipscoding/puffsy-sdk/contract"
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

// starFrom delivers member's ⭐ on message id, sent by author.
func starFrom(t *testing.T, h *sdktest.Host, id, member, author puffsy.ID) {
	t.Helper()
	r := h.DeliverReactionAdd(puffsy.ReactionAdd{ChannelID: lounge, MessageID: id, MemberID: member, Emoji: "⭐", MessageAuthorID: author})
	if r.Err != nil {
		t.Fatalf("star from %d: %v", member, r.Err)
	}
}

// openPage opens a Page as a Server Admin, failing the test if it can't be
// shown.
func openPage(t *testing.T, h *sdktest.Host, page string, args ...sdktest.Arg) []puffsy.Block {
	t.Helper()
	p := h.OpenPage(page, append([]sdktest.Arg{sdktest.AsViewer(7)}, args...)...)
	if p.Err != nil {
		t.Fatalf("opening %s: %v", page, p.Err)
	}
	return p.Blocks
}

// tableIn is the first table among blocks, failing the test if there's none.
func tableIn(t *testing.T, blocks []puffsy.Block) *puffsy.TableBlock {
	t.Helper()
	for _, b := range blocks {
		if b.Table != nil {
			return b.Table
		}
	}
	t.Fatalf("no table in %+v", blocks)
	return nil
}

func TestTheLeaderboardRanksMembersByTheStarsTheirMessagesGot(t *testing.T) {
	h := starboard(t)
	const grace, linus puffsy.ID = 43, 44
	starFrom(t, h, 901, 1, grace)
	starFrom(t, h, 901, 2, grace)
	starFrom(t, h, 902, 1, ada)
	starFrom(t, h, 903, 3, grace) // another of grace's messages
	starFrom(t, h, 904, 1, linus)
	starFrom(t, h, 904, 2, linus)

	table := tableIn(t, openPage(t, h, "leaderboard"))

	type ranked struct {
		member puffsy.ID
		stars  int64
	}
	var got []ranked
	for _, row := range table.Rows {
		member, stars := row.Cells[1], row.Cells[2]
		got = append(got, ranked{puffsy.ID(member.ID), stars.Number})
	}
	want := []ranked{{grace, 3}, {linus, 2}, {ada, 1}}
	if !slices.Equal(got, want) {
		t.Errorf("leaderboard is %v, want %v", got, want)
	}
}

// leaders is the leaderboard's members and their stars, in order.
func leaders(t *testing.T, h *sdktest.Host) map[puffsy.ID]int64 {
	t.Helper()
	got := map[puffsy.ID]int64{}
	if p := h.OpenPage("leaderboard"); p.Err != nil {
		t.Fatal(p.Err)
	} else {
		for _, b := range p.Blocks {
			if b.Table != nil {
				for _, row := range b.Table.Rows {
					got[puffsy.ID(row.Cells[1].ID)] = row.Cells[2].Number
				}
			}
		}
	}
	return got
}

func TestTakingAStarOffTakesItOffTheLeaderboard(t *testing.T) {
	h := starboard(t)
	starFrom(t, h, 901, 1, ada)
	starFrom(t, h, 901, 2, ada)
	unstar(h, 901, 2)
	unstar(h, 901, 2) // delivered twice

	if got := leaders(t, h); !maps.Equal(got, map[puffsy.ID]int64{ada: 1}) {
		t.Errorf("leaderboard is %v, want ada with 1", got)
	}
	unstar(h, 901, 1)
	if got := leaders(t, h); len(got) != 0 {
		t.Errorf("leaderboard is %v, want nobody", got)
	}
}

func TestAStarFromBeforeTheLeaderboardDoesntComeOffIt(t *testing.T) {
	h := starboard(t)
	// A star counted by an earlier Release of starboard, which credited
	// nobody.
	old := puffsy.NewDocument("901:1")
	old.SetInt("message", 901)
	old.SetMember("member", 1)
	if err := h.Collection("stars").Put(old); err != nil {
		t.Fatal(err)
	}
	starFrom(t, h, 901, 2, ada)

	unstar(h, 901, 1)

	if got := leaders(t, h); !maps.Equal(got, map[puffsy.ID]int64{ada: 1}) {
		t.Errorf("leaderboard is %v, want ada with the 1 star the leaderboard counted", got)
	}
}

func TestDeletingAMessageTakesItsStarsOffTheLeaderboard(t *testing.T) {
	h := starboard(t)
	says(t, h, 901, "kept")
	says(t, h, 902, "deleted")
	stars(t, h, 901, 1)
	stars(t, h, 902, 4)

	h.DeliverMessageDelete(puffsy.MessageDelete{ChannelID: lounge, MessageID: 902})
	h.TimePasses(0)

	if got := leaders(t, h); !maps.Equal(got, map[puffsy.ID]int64{ada: 1}) {
		t.Errorf("leaderboard is %v, want ada with only the kept message's star", got)
	}
}

func TestTheLeaderboardShowsStatsAndAChartOfStarsEachDay(t *testing.T) {
	h := starboard(t)
	day := 24 * time.Hour
	today := h.Now().UTC().Truncate(day).Add(8 * day)
	starFrom(t, h, message, 1, ada) // 8 days ago
	h.TimePasses(7 * day)
	starFrom(t, h, message, 2, ada) // yesterday
	starFrom(t, h, message, 3, ada) // reaches the threshold: reposted
	h.TimePasses(day)
	starFrom(t, h, message, 4, ada) // today
	starFrom(t, h, message, 5, ada)
	starFrom(t, h, message, 6, ada)
	unstar(h, message, 6)

	blocks := openPage(t, h, "leaderboard")

	var stats []puffsy.StatBlock
	var chart *puffsy.ChartBlock
	for _, b := range blocks {
		if b.Stat != nil {
			stats = append(stats, *b.Stat)
		}
		if b.Chart != nil {
			chart = b.Chart
		}
	}
	wantStats := []puffsy.StatBlock{
		{Label: "Stars given", Value: "5"},
		{Label: "Stars this week", Value: "4", Change: "+3 on the week before", Direction: puffsy.Up},
		{Label: "Messages reposted", Value: "1"},
	}
	if !slices.Equal(stats, wantStats) {
		t.Errorf("stats are %+v, want %+v", stats, wantStats)
	}

	if chart == nil || chart.Kind != puffsy.ChartBar {
		t.Fatalf("chart is %+v, want a bar chart", chart)
	}
	if len(chart.Times) != 14 || len(chart.Series) != 1 {
		t.Fatalf("chart has %d days and %d series, want the last 14 days of one", len(chart.Times), len(chart.Series))
	}
	for i, at := range chart.Times {
		// Each day at noon UTC, so it reads as its own date anywhere.
		if want := today.Add(time.Duration(i-13)*day + 12*time.Hour); !at.Equal(want) {
			t.Errorf("chart's day %d is %v, want %v", i, at, want)
		}
	}
	want := make([]int64, 14)
	want[13-8], want[13-1], want[13] = 1, 2, 2
	if got := chart.Series[0].Values; !slices.Equal(got, want) {
		t.Errorf("stars each day are %v, want %v", got, want)
	}
}

func TestStatsSayHowThisWeekComparesWithTheLast(t *testing.T) {
	for _, c := range []struct {
		name      string
		last, now int
		change    string
		direction puffsy.Direction
	}{
		{"fewer", 3, 1, "−2 on the week before", puffsy.Down},
		{"the same", 2, 2, "Same as the week before", puffsy.Flat},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := starboard(t)
			m := puffsy.ID(1)
			for range c.last {
				starFrom(t, h, message, m, ada)
				m++
			}
			h.TimePasses(7 * 24 * time.Hour)
			for range c.now {
				starFrom(t, h, message, m, ada)
				m++
			}

			for _, b := range openPage(t, h, "leaderboard") {
				if s := b.Stat; s != nil && s.Label == "Stars this week" {
					if s.Change != c.change || s.Direction != c.direction {
						t.Errorf("change is %q %v, want %q %v", s.Change, s.Direction, c.change, c.direction)
					}
					return
				}
			}
			t.Fatal("no stat for this week")
		})
	}
}

func TestAnEmptyLeaderboardSaysSo(t *testing.T) {
	h := sdktest.New(t, Module) // not even set up

	blocks := openPage(t, h, "leaderboard")

	for _, b := range blocks {
		if b.Table != nil {
			t.Errorf("got table %+v, want none", b.Table)
		}
	}
	last := blocks[len(blocks)-1].Text
	if last == nil || last.Spans[0].Text != "Nobody's messages have stars yet." {
		t.Errorf("last block is %+v, want it to say there are no stars yet", blocks[len(blocks)-1])
	}
}

// reposted has ada's message id, with text, reach the threshold.
func reposted(t *testing.T, h *sdktest.Host, id puffsy.ID, text string) {
	t.Helper()
	says(t, h, id, text)
	if r := stars(t, h, id, 3); len(r.Messages) != 1 {
		t.Fatalf("got %+v, want a repost", r)
	}
}

func TestModerationListsWhatsOnTheStarboardNewestFirst(t *testing.T) {
	h := starboard(t)
	reposted(t, h, 901, "first")
	says(t, h, 902, "not starred enough")
	stars(t, h, 902, 2)
	reposted(t, h, 903, "")
	star(h, 903, 4)

	table := tableIn(t, openPage(t, h, "moderation"))

	if want := []string{"Message", "Author", "Channel", "Stars", "Sent", "Remove"}; !slices.Equal(table.Columns, want) {
		t.Errorf("columns are %q, want %q", table.Columns, want)
	}
	if len(table.Rows) != 2 {
		t.Fatalf("rows are %+v, want the 2 reposted messages", table.Rows)
	}
	for i, want := range []struct {
		id    puffsy.ID
		text  string
		stars int64
	}{{903, "(no text)", 4}, {901, "first", 3}} {
		c := table.Rows[i].Cells
		if c[0].Text != want.text || c[0].Link == nil || c[0].Link.URL != jumpLink(want.id) {
			t.Errorf("row %d's message is %+v, want %q linking to it", i, c[0], want.text)
		}
		if puffsy.ID(c[1].ID) != ada || puffsy.ID(c[2].ID) != lounge || c[3].Number != want.stars || !c[4].Time.Equal(sentAt) {
			t.Errorf("row %d is %+v, want ada in the lounge with %d stars", i, c, want.stars)
		}
		b := c[5].Button
		if b == nil || b.Label != "Remove from starboard" || !b.Destructive || b.Action != "remove" ||
			len(b.Params) != 1 || b.Params[0] != (puffsy.PageParam{Key: "id", Value: want.id.String()}) {
			t.Errorf("row %d's button is %+v, want a destructive Remove from starboard for it", i, b)
		}
	}
}

// listed is the messages the Moderation Page's table names, in order, and
// the parameters of its link to older reposts, if any.
func listed(t *testing.T, blocks []puffsy.Block) ([]string, map[string]string) {
	t.Helper()
	var texts []string
	var next map[string]string
	for _, b := range blocks {
		if b.Table != nil {
			for _, row := range b.Table.Rows {
				texts = append(texts, row.Cells[0].Text)
			}
		}
		if b.Text != nil && b.Text.Spans[0].Link != nil {
			l := b.Text.Spans[0].Link
			if l.Page != "moderation" {
				t.Fatalf("link %+v, want one to older reposts", l)
			}
			next = map[string]string{}
			for _, p := range l.Params {
				next[p.Key] = p.Value
			}
		}
	}
	return texts, next
}

func TestModerationListsTwentyFiveAtATime(t *testing.T) {
	h := starboard(t)
	var want []string
	for i := range 30 {
		text := "post " + strconv.Itoa(i)
		reposted(t, h, message+puffsy.ID(i), text)
		want = slices.Insert(want, 0, text) // newest first
	}

	first, next := listed(t, openPage(t, h, "moderation"))
	if !slices.Equal(first, want[:25]) || next == nil {
		t.Fatalf("first page is %q with link %v, want %q and a link to older ones", first, next, want[:25])
	}
	rest, end := listed(t, openPage(t, h, "moderation", sdktest.WithParams(next)))
	if !slices.Equal(rest, want[25:]) || end != nil {
		t.Errorf("second page is %q with link %v, want %q and no link", rest, end, want[25:])
	}
}

func TestModerationShowsTheStartOfALongMessageOnOneLine(t *testing.T) {
	h := starboard(t)
	long := strings.Repeat("a", 60) + "\n\n" + strings.Repeat("é", 60)
	reposted(t, h, message, long)

	got, _ := listed(t, openPage(t, h, "moderation"))

	if want := strings.Repeat("a", 60) + " " + strings.Repeat("é", 38) + "…"; len(got) != 1 || got[0] != want {
		t.Errorf("listed %q, want %q", got, want)
	}
}

func TestModerationSaysWhenNothingIsOnTheStarboard(t *testing.T) {
	h := starboard(t)

	for params, want := range map[string]string{"": "Nothing is on the starboard.", "12": "Nothing older is on the starboard.", "x": "Nothing is on the starboard."} {
		blocks := openPage(t, h, "moderation", sdktest.WithParams(map[string]string{"before": params}))
		if len(blocks) != 1 || blocks[0].Text == nil || blocks[0].Text.Spans[0].Text != want {
			t.Errorf("before=%q: blocks %+v, want %q", params, blocks, want)
		}
	}
}

// remove presses Remove from starboard on message id's row.
func remove(h *sdktest.Host, id puffsy.ID) sdktest.SubmitResult {
	return h.SubmitPage("moderation", "remove", nil, sdktest.AsViewer(7), sdktest.WithButtonParams(map[string]string{"id": id.String()}))
}

func TestRemovingFromTheStarboardDeletesTheRepostForGood(t *testing.T) {
	h := starboard(t)
	reposted(t, h, 901, "kept")      // repost 1
	reposted(t, h, 902, "unwelcome") // repost 2

	s := remove(h, 902)

	if s.Err != nil || len(s.Problems) != 0 || s.Done == nil {
		t.Fatalf("got %+v, want it done", s)
	}
	if d := s.Done; d.Message != "Removed from the starboard." || d.Page != "" || d.Params != nil {
		t.Errorf("done is %+v, want the same Page with a message", *s.Done)
	}
	if len(s.Deletes) != 1 || s.Deletes[0] != (sdktest.Delete{ChannelID: board, MessageID: 2}) {
		t.Errorf("deleted %+v, want the repost", s.Deletes)
	}
	if got, _ := listed(t, openPage(t, h, "moderation")); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("moderation lists %q, want only the kept one", got)
	}
	// More stars, or an edit, don't bring it back.
	if r := star(h, 902, 4); len(r.Messages) != 0 || len(r.Edits) != 0 {
		t.Errorf("star after removal: got %+v, want nothing posted or edited", r)
	}
	h.DeliverMessageEdit(puffsy.MessageEdit{ChannelID: lounge, MessageID: 902, AuthorID: ada, Username: "ada", SentAt: sentAt, Content: "edited"})
	// Its stars still count for its author.
	if got := leaders(t, h); !maps.Equal(got, map[puffsy.ID]int64{ada: 7}) {
		t.Errorf("leaderboard is %v, want ada still with all 7 stars", got)
	}
}

func TestRemovingARepostAModeratorAlreadyDeletedTakesItOffTheList(t *testing.T) {
	h := starboard(t)
	// A repost a moderator has since deleted in Discord, which starboard
	// hasn't noticed: it's no longer puffsy's message.
	doc := puffsy.NewDocument("901")
	doc.SetInt("channel", int64(lounge))
	doc.SetInt("stars", 3)
	doc.SetInt("repost", 77)
	doc.SetInt("listed", 77)
	doc.SetInt("repost_channel", int64(board))
	if err := h.Collection("messages").Put(doc); err != nil {
		t.Fatal(err)
	}
	if got, _ := listed(t, openPage(t, h, "moderation")); len(got) != 1 {
		t.Fatalf("moderation lists %q, want the repost", got)
	}

	s := remove(h, 901)

	if s.Err != nil || s.Done == nil {
		t.Fatalf("got %+v, want it done", s)
	}
	if got, _ := listed(t, openPage(t, h, "moderation")); len(got) != 0 {
		t.Errorf("moderation lists %q, want nothing", got)
	}
}

func TestTheRepostLinksToNoPage(t *testing.T) {
	h := starboard(t)
	says(t, h, message, "hello")

	r := stars(t, h, message, 3)
	if len(r.Messages) != 1 || len(r.Messages[0].Components()) != 0 {
		t.Fatalf("repost is %+v, want one without buttons", r.Messages)
	}
	if r := star(h, message, 4); len(r.Edits) != 1 || len(r.Edits[0].Components()) != 0 {
		t.Fatalf("edit is %+v, want one without buttons", r.Edits)
	}
}

func TestTheManifestHasTheLeaderboardAndModerationPages(t *testing.T) {
	h := sdktest.New(t, Module)

	want := []contract.Page{{Name: "leaderboard", Title: "Leaderboard"}, {Name: "moderation", Title: "Moderation"}}
	if got := h.Manifest().Pages; !slices.Equal(got, want) {
		t.Errorf("pages = %+v, want %+v", got, want)
	}
}
