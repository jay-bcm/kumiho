package util

import (
	"fmt"
	"testing"

	"github.com/aha-hyeong/kumiho/backend/internal/model"
)

func TestVirtualPageIDRoundTrip(t *testing.T) {
	cid := "0bf40b8f-1508-4389-a3e9-eb12b6c2a9a9"
	id := FormatVirtualPageID(cid, 42)
	gotCID, gotNum, ok := ParseVirtualPageID(id)
	if !ok || gotCID != cid || gotNum != 42 {
		t.Fatalf("ParseVirtualPageID(%q) = (%q, %d, %v)", id, gotCID, gotNum, ok)
	}
	if _, _, ok := ParseVirtualPageID("f6156c39-eaaf-43e4-b06e-062a0543f9dc"); ok {
		t.Fatal("legacy UUID should not parse as virtual page ID")
	}
}

func TestPageManifestEncodeDecode(t *testing.T) {
	cid := "ch-1"
	pages := make([]model.Page, 120)
	for i := range pages {
		pages[i] = model.Page{
			ChapterID:  cid,
			PageNumber: i + 1,
			Path:       fmt.Sprintf("%04d.jpg", i),
		}
	}
	pages[5].Width = 800
	pages[5].Height = 1200

	blob, err := EncodePageManifest(pages)
	if err != nil {
		t.Fatalf("EncodePageManifest failed: %v", err)
	}
	// 120 pages should compress to < 600 bytes (vs ~23 KB in pages table + indexes)
	if len(blob) >= 600 {
		t.Fatalf("expected compact blob < 600 bytes, got %d", len(blob))
	}

	decoded, err := DecodePageManifest(cid, blob)
	if err != nil {
		t.Fatalf("DecodePageManifest failed: %v", err)
	}
	if len(decoded) != len(pages) {
		t.Fatalf("decoded len = %d, want %d", len(decoded), len(pages))
	}
	if decoded[0].ID != "ch-1:1" || decoded[0].Path != "0000.jpg" || decoded[0].Width != 0 {
		t.Fatalf("unexpected page 0: %+v", decoded[0])
	}
	if decoded[5].ID != "ch-1:6" || decoded[5].Width != 800 || decoded[5].Height != 1200 {
		t.Fatalf("unexpected page 5: %+v", decoded[5])
	}
}
