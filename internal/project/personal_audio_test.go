package project

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestPersonalAudioFilePlan(t *testing.T) {
	a := personalAudio{Commit: newID(), Revision: newID(), Ref: ContentRef{newID(), newID(), newID()}, SHA: strings.Repeat("a", 64), Model: strings.Repeat("1", 64), Kind: "voice", Label: "清晨", Engine: "indextts2"}
	files := a.updates()
	if !a.valid() || len(files) != 2 || *files[0].Content != a.Ref || files[1].Path != "speech/voices/v-"+a.Commit+"/profile.json" || !strings.Contains(*files[1].Text, a.Ref.VersionID) {
		t.Fatal("voice profile not pinned to audio")
	}
	a.Kind = "emotion"
	if a.valid() {
		t.Fatal("emotion cannot carry profile fields")
	}
	a.Label, a.Engine, a.Model = "", "", ""
	if !a.valid() || len(a.updates()) != 1 {
		t.Fatal("emotion must only add one reference")
	}
	a.Commit = "../outside"
	if a.valid() {
		t.Fatal("invalid id")
	}
}

func personalAudioSample() []byte {
	b := make([]byte, 44+3*16000*2)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[36:], "data")
	for i, v := range map[int]int{4: len(b) - 8, 16: 16, 20: 65537, 24: 16000, 28: 32000, 32: 2 + 16*65536, 40: len(b) - 44} {
		binary.LittleEndian.PutUint32(b[i:], uint32(v))
	}
	return b
}

func TestPersonalAudioWAV(t *testing.T) {
	b := personalAudioSample()
	if !validPersonalWAV(b) || validPersonalWAV(b[:44]) {
		t.Fatal("duration or size validation")
	}
	for _, i := range []int{0, 4, 16, 20, 22, 24, 32, 34, 40} {
		b[i] ^= 255
		if validPersonalWAV(b) {
			t.Fatalf("accepted modified field at %d", i)
		}
		b[i] ^= 255
	}
}

func TestPersonalAudioRegistrationRequiresFixedVersion(t *testing.T) {
	in := personalAudioInput{Commit: newID(), Revision: newID(), Kind: "emotion", SHA: strings.Repeat("b", 64)}
	for _, value := range []string{"", newID(), "vfa1_bad", "https://example.invalid", "vfa1_" + newID() + "/content"} {
		in.MediaID = value
		if _, ok := in.audio(); ok {
			t.Fatal("invalid audio handle", value)
		}
	}
	in.MediaID = "vfa1_" + newID()
	if a, ok := in.audio(); !ok || a.Ref != (ContentRef{}) || a.Commit != in.Commit || a.SHA != in.SHA {
		t.Fatal("unexpected inbound reference")
	}
}
