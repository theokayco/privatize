package privatize

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Error is every error the API (or this library) reports, built from RFC 9457 problem details.
type Error struct {
	// Status is the HTTP status, or 0 when no answer came back (network, timeout) or the library caught it before
	// sending.
	Status int
	// Code is stable and machine-readable: "invalid_key", "rate_limited", "insufficient_credit", …
	Code   string
	Title  string
	Detail string
	// RequestID is the Privatize-Request-Id: quote it when you write to us.
	RequestID string
	// DocURL is the problem's type: a link to this error's documentation.
	DocURL string
	Param  string
	// RetryAfter is how long the API asked you to wait, if it said.
	RetryAfter time.Duration
	Header     http.Header
	Raw        []byte
	// Err is the underlying error for network failures and timeouts.
	Err error
}

func (e *Error) Error() string {
	msg := e.Title
	if e.Detail != "" {
		msg += " " + e.Detail
	}
	tail := []string{}
	if e.Code != "" {
		tail = append(tail, e.Code)
	}
	if e.RequestID != "" {
		tail = append(tail, "request "+e.RequestID)
	}
	if len(tail) > 0 {
		msg += " [" + strings.Join(tail, ", ") + "]"
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

// IsRateLimited: too many requests (also the daily test-key and CLI fair-use limits). Wait RetryAfter.
func (e *Error) IsRateLimited() bool {
	return e.Status == 429 || e.Code == "rate_limited" || e.Code == "test_limit" || e.Code == "fair_use"
}

// IsInsufficientCredit: the free allowance is used up and there's no credit left, or the spend cap was reached.
func (e *Error) IsInsufficientCredit() bool {
	return e.Code == "insufficient_credit" || e.Code == "spend_cap_reached"
}

// IsInvalidKey: the key is missing, unknown, mistyped or revoked.
func (e *Error) IsInvalidKey() bool { return e.Code == "invalid_key" || e.Code == "missing_key" }

// IsRateLimited reports whether err is a *Error for too many requests.
func IsRateLimited(err error) bool { var e *Error; return errors.As(err, &e) && e.IsRateLimited() }

// IsInsufficientCredit reports whether err is a *Error for no credit left (or a reached spend cap).
func IsInsufficientCredit(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.IsInsufficientCredit()
}

// IsInvalidKey reports whether err is a *Error for a missing, unknown or revoked key.
func IsInvalidKey(err error) bool { var e *Error; return errors.As(err, &e) && e.IsInvalidKey() }

// ErrorFromResponse builds an *Error from a failed response's status, body and headers.
func ErrorFromResponse(status int, body []byte, header http.Header) *Error {
	var p Problem
	_ = json.Unmarshal(body, &p)
	e := &Error{Status: status, Code: p.Code, Title: p.Title, Detail: p.Detail, RequestID: p.RequestID, DocURL: p.Type,
		Param: p.Param, Header: header, Raw: body}
	if e.Code == "" {
		e.Code = fmt.Sprintf("http_%d", status)
	}
	if e.Title == "" {
		e.Title = fmt.Sprintf("The API answered with HTTP %d.", status)
	}
	if e.RequestID == "" && header != nil {
		e.RequestID = header.Get("Privatize-Request-Id")
	}
	if d, ok := retryAfter(header, p); ok {
		e.RetryAfter = d
	}
	return e
}

func localError(code, title, param string) *Error {
	return &Error{Code: code, Title: title, Param: param}
}

// retryAfter reads the Retry-After header (seconds or an HTTP date), then retry_after in the problem body.
func retryAfter(h http.Header, p Problem) (time.Duration, bool) {
	if h != nil {
		if v := h.Get("Retry-After"); v != "" {
			if secs, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				return max(0, time.Duration(secs*float64(time.Second))), true
			}
			if t, err := http.ParseTime(v); err == nil {
				return max(0, time.Until(t)), true
			}
		}
	}
	if p.RetryAfter != nil {
		return max(0, time.Duration(*p.RetryAfter*float64(time.Second))), true
	}
	return 0, false
}
