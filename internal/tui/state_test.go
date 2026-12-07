package tui

import "testing"

func TestMergeEntriesKeepsNewerVersion(t *testing.T) {
	old := []Entry{{MangaID: "a", CurrentChapter: 9, Version: 3}}
	got := mergeEntries(old, []Entry{{MangaID: "a", CurrentChapter: 5, Version: 2}, {MangaID: "b", Version: 1}})
	if len(got) != 2 || got[0].CurrentChapter != 9 || got[1].MangaID != "b" {
		t.Fatalf("got %+v", got)
	}
}

func TestWebsocketURL(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:8080": "ws://127.0.0.1:8080/ws",
		"https://example.test/": "wss://example.test/ws",
	} {
		if got, err := websocketURL(in); err != nil || got != want {
			t.Errorf("%s: got %q, %v", in, got, err)
		}
	}
}
