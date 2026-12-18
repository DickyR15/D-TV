package core

import (
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Conservative in-stream ad stripping for VOD HLS media playlists.
//
// Sampled evidence behind the thresholds (2026-12-18): one source inserts
// 6-9 blocks of 17.6s each from a different host/directory (105-159s
// total); another inserts 4 blocks of ~28s (~112s), while a different line
// of the same source carries a discontinuity every ~15s (425 total) that
// are all programme content; a third inserts head/mid/tail blocks totalling
// 86s from the same host as the programme.
//
// Rules: only VOD (ENDLIST present), each removed block is 5-40s, carries
// at least two independent ad signals, and the total removed duration is
// at most 5% of the playlist. Anything ambiguous fails open: the original
// playlist is returned unchanged so playback is never put at risk. A whole
// pre-roll served as its own playlist is never touched (master playlists
// and non-VOD playlists pass through).

const (
	adStripMinBlockSeconds    = 5.0
	adStripMaxBlockSeconds    = 40.0
	adStripMaxTotalFraction   = 0.05
	adStripMaxDiscontinuities = 24
)

var adStripKeywordPattern = regexp.MustCompile(`(?i)(^|[/_.\-])(ad|ads|advert|advertisement|commercial|promo|preroll|pre-roll|midroll|mid-roll|postroll|post-roll)([/_.\-]|$)`)

type adStripSegment struct {
	extinfLine int
	uriLine    int
	duration   float64
	title      string
	host       string
	directory  string // host + parent directory of the segment path
	uriPath    string
}

type adStripBlock struct {
	segments  []adStripSegment
	duration  float64
	otherTags bool // tag lines other than EXTINF/DISCONTINUITY inside the block
	startLine int  // first line belonging to the block (segment area)
	endLine   int  // last line belonging to the block, inclusive
}

// stripHLSAds returns the playlist with qualifying ad blocks removed, the
// number of blocks removed and their total duration in seconds. When no
// block qualifies (or any safety check fails) it returns the input body
// unchanged with zero counts.
func stripHLSAds(body, base string) (string, int, float64) {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(strings.TrimPrefix(lines[0], "\ufeff")) != "#EXTM3U" {
		return body, 0, 0
	}
	baseURL, err := url.Parse(base)
	if err != nil || baseURL.Host == "" {
		return body, 0, 0
	}

	endList := false
	discontinuities := 0
	keyTags := map[string]bool{}
	mediaSequence := -1
	discontinuitySequenceLine := -1
	discontinuitySequence := 0

	type pendingSegment struct {
		extinfLine int
		duration   float64
		title      string
	}
	var pending *pendingSegment
	var blocks []*adStripBlock
	current := &adStripBlock{startLine: -1, endLine: -1}
	blocks = append(blocks, current)
	totalDuration := 0.0
	segmentCount := 0

	for index, raw := range lines {
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"),
			strings.HasPrefix(line, "#EXT-X-I-FRAME-STREAM-INF:"),
			strings.HasPrefix(line, "#EXT-X-MAP:"),
			strings.HasPrefix(line, "#EXT-X-BYTERANGE:"),
			strings.HasPrefix(line, "#EXT-X-PART:"),
			strings.HasPrefix(line, "#EXT-X-PART-INF:"),
			strings.HasPrefix(line, "#EXT-X-PRELOAD-HINT:"),
			strings.HasPrefix(line, "#EXT-X-PROGRAM-DATE-TIME:"),
			strings.HasPrefix(line, "#EXT-X-DATERANGE:"),
			strings.HasPrefix(line, "#EXT-X-DEFINE:"):
			// Master playlists, fMP4 init segments, byte ranges, LL-HLS
			// parts, wall-clock/SCTE timelines and variable substitution
			// all make segment removal risky. Fail open.
			return body, 0, 0
		case line == "#EXT-X-ENDLIST":
			endList = true
		case strings.HasPrefix(line, "#EXT-X-PLAYLIST-TYPE:"):
			if !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-PLAYLIST-TYPE:")), "VOD") {
				return body, 0, 0
			}
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			value, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:")))
			if convErr != nil || value != 0 {
				return body, 0, 0
			}
			mediaSequence = value
		case strings.HasPrefix(line, "#EXT-X-DISCONTINUITY-SEQUENCE:"):
			value, convErr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-DISCONTINUITY-SEQUENCE:")))
			if convErr != nil || value < 0 {
				return body, 0, 0
			}
			discontinuitySequenceLine = index
			discontinuitySequence = value
		case line == "#EXT-X-DISCONTINUITY":
			if pending != nil {
				return body, 0, 0
			}
			discontinuities++
			current = &adStripBlock{startLine: -1, endLine: -1}
			blocks = append(blocks, current)
		case strings.HasPrefix(line, "#EXT-X-KEY:") || strings.HasPrefix(line, "#EXT-X-SESSION-KEY:"):
			attrs := line[strings.Index(line, ":")+1:]
			method := adStripAttr(attrs, "METHOD")
			if method == "" {
				return body, 0, 0
			}
			if !strings.EqualFold(method, "NONE") {
				// Only AES-128 with an explicit IV survives segment
				// removal: without an IV the IV is derived from the
				// media sequence number, which removal would shift.
				if !strings.EqualFold(method, "AES-128") || adStripAttr(attrs, "IV") == "" {
					return body, 0, 0
				}
			}
			keyTags[line] = true
			if len(keyTags) > 1 {
				// Key rotation: a removed block might carry the key the
				// following programme segments need.
				return body, 0, 0
			}
			if len(current.segments) > 0 {
				current.otherTags = true
			}
		case strings.HasPrefix(line, "#EXTINF:"):
			if pending != nil {
				return body, 0, 0
			}
			rest := strings.TrimPrefix(line, "#EXTINF:")
			value, title, _ := strings.Cut(rest, ",")
			duration, convErr := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if convErr != nil || duration <= 0 {
				return body, 0, 0
			}
			pending = &pendingSegment{extinfLine: index, duration: duration, title: title}
		case strings.HasPrefix(line, "#"):
			if pending != nil {
				// A tag between EXTINF and its URI (other than the ones
				// already rejected above) is not modelled; fail open.
				return body, 0, 0
			}
			if len(current.segments) > 0 {
				current.otherTags = true
			}
		default:
			if pending == nil {
				return body, 0, 0
			}
			reference, parseErr := url.Parse(line)
			if parseErr != nil {
				return body, 0, 0
			}
			resolved := baseURL.ResolveReference(reference)
			if resolved.Host == "" {
				return body, 0, 0
			}
			segment := adStripSegment{
				extinfLine: pending.extinfLine,
				uriLine:    index,
				duration:   pending.duration,
				title:      pending.title,
				host:       strings.ToLower(resolved.Host),
				directory:  strings.ToLower(resolved.Host) + path.Dir(resolved.EscapedPath()),
				uriPath:    resolved.EscapedPath(),
			}
			if current.startLine < 0 {
				current.startLine = pending.extinfLine
			}
			current.endLine = index
			current.segments = append(current.segments, segment)
			current.duration += segment.duration
			totalDuration += segment.duration
			segmentCount++
			pending = nil
		}
	}
	_ = mediaSequence
	if !endList || pending != nil || segmentCount < 3 || totalDuration <= 0 {
		// Live (or otherwise not provably VOD) playlists pass through.
		return body, 0, 0
	}
	// Dense discontinuities mean the discontinuities are programme
	// structure (e.g. one every ~15s, hundreds in total), not ad seams.
	if discontinuities > adStripMaxDiscontinuities ||
		float64(discontinuities) > totalDuration/60.0 {
		return body, 0, 0
	}
	// Drop empty blocks (leading/trailing/consecutive discontinuities).
	nonEmpty := blocks[:0]
	for _, block := range blocks {
		if len(block.segments) > 0 {
			nonEmpty = append(nonEmpty, block)
		}
	}
	blocks = nonEmpty
	if len(blocks) < 2 {
		return body, 0, 0
	}

	// Dominant programme host/directory by duration, and the median
	// segment duration of long (programme) blocks.
	hostDuration := map[string]float64{}
	directoryDuration := map[string]float64{}
	var programmeSegmentDurations []float64
	for _, block := range blocks {
		for _, segment := range block.segments {
			hostDuration[segment.host] += segment.duration
			directoryDuration[segment.directory] += segment.duration
			if block.duration > adStripMaxBlockSeconds {
				programmeSegmentDurations = append(programmeSegmentDurations, segment.duration)
			}
		}
	}
	dominantHost, dominantHostDuration := adStripDominant(hostDuration)
	dominantDirectory, dominantDirectoryDuration := adStripDominant(directoryDuration)
	// The host signal is only meaningful when one host clearly carries
	// the programme.
	hostSignalUsable := dominantHostDuration >= totalDuration*0.5
	directorySignalUsable := dominantDirectoryDuration >= totalDuration*0.5
	medianProgrammeSegment := adStripMedian(programmeSegmentDurations)

	var candidates []*adStripBlock
	candidateDuration := 0.0
	for _, block := range blocks {
		if block.otherTags || block.duration < adStripMinBlockSeconds ||
			block.duration > adStripMaxBlockSeconds {
			continue
		}
		signals := 0
		strongSignals := 0
		// Signal 1: discontinuity seam. Every block here is separated
		// from its neighbours by a discontinuity by construction.
		signals++
		// Signal 2: every segment comes from a host other than the
		// programme's dominant host.
		if hostSignalUsable && adStripAllSegments(block, func(s adStripSegment) bool {
			return s.host != dominantHost
		}) {
			signals++
			strongSignals++
		}
		// Signal 3: every segment lives in a different directory than
		// the programme's dominant directory (covers same-host inserts).
		if directorySignalUsable && adStripAllSegments(block, func(s adStripSegment) bool {
			return s.directory != dominantDirectory
		}) {
			signals++
			strongSignals++
		}
		// Signal 4: ad keyword in a segment path or EXTINF title.
		if adStripAnySegment(block, func(s adStripSegment) bool {
			return adStripKeywordPattern.MatchString(s.uriPath) ||
				strings.Contains(s.title, "廣告") ||
				adStripKeywordPattern.MatchString(s.title)
		}) {
			signals++
			strongSignals++
		}
		// Signal 5: segment-duration pattern unlike the programme
		// (e.g. one 17.6s/28s segment where programme segments are ~6s).
		if medianProgrammeSegment > 0 {
			average := block.duration / float64(len(block.segments))
			if average >= medianProgrammeSegment*1.8 || average <= medianProgrammeSegment*0.45 {
				signals++
				strongSignals++
			}
		}
		// Signal 6: another short block of (nearly) the same duration
		// from the same host — repeated identical inserts.
		for _, other := range blocks {
			if other == block || other.duration < adStripMinBlockSeconds ||
				other.duration > adStripMaxBlockSeconds {
				continue
			}
			if diff := other.duration - block.duration; diff < -0.15 || diff > 0.15 {
				continue
			}
			if len(other.segments) > 0 && len(block.segments) > 0 &&
				other.segments[0].host == block.segments[0].host {
				signals++
				break
			}
		}
		// Discontinuity seams and repeated durations are weak evidence on
		// their own (opening/ending themes share both); at least one
		// strong signal (host, directory, keyword, duration pattern)
		// must also be present.
		if signals >= 2 && strongSignals >= 1 {
			candidates = append(candidates, block)
			candidateDuration += block.duration
		}
	}
	if len(candidates) == 0 || candidateDuration > totalDuration*adStripMaxTotalFraction {
		return body, 0, 0
	}
	if totalDuration-candidateDuration < 60 {
		return body, 0, 0
	}

	remove := make([]bool, len(lines))
	for _, block := range candidates {
		for lineIndex := block.startLine; lineIndex <= block.endLine; lineIndex++ {
			remove[lineIndex] = true
		}
	}
	// Collapse discontinuity runs left behind by removed blocks, and drop
	// discontinuities that end up before the first or after the last
	// remaining segment. Track how many discontinuities disappear before
	// the new first segment so DISCONTINUITY-SEQUENCE stays truthful.
	firstKeptSegmentLine := -1
	lastKeptSegmentLine := -1
	for _, block := range blocks {
		isCandidate := false
		for _, candidate := range candidates {
			if candidate == block {
				isCandidate = true
				break
			}
		}
		if isCandidate {
			continue
		}
		for _, segment := range block.segments {
			if firstKeptSegmentLine < 0 {
				firstKeptSegmentLine = segment.uriLine
			}
			lastKeptSegmentLine = segment.uriLine
		}
	}
	removedLeadingDiscontinuities := 0
	previousKeptWasDiscontinuity := false
	for index, raw := range lines {
		if remove[index] {
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "#EXT-X-DISCONTINUITY" {
			if index < firstKeptSegmentLine {
				remove[index] = true
				removedLeadingDiscontinuities++
				continue
			}
			if index > lastKeptSegmentLine || previousKeptWasDiscontinuity {
				remove[index] = true
				continue
			}
			previousKeptWasDiscontinuity = true
			continue
		}
		if line != "" && !strings.HasPrefix(line, "#") {
			previousKeptWasDiscontinuity = false
		}
	}

	output := make([]string, 0, len(lines))
	for index, raw := range lines {
		if remove[index] {
			continue
		}
		if index == discontinuitySequenceLine && removedLeadingDiscontinuities > 0 {
			raw = "#EXT-X-DISCONTINUITY-SEQUENCE:" +
				strconv.Itoa(discontinuitySequence+removedLeadingDiscontinuities)
		}
		output = append(output, raw)
	}
	return strings.Join(output, "\n"), len(candidates), candidateDuration
}

func adStripAttr(attrs, name string) string {
	for _, part := range strings.Split(attrs, ",") {
		key, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if found && strings.EqualFold(strings.TrimSpace(key), name) {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}

func adStripDominant(durations map[string]float64) (string, float64) {
	best, bestDuration := "", 0.0
	for key, duration := range durations {
		if duration > bestDuration {
			best, bestDuration = key, duration
		}
	}
	return best, bestDuration
}

func adStripMedian(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64{}, values...)
	sort.Float64s(sorted)
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / 2
}

func adStripAllSegments(block *adStripBlock, match func(adStripSegment) bool) bool {
	if len(block.segments) == 0 {
		return false
	}
	for _, segment := range block.segments {
		if !match(segment) {
			return false
		}
	}
	return true
}

func adStripAnySegment(block *adStripBlock, match func(adStripSegment) bool) bool {
	for _, segment := range block.segments {
		if match(segment) {
			return true
		}
	}
	return false
}
