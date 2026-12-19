package assembly

import (
	"sort"

	"github.com/asimmons91/picolsp/internal/source"
)

// SourceMap wraps sorted contiguous segments mapping flat and origin offsets.
type SourceMap struct {
	Segments []Segment
	FlatLen  int
}

// SegmentAt returns the segment containing flat offset, or nil.
func (m *SourceMap) SegmentAt(offset int) *Segment {
	if m == nil || offset < 0 || offset >= m.FlatLen {
		return nil
	}
	i := sort.Search(len(m.Segments), func(i int) bool {
		return m.Segments[i].FlatEnd > offset
	})
	if i >= len(m.Segments) {
		return nil
	}
	seg := &m.Segments[i]
	if offset >= seg.FlatStart && offset < seg.FlatEnd {
		return seg
	}
	return nil
}

// FlatToOrigin maps a flat byte offset to an origin position. Synthetic
// segments and out-of-range offsets are not mapped.
func (m *SourceMap) FlatToOrigin(offset int) (OriginPos, bool) {
	seg := m.SegmentAt(offset)
	if seg == nil || seg.Kind == SegmentSynthetic {
		return OriginPos{}, false
	}
	return OriginPos{URI: seg.OriginURI, Offset: seg.OriginStart + (offset - seg.FlatStart)}, true
}

