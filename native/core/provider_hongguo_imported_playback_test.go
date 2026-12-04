package core

import "testing"

func TestHongguoImportedPublicChoice(t *testing.T) {
	a := providerMedia{URL: "https://example.test/a.mp4", Quality: 720}
	b := providerMedia{URL: "https://example.test/b.mp4", Quality: 1080, Referer: "https://hongguoduanju.com/"}
	approved := a
	approved.Variants = []providerMedia{a, b}
	selected, err := hongguoImportedPublicChoice(approved, b.URL)
	if err != nil || selected.URL != b.URL || selected.Quality != 1080 || selected.Referer != b.Referer || len(selected.Variants) != 0 {
		t.Fatal("approved selection not preserved")
	}
	if _, err = hongguoImportedPublicChoice(approved, "https://example.test/other.mp4"); err == nil {
		t.Fatal("unapproved URL accepted")
	}
}

func TestHongguoImportedPublicPlayResult(t *testing.T) {
	approved := providerMedia{
		URL: "https://example.test/approved.mp4", Quality: 1080,
		Referer: "https://hongguoduanju.com/", StandardHTTP: true, fullEpisodeUnverified: true,
	}
	raw := []byte(`{"parse":0,"url":"https://example.test/approved.mp4","header":{"Referer":"https://other.example.test/"}}`)
	got, err := hongguoImportedPublicPlayResult(raw, approved)
	if err != nil || got.URL != approved.URL || got.Referer != approved.Referer ||
		got.Quality != 1080 || !got.StandardHTTP || !got.fullEpisodeUnverified {
		t.Fatalf("native-approved single route attributes not preserved: %v", err)
	}
	for _, bad := range []string{
		`{"parse":1,"url":"https://example.test/approved.mp4"}`,
		`{"url":"https://example.test/approved.mp4"}`,
		`{"parse":null,"url":"https://example.test/approved.mp4"}`,
		`{"parse":0,"url":"https://example.test/approved.mp4","error":"MISSING_EPISODE"}`,
		`{"parse":0,"url":"https://example.test/other.mp4"}`,
		`{"parse":0,"url":""}`,
	} {
		if _, err := hongguoImportedPublicPlayResult([]byte(bad), approved); err == nil {
			t.Fatal("invalid or unapproved playback result accepted")
		}
	}
	approved.CENCKey = []byte{1}
	if _, err := hongguoImportedPublicPlayResult(raw, approved); err == nil {
		t.Fatal("protected media accepted")
	}
}
