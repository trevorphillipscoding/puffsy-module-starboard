// Command starboard is a puffsy Module that collects a Server's best
// messages. Once a message gets enough ⭐ reactions, it reposts it in the
// channel a Server Admin picks, as an embed with the message's text and a
// link back to it, and edits the repost as the count changes. It has no
// Command: Server Admins set its Settings with
// /puffsy settings module:trevorphillipscoding/puffsy-module-starboard.
package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/trevorphillipscoding/puffsy-sdk/puffsy"
)

// starEmoji is the reaction starboard counts.
const starEmoji = "⭐"

// defaultThreshold is how many stars a message needs until a Server Admin
// sets the threshold Setting.
const defaultThreshold = 3

// keepFor is how long starboard keeps a message without stars. The daily
// clear-up forgets older ones, so their text isn't kept for good.
const keepFor = 14 * 24 * time.Hour

// page is how many documents one step of a batch deletes.
const page = 100

// gold is the repost embed's colour.
const gold = 0xFFAC33

// Module is this Module's manifest and handlers. puffsy reads the manifest
// from the built .wasm; the tests load the same value through sdktest.
var Module = &puffsy.Module{
	Capabilities: []puffsy.Capability{puffsy.SeeMessages, puffsy.ReadMessageContent, puffsy.SendMessages},
	Events: puffsy.Events{
		MessageSend:    sent,
		MessageEdit:    edited,
		MessageDelete:  deleted,
		ReactionAdd:    starred,
		ReactionRemove: unstarred,
	},
	Settings: []puffsy.Setting{
		{
			Name:        "channel",
			Label:       "Channel",
			Description: "Where to repost starred messages",
			Type:        puffsy.ChannelSetting,
		},
		{
			Name:        "threshold",
			Label:       "Threshold",
			Description: "How many ⭐ reactions a message needs to be reposted",
			Type:        puffsy.IntegerSetting,
			Default:     puffsy.DefaultInteger(defaultThreshold),
		},
	},
	Collections: []puffsy.Collection{
		{
			// One document per message starboard has seen, keyed by the
			// message's ID: where it is, who sent it, its text when
			// starboard could read it, its count, and its repost.
			// unstarred_at, when the message was sent, is set only while
			// it has no stars and no repost, so the clear-up finds just
			// those.
			// listed, the repost's ID, is set while the repost is on the
			// starboard, so the Moderation Page finds just those, newest
			// first.
			Name:         "messages",
			Indexes:      []puffsy.Index{{Field: "unstarred_at", Type: puffsy.IntField}, {Field: "listed", Type: puffsy.IntField}},
			MemberFields: []string{"author"},
		},
		{
			// One document per member's ⭐ on a message, keyed
			// <message>:<member>, so a reaction puffsy delivers twice
			// counts once.
			Name:         "stars",
			Indexes:      []puffsy.Index{{Field: "message", Type: puffsy.IntField}},
			MemberFields: []string{"member", "author"},
		},
		{
			// One document per member whose messages got stars, keyed by
			// the member's ID, with how many they have now.
			Name:         "members",
			Indexes:      []puffsy.Index{{Field: "stars", Type: puffsy.IntField}},
			MemberFields: []string{"member"},
		},
		{
			// One document per day stars were given, keyed by the day's
			// number since 1970 in UTC, with how many it has now.
			Name:    "days",
			Indexes: []puffsy.Index{{Field: "day", Type: puffsy.IntField}},
		},
		{
			// One document, "all", with the stars ever given and the
			// messages ever reposted.
			Name: "totals",
		},
	},
	Schedules: []puffsy.Schedule{
		{Name: "clear-up", When: puffsy.Daily(puffsy.At(4, 0)), Handler: clearUp},
	},
	Pages: []puffsy.Page{
		{Name: "leaderboard", Title: "Leaderboard", Handler: leaderboard},
		{Name: "moderation", Title: "Moderation", Handler: moderation, Submit: removeFromStarboard},
	},
	OnBatch: step,
}

