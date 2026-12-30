package model

import (
	"strconv"
	"strings"
	"time"
)

// ChangeAuthor is what one author changed: the tracked insertions and
// deletions marked in the text, as Summary.TrackChanges counts them, so
// the counts of all authors add up to it. Author is "" when the document
// does not name one. First and Last are the earliest and latest dates of
// these changes, "" when no change has one.
type ChangeAuthor struct {
	Author     string `json:"author"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	First      string `json:"first,omitempty"`
	Last       string `json:"last,omitempty"`
}

// ChangeTally groups tracked changes by author, in the order the authors
// first appear.
type ChangeTally struct {
	Authors []ChangeAuthor
	index   map[string]int
}

// Add counts one tracked change. date is "" or a date as DateString writes
// it, which sorts as text.
func (t *ChangeTally) Add(author, date string, deleted bool) {
	i, ok := t.index[author]
	if !ok {
		if t.index == nil {
			t.index = map[string]int{}
		}
		i = len(t.Authors)
		t.index[author] = i
		t.Authors = append(t.Authors, ChangeAuthor{Author: author})
	}
	a := &t.Authors[i]
	if deleted {
		a.Deletions++
	} else {
		a.Insertions++
	}
	if date == "" {
		return
	}
	if a.First == "" || date < a.First {
		a.First = date
	}
	if date > a.Last {
		a.Last = date
	}
}

// DateString is the form of the dates in a Summary: RFC 3339 in UTC, to the
// second.
func DateString(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// filetimeEpoch is the Unix time of FILETIME 0 (1601-01-01) in 100 ns ticks.
const filetimeEpoch = -116444736000000000

// FiletimeDate is DateString of a Windows FILETIME, the form HWP and HWPX
// memos hold their time in. It is "" for 0 and for a time past year 9999.
func FiletimeDate(ticks uint64) string {
	const last = 2650467743999999999 // 9999-12-31T23:59:59.9999999Z
	if ticks == 0 || ticks > last {
		return ""
	}
	unix := int64(ticks) + filetimeEpoch
	return DateString(time.Unix(unix/1e7, unix%1e7*100))
}

// Filetime is the Windows FILETIME of t.
func Filetime(t time.Time) uint64 {
	return uint64(t.Unix()*1e7 + int64(t.Nanosecond())/100 - filetimeEpoch)
}

// MemoCommand returns the author and date in a memo's field command,
// "MEMO/<shape>/<number>/<FILETIME low>/<FILETIME high>/<author>/\;;". What
// the command does not have is "".
func MemoCommand(cmd string) (author, date string) {
	parts := strings.SplitN(cmd, "/", 6)
	if len(parts) < 6 || parts[0] != "MEMO" {
		return "", ""
	}
	low, err1 := strconv.ParseUint(parts[3], 10, 32)
	high, err2 := strconv.ParseUint(parts[4], 10, 32)
	if err1 == nil && err2 == nil {
		date = FiletimeDate(high<<32 | low)
	}
	author = parts[5]
	if i := strings.LastIndexByte(author, '/'); i >= 0 {
		author = author[:i]
	}
	return author, date
}
