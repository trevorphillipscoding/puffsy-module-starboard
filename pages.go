package main

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/trevorphillipscoding/puffsy-sdk/puffsy"
)

// top is how many members the leaderboard ranks.
const top = 10

// chartDays is how many days the leaderboard's chart shows, today the last.
const chartDays = 14

// leaderboard draws the stars given lately, and the members whose messages
// got the most.
func leaderboard(v *puffsy.PageView) ([]puffsy.Block, error) {
	totals, err := v.Collection("totals").Get("all")
	if err != nil {
		return nil, err
	}
	given, _ := totals.Int("stars")
	reposts, _ := totals.Int("reposts")

	today := dayOf(v.Now())
	recent, err := v.Collection("days").Query(puffsy.ByInt("day").AtLeast(today - 2*7 + 1))
	if err != nil {
		return nil, err
	}
	daily := make([]int64, chartDays)
	var thisWeek, lastWeek int64
	for _, doc := range recent {
		day, _ := doc.Int("day")
		n := count(doc)
		if i := chartDays - 1 - (today - day); i >= 0 && i < chartDays {
			daily[i] = n
		}
		switch {
		case today-day < 7:
			thisWeek += n
		case today-day < 14:
			lastWeek += n
		}
	}
	noons := make([]time.Time, chartDays)
	for i := range noons {
		day := today - int64(chartDays-1-i)
		noons[i] = time.Unix(day*secondsADay+secondsADay/2, 0).UTC()
	}

	found, err := v.Collection("members").Query(puffsy.ByInt("stars").AtLeast(1).Descending().Limit(top))
	if err != nil {
		return nil, err
	}
	blocks := []puffsy.Block{
		puffsy.Stat("Stars given", thousands(given)),
		weekStat(thisWeek, lastWeek),
		puffsy.Stat("Messages reposted", thousands(reposts)),
		puffsy.BarChart("Stars given each day", puffsy.Times(noons...), puffsy.Series("Stars", daily...)),
		puffsy.Heading(2, puffsy.Text("Most starred members")),
	}
	if len(found) == 0 {
		return append(blocks, puffsy.Paragraph(puffsy.Text("Nobody's messages have stars yet."))), nil
	}
	var rows []puffsy.TableRow
	for i, doc := range found {
		member, _ := doc.Member("member")
		rows = append(rows, puffsy.Row(puffsy.NumberCell(int64(i+1)), puffsy.MemberCell(member), puffsy.NumberCell(count(doc))))
	}
	return append(blocks, puffsy.Table([]string{"Rank", "Member", "Stars"}, rows...)), nil
}

// weekStat is the stars given in the last 7 days, against the 7 before.
func weekStat(thisWeek, lastWeek int64) puffsy.Block {
	change, direction := "Same as the week before", puffsy.Flat
	switch {
	case thisWeek > lastWeek:
		change, direction = "+"+thousands(thisWeek-lastWeek)+" on the week before", puffsy.Up
	case thisWeek < lastWeek:
		change, direction = "−"+thousands(lastWeek-thisWeek)+" on the week before", puffsy.Down
	}
	return puffsy.StatWithChange("Stars this week", thousands(thisWeek), change, direction)
}