// settings reads the Settings: the starboard channel, false while it's unset,
// and the threshold, at least 1.
func settings(c interface {
	Settings() (*puffsy.Settings, error)
}) (puffsy.ID, int64, bool, error) {
	s, err := c.Settings()
	if err != nil {
		return 0, 0, false, err
	}
	channel, ok := s.Channel("channel")
	threshold, _ := s.Integer("threshold") // has a default, so it's always there
	return channel, max(threshold, 1), ok, nil
}

// sent remembers a message, with its text when starboard can read it, in
// case it's starred later.
func sent(e *puffsy.Event, m *puffsy.MessageSend) error {
	channel, _, ok, err := settings(e)
	if err != nil || !ok || m.ChannelID == channel {
		return err
	}
	messages := e.Collection("messages")
	doc, err := messages.Get(m.MessageID.String())
	if err != nil {
		return err
	}
	seen(doc, m.ChannelID, m.AuthorID, m.Username, m.SentAt)
	if m.ContentAvailable {
		setText(doc, m.Content)
	}
	return messages.Put(doc)
}

// seen fills in what every message Event says about a message. A message
// delivered twice, or edited, keeps its count and repost.
func seen(doc *puffsy.Document, channel, author puffsy.ID, username string, at time.Time) {
	doc.SetInt("channel", int64(channel))
	doc.SetMember("author", author)
	doc.SetString("username", username)
	doc.SetInt("at", at.Unix())
	if count(doc) == 0 && repost(doc) == 0 {
		doc.SetInt("unstarred_at", at.Unix())
	}
}

func setText(doc *puffsy.Document, text string) {
	if text == "" {
		doc.Unset("text")
		return
	}
	doc.SetString("text", text)
}

// edited keeps the message's new text, and edits its repost to match. An
// edit starboard can't read leaves the text it had.
func edited(e *puffsy.Event, m *puffsy.MessageEdit) error {
	channel, _, ok, err := settings(e)
	if err != nil || !ok || m.ChannelID == channel {
		return err
	}
	messages := e.Collection("messages")
	doc, err := messages.Get(m.MessageID.String())
	if err != nil {
		return err
	}
	seen(doc, m.ChannelID, m.AuthorID, m.Username, m.SentAt)
	if m.ContentAvailable {
		setText(doc, m.Content)
	}
	if err := refresh(e, doc); err != nil {
		return err
	}
	return messages.Put(doc)
}

// deleted forgets a deleted message and deletes its repost. Its stars are
// forgotten by a batch, a page at a time, however many there are.
func deleted(e *puffsy.Event, m *puffsy.MessageDelete) error {
	messages := e.Collection("messages")
	doc, err := messages.Get(m.MessageID.String())
	if err != nil || doc.Revision == 0 {
		return err
	}
	if id := repost(doc); id > 0 {
		in, _ := doc.Int("repost_channel")
		err := e.DeleteMessage(puffsy.ID(in), puffsy.ID(id))
		if err != nil && !puffsy.IsCode(err, puffsy.CodeNotOwnMessage) {
			return err
		}
	}
	if err := messages.Delete(doc.ID); err != nil {
		return err
	}
	if count(doc) > 0 {
		return e.StartBatch("forget:"+doc.ID, doc.ID)
	}
	return nil
}

// starred counts a member's ⭐, and reposts the message once it reaches
// the threshold.
func starred(e *puffsy.Event, r *puffsy.ReactionAdd) error {
	if r.Emoji != starEmoji {
		return nil
	}
	channel, threshold, ok, err := settings(e)
	if err != nil || !ok || r.ChannelID == channel {
		return err
	}
	stars := e.Collection("stars")
	mark, err := stars.Get(r.MessageID.String() + ":" + r.MemberID.String())
	if err != nil || mark.Revision != 0 {
		return err // already counted
	}
	messages := e.Collection("messages")
	doc, err := messages.Get(r.MessageID.String())
	if err != nil {
		return err
	}
	if doc.Revision == 0 { // sent before starboard saw it, or cleared up
		doc.SetInt("channel", int64(r.ChannelID))
		if r.MessageAuthorID != 0 {
			doc.SetMember("author", r.MessageAuthorID)
		}
	}

	mark.SetInt("message", int64(r.MessageID))
	mark.SetMember("member", r.MemberID)
	mark.SetInt("day", dayOf(e.Now()))
	author, known := doc.Member("author")
	if known {
		// The mark says whom the star was credited to, so taking it off
		// takes it from them, whatever starboard learns later.
		mark.SetMember("author", author)
	}
	if err := stars.Put(mark); err != nil {
		return err
	}
	if known {
		if err := credit(e, author, 1); err != nil {
			return err
		}
	}
	if err := countGiven(e, mark, 1); err != nil {
		return err
	}
	doc.SetInt("stars", count(doc)+1)
	doc.Unset("unstarred_at")
	switch {
	case repost(doc) != 0:
		err = refresh(e, doc)
	case count(doc) >= threshold:
		err = post(e, doc, channel)
	}
	if err != nil {
		return err
	}
	return messages.Put(doc)
}

