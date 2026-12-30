package media

// AUSplitter turns a byte stream of Annex-B NAL units into access units.
//
// RTSP sources hand us a continuous byte stream: ffmpeg writes start codes and
// NAL units as they arrive, with no framing at all. The recorder needs access
// units (one coded picture each), so this reassembles them. A new access unit
// starts at an access-unit delimiter, at a parameter set or SEI that follows
// coded data, or at a slice that says it is the first slice of a picture. All
// three signals are cheap to test and together they cover what cameras send
// (some include AUDs, some do not).
type AUSplitter struct {
	buf     []byte
	codec   Codec
	au      []byte
	haveVCL bool

	// The only NAL revisited on the next Feed is the trailing partial one.
	headerUS int64 // read containing its first header byte, if present
	auUS     int64 // first VCL header, or first NAL for a non-picture AU
}

// NewAUSplitter returns a splitter for the given codec. Pass CodecUnknown to
// let the first access unit be sniffed.
func NewAUSplitter(codec Codec) *AUSplitter {
	return &AUSplitter{codec: codec}
}

// Feed consumes bytes and returns every access unit completed by them. The
// returned slices are freshly allocated and own their memory.
func (s *AUSplitter) Feed(p []byte) [][]byte {
	var out [][]byte
	s.FeedAt(p, 0, func(au []byte, _ int64) { out = append(out, au) })
	return out
}

// FeedAt is Feed with a read timestamp in Unix microseconds. Each completed
// picture inherits the read of its first VCL header byte, even if a later
// read supplies the slice flag or the boundary. emit runs synchronously and
// owns the AU. Use one splitter per stream and do not mix Feed and FeedAt.
func (s *AUSplitter) FeedAt(p []byte, readUS int64, emit func([]byte, int64)) {
	oldLen := len(s.buf)
	s.buf = append(s.buf, p...)

	pos, scLen := startCodes(s.buf)
	for i := 0; i < len(pos); i++ {
		complete := i+1 < len(pos)
		end := len(s.buf)
		if complete {
			end = pos[i+1]
		}
		header := pos[i] + scLen[i]
		nal := s.buf[header:end]
		if len(nal) == 0 {
			if !complete {
				break
			}
			continue
		}
		if header >= oldLen {
			s.headerUS = readUS
		}
		if s.codec == CodecUnknown {
			s.codec = Sniff(s.buf[pos[i]:end])
		}
		typ := NALType(s.codec, nal[0])
		vcl := isVCL(s.codec, typ)
		// The boundary test only needs the NAL header, so it also runs for the
		// trailing partial NAL: a picture that starts there ends the previous
		// access unit even though its own bytes are still arriving.
		if len(s.au) > 0 && s.startsAU(typ, vcl, nal) {
			emit(s.au, s.auUS)
			s.au = nil
			s.haveVCL = false
		}
		if !complete {
			break
		}
		if len(s.au) == 0 || vcl && !s.haveVCL {
			s.auUS = s.headerUS
		}
		s.au = append(s.au, s.buf[pos[i]:end]...)
		if vcl {
			s.haveVCL = true
		}
	}

	// Keep the trailing partial NAL (or nothing) for the next call.
	if n := len(pos); n > 0 {
		s.buf = append(s.buf[:0], s.buf[pos[n-1]:]...)
	}
}

// Flush returns whatever has been buffered as a final access unit. Call it when
// the stream ends so the last picture is not lost.
func (s *AUSplitter) Flush() []byte {
	if len(s.buf) > 0 {
		s.au = append(s.au, s.buf...)
		s.buf = s.buf[:0]
	}
	au := s.au
	s.au = nil
	s.haveVCL = false
	s.headerUS, s.auUS = 0, 0
	return au
}

// startsAU reports whether the NAL about to be appended begins a new picture.
func (s *AUSplitter) startsAU(typ byte, vcl bool, nal []byte) bool {
	if s.codec == CodecH264 {
		switch typ {
		case 9: // access unit delimiter
			return true
		case 6, 7, 8: // SEI, SPS, PPS
			return s.haveVCL
		}
		if vcl && s.haveVCL {
			// first_mb_in_slice == 0 → ue(v) begins with a 1 bit.
			return len(nal) > 1 && nal[1]&0x80 != 0
		}
		return false
	}
	if s.codec == CodecH265 {
		switch typ {
		case 35: // access unit delimiter
			return true
		case 32, 33, 34, 39, 40: // VPS, SPS, PPS, SEI prefix/suffix
			return s.haveVCL
		}
		if vcl && s.haveVCL {
			// first_slice_segment_in_pic_flag is the first bit after the
			// two-byte NAL header.
			return len(nal) > 2 && nal[2]&0x80 != 0
		}
	}
	return false
}

func isVCL(codec Codec, typ byte) bool {
	switch codec {
	case CodecH264:
		return typ >= 1 && typ <= 5
	case CodecH265:
		return typ < 32
	}
	return false
}

// startCodes returns the offsets of every Annex-B start code in b and the
// length of each (3 or 4 bytes).
func startCodes(b []byte) ([]int, []int) {
	var pos, ln []int
	for i := 0; i+3 <= len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			pos = append(pos, i)
			ln = append(ln, 3)
			i += 3
			continue
		}
		if i+4 <= len(b) && b[i] == 0 && b[i+1] == 0 && b[i+2] == 0 && b[i+3] == 1 {
			pos = append(pos, i)
			ln = append(ln, 4)
			i += 4
			continue
		}
		i++
	}
	return pos, ln
}
