package core

import (
	"testing"

	"github.com/dop251/goja"
)

// General-source episode label audit (2026-12-19): date-named variety
// episodes must not become fake episode numbers in the bundled JS
// presets either. kkys live labels include "第20260905期 回顾特辑";
// xykk live labels include "20260905回顾特辑" / "第20220101期".
func TestManifestPresetEpisodeLabelsRejectDates(t *testing.T) {
	kkys := goja.New()
	_, _ = kkys.RunString("var module = { exports: {} }; var host = {};")
	if _, err := kkys.RunString(kkysPresetScript); err != nil {
		t.Fatalf("load kkys preset: %v", err)
	}
	episodeNumberOf, ok := goja.AssertFunction(kkys.Get("episodeNumberOf"))
	if !ok {
		t.Fatal("kkys episodeNumberOf missing")
	}
	kkysCases := []struct {
		label string
		want  any // nil means JS null
	}{
		{"第20260905期 回顾特辑", nil},
		{"20260905回顾特辑", nil},
		{"第20220101期", nil},
		{"2026", nil},
		{"4K", nil},
		{"1080P", nil},
		{"第1期上", int64(1)},
		{"第12集", int64(12)},
		{"EP08", int64(8)},
		{"12", int64(12)},
	}
	for _, test := range kkysCases {
		got, err := episodeNumberOf(goja.Undefined(), kkys.ToValue(test.label))
		if err != nil {
			t.Fatalf("kkys episodeNumberOf(%q): %v", test.label, err)
		}
		if test.want == nil {
			if !goja.IsNull(got) && !goja.IsUndefined(got) {
				t.Fatalf("kkys episodeNumberOf(%q) = %v, want null", test.label, got)
			}
			continue
		}
		if got.ToInteger() != test.want.(int64) {
			t.Fatalf("kkys episodeNumberOf(%q) = %v, want %v", test.label, got, test.want)
		}
	}

	xykk := goja.New()
	_, _ = xykk.RunString("var module = { exports: {} }; var host = {};")
	if _, err := xykk.RunString(xykkPresetScript); err != nil {
		t.Fatalf("load xykk preset: %v", err)
	}
	labelEpisodeNumber, ok := goja.AssertFunction(xykk.Get("labelEpisodeNumber"))
	if !ok {
		t.Fatal("xykk labelEpisodeNumber missing")
	}
	xykkCases := []struct {
		label string
		want  int64
	}{
		{"第20220101期", 0},
		{"20260905回顾特辑", 0},
		{"20250104", 0},
		{"第1期上", 1},
		{"第12集", 12},
		{"12", 12},
	}
	for _, test := range xykkCases {
		got, err := labelEpisodeNumber(goja.Undefined(), xykk.ToValue(test.label))
		if err != nil {
			t.Fatalf("xykk labelEpisodeNumber(%q): %v", test.label, err)
		}
		if got.ToInteger() != test.want {
			t.Fatalf("xykk labelEpisodeNumber(%q) = %v, want %d", test.label, got, test.want)
		}
	}
	episodeTitle, ok := goja.AssertFunction(xykk.Get("episodeTitle"))
	if !ok {
		t.Fatal("xykk episodeTitle missing")
	}
	title, err := episodeTitle(goja.Undefined(),
		xykk.ToValue("第20220101期"), xykk.ToValue("1"), xykk.ToValue(10))
	if err != nil {
		t.Fatalf("xykk episodeTitle: %v", err)
	}
	if title.String() != "第20220101期" {
		t.Fatalf("xykk date title = %q, want raw label kept", title.String())
	}

	nunuyy := goja.New()
	_, _ = nunuyy.RunString("var module = { exports: {} }; var host = {};")
	if _, err := nunuyy.RunString(nunuyyPresetScript); err != nil {
		t.Fatalf("load nunuyy preset: %v", err)
	}
	nunuyyNumberOf, ok := goja.AssertFunction(nunuyy.Get("episodeNumberOf"))
	if !ok {
		t.Fatal("nunuyy episodeNumberOf missing")
	}
	nunuyyCases := []struct {
		label string
		want  any
	}{
		{"20260905", nil},
		{"20260905回顾特辑", nil},
		{"第20261010期上", nil},
		{"20261010第1期上", nil},
		{"2026", nil},
		{"正片", nil},
		{"英语版", nil},
		{"第12集", int64(12)},
		{"12", int64(12)},
	}
	for _, test := range nunuyyCases {
		got, err := nunuyyNumberOf(goja.Undefined(), nunuyy.ToValue(test.label))
		if err != nil {
			t.Fatalf("nunuyy episodeNumberOf(%q): %v", test.label, err)
		}
		if test.want == nil {
			if !goja.IsNull(got) && !goja.IsUndefined(got) {
				t.Fatalf("nunuyy episodeNumberOf(%q) = %v, want null", test.label, got)
			}
			continue
		}
		if got.ToInteger() != test.want.(int64) {
			t.Fatalf("nunuyy episodeNumberOf(%q) = %v, want %v", test.label, got, test.want)
		}
	}
}