// unstarred takes a member's ⭐ off the count, and edits the repost to
// match. The repost stays, even below the threshold.
func unstarred(e *puffsy.Event, r *puffsy.ReactionRemove) error {
	if r.Emoji != starEmoji {
		return nil
	}
	stars := e.Collection("stars")
	id := r.MessageID.String() + ":" + r.MemberID.String()
	mark, err := stars.Get(id)
	if err != nil || mark.Revision == 0 {
		return err // never counted
	}
	if err := stars.Delete(id); err != nil {
		return err
	}
	if err := uncredit(e, mark); err != nil {
		return err
	}
	if err := countGiven(e, mark, -1); err != nil {
		return err
	}
	messages := e.Collection("messages")
	doc, err := messages.Get(r.MessageID.String())
	if err != nil || doc.Revision == 0 {
		return err
	}
	doc.SetInt("stars", max(count(doc)-1, 0))
	if count(doc) == 0 && repost(doc) == 0 {
		at, ok := doc.Int("at")
		if !ok {
			at = e.Now().Unix()
		}
		doc.SetInt("unstarred_at", at)
	}
	if err := refresh(e, doc); err != nil {
		return err
	}
	return messages.Put(doc)
}

// credit adds by to the stars member's messages have, for the leaderboard.
func credit(c collections, member puffsy.ID, by int64) error {
	_, err := c.Collection("members").Increment(member.String(), "stars", by, puffsy.WithMember("member", member))
	return err
}

// uncredit takes a forgotten star's mark off the member it was credited
// to. A star counted before the leaderboard credited nobody.
func uncredit(c collections, mark *puffsy.Document) error {
	author, ok := mark.Member("author")
	if !ok {
		return nil
	}
	return credit(c, author, -1)
}

// countGiven adds by to the stars given on the day of a star's mark, and to
// the stars ever given. A star counted before the leaderboard has no day,
// and counts in neither.
func countGiven(c collections, mark *puffsy.Document, by int64) error {
	day, ok := mark.Int("day")
	if !ok {
		return nil
	}
	if _, err := c.Collection("days").Increment(strconv.FormatInt(day, 10), "stars", by, puffsy.WithInt("day", day)); err != nil {
		return err
	}
	_, err := c.Collection("totals").Increment("all", "stars", by)
	return err
}

// dayOf is the number of the UTC day t falls on, counting from 1970.
func dayOf(t time.Time) int64 { return t.Unix() / secondsADay }

const secondsADay = 24 * 60 * 60

// collections is any handler that reads and writes Collections.
type collections interface {
	Collection(name string) *puffsy.Documents
}

func count(doc *puffsy.Document) int64 {
	n, _ := doc.Int("stars")
	return n
}

// repost is the ID of the message's repost: 0 for none yet, and -1 for one
// that's gone, which starboard doesn't post again.
func repost(doc *puffsy.Document) int64 {
	id, _ := doc.Int("repost")
	return id
}

// post reposts the message in the starboard channel.
func post(e *puffsy.Event, doc *puffsy.Document, channel puffsy.ID) error {
	id, err := e.Send(channel, render(e.ServerID, doc))
	if err != nil {
		return err
	}
	doc.SetInt("repost", int64(id))
	doc.SetInt("listed", int64(id))
	doc.SetInt("repost_channel", int64(channel))
	_, err = e.Collection("totals").Increment("all", "reposts", 1)
	return err
}

