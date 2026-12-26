package store

import "testing"

func TestSessionTitle(t *testing.T) {
	cases := []struct {
		name     string
		messages string
		want     string
	}{
		{
			name:     "first user text",
			messages: `[{"role":"user","content":"  hello   world  "}]`,
			want:     "hello world",
		},
		{
			name:     "empty content falls back to the media filename",
			messages: `[{"role":"user","content":"","media":[{"filename":"clip.mp4","mime_type":"video/mp4","url":"uploads/1-clip.mp4"}]}]`,
			want:     "clip.mp4",
		},
		{
			name:     "empty filename falls back to media_id",
			messages: `[{"role":"user","content":"  ","media":[{"media_id":"media-7","mime_type":"image/png"}]}]`,
			want:     "media-7",
		},
		{
			name:     "text wins over media",
			messages: `[{"role":"user","content":"看这张图","media":[{"filename":"x.png"}]}]`,
			want:     "看这张图",
		},
		{
			name:     "old row without media unchanged",
			messages: `[{"role":"user","content":"old text"}]`,
			want:     "old text",
		},
		{
			name:     "assistant row is skipped",
			messages: `[{"role":"assistant","content":"hi"},{"role":"user","content":"question"}]`,
			want:     "question",
		},
		{
			name:     "empty media and content yields no title",
			messages: `[{"role":"user","content":"","media":[{"filename":"","media_id":""}]}]`,
			want:     "",
		},
		{
			name:     "malformed json yields no title",
			messages: `not json`,
			want:     "",
		},
		{
			name:     "long title is truncated on rune boundaries",
			messages: `[{"role":"user","content":"` + "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五" + `"}]`,
			want:     "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十…",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionTitle(tc.messages); got != tc.want {
				t.Fatalf("sessionTitle = %q, want %q", got, tc.want)
			}
		})
	}
}
