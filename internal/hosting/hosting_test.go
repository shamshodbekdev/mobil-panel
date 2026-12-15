package hosting

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shamshodbekdev/mobil-panel/internal/platform/auth"
)

const (
	me      = "11111111-1111-1111-1111-111111111111"
	someone = "22222222-2222-2222-2222-222222222222"
	mine    = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	theirs  = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	gone    = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	resold  = "dddddddd-dddd-dddd-dddd-dddddddddddd"
)

func fake(t *testing.T, hits *int32) *Client {
	accounts := map[string]Account{
		mine:   {ID: mine, UserID: me, PanelUser: "uxs1a2b3c", Status: "active", Domain: "site.uz"},
		theirs: {ID: theirs, UserID: someone, PanelUser: "uxs9z8y7x", Status: "active"},
		gone:   {ID: gone, UserID: me, PanelUser: "uxs000001", Status: "terminated"},
		resold: {ID: resold, UserID: me, PanelUser: "r1a2b3c4", Status: "active", Domain: "r1a2b3c4", IsReseller: true},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/api/v1/hosting/accounts" {
			items := []Account{}
			for _, a := range accounts {
				items = append(items, a)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "total": len(items)})
			return
		}
		id := r.URL.Path[len("/api/v1/hosting/accounts/"):]
		a, ok := accounts[id]
		if !ok {
			w.WriteHeader(404)
			return
		}
		// hosting-service lets staff read anyone's account: the panel must not
		_ = json.NewEncoder(w).Encode(a)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, time.Second, time.Minute)
}

var caller = &auth.Principal{UserID: me, Token: "tok", Staff: true}

func TestGetReturnsOnlyTheCallersLiveAccounts(t *testing.T) {
	var hits int32
	c := fake(t, &hits)
	ctx := context.Background()

	a, err := c.Get(ctx, caller, mine)
	if err != nil || a.PanelUser != "uxs1a2b3c" || !a.Active() {
		t.Fatalf("own account: %+v %v", a, err)
	}
	for _, id := range []string{theirs, gone, "not-a-uuid", "../../admin"} {
		if _, err := c.Get(ctx, caller, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: err = %v", id, err)
		}
	}
}

func TestGetIsCachedPerCaller(t *testing.T) {
	var hits int32
	c := fake(t, &hits)
	for i := 0; i < 5; i++ {
		if _, err := c.Get(context.Background(), caller, mine); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 1 {
		t.Fatalf("%d upstream calls", hits)
	}
	c.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	_, _ = c.Get(context.Background(), caller, mine)
	if hits != 2 {
		t.Fatalf("cache did not expire: %d calls", hits)
	}
}

func TestListFiltersOtherPeopleAndDeadAccounts(t *testing.T) {
	var hits int32
	list, err := fake(t, &hits).List(context.Background(), caller)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != mine {
		t.Fatalf("list = %+v", list)
	}
}

func TestUpstreamFailureIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	_, err := New(srv.URL, time.Second, time.Minute).Get(context.Background(), caller, mine)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestResellerAccountsAreNotPanelAccounts(t *testing.T) {
	var hits int32
	c := fake(t, &hits)
	if _, err := c.Get(context.Background(), caller, resold); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reseller account: %v", err)
	}
	list, _ := c.List(context.Background(), caller)
	for _, a := range list {
		if a.ID == resold {
			t.Fatal("reseller listed")
		}
	}
}
