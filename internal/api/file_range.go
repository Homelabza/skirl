// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// planDownload decides, before anything is counted against the visitor's
// daily download volume, what a GET or HEAD of a file will carry, makes
// http.ServeContent send exactly that, and returns how many bytes of the
// file that is (SEC1 XSS1).
//
// Skirl serves the whole file or one range of it, never several:
//   - one satisfiable range (bytes=a-b, bytes=a- or bytes=-n) is rewritten
//     as bytes=<first>-<last>, so ServeContent reads it as Skirl counted it;
//   - anything else (several ranges, which ServeContent would send as a
//     multipart answer or, when they add up to more than the file, as the
//     whole file; a range past the end; one that does not parse) is
//     ignored, as RFC 9110 section 14.2 allows, and the whole file is sent
//     and counted;
//   - an If-Range is decided here as ServeContent would (no ETag is sent,
//     so only the file's own date matches) and then removed: when it does
//     not match, the whole file is sent and counted.
//
// A precondition (If-None-Match, If-Modified-Since, ...) can only make the
// answer smaller (304, 412), never larger than what was counted.
func planDownload(r *http.Request, size int64, modtime time.Time) int64 {
	h := r.Header
	spec := h.Get("Range")
	if spec == "" {
		h.Del("If-Range")
		return size
	}
	start, n, err := oneRange(spec, size)
	if ir := h.Get("If-Range"); err == nil && ir != "" && !ifRangeMatches(ir, modtime) {
		err = errors.New("If-Range does not match")
	}
	h.Del("If-Range")
	if err != nil {
		h.Del("Range")
		return size
	}
	h.Set("Range", "bytes="+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(start+n-1, 10))
	return n
}

// oneRange reads a Range header that asks for exactly one range of a file
// of size bytes and overlaps it: its first byte and its length (at least
// 1). The syntax is RFC 9110's byte-range-spec and suffix-range, as
// net/http reads them.
func oneRange(header string, size int64) (start, n int64, err error) {
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok {
		return 0, 0, errors.New("not a byte range")
	}
	if strings.Contains(spec, ",") {
		return 0, 0, errors.New("several ranges")
	}
	from, to, ok := strings.Cut(strings.Trim(spec, " \t"), "-")
	if !ok {
		return 0, 0, errors.New("no dash")
	}
	from, to = strings.Trim(from, " \t"), strings.Trim(to, " \t")
	if from == "" { // the last n bytes
		last, err := digits(to)
		if err != nil || last == 0 || size == 0 {
			return 0, 0, errors.New("unsatisfiable suffix")
		}
		n = min(last, size)
		return size - n, n, nil
	}
	start, err = digits(from)
	if err != nil || start >= size {
		return 0, 0, errors.New("starts past the end")
	}
	end := size - 1
	if to != "" {
		e, err := digits(to)
		if err != nil || e < start {
			return 0, 0, errors.New("ends before it starts")
		}
		end = min(e, end)
	}
	return start, end - start + 1, nil
}

// digits parses a non-negative decimal number with no sign or spaces.
func digits(s string) (int64, error) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, errors.New("not a number")
	}
	return strconv.ParseInt(s, 10, 64)
}

// ifRangeMatches is http.ServeContent's If-Range rule for an answer that
// has no ETag: an entity tag never matches, a date matches the file's
// modification time to the second.
func ifRangeMatches(ir string, modtime time.Time) bool {
	t, err := http.ParseTime(ir)
	return err == nil && !modtime.IsZero() && t.Unix() == modtime.Unix()
}

// countedBody lets an answer of a file carry no more bytes than were
// counted for it (planDownload): a safety net, should ServeContent ever
// send more than Skirl planned. Error answers are not limited.
type countedBody struct {
	http.ResponseWriter
	left    int64
	code    int
	trimmed bool
}

func (c *countedBody) WriteHeader(code int) {
	if c.code == 0 {
		c.code = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *countedBody) Write(p []byte) (int, error) {
	if c.code == 0 {
		c.code = http.StatusOK
	}
	if c.code != http.StatusOK && c.code != http.StatusPartialContent {
		return c.ResponseWriter.Write(p)
	}
	if int64(len(p)) > c.left {
		c.trimmed = true
		n, _ := c.ResponseWriter.Write(p[:c.left])
		c.left -= int64(n)
		return n, errors.New("more than was counted")
	}
	n, err := c.ResponseWriter.Write(p)
	c.left -= int64(n)
	return n, err
}

func (c *countedBody) Unwrap() http.ResponseWriter { return c.ResponseWriter }