// refresh edits the message's repost, if it has one, to show it as it is
// now. A repost that's no longer puffsy's to edit was deleted, most likely
// by a moderator, so starboard leaves it gone.
func refresh(e *puffsy.Event, doc *puffsy.Document) error {
	id := repost(doc)
	if id <= 0 {
		return nil
	}
	doc.SetInt("listed", id) // for reposts made before the Moderation Page
	in, _ := doc.Int("repost_channel")
	err := e.EditMessage(puffsy.ID(in), puffsy.ID(id), render(e.ServerID, doc))
	if puffsy.IsCode(err, puffsy.CodeNotOwnMessage) {
		markRepostGone(doc)
		return nil
	}
	return err
}

// markRepostGone marks the message's repost as deleted, so starboard
// doesn't post it again, and takes it off the Moderation Page.
func markRepostGone(doc *puffsy.Document) {
	doc.SetInt("repost", -1)
	doc.Unset("listed")
}

// render is the repost: the count, and an embed with the message's text,
// who sent it, where, and a link back to it. A message whose text
// starboard couldn't read is reposted without it.
func render(server puffsy.ID, doc *puffsy.Document) puffsy.Message {
	channel, _ := doc.Int("channel")
	source := "<#" + puffsy.ID(channel).String() + "> · [Jump to the message](" + jumpURL(server, doc) + ")"
	if author, ok := doc.Member("author"); ok {
		source = puffsy.Mention(author) + " in " + source
	}
	embed := puffsy.Embed{
		Color:  gold,
		Fields: []puffsy.EmbedField{{Name: "Source", Value: source}},
	}
	embed.Description, _ = doc.String("text")
	if name, _ := doc.String("username"); name != "" {
		embed.Author = &puffsy.EmbedAuthor{Name: name}
	}
	if at, ok := doc.Int("at"); ok {
		embed.Timestamp = time.Unix(at, 0).UTC()
	}
	return puffsy.Message{
		Content: starEmoji + " **" + strconv.FormatInt(count(doc), 10) + "**",
		Embeds:  []puffsy.Embed{embed},
	}
}

// jumpURL is the link to the message in Discord.
func jumpURL(server puffsy.ID, doc *puffsy.Document) string {
	channel, _ := doc.Int("channel")
	return "https://discord.com/channels/" + server.String() + "/" + puffsy.ID(channel).String() + "/" + doc.ID
}

// clearUp starts the batch that forgets messages sent more than keepFor
// ago that have no stars. Its cursor is the cutoff, so a step that runs
// twice does no harm.
func clearUp(f *puffsy.Firing) error {
	cutoff := f.At.Add(-keepFor).Unix()
	return f.StartBatch("clear-up", strconv.FormatInt(cutoff, 10))
}

// step runs one page of a batch: the daily clear-up, or forgetting the
// stars of a deleted message (forget:<message>).
func step(b *puffsy.Batch) (string, bool, error) {
	var (
		collection string
		query      puffsy.Query
	)
	switch {
	case b.Name == "clear-up":
		cutoff, err := strconv.ParseInt(b.Cursor, 10, 64)
		if err != nil {
			return "", false, err
		}
		collection, query = "messages", puffsy.ByInt("unstarred_at").LessThan(cutoff).Limit(page)
	case strings.HasPrefix(b.Name, "forget:"):
		message, err := strconv.ParseInt(b.Cursor, 10, 64)
		if err != nil {
			return "", false, err
		}
		collection, query = "stars", puffsy.ByInt("message").Equals(message).Limit(page)
	default:
		return "", true, nil
	}
	docs := b.Collection(collection)
	found, err := docs.Query(query)
	if err != nil {
		return "", false, err
	}
	for _, doc := range found {
		if err := docs.Delete(doc.ID); err != nil {
			return "", false, err
		}
		if collection == "stars" {
			if err := uncredit(b, doc); err != nil {
				return "", false, err
			}
		}
	}
	return b.Cursor, len(found) < page, nil
}

func init() { puffsy.Register(Module) }

// main is never called: puffsy runs the Module through its exports.
func main() {}
