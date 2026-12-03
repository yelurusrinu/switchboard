package store

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

/**
 * When a WhatsApp line was said, as well as can be told.
 *
 * WhatsApp prints a time in the form it fits the space: "10:15 AM" today, "Yesterday", a weekday within the last
 * week, then a date. "Yesterday" is wrong the next day, so the thread keeps a real date instead, worked out when the
 * line was seen. A line is never given a time WhatsApp did not print: when only the day is known the label is the day.
 */

var (
	waClock   = regexp.MustCompile(`(?i)^(\d{1,2}):(\d{2})(?::\d{2})?\s*([ap]\.?m\.?)?$`)
	waDate    = regexp.MustCompile(`^(\d{1,2})[/.-](\d{1,2})[/.-](\d{2,4})$`)
	waWeekday = map[string]time.Weekday{
		"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
		"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
	}
)

// waResolve works out when a printed time means, relative to ref (when it was seen). hasTime is false when only the
// day is known. ok is false when the text is not a time WhatsApp prints (the caller then uses ref and the text).
func waResolve(shown string, ref time.Time) (t time.Time, hasTime, ok bool) {
	s := strings.TrimSpace(shown)
	if s == "" {
		return time.Time{}, false, false
	}
	loc := ref.Location()
	day := func(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc) }
	// "10:15 AM, 11/5/2026": a clock and a date, as a message's own stamp has them.
	if i := strings.Index(s, ","); i > 0 {
		clock, date := strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
		if dt, _, ok := waResolve(date, ref); ok {
			if c, has, ok := waResolve(clock, ref); ok && has {
				return time.Date(dt.Year(), dt.Month(), dt.Day(), c.Hour(), c.Minute(), 0, 0, loc), true, true
			}
			return dt, false, true
		}
		return time.Time{}, false, false
	}
	if m := waClock.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		min, _ := strconv.Atoi(m[2])
		switch ap := strings.ToLower(strings.ReplaceAll(m[3], ".", "")); ap {
		case "pm":
			if h < 12 {
				h += 12
			}
		case "am":
			if h == 12 {
				h = 0
			}
		}
		if h > 23 || min > 59 {
			return time.Time{}, false, false
		}
		return time.Date(ref.Year(), ref.Month(), ref.Day(), h, min, 0, 0, loc), true, true
	}
	low := strings.ToLower(s)
	if low == "today" {
		return day(ref), false, true
	}
	if low == "yesterday" {
		return day(ref).AddDate(0, 0, -1), false, true
	}
	if wd, found := waWeekday[low]; found {
		back := (int(ref.Weekday()) - int(wd) + 7) % 7
		if back == 0 {
			back = 7
		}
		return day(ref).AddDate(0, 0, -back), false, true
	}
	if m := waDate.FindStringSubmatch(s); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		if y < 100 {
			y += 2000
		}
		// Day first or month first depends on the phone's region, and the page does not say. Take the reading that is
		// a real date and not in the future; when both are, the more recent one (a message is seen soon after it is sent).
		var best time.Time
		for _, c := range [][2]int{{a, b}, {b, a}} { // month/day, then day/month
			mo, d := c[0], c[1]
			if mo < 1 || mo > 12 || d < 1 || d > 31 {
				continue
			}
			cand := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, loc)
			if cand.Month() != time.Month(mo) || cand.After(ref.Add(36*time.Hour)) {
				continue
			}
			if best.IsZero() || cand.After(best) {
				best = cand
			}
		}
		if !best.IsZero() {
			return best, false, true
		}
	}
	return time.Time{}, false, false
}

// waLabel is the stamp shown on a line of the thread, the way Slack's are: "10 Nov 10:12", or "10 Nov" when only the
// day is known.
func waLabel(t time.Time, hasTime bool) string {
	if hasTime {
		return t.Format("2 Jan 15:04")
	}
	return t.Format("2 Jan")
}

// waIconWord matches the names of WhatsApp's own icons ("wds-ic-read", "ic-push-pin", "msg-dblcheck", "status-check"): they
// are inside the row but are not words anyone wrote, and used to end up in the text of a line. Only the names WhatsApp
// uses are matched, so ordinary hyphenated words ("status-quo", "ic-" in a ticket id) are left alone.
var waIconWord = regexp.MustCompile(`(?i)(?:^|\s)(?:wds-ic-[a-z0-9-]+|ic-(?:push-pin|pinned|muted|mute|check|dblcheck|schedule|time|read|delivered|forward|reply|camera|image|video|audio|ptt|document|sticker|gif|location|contact|poll)[a-z0-9-]*|(?:msg|status)-(?:check|dblcheck|time|read|delivered))(?:\s|$)`)

var waYouPrefix = regexp.MustCompile(`(?i)^you:\s+`)

// waCleanLine takes the markers that are not part of what was said out of a line read from the chat list: icon names,
// the time WhatsApp printed beside it when that got in front of the line, and your own "You:" (the line is yours when
// fromMe says so, not because of a word in it).
func waCleanLine(line, shownAt string) string {
	s := " " + line + " "
	for i := 0; i < 4; i++ { // adjacent icon names share a space, so each pass takes the next one
		n := waIconWord.ReplaceAllString(s, " ")
		if n == s {
			break
		}
		s = n
	}
	s = strings.Join(strings.Fields(s), " ")
	if shownAt = strings.TrimSpace(shownAt); shownAt != "" {
		for strings.HasPrefix(strings.ToLower(s), strings.ToLower(shownAt)+" ") {
			s = strings.TrimSpace(s[len(shownAt):])
		}
	}
	return waYouPrefix.ReplaceAllString(s, "")
}

