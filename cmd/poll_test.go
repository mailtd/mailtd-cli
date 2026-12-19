package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mailtd/mailtd-cli/internal/client"
)

// Replies are consumed in order so extra baseline/history reads fail the test.
type pollReply struct {
	page   int
	rows   []string
	status int
	err    error
}

func pollTestTarget(t *testing.T, replies ...pollReply) pollerTarget {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() {
		http.DefaultTransport = old
		if len(replies) != 0 {
			t.Errorf("%d expected requests not made", len(replies))
		}
	})
	http.DefaultTransport = mcpTransport(func(r *http.Request) (*http.Response, error) {
		if len(replies) == 0 {
			t.Errorf("unexpected request: %s", r.URL)
			return nil, io.ErrUnexpectedEOF
		}
		reply := replies[0]
		replies = replies[1:]
		want := fmt.Sprintf("/api/accounts/local/messages?page=%d", reply.page)
		if r.Method != "GET" || r.URL.RequestURI() != want || r.Header.Get("Authorization") != "Bearer saved" || r.Header.Get("X-Tenant-Id") != "" {
			t.Errorf("unexpected mailbox request: %s %s", r.Method, r.URL)
		}
		if reply.err != nil {
			return nil, reply.err
		}
		status := reply.status
		body := `{"error":"denied"}`
		if status == 0 {
			status = http.StatusOK
			body = fmt.Sprintf(`{"page":%d,"messages":[%s]}`, reply.page, strings.Join(reply.rows, ","))
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return pollerTarget{accountPath: "/accounts/local", client: client.New("https://test.invalid/api", "saved")}
}

func pollMail(id string, second int) string {
	return fmt.Sprintf(`{"id":%q,"created_at":"2026-01-15T12:00:%02dZ","from":null,"sender":"sender@test"}`, id, second)
}

func TestPollBoundary(t *testing.T) {
	tied := make([]string, pollPageSize)
	for i := range tied {
		tied[i] = pollMail(fmt.Sprintf("old%d", i), 1)
	}
	tail := make([]string, pollPageSize)
	tail[0] = pollMail("last", 1)
	for i := 1; i < len(tail); i++ {
		tail[i] = pollMail(fmt.Sprintf("older%d", i), 0)
	}
	// The baseline stops inside a full second page. On the next scan a
	// previously unknown ID sorts after a known ID on the same second.
	target := pollTestTarget(t,
		pollReply{page: 1, rows: tied}, pollReply{page: 2, rows: tail},
		pollReply{page: 1, rows: tied}, pollReply{page: 2, rows: []string{tail[0], `{"id":"late","created_at":"2026-01-15T13:00:01+01:00"}`, tail[1]}},
		pollReply{page: 1, rows: []string{pollMail("late", 1), tied[9]}},
		pollReply{page: 1, rows: []string{tail[1]}},
		pollReply{page: 1, rows: []string{pollMail("new", 2), tied[0]}},
	)
	var cursor pollCursor
	for i, want := range []string{"", "late", "", "", "new"} {
		got, err := cursor.scan(t.Context(), target)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].ID != want) {
			t.Fatalf("scan %d: %+v", i, got)
		}
	}
	if len(cursor.ids) != 1 {
		t.Errorf("old IDs retained: %d", len(cursor.ids))
	}
}

