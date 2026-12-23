package main

import (
	"strconv"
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
func weekStat(now, last int64) puffsy.Block {
	change, direction := "Same as the week before", puffsy.Flat
	switch {
	case now > last:
		change, direction = "+"+thousands(now-last)+" on the week before", puffsy.Up
	case now < last:
		change, direction = "−"+thousands(last-now)+" on the week before", puffsy.Down
	}
	return puffsy.StatWithChange("Stars this week", thousands(now), change, direction)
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
