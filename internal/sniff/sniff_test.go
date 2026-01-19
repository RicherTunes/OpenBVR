package sniff

import "testing"

func TestDetectContainerMP4(t *testing.T) {
	b := make([]byte, 12)
	copy(b[4:8], []byte("ftyp"))
	r := DetectContainer(b)
	if r.Kind != ContainerMP4 {
		t.Fatalf("expected mp4, got %s", r.Kind)
	}
}

func TestDetectContainerMKV(t *testing.T) {
	b := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x01, 0x02}
	r := DetectContainer(b)
	if r.Kind != ContainerMKV {
		t.Fatalf("expected mkv, got %s", r.Kind)
	}
}

func TestDetectContainerTS(t *testing.T) {
	b := make([]byte, 188*4)
	b[0] = 0x47
	b[188] = 0x47
	b[376] = 0x47
	r := DetectContainer(b)
	if r.Kind != ContainerTS {
		t.Fatalf("expected ts, got %s", r.Kind)
	}
}

func TestDetectAnnexBH264(t *testing.T) {
	// 00 00 01 <hdr> where hdr has nal_type 7 => SPS
	b := []byte{0x00, 0x00, 0x01, 0x67, 0x11, 0x22, 0x33}
	r := DetectAnnexBCodec(b)
	if r.Codec != RawH264 {
		t.Fatalf("expected h264, got %s", r.Codec)
	}
}

func TestDetectAnnexBHEVC(t *testing.T) {
	// HEVC VPS type 32: (hdr >> 1) & 0x3F == 32
	// Choose hdr so hdr>>1 == 32 => hdr = 64 (0x40)
	b := []byte{0x00, 0x00, 0x01, 0x40, 0x01, 0x02}
	r := DetectAnnexBCodec(b)
	if r.Codec != RawHEVC {
		t.Fatalf("expected hevc, got %s", r.Codec)
	}
}
