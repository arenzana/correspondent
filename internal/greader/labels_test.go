package greader

import (
	"context"
	"net/url"
	"strconv"
	"testing"
)

func TestStreamAndItCombine(t *testing.T) {
	c, st, ids := setup(t)
	login(t, c)
	uid, _ := st.UserIDByName(context.Background(), "reader")
	st.SetState(context.Background(), uid, "star", ids[:2])
	st.SetState(context.Background(), uid, "read", ids[1:4]) // only ids[1] is both
	for _, q := range []url.Values{
		{"s": {stateStar}, "it": {stateRead}},
		{"s": {stateRead}, "it": {stateStar}},
		{"s": {stateStar}, "xt": {stateUnread}},
	} {
		var got idRefs
		c.json("GET", "/reader/api/0/stream/items/ids", q, &got)
		if len(got.ItemRefs) != 1 || got.ItemRefs[0].ID != strconv.FormatInt(ids[1], 10) {
			t.Errorf("%v: %+v", q, got.ItemRefs)
		}
	}
	var got idRefs
	c.json("GET", "/reader/api/0/stream/items/ids", url.Values{"s": {stateStar}, "it": {stateUnread}}, &got)
	if len(got.ItemRefs) != 1 || got.ItemRefs[0].ID != strconv.FormatInt(ids[0], 10) {
		t.Errorf("starred and unread: %+v", got.ItemRefs)
	}
}

func TestRenameAndDeleteLabels(t *testing.T) {
	c, st, _ := setup(t)
	tok := login(t, c)
	ctx := context.Background()
	uid, _ := st.UserIDByName(ctx, "reader")
	st.EnsureFolder(ctx, uid, "Other")
	other, _ := st.CreateUser(ctx, "someone", "password-123")
	st.EnsureFolder(ctx, other, "Theirs")
	post := func(path string, form url.Values) int {
		form.Set("T", tok)
		code, _ := c.do("POST", "/reader/api/0/"+path, form)
		return code
	}
	names := func(uid int64) (out []string) {
		fs, _ := st.Folders(ctx, uid)
		for _, f := range fs {
			out = append(out, f.Name)
		}
		return out
	}
	if code, _ := c.do("POST", "/reader/api/0/disable-tag", url.Values{"s": {labelPrefix + "Other"}}); code != 401 {
		t.Errorf("without T: %d", code)
	}
	for form, want := range map[*url.Values]int{
		{"s": {labelPrefix + "Tech & Co/Ops"}, "dest": {labelPrefix + "Other"}}: 400, // taken
		{"s": {labelPrefix + "Tech & Co/Ops"}, "dest": {labelPrefix}}:           400,
		{"s": {labelPrefix + "Theirs"}, "dest": {labelPrefix + "Mine"}}:         404,
	} {
		if code := post("rename-tag", *form); code != want {
			t.Errorf("rename %v: %d, want %d", *form, code, want)
		}
	}
	if code := post("rename-tag", url.Values{"s": {"user/reader/label/Tech & Co/Ops"}, "dest": {"user/reader/label/Ops"}}); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	if code := post("disable-tag", url.Values{"s": {labelPrefix + "Theirs"}}); code != 404 || len(names(other)) != 1 {
		t.Errorf("another reader's folder: %d", code)
	}
	if got := names(uid); len(got) != 2 || got[0] != "Ops" {
		t.Fatalf("folders %q", got)
	}
	if code := post("disable-tag", url.Values{"s": {labelPrefix + "Ops"}}); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	feeds, _ := st.Feeds(ctx, uid)
	if got := names(uid); len(got) != 1 || len(feeds) != 1 || feeds[0].FolderID != nil || feeds[0].Total != 5 {
		t.Errorf("folders %q, feeds %+v", got, feeds)
	}
}
