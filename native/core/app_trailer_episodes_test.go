package core

import "testing"

func TestFilmSourceTrailersRemoved(t *testing.T) {
	chapters := []Chapter{
		{Title: "預告片"},
		{Title: "正片"},
		{Title: "Trailer"},
		{Title: "第2集"},
	}
	for _, source := range []string{sourceMaple, sourceGimyAI, sourceKKYS, sourceXYKK, sourceDuoduo, sourceIkanBot, sourceHanxiaoquan, sourceFourKVM, sourcePPNix, sourceNunuyy} {
		got := filmSourceTrailersRemoved(source, append([]Chapter(nil), chapters...))
		if len(got) != 2 || got[0].Title != "正片" || got[1].Title != "第2集" {
			t.Fatalf("%s: got %+v", source, got)
		}
	}
	// Non-film sources untouched.
	if got := filmSourceTrailersRemoved(sourceJable, append([]Chapter(nil), chapters...)); len(got) != 4 {
		t.Fatalf("jable changed: %+v", got)
	}
}