// OriginToFlat returns all flat offsets for an origin URI byte offset, sorted.
// Segment origin ranges include their end boundary.
func (m *SourceMap) OriginToFlat(uri string, offset int) []FlatPos {
	if m == nil {
		return nil
	}
	var out []FlatPos
	for _, seg := range m.Segments {
		if seg.Kind == SegmentSynthetic || seg.OriginURI != uri {
			continue
		}
		if offset >= seg.OriginStart && offset <= seg.OriginEnd {
			off := seg.FlatStart + (offset - seg.OriginStart)
			if off >= seg.FlatStart && off <= seg.FlatEnd {
				out = append(out, FlatPos{Offset: off})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	// Deduplicate boundary results.
	if len(out) > 1 {
		dst := out[:1]
		for _, p := range out[1:] {
			if p.Offset != dst[len(dst)-1].Offset {
				dst = append(dst, p)
			}
		}
		out = dst
	}
	return out
}

// SegmentsForOrigin returns a copy of segments with the given origin URI.
func (m *SourceMap) SegmentsForOrigin(uri string) []Segment {
	if m == nil {
		return nil
	}
	var out []Segment
	for _, seg := range m.Segments {
		if seg.Kind != SegmentSynthetic && seg.OriginURI == uri {
			out = append(out, seg)
		}
	}
	return out
}

// MapSpan maps a flat span to an origin URI and byte span.
func (m *SourceMap) MapSpan(flat source.Span) (string, source.Span, bool) {
	if m == nil || len(m.Segments) == 0 {
		return "", source.Span{}, false
	}
	if flat.End < flat.Start {
		flat.End = flat.Start
	}
	if flat.Start == flat.End {
		// Zero-width markers/diagnostics prefer a mapped segment at or
		// immediately surrounding the boundary.
		if pos, ok := m.mapZeroWidth(flat.Start); ok {
			return pos.URI, source.Span{Start: pos.Offset, End: pos.Offset}, true
		}
		return "", source.Span{}, false
	}
	if flat.Start < 0 {
		flat.Start = 0
	}
	if flat.End > m.FlatLen {
		flat.End = m.FlatLen
	}
	if flat.Start >= m.FlatLen {
		if pos, ok := m.mapZeroWidth(flat.Start); ok {
			return pos.URI, source.Span{Start: pos.Offset, End: pos.Offset}, true
		}
		return "", source.Span{}, false
	}
	startSeg := m.SegmentAt(flat.Start)
	if startSeg == nil || startSeg.Kind == SegmentSynthetic {
		// Find a nearby mapped segment if the span starts in synthetic bytes.
		pos, ok := m.mapRangeNear(flat)
		return pos.URI, pos.Span, ok
	}
	origin := OriginPos{URI: startSeg.OriginURI, Offset: startSeg.OriginStart + (flat.Start - startSeg.FlatStart)}
	endOff := origin.Offset
	if flat.End > flat.Start {
		if flat.End <= startSeg.FlatEnd {
			endOff = startSeg.OriginStart + (flat.End - startSeg.FlatStart)
		} else {
			endSeg := m.SegmentAt(flat.End - 1)
			if endSeg == nil || endSeg.Kind == SegmentSynthetic {
				// A span may include synthetic suffix/wrapper bytes after its last
				// mapped origin byte; map the end to the last mapped segment
				// overlapping the span when it is part of the same occurrence.
				endSeg = nil
				for i := len(m.Segments) - 1; i >= 0; i-- {
					seg := &m.Segments[i]
					if seg.FlatStart >= flat.End {
						continue
					}
					if seg.FlatEnd <= flat.Start {
						break
					}
					if seg.Kind != SegmentSynthetic {
						endSeg = seg
						break
					}
				}
			}
			if endSeg != nil && endSeg.Kind != SegmentSynthetic &&
				endSeg.OriginURI == startSeg.OriginURI && m.sameOriginSpan(startSeg, endSeg) {
				if flat.End <= endSeg.FlatEnd {
					endOff = endSeg.OriginStart + (flat.End - endSeg.FlatStart)
				} else {
					endOff = endSeg.OriginEnd
				}
			} else {
				// Span crosses synthetic bytes or another occurrence of the same
				// file; clamp to the end of the starting verbatim segment rather
				// than collapsing into a different occurrence.
				endOff = startSeg.OriginEnd
			}
		}
	}
	if endOff < origin.Offset {
		endOff = origin.Offset
	}
	return origin.URI, source.Span{Start: origin.Offset, End: endOff}, true
}

// sameOriginSpan reports whether segments between start and end all belong to
// the same origin URI occurrence with monotonically increasing origin ranges.
func (m *SourceMap) sameOriginSpan(start, end *Segment) bool {
	if start == nil || end == nil || start == end {
		return true
	}
	startIdx, endIdx := -1, -1
	for i := range m.Segments {
		seg := &m.Segments[i]
		if seg == start {
			startIdx = i
		}
		if seg == end {
			endIdx = i
		}
	}
	if startIdx < 0 || endIdx < startIdx {
		return false
	}
	prevEnd := -1
	for i := startIdx; i <= endIdx; i++ {
		seg := &m.Segments[i]
		if seg.Kind == SegmentSynthetic || seg.OriginURI != start.OriginURI {
			return false
		}
		if prevEnd >= 0 && seg.OriginStart < prevEnd {
			return false
		}
		prevEnd = seg.OriginEnd
	}
	return true
}

type mapRangeResult struct {
	URI  string
	Span source.Span
}

func (m *SourceMap) mapRangeNear(flat source.Span) (mapRangeResult, bool) {
	seg := m.nextNonSynthetic(flat.Start)
	if seg == nil {
		seg = m.prevNonSynthetic(flat.Start)
	}
	if seg == nil {
		return mapRangeResult{}, false
	}
	off := seg.OriginStart
	if flat.Start >= seg.FlatStart && flat.Start < seg.FlatEnd {
		off = seg.OriginStart + (flat.Start - seg.FlatStart)
	}
	return mapRangeResult{URI: seg.OriginURI, Span: source.Span{Start: off, End: off}}, true
}

func (m *SourceMap) mapZeroWidth(offset int) (OriginPos, bool) {
	if offset < 0 {
		offset = 0
	}
	if seg := m.SegmentAt(offset); seg != nil && seg.Kind != SegmentSynthetic {
		return OriginPos{URI: seg.OriginURI, Offset: seg.OriginStart + (offset - seg.FlatStart)}, true
	}
	if seg := m.nextNonSynthetic(offset); seg != nil {
		if offset <= seg.FlatStart {
			return OriginPos{URI: seg.OriginURI, Offset: seg.OriginStart}, true
		}
	}
	if seg := m.prevNonSynthetic(offset); seg != nil {
		if offset >= seg.FlatEnd {
			return OriginPos{URI: seg.OriginURI, Offset: seg.OriginEnd}, true
		}
	}
	return OriginPos{}, false
}

func (m *SourceMap) nextNonSynthetic(offset int) *Segment {
	for i := range m.Segments {
		seg := &m.Segments[i]
		if seg.FlatEnd <= offset && offset > seg.FlatStart {
			continue
		}
		if seg.FlatStart >= offset || (offset >= seg.FlatStart && offset < seg.FlatEnd) {
			if seg.Kind != SegmentSynthetic {
				return seg
			}
		}
	}
	return nil
}

func (m *SourceMap) prevNonSynthetic(offset int) *Segment {
	for i := len(m.Segments) - 1; i >= 0; i-- {
		seg := &m.Segments[i]
		if seg.FlatStart > offset {
			continue
		}
		if seg.Kind != SegmentSynthetic {
			return seg
		}
	}
	return nil
}
