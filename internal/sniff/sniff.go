package sniff

import "bytes"

// ContainerKind is a best-effort guess of the outer container.
type ContainerKind string

const (
	ContainerUnknown ContainerKind = "unknown"
	ContainerMP4     ContainerKind = "mp4"
	ContainerMKV     ContainerKind = "mkv"
	ContainerAVI     ContainerKind = "avi"
	ContainerASF     ContainerKind = "asf"
	ContainerFLV     ContainerKind = "flv"
	ContainerMPEGPS  ContainerKind = "mpegps"
	ContainerTS      ContainerKind = "ts"
)

// RawCodec is a best-effort guess of an Annex-B elementary stream codec.
type RawCodec string

const (
	RawUnknown RawCodec = "unknown"
	RawH264    RawCodec = "h264"
	RawHEVC    RawCodec = "hevc"
)

// ContainerResult describes a detected container.
type ContainerResult struct {
	Kind    ContainerKind
	Offset  int // for TS sync alignment when Kind == ts
	Details string
}

// RawResult describes a detected raw codec.
type RawResult struct {
	Codec        RawCodec
	FirstNALPos  int
	Details      string
	SawStartCode bool
}

// DetectContainer inspects the prefix bytes and tries to identify a common container format.
func DetectContainer(b []byte) ContainerResult {
	if len(b) >= 12 {
		// MP4 / QuickTime: [size][ftyp]
		if bytes.Equal(b[4:8], []byte("ftyp")) {
			return ContainerResult{Kind: ContainerMP4, Offset: 0, Details: "ftyp"}
		}
	}
	if len(b) >= 4 {
		// MKV/WebM EBML header: 1A 45 DF A3
		if b[0] == 0x1A && b[1] == 0x45 && b[2] == 0xDF && b[3] == 0xA3 {
			return ContainerResult{Kind: ContainerMKV, Offset: 0, Details: "ebml"}
		}
		// FLV: "FLV"
		if len(b) >= 3 && bytes.Equal(b[0:3], []byte("FLV")) {
			return ContainerResult{Kind: ContainerFLV, Offset: 0, Details: "flv"}
		}
		// MPEG Program Stream pack header: 00 00 01 BA
		if b[0] == 0x00 && b[1] == 0x00 && b[2] == 0x01 && b[3] == 0xBA {
			return ContainerResult{Kind: ContainerMPEGPS, Offset: 0, Details: "mpeg-ps"}
		}
		// RIFF (AVI): "RIFF....AVI "
		if bytes.Equal(b[0:4], []byte("RIFF")) && len(b) >= 12 {
			if bytes.Equal(b[8:12], []byte("AVI ")) || bytes.Equal(b[8:12], []byte("AVIX")) {
				return ContainerResult{Kind: ContainerAVI, Offset: 0, Details: "riff/avi"}
			}
		}
	}

	// ASF/WMV GUID: 30 26 B2 75 8E 66 CF 11 A6 D9 00 AA 00 62 CE 6C
	if len(b) >= 16 {
		asf := []byte{0x30, 0x26, 0xB2, 0x75, 0x8E, 0x66, 0xCF, 0x11, 0xA6, 0xD9, 0x00, 0xAA, 0x00, 0x62, 0xCE, 0x6C}
		if bytes.Equal(b[:16], asf) {
			return ContainerResult{Kind: ContainerASF, Offset: 0, Details: "asf"}
		}
	}

	// MPEG-TS: sync byte 0x47 every 188 bytes.
	maxCheck := len(b)
	if maxCheck > 188*6 {
		maxCheck = 188 * 6
	}
	for start := 0; start < 188 && (start+188*3) < maxCheck; start++ {
		if b[start] == 0x47 && b[start+188] == 0x47 && b[start+376] == 0x47 {
			return ContainerResult{Kind: ContainerTS, Offset: start, Details: "ts sync"}
		}
	}

	return ContainerResult{Kind: ContainerUnknown, Offset: 0, Details: ""}
}

// DetectAnnexBCodec looks for NAL start codes and attempts to classify H.264 vs HEVC.
func DetectAnnexBCodec(b []byte) RawResult {
	firstNAL := -1
	sawStart := false
	sawH264SPS := false
	sawHEVCParam := false

	// Need at least room for a start code + one NAL header byte.
	for i := 0; i+4 < len(b); i++ {
		startLen := 0
		if b[i] == 0x00 && b[i+1] == 0x00 && b[i+2] == 0x01 {
			startLen = 3
		} else if b[i] == 0x00 && b[i+1] == 0x00 && b[i+2] == 0x00 && b[i+3] == 0x01 {
			startLen = 4
		}
		if startLen == 0 {
			continue
		}
		sawStart = true
		if firstNAL < 0 {
			firstNAL = i
		}
		// Ensure we have a header byte after the start code.
		if i+startLen >= len(b) {
			break
		}
		hdr := b[i+startLen]

		// H.264 NAL unit type: low 5 bits.
		h264Type := hdr & 0x1F
		if h264Type == 7 { // SPS
			sawH264SPS = true
			break
		}

		// HEVC NAL unit type: bits 1..6 of first header byte.
		hevcType := (hdr >> 1) & 0x3F
		if hevcType == 32 || hevcType == 33 || hevcType == 34 { // VPS/SPS/PPS
			sawHEVCParam = true
			break
		}
	}

	if sawHEVCParam {
		return RawResult{Codec: RawHEVC, FirstNALPos: firstNAL, Details: "hevc vps/sps/pps", SawStartCode: sawStart}
	}
	if sawH264SPS {
		return RawResult{Codec: RawH264, FirstNALPos: firstNAL, Details: "h264 sps", SawStartCode: sawStart}
	}
	return RawResult{Codec: RawUnknown, FirstNALPos: firstNAL, Details: "", SawStartCode: sawStart}
}