var waLeadSender = regexp.MustCompile(`^[^:]{1,80}:\s+`)

// waSameLine is what makes two readings of the latest line the same line: lowercased, without the sender that is
// sometimes in front of it (the old reader left "Mamtha HDFC HR:" in the line, the new one keeps it in the sender). A
// change in this is a new message; a change only in how the line was read is not.
func waSameLine(line, shownAt string) string {
	s := waCleanLine(line, shownAt)
	s = waLeadSender.ReplaceAllString(s, "")
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// waDraftOrTyping: the chat list shows "typing..." and "Draft" in place of a line. Not messages.
func waDraftOrTyping(line string) bool {
	l := strings.ToLower(strings.TrimSpace(line))
	return strings.HasSuffix(l, "typing…") || strings.HasSuffix(l, "typing...") || strings.HasSuffix(l, "recording audio…") || strings.HasSuffix(l, "recording audio...")
}

// waDateOrder looks at the dates printed on a chat's open messages ("10:15 AM, 11/5/2026") to learn whether this phone
// writes month first or day first: a date whose first part is above 12 can only be a day. "" when it cannot be told.
func waDateOrder(msgs []WAMessage) string {
	for _, m := range msgs {
		i := strings.Index(m.When, ",")
		if i < 0 {
			continue
		}
		if d := waDate.FindStringSubmatch(strings.TrimSpace(m.When[i+1:])); d != nil {
			a, _ := strconv.Atoi(d[1])
			b, _ := strconv.Atoi(d[2])
			if a > 12 {
				return "dmy"
			}
			if b > 12 {
				return "mdy"
			}
		}
	}
	return ""
}

// waResolveOrdered is waResolve with the date order a chat has shown (when it has).
func waResolveOrdered(shown string, ref time.Time, order string) (time.Time, bool, bool) {
	if order != "" {
		if i := strings.Index(shown, ","); i > 0 {
			if d := waDate.FindStringSubmatch(strings.TrimSpace(shown[i+1:])); d != nil {
				a, _ := strconv.Atoi(d[1])
				b, _ := strconv.Atoi(d[2])
				y, _ := strconv.Atoi(d[3])
				if y < 100 {
					y += 2000
				}
				mo, day := a, b
				if order == "dmy" {
					mo, day = b, a
				}
				if mo >= 1 && mo <= 12 && day >= 1 && day <= 31 {
					clock, has, ok := waResolve(strings.TrimSpace(shown[:i]), ref)
					if ok && has {
						return time.Date(y, time.Month(mo), day, clock.Hour(), clock.Minute(), 0, 0, ref.Location()), true, true
					}
					return time.Date(y, time.Month(mo), day, 0, 0, 0, 0, ref.Location()), false, true
				}
			}
		}
	}
	return waResolve(shown, ref)
}

// Exported for the Inbox's thread (the same cleaning and dating as the store uses).
func WACleanLine(line, shownAt string) string  { return waCleanLine(line, shownAt) }
func WASameLine(line, shownAt string) string   { return waSameLine(line, shownAt) }
func WALabel(t time.Time, hasTime bool) string { return waLabel(t, hasTime) }

// waNow is the clock the times are worked out against (a variable so a test can fix it).
var waNow = time.Now

// waSameStamp: do two stamps mean the same moment? Both with a clock: within a minute. Either only a day: the same day.
// A stamp that cannot be read is taken as the same (nothing says otherwise).
func waSameStamp(aAt string, aHas int, b time.Time, bHas int) bool {
	a, err := time.Parse(time.RFC3339, aAt)
	if err != nil || b.IsZero() {
		return true
	}
	if aHas == 1 && bHas == 1 {
		d := a.Sub(b)
		if d < 0 {
			d = -d
		}
		return d <= time.Minute
	}
	// A day is the person's day: both stamps are stored in UTC, and 10:33 PM in India is already the next day in UTC, so comparing the
	// UTC dates called the same message two different days and it was kept twice.
	return a.In(time.Local).Format("2006-01-02") == b.In(time.Local).Format("2006-01-02")
}

// waSameShown: is the time WhatsApp prints beside a chat's latest line now (shownNow, as of ref) the same moment as the
// one printed before (shownBefore, as of the time it was seen, seenAt)? "10:15 AM" seen at 10:20 and "Yesterday" seen
// the next day are the same moment. A time that cannot be read on either side is taken as the same.
func waSameShown(shownBefore, seenAt, shownNow string, ref time.Time) bool {
	seen, err := time.Parse(time.RFC3339Nano, seenAt)
	if err != nil {
		return true
	}
	a, aHas, aOK := waResolve(shownBefore, seen.In(ref.Location()))
	b, bHas, bOK := waResolve(shownNow, ref)
	if !aOK || !bOK {
		return true
	}
	if aHas && bHas {
		return waSameStamp(a.UTC().Format(time.RFC3339), 1, b, 1)
	}
	return a.Format("2006-01-02") == b.Format("2006-01-02")
}