// thousands formats n with a comma between each group of three digits,
// such as 1,204.
func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	sign := ""
	if n < 0 {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// perPage is how many reposts the Moderation Page lists at a time.
const perPage = 25

// moderation lists the messages on the starboard, newest repost first, a
// page at a time, each with a button to remove it. Its before parameter,
// a repost's ID, starts the list after that repost.
func moderation(v *puffsy.PageView) ([]puffsy.Block, error) {
	query := puffsy.ByInt("listed").AtLeast(1).Descending().Limit(perPage + 1)
	before, err := strconv.ParseInt(v.Params["before"], 10, 64)
	older := err == nil && before > 0 // untrusted: anything else starts at the newest
	if older {
		query = query.LessThan(before)
	}
	found, err := v.Collection("messages").Query(query)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		text := "Nothing is on the starboard."
		if older {
			text = "Nothing older is on the starboard."
		}
		return []puffsy.Block{puffsy.Paragraph(puffsy.Text(text))}, nil
	}
	more := len(found) > perPage
	found = found[:min(len(found), perPage)]

	var rows []puffsy.TableRow
	for _, doc := range found {
		channel, _ := doc.Int("channel")
		author := puffsy.TextCell("")
		if id, ok := doc.Member("author"); ok {
			author = puffsy.MemberCell(id)
		}
		sent := puffsy.TextCell("")
		if at, ok := doc.Int("at"); ok {
			sent = puffsy.TimeCell(time.Unix(at, 0).UTC())
		}
		rows = append(rows, puffsy.Row(
			puffsy.LinkCell(preview(doc), puffsy.ToURL(jumpURL(v.ServerID, doc))),
			author,
			puffsy.ChannelCell(puffsy.ID(channel)),
			puffsy.NumberCell(count(doc)),
			sent,
			puffsy.ButtonCell(puffsy.DestructiveButton("Remove from starboard", "remove",
				"Delete its repost? starboard won't post this message again.", map[string]string{"id": doc.ID})),
		))
	}
	blocks := []puffsy.Block{puffsy.Table([]string{"Message", "Author", "Channel", "Stars", "Sent", "Remove"}, rows...)}
	if more {
		last, _ := found[len(found)-1].Int("listed")
		next := puffsy.ToPage("moderation", map[string]string{"before": strconv.FormatInt(last, 10)})
		blocks = append(blocks, puffsy.Paragraph(puffsy.Linked("Older reposts", next)))
	}
	return blocks, nil
}

// previewLength is the most characters of a message's text the
// Moderation Page shows.
const previewLength = 100

// preview is the start of the message's text on one line, or "(no text)"
// when starboard couldn't read it.
func preview(doc *puffsy.Document) string {
	text, _ := doc.String("text")
	words := []rune(strings.Join(strings.Fields(text), " "))
	switch {
	case len(words) == 0:
		return "(no text)"
	case len(words) > previewLength:
		return string(words[:previewLength-1]) + "…"
	}
	return string(words)
}

// removeFromStarboard answers the Moderation Page's Remove button: it
// deletes the message's repost, and starboard never posts the message
// again. Its stars still count.
func removeFromStarboard(s *puffsy.PageSubmit) (puffsy.Submitted, error) {
	if s.Action != "remove" {
		return puffsy.Submitted{}, errors.New("unknown action " + s.Action)
	}
	// The id is untrusted: it must be a message starboard reposted.
	id, err := strconv.ParseInt(s.Params["id"], 10, 64)
	if err != nil || id <= 0 {
		return puffsy.Problems(puffsy.FormProblem(notOnTheStarboard)), nil
	}
	messages := s.Collection("messages")
	doc, err := messages.Get(strconv.FormatInt(id, 10))
	if err != nil {
		return puffsy.Submitted{}, err
	}
	if repost(doc) <= 0 {
		return puffsy.Problems(puffsy.FormProblem(notOnTheStarboard)), nil
	}
	in, _ := doc.Int("repost_channel")
	err = s.DeleteMessage(puffsy.ID(in), puffsy.ID(repost(doc)))
	if err != nil && !puffsy.IsCode(err, puffsy.CodeNotOwnMessage) { // already deleted in Discord
		return puffsy.Submitted{}, err
	}
	// A star may have changed the message meanwhile, so keep its count.
	_, err = messages.Update(doc.ID, func(d *puffsy.Document) error {
		if d.Revision == 0 {
			return errDeleted // the message itself was deleted meanwhile
		}
		markRepostGone(d)
		return nil
	})
	if err != nil && !errors.Is(err, errDeleted) {
		return puffsy.Submitted{}, err
	}
	return puffsy.Done("Removed from the starboard."), nil
}

var errDeleted = errors.New("deleted")

const notOnTheStarboard = "That message isn't on the starboard any more."