func TestPollMultiPageRecovery(t *testing.T) {
	full := make([]string, pollPageSize)
	for i := range full {
		full[i] = pollMail(fmt.Sprint(32-i), 32-i)
	}
	target := pollTestTarget(t,
		pollReply{page: 1},
		pollReply{page: 1, rows: full}, pollReply{page: 2, status: 500},
		pollReply{page: 1, rows: full}, pollReply{page: 2, rows: []string{full[len(full)-1], pollMail("2", 2), pollMail("1", 1)}},
		pollReply{page: 1, rows: full},
	)
	var cursor pollCursor
	if got, err := cursor.scan(t.Context(), target); err != nil || len(got) != 0 {
		t.Fatalf("empty baseline: %v %v", got, err)
	}
	if got, err := cursor.scan(t.Context(), target); err == nil || len(got) != 0 || !cursor.latest.IsZero() {
		t.Fatal("partial page scan committed")
	}
	got, err := cursor.scan(t.Context(), target)
	if err != nil || len(got) != 32 {
		t.Fatalf("recovery: %d messages, %v", len(got), err)
	}
	for i, m := range got {
		if m.ID != fmt.Sprint(i+1) {
			t.Fatalf("message %d: %+v", i, m)
		}
	}
	data, err := json.Marshal(got[0])
	if err != nil || string(data) != `{"id":"1","from":"sender@test","subject":"","address":""}` {
		t.Errorf("stream shape changed: %s %v", data, err)
	}
	if got, err := cursor.scan(t.Context(), target); err != nil || len(got) != 0 {
		t.Fatalf("duplicate delivery: %v %v", got, err)
	}
}

func TestPollInvalidRowsAndCancellation(t *testing.T) {
	target := pollTestTarget(t, pollReply{page: 1, rows: []string{pollMail("old", 1)}},
		pollReply{page: 1, rows: []string{pollMail("new", 2), `{"id":"bad"}`}},
		pollReply{page: 1, rows: []string{pollMail("", 2)}},
		pollReply{page: 1, rows: []string{pollMail("new", 2)}},
	)
	var cursor pollCursor
	if _, err := cursor.scan(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := cursor.scan(t.Context(), target); err == nil {
			t.Fatal("accepted invalid message")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := cursor.scan(ctx, target); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got, err := cursor.scan(t.Context(), target); err != nil || len(got) != 1 || got[0].ID != "new" {
		t.Fatalf("recovery: %v %v", got, err)
	}
}

func TestPollTimeoutAndFatalError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		target := pollTestTarget(t, pollReply{page: 1}, pollReply{page: 1, err: context.DeadlineExceeded},
			pollReply{page: 1, rows: []string{pollMail("new", 2)}}, pollReply{page: 1, status: 401})
		messages := make(chan pollMessage, 1)
		err := runPoller(t.Context(), target, messages)
		var api *client.APIError
		if !errors.As(err, &api) || api.Status != 401 || len(messages) != 1 {
			t.Fatalf("messages=%d err=%v", len(messages), err)
		}
	})
}

func TestPollFailureLimitResetsAfterSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var replies []pollReply
		for _, failures := range []int{maxConsecutiveFail - 1, maxConsecutiveFail} {
			replies = append(replies, pollReply{page: 1})
			for range failures {
				replies = append(replies, pollReply{page: 1, status: 500})
			}
		}
		target := pollTestTarget(t, replies...)
		err := runPoller(t.Context(), target, make(chan pollMessage))
		var api *client.APIError
		if !errors.As(err, &api) || api.Status != 500 {
			t.Fatalf("lost final polling error: %v", err)
		}
	})
}

func TestPollCancelBlockedDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		target := pollTestTarget(t, pollReply{page: 1}, pollReply{page: 1, rows: []string{pollMail("new", 2)}})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- runPoller(ctx, target, make(chan pollMessage)) }()
		time.Sleep(pollInterval + time.Millisecond)
		synctest.Wait()
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestWatchHistory(t *testing.T) {
	var h watchHistory
	for i := 0; i < 3*watchHistoryLimit; i++ {
		h.add(pollMessage{ID: fmt.Sprint(i)}, false)
		if h.count > watchHistoryLimit || h.selected != 0 || h.at(0).ID != fmt.Sprint(i) {
			t.Fatalf("invalid history at %d", i)
		}
	}
	if h.count != watchHistoryLimit || h.at(h.count-1).ID != fmt.Sprint(2*watchHistoryLimit) {
		t.Error("unexpected retained history")
	}
	selected := h.at(h.selected)
	h.add(pollMessage{ID: "next"}, true)
	h.add(pollMessage{ID: "another"}, false)
	if h.at(h.selected) != selected {
		t.Error("selection moved")
	}
	h.selected = h.count - 1
	h.add(pollMessage{ID: "last"}, false)
	if h.selected != h.count-1 {
		t.Error("evicted selection out of range")
	}
}
